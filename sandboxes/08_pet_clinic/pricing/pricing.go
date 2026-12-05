package pricing

import (
	"fmt"

	domain "petclinic/domain"
)

// Treatment represents a billable veterinary service (Decorator + Strategy).
type Treatment interface {
	Description() string
	CostCents() int
	Bill(strategy BillingStrategy) int
}

// BaseConsultation is the starting consultation before add-on treatments.
type BaseConsultation struct {
	BaseCents int
}

func (b *BaseConsultation) Description() string { return "Consultation" }
func (b *BaseConsultation) CostCents() int      { return b.BaseCents }
func (b *BaseConsultation) Bill(strategy BillingStrategy) int {
	return strategy(b.CostCents())
}

// Validate checks if the BaseConsultation has valid data.
func (b *BaseConsultation) Validate() error {
	if b.BaseCents < 0 {
		return fmt.Errorf("%w: base cents cannot be negative", domain.ErrInvalidVisit)
	}
	return nil
}

// Vaccination decorator that adds a vaccination description and cost.
type Vaccination struct {
	treatment Treatment
}

func NewVaccination(t Treatment) *Vaccination {
	return &Vaccination{treatment: t}
}

func (v *Vaccination) Description() string {
	return v.treatment.Description() + ", Vaccination"
}
func (v *Vaccination) CostCents() int {
	return v.treatment.CostCents() + 2500
}
func (v *Vaccination) Bill(strategy BillingStrategy) int {
	return strategy(v.CostCents())
}

// LabWork decorator that adds a lab work description and cost.
type LabWork struct {
	treatment Treatment
}

func NewLabWork(t Treatment) *LabWork {
	return &LabWork{treatment: t}
}

func (l *LabWork) Description() string {
	return l.treatment.Description() + ", LabWork"
}
func (l *LabWork) CostCents() int {
	return l.treatment.CostCents() + 3500
}
func (l *LabWork) Bill(strategy BillingStrategy) int {
	return strategy(l.CostCents())
}

// BillingStrategy function type.
type BillingStrategy func(int) int

// StandardBilling returns the cents as is.
func StandardBilling(cents int) int {
	return cents
}

// EmergencyBilling returns the cents multiplied by 3/2.
func EmergencyBilling(cents int) int {
	return cents * 3 / 2
}

// VIPBilling returns the cents multiplied by 4/5.
func VIPBilling(cents int) int {
	return cents * 4 / 5
}
