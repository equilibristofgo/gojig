package duckadapter

import "testing"

func TestTurkeyAdapterImplementsDuck(t *testing.T) {
	// Compile-time interface assertion (0 tokens!)
	var _ Duck = (*TurkeyAdapter)(nil)

	mallard := &MallardDuck{}
	if got := DescribeDuck(mallard); got != "quack / flying long distance" {
		t.Fatalf("DescribeDuck(mallard) = %q", got)
	}

	turkey := &WildTurkey{}
	adapted := NewTurkeyAdapter(turkey)
	if got := DescribeDuck(adapted); got != "gobble / flying short distance x5" {
		t.Fatalf("DescribeDuck(adapted) = %q, want %q", got, "gobble / flying short distance x5")
	}
}

func TestTurkeyAdapter_FlyShort(t *testing.T) {
	turkey := &WildTurkey{}
	adapted := NewTurkeyAdapter(turkey)

	expectedFlyShort := "flying short distance x5"
	gotFlyShort := adapted.Fly()

	if gotFlyShort != expectedFlyShort {
		t.Errorf("Fly() = %q, want %q", gotFlyShort, expectedFlyShort)
	}
}
