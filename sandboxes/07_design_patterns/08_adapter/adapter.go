package duckadapter

import (
	"fmt"
)

// Duck is the target interface expected by the pond simulator.
type Duck interface {
	Quack() string
	Fly() string
}

// Turkey is an incompatible adaptee interface.
type Turkey interface {
	Gobble() string
	FlyShort() string
}

// MallardDuck implements Duck.
type MallardDuck struct{}

func (m *MallardDuck) Quack() string { return "quack" }
func (m *MallardDuck) Fly() string   { return "flying long distance" }

// WildTurkey implements Turkey.
type WildTurkey struct{}

func (w *WildTurkey) Gobble() string   { return "gobble" }
func (w *WildTurkey) FlyShort() string { return "flying short distance" }

// TurkeyAdapter wraps a Turkey and implements Duck.
type TurkeyAdapter struct {
	turkey Turkey
}

func NewTurkeyAdapter(t Turkey) *TurkeyAdapter {
	return &TurkeyAdapter{turkey: t}
}

func (ta *TurkeyAdapter) Quack() string {
	return ta.turkey.Gobble()
}

func (ta *TurkeyAdapter) Fly() string {
	return fmt.Sprintf("%s x5", ta.turkey.FlyShort())
}

func (ta *TurkeyAdapter) FlyShort() string {
	// TODO: implement FlyShort
	return ""
}

// DescribeDuck returns a description of a Duck.
func DescribeDuck(d Duck) string {
	return d.Quack() + " / " + d.Fly()
}
