package discount

import "fmt"

// PriceCalculator computes a cart subtotal and summary (Decorator interface).
type PriceCalculator interface {
	Summary() string
	SubtotalCents() int
}

// ShippingStrategy computes shipping fee in cents given a subtotal (Strategy).
type ShippingStrategy func(subtotalCents int) int

// BaseCart is the starting cart total before decorators.
type BaseCart struct {
	Label      string
	TotalCents int
}

func (b *BaseCart) Summary() string    { return b.Label }
func (b *BaseCart) SubtotalCents() int { return b.TotalCents }

// CouponDiscount applies a percentage discount decorator.
type CouponDiscount struct {
	inner   PriceCalculator
	percent int
}

// NewCouponDiscount wraps a PriceCalculator with a percentage discount.
func NewCouponDiscount(inner PriceCalculator, percent int) *CouponDiscount {
	return &CouponDiscount{inner: inner, percent: percent}
}

func (c *CouponDiscount) Summary() string {
	return c.inner.Summary() + fmt.Sprintf(", Coupon(-%d%%)", c.percent)
}

func (c *CouponDiscount) SubtotalCents() int {
	sub := c.inner.SubtotalCents()
	return sub - (sub * c.percent / 100)
}

// GiftWrap adds 300 cents for gift wrapping.
type GiftWrap struct {
	inner PriceCalculator
}

// NewGiftWrap wraps a PriceCalculator with gift wrapping.
func NewGiftWrap(inner PriceCalculator) *GiftWrap {
	return &GiftWrap{inner: inner}
}

func (g *GiftWrap) Summary() string {
	return g.inner.Summary() + ", GiftWrap"
}

func (g *GiftWrap) SubtotalCents() int {
	return g.inner.SubtotalCents() + 300
}

// StandardShipping charges 500 cents, or 0 for orders >= 5000 cents.
func StandardShipping(subtotalCents int) int {
	if subtotalCents >= 5000 {
		return 0
	}
	return 500
}

// ExpressShipping charges a flat 1500 cents.
func ExpressShipping(_ int) int {
	return 1500
}
