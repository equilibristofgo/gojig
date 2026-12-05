package service

import (
	"fmt"

	"github.com/equilibristofgo/gojig/sandboxes/04_clean_arch/domain"
	"github.com/equilibristofgo/gojig/sandboxes/04_clean_arch/repo"
)

type OrderService struct {
	products repo.ProductRepository
	nextID   int
}

func NewOrderService(products repo.ProductRepository) *OrderService {
	return &OrderService{
		products: products,
		nextID:   1,
	}
}

func (s *OrderService) PlaceOrder(productID string, quantity int) (*domain.Order, error) {
	if quantity <= 0 {
		return nil, domain.ErrInvalidQuantity
	}

	product, err := s.products.FindByID(productID)
	if err != nil {
		return nil, err
	}

	if product.Stock < quantity {
		return nil, domain.ErrInsufficientStock
	}

	product.Stock -= quantity

	order := &domain.Order{
		ID:        fmt.Sprintf("ord-%d", s.nextID),
		ProductID: product.ID,
		Quantity:  quantity,
		Total:     product.Price * float64(quantity),
	}
	s.nextID++

	return order, nil
}
