package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCreateUserValidAge(t *testing.T) {
	store := NewMemoryUserStore()
	server := NewServer(store)

	reqBody := `{"name":"Charlie","email":"charlie@example.com","age":25,"priority":"high"}`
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

func TestCreateUserInvalidInputs(t *testing.T) {
	store := NewMemoryUserStore()
	server := NewServer(store)

	cases := []string{
		`{not-json`,
		`{"name":"NoEmail","email":"","age":25,"priority":"low"}`,
		`{"name":"David","email":"david@example.com","age":17,"priority":"low"}`,
		`{"name":"BadPrio","email":"p@example.com","age":22,"priority":"urgent"}`,
	}

	for _, body := range cases {
		req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %s: expected 400 Bad Request, got %d", body, rec.Code)
		}
	}
}

func TestGetListAndFilterUsers(t *testing.T) {
	store := NewMemoryUserStore()
	server := NewServer(store)

	if err := store.Create(&User{ID: "u1", Email: "a@example.com", Name: "Alice", Age: 30, Priority: "high"}); err != nil {
		t.Fatalf("seed u1: %v", err)
	}
	if err := store.Create(&User{ID: "u2", Email: "b@example.com", Name: "Bob", Age: 28, Priority: "low"}); err != nil {
		t.Fatalf("seed u2: %v", err)
	}

	// GET /users
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /users: expected 200, got %d", rec.Code)
	}
	var all []*User
	if err := json.NewDecoder(rec.Body).Decode(&all); err != nil || len(all) != 2 {
		t.Fatalf("GET /users: expected 2 users, got %d (err=%v)", len(all), err)
	}

	// GET /users/u1 (found) and /users/missing (404)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/u1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /users/u1: expected 200, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /users/missing: expected 404, got %d", rec.Code)
	}

	// GET /users/priority/?priority=high and missing param (400)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/priority/?priority=high", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /users/priority/?priority=high: expected 200, got %d", rec.Code)
	}
	var high []*User
	if err := json.NewDecoder(rec.Body).Decode(&high); err != nil || len(high) != 1 || high[0].ID != "u1" {
		t.Fatalf("unexpected priority filter result: %+v (err=%v)", high, err)
	}

	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/priority/", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("GET /users/priority/ without query: expected 400, got %d", rec.Code)
	}
}

func ExampleNewServer() {
	store := NewMemoryUserStore()
	srv := NewServer(store)

	req := httptest.NewRequest(http.MethodPost, "/users", bytes.NewBufferString(`{"name":"Ada","email":"ada@example.com","age":30,"priority":"high"}`))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	fmt.Println(rec.Code)
	// Output: 201
}
