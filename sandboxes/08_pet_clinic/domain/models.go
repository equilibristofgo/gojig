package domain

import (
	"errors"
	"fmt"
)

var (
	ErrInvalidOwner = errors.New("invalid owner")
	ErrInvalidPet   = errors.New("invalid pet")
	ErrInvalidVisit = errors.New("invalid visit")
	ErrNotFound     = errors.New("not found")
)

// Owner represents a pet owner registered at the clinic.
type Owner struct {
	ID    string
	Name  string
	Email string
}

// Pet represents a patient animal belonging to an Owner.
type Pet struct {
	ID      string
	OwnerID string
	Name    string
	Species string
}

// Visit represents a scheduled or completed clinic appointment.
type Visit struct {
	ID          string
	PetID       string
	Description string
	TotalCents  int
}

// NewOwner creates a new Owner instance with validation.
func NewOwner(id, name, email string) (Owner, error) {
	if id == "" || name == "" || email == "" {
		return Owner{}, fmt.Errorf("%w: ID, Name, and Email must not be empty", ErrInvalidOwner)
	}
	return Owner{ID: id, Name: name, Email: email}, nil
}

// NewPet creates a new Pet instance with validation.
func NewPet(id, ownerID, name, species string) (Pet, error) {
	if id == "" || ownerID == "" || name == "" || species == "" {
		return Pet{}, fmt.Errorf("%w: ID, OwnerID, Name, and Species must not be empty", ErrInvalidPet)
	}
	return Pet{ID: id, OwnerID: ownerID, Name: name, Species: species}, nil
}

// NewVisit creates a new Visit instance with validation.
func NewVisit(id, petID, description string, totalCents int) (Visit, error) {
	if id == "" || petID == "" || description == "" || totalCents < 0 {
		return Visit{}, fmt.Errorf("%w: ID, PetID, Description, and TotalCents must not be empty or negative", ErrInvalidVisit)
	}
	return Visit{ID: id, PetID: petID, Description: description, TotalCents: totalCents}, nil
}
