package saga

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/equilibristofgo/gojig/sandboxes/10_sagas/broker"
	"github.com/equilibristofgo/gojig/sandboxes/10_sagas/store"
)

// ErrInvalidOrderRequest is returned when StartOrder receives invalid order fields.
var ErrInvalidOrderRequest = errors.New("invalid order saga request")

// OrderRequest is the input payload to start an order fulfillment saga.
type OrderRequest struct {
	OrderID     string `json:"order_id"`
	SKU         string `json:"sku"`
	Quantity    int    `json:"quantity"`
	AmountCents int64  `json:"amount_cents"`
}

// OrderSagaOrchestrator coordinates Inventory and Payment microservices over MQTT topics
// and persists saga progress in SagaStore with automatic compensation on payment failure.
type OrderSagaOrchestrator struct {
	mqtt  broker.MQTTBroker
	store store.SagaStore
}

// NewOrderSagaOrchestrator wires MQTT topic subscriptions for saga completion and compensation.
func NewOrderSagaOrchestrator(mqtt broker.MQTTBroker, st store.SagaStore) *OrderSagaOrchestrator {
	o := &OrderSagaOrchestrator{mqtt: mqtt, store: st}

	mqtt.Subscribe("inventory/reserved", func(_ string, payload []byte) {
		var req OrderRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return
		}
		if cur, err := o.store.Get(context.Background(), req.OrderID); err == nil {
			cur.LastStep = "inventory/reserved"
			_ = o.store.Upsert(context.Background(), cur)
		}
		_ = o.mqtt.Publish("payment/charge", payload)
	})

	mqtt.Subscribe("payment/succeeded", func(_ string, payload []byte) {
		var req OrderRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return
		}
		if cur, err := o.store.Get(context.Background(), req.OrderID); err == nil {
			cur.Status = store.StatusCompleted
			cur.LastStep = "payment/succeeded"
			_ = o.store.Upsert(context.Background(), cur)
		}
	})

	mqtt.Subscribe("payment/failed", func(_ string, payload []byte) {
		var req OrderRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return
		}
		_ = o.mqtt.Publish("inventory/compensate", payload)
		if cur, err := o.store.Get(context.Background(), req.OrderID); err == nil {
			cur.Status = store.StatusCompensated
			cur.LastStep = "inventory/compensate"
			_ = o.store.Upsert(context.Background(), cur)
		}
	})

	return o
}

// StartOrder validates req, persists PENDING state, emits orders/created and inventory/reserve over MQTT,
// and returns the resulting SagaState.
func (o *OrderSagaOrchestrator) StartOrder(ctx context.Context, req OrderRequest) (store.SagaState, error) {
	if req.OrderID == "" || req.SKU == "" || req.Quantity <= 0 || req.AmountCents <= 0 {
		return store.SagaState{}, ErrInvalidOrderRequest
	}
	initial := store.SagaState{
		OrderID:     req.OrderID,
		SKU:         req.SKU,
		Quantity:    req.Quantity,
		AmountCents: req.AmountCents,
		Status:      store.StatusPending,
		LastStep:    "orders/created",
	}
	if err := o.store.Upsert(ctx, initial); err != nil {
		return store.SagaState{}, err
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return store.SagaState{}, err
	}
	if err := o.mqtt.Publish("orders/created", payload); err != nil {
		return store.SagaState{}, err
	}
	if err := o.mqtt.Publish("inventory/reserve", payload); err != nil {
		return store.SagaState{}, err
	}
	return o.store.Get(ctx, req.OrderID)
}

// GetOrder returns the persisted SagaState for orderID.
func (o *OrderSagaOrchestrator) GetOrder(ctx context.Context, orderID string) (store.SagaState, error) {
	return o.store.Get(ctx, orderID)
}
