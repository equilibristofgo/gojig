package discount

import "testing"

func TestCartDecorators(t *testing.T) {
	var _ PriceCalculator = (*BaseCart)(nil)
	var _ PriceCalculator = (*CouponDiscount)(nil)
	var _ PriceCalculator = (*GiftWrap)(nil)

	base := &BaseCart{Label: "Keyboard x2", TotalCents: 10000}
	calc := NewGiftWrap(NewCouponDiscount(base, 10)) // 10000 - 10% = 9000 + 300 = 9300
	if got := calc.SubtotalCents(); got != 9300 {
		t.Fatalf("SubtotalCents() = %d, want 9300", got)
	}
	if got := calc.Summary(); got != "Keyboard x2, Coupon(-10%), GiftWrap" {
		t.Fatalf("Summary() = %q", got)
	}
}

func TestShippingStrategies(t *testing.T) {
	if got := StandardShipping(4000); got != 500 {
		t.Fatalf("StandardShipping(4000) = %d, want 500", got)
	}
	if got := StandardShipping(5000); got != 0 { // free shipping at >=5000 cents!
		t.Fatalf("StandardShipping(5000) = %d, want 0", got)
	}
	if got := ExpressShipping(10000); got != 1500 {
		t.Fatalf("ExpressShipping(10000) = %d, want 1500", got)
	}
}

func TestStandardShippingBoundary(t *testing.T) {
	if got := StandardShipping(4999); got != 500 {
		t.Fatalf("StandardShipping(4999) = %d, want 500", got)
	}
	if got := StandardShipping(5001); got != 0 {
		t.Fatalf("StandardShipping(5001) = %d, want 0", got)
	}
}
