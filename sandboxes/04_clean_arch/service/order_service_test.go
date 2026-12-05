package service_test

import (
	"testing"

	"github.com/equilibristofgo/gojig/sandboxes/04_clean_arch/domain"
	"github.com/equilibristofgo/gojig/sandboxes/04_clean_arch/repo"
	"github.com/equilibristofgo/gojig/sandboxes/04_clean_arch/service"
)

func TestPlaceOrderSuccess(t *testing.T) {
	productRepo := repo.NewMemoryProductRepo()
	_ = productRepo.Save(&domain.Product{
		ID:    "prod-1",
		Name:  "Mechanical Keyboard",
		Price: 120.0,
		Stock: 5, // Ensure there is enough stock
	})

	svc := service.NewOrderService(productRepo)
	order, err := svc.PlaceOrder("prod-1", 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if order.Total != 240.0 {
		t.Errorf("expected total 240.0, got %v", order.Total)
	}
}

func TestPlaceOrderInsufficientStock(t *testing.T) {
	productRepo := repo.NewMemoryProductRepo()
	_ = productRepo.Save(&domain.Product{
		ID:    "prod-2",
		Name:  "Gaming Mouse",
		Price: 60.0,
		Stock: 1,
	})

	svc := service.NewOrderService(productRepo)
	_, err := svc.PlaceOrder("prod-2", 3)
	if err != domain.ErrInsufficientStock {
		t.Fatalf("expected ErrInsufficientStock, got %v", err)
	}
}
