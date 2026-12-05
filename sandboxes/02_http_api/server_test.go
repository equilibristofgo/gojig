package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCreateUserValidAge(t *testing.T) {
	store := NewMemoryUserStore()
	server := NewServer(store)

	reqBody := `{"name":"Charlie","email":"charlie@example.com","age":25}`
	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewBufferString(reqBody))
	rec := httptest.NewRecorder()

	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
	}

	var created User
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("failed to decode created user: %v", err)
	}

	if created.Age != 25 {
		t.Errorf("expected age 25, got %d", created.Age)
	}
}

func TestCreateUserInvalidAge(t *testing.T) {
	store := NewMemoryUserStore()
	server := NewServer(store)

	reqBody := `{"name":"David","email":"david@example.com","age":17}`
	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewBufferString(reqBody))
	rec := httptest.NewRecorder()

	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request, got %d", rec.Code)
	}
}
