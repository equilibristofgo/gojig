package saga_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/equilibristofgo/gojig/sandboxes/10_sagas/api"
	"github.com/equilibristofgo/gojig/sandboxes/10_sagas/broker"
	"github.com/equilibristofgo/gojig/sandboxes/10_sagas/saga"
	"github.com/equilibristofgo/gojig/sandboxes/10_sagas/store"
)

func wireMockMicroservices(mqtt broker.MQTTBroker, failPayment bool) (compensated *int) {
	compCount := 0
	mqtt.Subscribe("inventory/reserve", func(_ string, payload []byte) {
		_ = mqtt.Publish("inventory/reserved", payload)
	})
	mqtt.Subscribe("inventory/compensate", func(_ string, _ []byte) {
		compCount++
	})
	mqtt.Subscribe("payment/charge", func(_ string, payload []byte) {
		if failPayment {
			_ = mqtt.Publish("payment/failed", payload)
			return
		}
		_ = mqtt.Publish("payment/succeeded", payload)
	})
	return &compCount
}

func TestOrderSagaCompletedAndCompensated(t *testing.T) {
	// 1. Happy path -> COMPLETED
	mqtt1 := broker.NewMemoryMQTTBroker()
	st1 := store.NewMemorySagaStore()
	comp1 := wireMockMicroservices(mqtt1, false)
	orch1 := saga.NewOrderSagaOrchestrator(mqtt1, st1)

	got, err := orch1.StartOrder(context.Background(), saga.OrderRequest{
		OrderID: "ord-100", SKU: "GOPHER-MUG", Quantity: 2, AmountCents: 3500,
	})
	if err != nil {
		t.Fatalf("StartOrder happy path: %v", err)
	}
	if got.Status != store.StatusCompleted || *comp1 != 0 {
		t.Fatalf("expected COMPLETED with 0 compensations, got %s (comp=%d)", got.Status, *comp1)
	}

	// 2. Payment failure -> automatic MQTT inventory/compensate -> COMPENSATED
	mqtt2 := broker.NewMemoryMQTTBroker()
	st2 := store.NewMemorySagaStore()
	comp2 := wireMockMicroservices(mqtt2, true)
	orch2 := saga.NewOrderSagaOrchestrator(mqtt2, st2)

	got2, err := orch2.StartOrder(context.Background(), saga.OrderRequest{
		OrderID: "ord-200", SKU: "GOPHER-MUG", Quantity: 1, AmountCents: 999999,
	})
	if err != nil {
		t.Fatalf("StartOrder compensation path: %v", err)
	}
	if got2.Status != store.StatusCompensated || *comp2 != 1 {
		t.Fatalf("expected COMPENSATED with 1 compensation, got %s (comp=%d)", got2.Status, *comp2)
	}
}

func TestHTTPAPIStartAndGetSaga(t *testing.T) {
	mqtt := broker.NewMemoryMQTTBroker()
	st := store.NewMemorySagaStore()
	wireMockMicroservices(mqtt, false)
	srv := api.NewServer(saga.NewOrderSagaOrchestrator(mqtt, st))

	// POST /sagas/orders
	body := `{"order_id":"ord-api-1","sku":"GO-BOOK","quantity":1,"amount_cents":4200}`
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sagas/orders", bytes.NewBufferString(body)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /sagas/orders: expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}

	// GET /sagas/orders/ord-api-1
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sagas/orders/ord-api-1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /sagas/orders/ord-api-1: expected 200, got %d", rec.Code)
	}
	var stResp store.SagaState
	if err := json.NewDecoder(rec.Body).Decode(&stResp); err != nil || stResp.Status != store.StatusCompleted {
		t.Fatalf("unexpected saga state: %+v (err=%v)", stResp, err)
	}

	// GET /sagas/orders/missing -> 404
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sagas/orders/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET missing: expected 404, got %d", rec.Code)
	}
}

func ExampleNewOrderSagaOrchestrator() {
	mqtt := broker.NewMemoryMQTTBroker()
	st := store.NewMemorySagaStore()
	wireMockMicroservices(mqtt, false)
	orch := saga.NewOrderSagaOrchestrator(mqtt, st)
	state, _ := orch.StartOrder(context.Background(), saga.OrderRequest{
		OrderID: "ord-ex", SKU: "JIG-01", Quantity: 1, AmountCents: 1500,
	})
	fmt.Println(state.Status, len(mqtt.PublishedTopics()))
	// Output: COMPLETED 5
}
