package pricing

import (
	"testing"
)

func TestPricingDecorators(t *testing.T) {
	var _ Treatment = (*BaseConsultation)(nil)
	var _ Treatment = (*Vaccination)(nil)
	var _ Treatment = (*LabWork)(nil)

	tmt := NewLabWork(NewVaccination(&BaseConsultation{BaseCents: 5000}))
	if got := tmt.Description(); got != "Consultation, Vaccination, LabWork" {
		t.Fatalf("Description() = %q", got)
	}
	if got := tmt.CostCents(); got != 11000 { // 5000 + 2500 + 3500
		t.Fatalf("CostCents() = %d, want 11000", got)
	}
}

func TestBillingStrategies(t *testing.T) {
	if got := StandardBilling(11000); got != 11000 {
		t.Fatalf("StandardBilling = %d, want 11000", got)
	}
	if got := EmergencyBilling(11000); got != 16500 { // +50%
		t.Fatalf("EmergencyBilling = %d, want 16500", got)
	}
	if got := VIPBilling(11000); got != 8800 { // -20%
		t.Fatalf("VIPBilling = %d, want 8800", got)
	}
}

func TestTreatmentBillings(t *testing.T) {
	consultation := &BaseConsultation{BaseCents: 5000}
	vaccination := NewVaccination(consultation)
	labWork := NewLabWork(vaccination)

	strategy := StandardBilling
	bill := labWork.Bill(strategy)
	if bill != 11000 {
		t.Errorf("Expected bill for StandardBilling to be 11000, but got %d", bill)
	}

	strategy = EmergencyBilling
	bill = labWork.Bill(strategy)
	if bill != 16500 {
		t.Errorf("Expected bill for EmergencyBilling to be 16500, but got %d", bill)
	}

	strategy = VIPBilling
	bill = labWork.Bill(strategy)
	if bill != 8800 {
		t.Errorf("Expected bill for VIPBilling to be 8800, but got %d", bill)
	}
}
