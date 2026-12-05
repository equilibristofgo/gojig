package remote

import "testing"

func TestRemoteControlCommandAndUndo(t *testing.T) {
	light := &Light{}
	fan := &Fan{}

	rc := NewRemoteControl(2)
	rc.SetCommand(-1, &LightOnCommand{Light: light}) // out-of-bounds ignored safely
	rc.SetCommand(2, &LightOnCommand{Light: light})  // kills >= vs > mutant in SetCommand!
	rc.SetCommand(0, &LightOnCommand{Light: light})
	rc.SetCommand(1, &FanOnCommand{Fan: fan})

	// Undo before any command should safely return "nothing to undo"
	if got := rc.Undo(); got != "nothing to undo" {
		t.Fatalf("initial Undo() = %q, want %q", got, "nothing to undo")
	}

	// Out-of-bounds slot returns "invalid slot"
	if got := rc.Press(-1); got != "invalid slot" {
		t.Fatalf("Press(-1) = %q, want %q", got, "invalid slot")
	}
	if got := rc.Press(2); got != "invalid slot" {
		t.Fatalf("Press(2) = %q, want %q", got, "invalid slot")
	}

	// Execute slot 0 (Light)
	if got := rc.Press(0); got != "light on" || !light.On {
		t.Fatalf("Press(0) = %q light.On=%v, want 'light on' / true", got, light.On)
	}
	if got := rc.Undo(); got != "light off" || light.On {
		t.Fatalf("Undo() = %q light.On=%v, want 'light off' / false", got, light.On)
	}

	// Execute slot 1 (Fan)
	if got := rc.Press(1); got != "fan on" || !fan.Running {
		t.Fatalf("Press(1) = %q fan.Running=%v, want 'fan on' / true", got, fan.Running)
	}
	if got := rc.Undo(); got != "fan off" || fan.Running {
		t.Fatalf("Undo() = %q fan.Running=%v, want 'fan off' / false", got, fan.Running)
	}
}
