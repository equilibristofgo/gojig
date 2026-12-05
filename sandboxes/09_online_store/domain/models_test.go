package domain

import (
	"errors"
	"testing"
)

func TestNewProductValidation(t *testing.T) {
	p, err := NewProduct("SKU-1", "Mechanical Keyboard", 9900)
	if err != nil || p.SKU != "SKU-1" || p.PriceCents != 9900 {
		t.Fatalf("valid product failed: %+v err=%v", p, err)
	}
	if _, err := NewProduct("SKU-FREE", "Sticker", 0); err != nil {
		t.Fatalf("0-cent product should be allowed: %v", err)
	}
	if _, err := NewProduct("", "Keyboard", 100); !errors.Is(err, ErrInvalidProduct) {
		t.Fatalf("expected ErrInvalidProduct for empty SKU, got %v", err)
	}
	if _, err := NewProduct("SKU-1", "", 100); !errors.Is(err, ErrInvalidProduct) {
		t.Fatalf("expected ErrInvalidProduct for empty Name, got %v", err)
	}
	if _, err := NewProduct("SKU-1", "Keyboard", -1); !errors.Is(err, ErrInvalidProduct) {
		t.Fatalf("expected ErrInvalidProduct for negative price, got %v", err)
	}
}

func TestNewOrderValidation(t *testing.T) {
	o, err := NewOrder("ORD-1", "CUST-1", "SKU-1", 2, 19800, "Cart")
	if err != nil || o.Quantity != 2 || o.TotalCents != 19800 {
		t.Fatalf("valid order failed: %+v err=%v", o, err)
	}
	if _, err := NewOrder("ORD-2", "CUST-1", "SKU-1", 1, 0, "Free"); err != nil {
		t.Fatalf("0-cent order should be allowed: %v", err)
	}
	if _, err := NewOrder("", "CUST-1", "SKU-1", 1, 100, "x"); !errors.Is(err, ErrInvalidOrder) {
		t.Fatalf("expected ErrInvalidOrder for empty ID, got %v", err)
	}
	if _, err := NewOrder("ORD-1", "", "SKU-1", 1, 100, "x"); !errors.Is(err, ErrInvalidOrder) {
		t.Fatalf("expected ErrInvalidOrder for empty CustomerID, got %v", err)
	}
	if _, err := NewOrder("ORD-1", "CUST-1", "", 1, 100, "x"); !errors.Is(err, ErrInvalidOrder) {
		t.Fatalf("expected ErrInvalidOrder for empty SKU, got %v", err)
	}
	if _, err := NewOrder("ORD-1", "CUST-1", "SKU-1", 0, 100, "x"); !errors.Is(err, ErrInvalidOrder) {
		t.Fatalf("expected ErrInvalidOrder for qty=0, got %v", err)
	}
	if _, err := NewOrder("ORD-1", "CUST-1", "SKU-1", 1, -5, "x"); !errors.Is(err, ErrInvalidOrder) {
		t.Fatalf("expected ErrInvalidOrder for negative total, got %v", err)
	}
}

