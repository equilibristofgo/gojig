package checkout

import (
	"onlinestore/discount"
	"onlinestore/domain"
	"onlinestore/inventory"
	"onlinestore/notify"
	"onlinestore/payment"
)

// PlaceOrderRequest holds the inputs for a checkout transaction.
type PlaceOrderRequest struct {
	OrderID    string
	CustomerID string
	SKU        string
	Quantity   int
	Calculator discount.PriceCalculator
	Shipping   discount.ShippingStrategy
}

// Service is the Checkout Facade coordinating stock, pricing, payment, and notifications.
type Service struct {
	stock      *inventory.StockManager
	gateway    payment.PaymentGateway
	dispatcher *notify.Dispatcher
}

// NewService constructs a Checkout Facade backed by its 3 collaborator ports.
func NewService(stock *inventory.StockManager, gateway payment.PaymentGateway, dispatcher *notify.Dispatcher) *Service {
	return &Service{
		stock:      stock,
		gateway:    gateway,
		dispatcher: dispatcher,
	}
}

// PlaceOrder reserves stock, prices the cart, charges payment (rolling back stock on
// failure), and publishes the completed order to observers.
func (s *Service) PlaceOrder(req PlaceOrderRequest) (domain.Order, error) {
	if err := s.stock.Reserve(req.SKU, req.Quantity); err != nil {
		return domain.Order{}, err
	}

	sub := req.Calculator.SubtotalCents()
	total := sub + req.Shipping(sub)
	order, err := domain.NewOrder(req.OrderID, req.CustomerID, req.SKU, req.Quantity, total, req.Calculator.Summary())
	if err != nil {
		s.stock.Release(req.SKU, req.Quantity)
		return domain.Order{}, err
	}

	receipt, err := s.gateway.Charge(order.ID, order.TotalCents)
	if err != nil {
		s.stock.Release(req.SKU, req.Quantity)
		return domain.Order{}, err
	}

	order.ReceiptID = receipt
	s.dispatcher.Publish(*order)
	return *order, nil
}
