package payment

import (
	"fmt"
	"onlinestore/domain"
)

// PaymentGateway is the target payment interface (Strategy + Adapter).
type PaymentGateway interface {
	Charge(orderID string, cents int) (string, error)
}

// LegacyBankClient is an incompatible legacy banking SDK (Adaptee).
type LegacyBankClient struct {
	ShouldFail bool
	LastRef    string
	LastAmount int
}

// TransferCents performs a legacy transfer returning true on success.
func (c *LegacyBankClient) TransferCents(ref string, amount int) bool {
	if c.ShouldFail || amount <= 0 {
		return false
	}
	c.LastRef = ref
	c.LastAmount = amount
	return true
}

var _ = domain.ErrPaymentFailed

// StripeGateway implements PaymentGateway using a hypothetical Stripe service.
type StripeGateway struct{}

// Charge processes a payment via Stripe.
func (g *StripeGateway) Charge(orderID string, cents int) (string, error) {
	if cents <= 0 {
		return "", fmt.Errorf("%w: invalid cents amount", domain.ErrPaymentFailed)
	}
	return fmt.Sprintf("stripe:%s", orderID), nil
}

// LegacyBankAdapter wraps LegacyBankClient to conform to PaymentGateway.
type LegacyBankAdapter struct {
	client *LegacyBankClient
}

// NewLegacyBankAdapter creates a new LegacyBankAdapter.
func NewLegacyBankAdapter(client *LegacyBankClient) *LegacyBankAdapter {
	return &LegacyBankAdapter{client: client}
}

// Charge processes a payment using the legacy bank system.
func (a *LegacyBankAdapter) Charge(orderID string, cents int) (string, error) {
	if cents <= 0 {
		return "", fmt.Errorf("%w: invalid cents amount", domain.ErrPaymentFailed)
	}
	if a.client.TransferCents(orderID, cents) {
		return fmt.Sprintf("bank:%s", orderID), nil
	}
	return "", fmt.Errorf("%w: bank declined transaction", domain.ErrPaymentFailed)
}
