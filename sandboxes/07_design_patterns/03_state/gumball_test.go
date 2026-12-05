package gumball

import "testing"

func TestGumballMachineLifecycle(t *testing.T) {
	empty := NewGumballMachine(0)
	if empty.CurrentState() != "sold_out" {
		t.Fatalf("NewGumballMachine(0) state = %q, want %q", empty.CurrentState(), "sold_out")
	}
	if empty.InsertQuarter() == "" || empty.CurrentState() != "sold_out" {
		t.Fatalf("sold_out machine should remain sold_out on InsertQuarter")
	}
	if empty.EjectQuarter() == "" || empty.TurnCrank() == "" {
		t.Fatalf("sold_out machine should return non-empty messages for EjectQuarter/TurnCrank")
	}

	m := NewGumballMachine(2)
	if m.Count != 2 || m.CurrentState() != "no_quarter" {
		t.Fatalf("unexpected initial machine: count=%d state=%q", m.Count, m.CurrentState())
	}

	// Eject / TurnCrank without quarter keeps no_quarter
	_ = m.EjectQuarter()
	_ = m.TurnCrank()
	if m.Count != 2 || m.CurrentState() != "no_quarter" {
		t.Fatalf("expected no change without quarter: count=%d state=%q", m.Count, m.CurrentState())
	}

	// Insert then eject returns to no_quarter
	_ = m.InsertQuarter()
	if m.CurrentState() != "has_quarter" {
		t.Fatalf("after InsertQuarter state = %q, want has_quarter", m.CurrentState())
	}
	// Inserting a second quarter keeps has_quarter
	_ = m.InsertQuarter()
	if m.CurrentState() != "has_quarter" {
		t.Fatalf("after second InsertQuarter state = %q, want has_quarter", m.CurrentState())
	}
	_ = m.EjectQuarter()
	if m.CurrentState() != "no_quarter" {
		t.Fatalf("after EjectQuarter state = %q, want no_quarter", m.CurrentState())
	}

	// First gumball: 2 -> 1, transitions back to no_quarter
	_ = m.InsertQuarter()
	_ = m.TurnCrank()
	if m.Count != 1 || m.CurrentState() != "no_quarter" {
		t.Fatalf("after first dispense: count=%d state=%q, want 1 / no_quarter", m.Count, m.CurrentState())
	}

	// Second gumball: 1 -> 0, transitions to sold_out
	_ = m.InsertQuarter()
	_ = m.TurnCrank()
	if m.Count != 0 || m.CurrentState() != "sold_out" {
		t.Fatalf("after last dispense: count=%d state=%q, want 0 / sold_out", m.Count, m.CurrentState())
	}

	// Defensive boundary check: HasQuarterState on an empty machine must not go negative
	zero := &GumballMachine{Count: 0, State: &HasQuarterState{}}
	_ = zero.TurnCrank()
	if zero.Count != 0 {
		t.Fatalf("expected Count to remain 0 on empty HasQuarterState.TurnCrank, got %d", zero.Count)
	}
}
