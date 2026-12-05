package notify

import (
	"fmt"
	"onlinestore/domain"
)

// OrderObserver receives notifications when an order is placed.
type OrderObserver interface {
	OnOrderPlaced(o domain.Order)
}

// Dispatcher broadcasts order events to registered observers.
type Dispatcher struct {
	observers []OrderObserver
}

// Register adds an observer to the dispatcher's list of observers.
func (d *Dispatcher) Register(observer OrderObserver) {
	d.observers = append(d.observers, observer)
}

// Publish sends an order notification to all registered observers.
func (d *Dispatcher) Publish(order domain.Order) {
	for _, observer := range d.observers {
		observer.OnOrderPlaced(order)
	}
}

// EmailNotifier notifies observers via email.
type EmailNotifier struct {
	SentOrderIDs []string
}

// OnOrderPlaced implements the OrderObserver interface.
func (e *EmailNotifier) OnOrderPlaced(order domain.Order) {
	e.SentOrderIDs = append(e.SentOrderIDs, order.ID)
}

// AuditLogNotifier logs order details to a file or console.
type AuditLogNotifier struct {
	Entries []string
}

// OnOrderPlaced implements the OrderObserver interface.
func (a *AuditLogNotifier) OnOrderPlaced(order domain.Order) {
	entry := fmt.Sprintf("%s:%d", order.ID, order.TotalCents)
	a.Entries = append(a.Entries, entry)
}
