package main

import (
	"context"
	"testing"
	"time"
)

type mockLimiter struct {
	calls int
}

func (m *mockLimiter) Take() time.Time {
	m.calls++
	return time.Now()
}

func TestAPIGatewayHandleRequest(t *testing.T) {
	mock := &mockLimiter{}
	gw := NewAPIGateway(mock)

	resp, err := gw.HandleRequest(context.Background(), "client-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if mock.calls != 1 {
		t.Errorf("expected 1 call to Take(), got %d", mock.calls)
	}

	if len(resp) == 0 {
		t.Errorf("expected non-empty response")
	}
}

