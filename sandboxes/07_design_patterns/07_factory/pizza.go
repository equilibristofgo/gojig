package pizzastore

import (
	"errors"
)

// Pizza represents a prepared pizza.
type Pizza struct {
	Name  string
	Dough string
	Sauce string
}

// PizzaFactory is an interface for creating pizzas.
type PizzaFactory interface {
	CreatePizza(kind string) (Pizza, error)
}

// NYPizzaFactory implements PizzaFactory for New York style pizzas.
type NYPizzaFactory struct{}

func (f *NYPizzaFactory) CreatePizza(kind string) (Pizza, error) {
	switch kind {
	case "cheese":
		return Pizza{Name: "NY Style Cheese", Dough: "thin crust", Sauce: "marinara"}, nil
	case "veggie":
		return Pizza{Name: "NY Style Veggie", Dough: "thin crust", Sauce: "marinara"}, nil
	default:
		return Pizza{}, errors.New("unknown pizza")
	}
}

// ChicagoPizzaFactory implements PizzaFactory for Chicago style pizzas.
type ChicagoPizzaFactory struct{}

func (f *ChicagoPizzaFactory) CreatePizza(kind string) (Pizza, error) {
	switch kind {
	case "cheese":
		return Pizza{Name: "Chicago Deep Dish Cheese", Dough: "thick crust", Sauce: "plum tomato"}, nil
	default:
		return Pizza{}, errors.New("unknown pizza")
	}
}

// PizzaStore represents a store that can order pizzas.
type PizzaStore struct {
	factory PizzaFactory
}

// NewPizzaStore creates a new PizzaStore with the given factory.
func NewPizzaStore(factory PizzaFactory) *PizzaStore {
	return &PizzaStore{factory: factory}
}

// OrderPizza orders a pizza based on the kind.
func (ps *PizzaStore) OrderPizza(kind string) (Pizza, error) {
	return ps.factory.CreatePizza(kind)
}
