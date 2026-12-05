//go:build ruleguard

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noSwitchOnRemoteAction(m dsl.Matcher) {
	m.Match("switch $action { case $_: $*_; case $_: $*_; case $_: $*_; $*_ }").
		Where(m["action"].Type.Is("string") && !m.File().Name.Matches("_test\\.go$")).
		Report("GoF Command: RemoteControl must not switch on string action names; define a Command interface (Execute() string, Undo() string) with LightOnCommand and FanOnCommand structs, and decouple RemoteControl via SetCommand(slot int, cmd Command), Press(slot int) string, and Undo() string")
}
