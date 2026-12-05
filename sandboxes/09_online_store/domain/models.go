package domain

import (
	"errors"
	"fmt"
)

var (
	ErrInvalidProduct = errors.New("invalid product")
	ErrInvalidOrder   = errors.New("invalid order")
	ErrOutOfStock     = errors.New("out of stock")
	ErrPaymentFailed  = errors.New("payment failed")
)

// Product represents an item sold in the online store.
type Product struct {
	SKU        string
	Name       string
	PriceCents int
}

// Order represents a completed or pending customer order.
type Order struct {
	ID         string
	CustomerID string
	SKU        string
	Quantity   int
	TotalCents int
	Summary    string
	ReceiptID  string
}

// NewProduct creates a new Product instance with validation.
func NewProduct(sku, name string, priceCents int) (*Product, error) {
	if sku == "" {
		return nil, fmt.Errorf("%w: empty SKU", ErrInvalidProduct)
	}
	if name == "" {
		return nil, fmt.Errorf("%w: empty Name", ErrInvalidProduct)
	}
	if priceCents < 0 {
		return nil, fmt.Errorf("%w: negative price", ErrInvalidProduct)
	}
	return &Product{SKU: sku, Name: name, PriceCents: priceCents}, nil
}

// NewOrder creates a new Order instance with validation.
func NewOrder(id, customerID, sku string, quantity, totalCents int, summary string) (*Order, error) {
	if id == "" {
		return nil, fmt.Errorf("%w: empty ID", ErrInvalidOrder)
	}
	if customerID == "" {
		return nil, fmt.Errorf("%w: empty CustomerID", ErrInvalidOrder)
	}
	if sku == "" {
		return nil, fmt.Errorf("%w: empty SKU", ErrInvalidOrder)
	}
	if quantity <= 0 {
		return nil, fmt.Errorf("%w: invalid quantity", ErrInvalidOrder)
	}
	if totalCents < 0 {
		return nil, fmt.Errorf("%w: negative total", ErrInvalidOrder)
	}
	return &Order{
		ID:         id,
		CustomerID: customerID,
		SKU:        sku,
		Quantity:   quantity,
		TotalCents: totalCents,
		Summary:    summary,
	}, nil
}
