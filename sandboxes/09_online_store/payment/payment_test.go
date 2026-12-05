package payment

import (
	"errors"
	"testing"

	"onlinestore/domain"
)

func TestStripeGateway(t *testing.T) {
	var _ PaymentGateway = (*StripeGateway)(nil)
	gw := &StripeGateway{}
	receipt, err := gw.Charge("ORD-1", 5000)
	if err != nil || receipt != "stripe:ORD-1" {
		t.Fatalf("Charge valid = %q err=%v", receipt, err)
	}
	if _, err := gw.Charge("ORD-1", 0); !errors.Is(err, domain.ErrPaymentFailed) {
		t.Fatalf("expected ErrPaymentFailed for 0 cents, got %v", err)
	}
	if _, err := gw.Charge("ORD-1", -10); !errors.Is(err, domain.ErrPaymentFailed) {
		t.Fatalf("expected ErrPaymentFailed for negative cents, got %v", err)
	}
}

func TestLegacyBankAdapter(t *testing.T) {
	var _ PaymentGateway = (*LegacyBankAdapter)(nil)
	bank := &LegacyBankClient{}
	adapter := NewLegacyBankAdapter(bank)

	receipt, err := adapter.Charge("ORD-2", 7500)
	if err != nil || receipt != "bank:ORD-2" || bank.LastRef != "ORD-2" || bank.LastAmount != 7500 {
		t.Fatalf("adapter Charge = %q err=%v bank=%+v", receipt, err, bank)
	}

	bank.ShouldFail = true
	if _, err := adapter.Charge("ORD-3", 7500); !errors.Is(err, domain.ErrPaymentFailed) {
		t.Fatalf("expected ErrPaymentFailed when bank declines, got %v", err)
	}
}

// <<<<<<< SEARCH
func TestLegacyBankAdapter_ErrorHandling(t *testing.T) {
	bank := &LegacyBankClient{ShouldFail: true}
	adapter := NewLegacyBankAdapter(bank)

	receipt, err := adapter.Charge("ORD-4", 7500)
	if err == nil {
		t.Fatalf("expected ErrPaymentFailed when bank declines, got nil")
	}
	if !errors.Is(err, domain.ErrPaymentFailed) {
		t.Fatalf("expected ErrPaymentFailed, got %v", err)
	}
	if receipt != "" {
		t.Fatalf("expected empty receipt, got %q", receipt)
	}
}

// =======
// >>>>>>> REPLACE
