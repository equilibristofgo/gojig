package notify

import (
	"testing"

	"onlinestore/domain"
)

func TestDispatcherAndObservers(t *testing.T) {
	var _ OrderObserver = (*EmailNotifier)(nil)
	var _ OrderObserver = (*AuditLogNotifier)(nil)

	d := &Dispatcher{}
	email := &EmailNotifier{}
	audit := &AuditLogNotifier{}
	d.Register(email)
	d.Register(audit)

	ord, _ := domain.NewOrder("ORD-1", "CUST-1", "SKU-1", 1, 5000, "Keyboard")
	d.Publish(*ord)

	if len(email.SentOrderIDs) != 1 || email.SentOrderIDs[0] != "ORD-1" {
		t.Fatalf("email.SentOrderIDs = %v, want [ORD-1]", email.SentOrderIDs)
	}
	if len(audit.Entries) != 1 || audit.Entries[0] != "ORD-1:5000" {
		t.Fatalf("audit.Entries = %v, want [ORD-1:5000]", audit.Entries)
	}
}

func TestDispatcherMultiplePublishes(t *testing.T) {
	d := &Dispatcher{}
	audit := &AuditLogNotifier{}
	d.Register(audit)

	o1, _ := domain.NewOrder("ORD-1", "C1", "S1", 1, 100, "A")
	o2, _ := domain.NewOrder("ORD-2", "C1", "S1", 1, 200, "B")
	d.Publish(*o1)
	d.Publish(*o2)
	if len(audit.Entries) != 2 {
		t.Fatalf("expected 2 audit entries, got %d", len(audit.Entries))
	}
}
