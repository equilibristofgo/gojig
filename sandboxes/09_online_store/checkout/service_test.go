package checkout

import (
	"errors"
	"testing"

	"onlinestore/discount"
	"onlinestore/domain"
	"onlinestore/inventory"
	"onlinestore/notify"
	"onlinestore/payment"
)

func TestCheckoutSuccessFlow(t *testing.T) {
	stock := inventory.NewStockManager(map[string]int{"SKU-KB": 3})
	bank := &payment.LegacyBankClient{}
	gw := payment.NewLegacyBankAdapter(bank)
	disp := &notify.Dispatcher{}
	email := &notify.EmailNotifier{}
	audit := &notify.AuditLogNotifier{}
	disp.Register(email)
	disp.Register(audit)

	svc := NewService(stock, gw, disp)
	calc := discount.NewGiftWrap(discount.NewCouponDiscount(&discount.BaseCart{Label: "KB x2", TotalCents: 10000}, 10)) // 9300
	order, err := svc.PlaceOrder(PlaceOrderRequest{
		OrderID:    "ORD-100",
		CustomerID: "CUST-1",
		SKU:        "SKU-KB",
		Quantity:   2,
		Calculator: calc,
		Shipping:   discount.StandardShipping, // >= 5000 -> 0
	})
	if err != nil {
		t.Fatalf("PlaceOrder failed: %v", err)
	}
	if order.TotalCents != 9300 || order.ReceiptID != "bank:ORD-100" {
		t.Fatalf("unexpected order: %+v", order)
	}
	if stock.Available("SKU-KB") != 1 {
		t.Fatalf("expected 1 remaining in stock, got %d", stock.Available("SKU-KB"))
	}
	if len(email.SentOrderIDs) != 1 || len(audit.Entries) != 1 {
		t.Fatalf("expected observers notified: email=%v audit=%v", email.SentOrderIDs, audit.Entries)
	}
}

func TestCheckoutRollbackStockOnPaymentFailure(t *testing.T) {
	stock := inventory.NewStockManager(map[string]int{"SKU-KB": 3})
	bank := &payment.LegacyBankClient{ShouldFail: true}
	gw := payment.NewLegacyBankAdapter(bank)
	disp := &notify.Dispatcher{}
	audit := &notify.AuditLogNotifier{}
	disp.Register(audit)

	svc := NewService(stock, gw, disp)
	calc := &discount.BaseCart{Label: "KB x1", TotalCents: 4000}
	_, err := svc.PlaceOrder(PlaceOrderRequest{
		OrderID:    "ORD-FAIL",
		CustomerID: "CUST-1",
		SKU:        "SKU-KB",
		Quantity:   2,
		Calculator: calc,
		Shipping:   discount.ExpressShipping,
	})
	if !errors.Is(err, domain.ErrPaymentFailed) {
		t.Fatalf("expected ErrPaymentFailed, got %v", err)
	}
	// Crucial transactional invariant: stock MUST be released back to 3!
	if got := stock.Available("SKU-KB"); got != 3 {
		t.Fatalf("expected stock rolled back to 3 after payment failure, got %d", got)
	}
	if len(audit.Entries) != 0 {
		t.Fatalf("observers must NOT be notified on failed payment: %v", audit.Entries)
	}
}

func TestCheckoutOutOfStock(t *testing.T) {
	stock := inventory.NewStockManager(map[string]int{"SKU-KB": 1})
	svc := NewService(stock, &payment.StripeGateway{}, &notify.Dispatcher{})
	_, err := svc.PlaceOrder(PlaceOrderRequest{
		OrderID:    "ORD-OOS",
		CustomerID: "CUST-1",
		SKU:        "SKU-KB",
		Quantity:   5,
		Calculator: &discount.BaseCart{Label: "KB", TotalCents: 1000},
		Shipping:   discount.StandardShipping,
	})
	if !errors.Is(err, domain.ErrOutOfStock) {
		t.Fatalf("expected ErrOutOfStock, got %v", err)
	}
}
