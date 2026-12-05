package remote

// Command interface defines the execute and undo operations.
type Command interface {
	Execute() string
	Undo() string
}

// Light represents a light device.
type Light struct {
	On bool
}

// LightOnCommand implements the Command interface for turning a light on.
type LightOnCommand struct {
	Light *Light
}

func (l *LightOnCommand) Execute() string {
	l.Light.On = true
	return "light on"
}

func (l *LightOnCommand) Undo() string {
	l.Light.On = false
	return "light off"
}

// Fan represents a fan device.
type Fan struct {
	Running bool
}

// FanOnCommand implements the Command interface for turning a fan on.
type FanOnCommand struct {
	Fan *Fan
}

func (f *FanOnCommand) Execute() string {
	f.Fan.Running = true
	return "fan on"
}

func (f *FanOnCommand) Undo() string {
	f.Fan.Running = false
	return "fan off"
}

// RemoteControl manages a set of commands.
type RemoteControl struct {
	slots       []Command
	lastCommand Command
}

// NewRemoteControl creates a new RemoteControl with a given number of slots.
func NewRemoteControl(slots int) *RemoteControl {
	return &RemoteControl{
		slots: make([]Command, slots),
	}
}

// SetCommand assigns a command to a specific slot.
func (r *RemoteControl) SetCommand(slot int, cmd Command) {
	if slot < 0 || slot >= len(r.slots) {
		return
	}
	r.slots[slot] = cmd
}

// Press executes the command in the specified slot.
func (r *RemoteControl) Press(slot int) string {
	if slot < 0 || slot >= len(r.slots) || r.slots[slot] == nil {
		return "invalid slot"
	}
	r.lastCommand = r.slots[slot]
	return r.slots[slot].Execute()
}

// Undo undoes the last executed command.
func (r *RemoteControl) Undo() string {
	if r.lastCommand == nil {
		return "nothing to undo"
	}
	return r.lastCommand.Undo()
}

// Execute executes the command in the specified slot.
func (r *RemoteControl) Execute() string {
	// TODO: implement Execute
	return ""
}
