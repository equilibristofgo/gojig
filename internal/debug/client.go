package debug

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-delve/delve/service/api"
	"github.com/go-delve/delve/service/rpc2"
)

// VariableSnapshot holds human-readable information about a local variable or argument
type VariableSnapshot struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

// RuntimeSnapshot holds the execution context at the breakpoint
type RuntimeSnapshot struct {
	Function   string             `json:"function"`
	File       string             `json:"file"`
	Line       int                `json:"line"`
	Arguments  []VariableSnapshot `json:"arguments"`
	Locals     []VariableSnapshot `json:"locals"`
	CallStack  []string           `json:"call_stack"`
	Error      string             `json:"error,omitempty"`
}

// OneShotSession configures an ephemeral delve debug session
type OneShotSession struct {
	TargetDir string
	TestName  string
	File      string
	Line      int
}

var listeningRegex = regexp.MustCompile(`listening at: (?:127\.0\.0\.1|\[::1\]):(\d+)`)

// CaptureTestSnapshot compiles the test binary, sets an ephemeral breakpoint, runs to it,
// captures variable state, and halts/terminates delve in a single pass.
func CaptureTestSnapshot(ctx context.Context, session OneShotSession) (*RuntimeSnapshot, error) {
	dlvPath, err := exec.LookPath("dlv")
	if err != nil {
		return nil, fmt.Errorf("dlv debugger binary not found in PATH: %w", err)
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	// 1. Launch Delve headless from TargetDir so standalone go.mod workspaces resolve cleanly
	args := []string{
		"test",
		".",
		"--headless",
		"--listen=127.0.0.1:0",
		"--api-version=2",
		"--accept-multiclient=false",
	}

	if session.TestName != "" {
		args = append(args, "--", "-test.run", fmt.Sprintf("^%s$", session.TestName), "-test.v")
	}

	cmd := exec.CommandContext(timeoutCtx, dlvPath, args...)
	cmd.Dir = session.TargetDir
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("failed to pipe stdout: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start dlv test: %w", err)
	}

	// Ensure cleanup on return
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	// 2. Discover listening port from stdout
	portChan := make(chan string, 1)
	errChan := make(chan error, 1)

	go func() {
		scanner := bufio.NewScanner(stdoutPipe)
		for scanner.Scan() {
			line := scanner.Text()
			matches := listeningRegex.FindStringSubmatch(line)
			if len(matches) >= 2 {
				portChan <- matches[1]
				return
			}
		}
		if err := scanner.Err(); err != nil {
			errChan <- err
		} else {
			errChan <- fmt.Errorf("dlv exited without reporting listen address")
		}
	}()

	var port string
	select {
	case p := <-portChan:
		port = p
	case err := <-errChan:
		return nil, fmt.Errorf("error detecting dlv port: %w", err)
	case <-timeoutCtx.Done():
		return nil, fmt.Errorf("timed out waiting for dlv server to start: %w", timeoutCtx.Err())
	}

	// 3. Connect JSON-RPC Delve Client
	clientAddr := net.JoinHostPort("127.0.0.1", port)
	client := rpc2.NewClient(clientAddr)
	defer func() {
		_ = client.Detach(true)
	}()

	// 4. Set Breakpoint at target location
	targetFile := session.File
	if targetFile != "" {
		// Delve expects either full path or base filename depending on compile paths
		if !filepath.IsAbs(targetFile) && session.TargetDir != "" {
			targetFile = filepath.Join(session.TargetDir, targetFile)
		}
	}

	bp := &api.Breakpoint{
		File: targetFile,
		Line: session.Line,
	}

	createdBp, err := client.CreateBreakpoint(bp)
	if err != nil {
		// Fallback: try base file name
		bp.File = filepath.Base(targetFile)
		createdBp, err = client.CreateBreakpoint(bp)
		if err != nil {
			return nil, fmt.Errorf("failed to create breakpoint at %s:%d: %w", session.File, session.Line, err)
		}
	}
	defer func() {
		if createdBp != nil {
			_, _ = client.ClearBreakpoint(createdBp.ID)
		}
	}()

	// 5. Continue execution to reach breakpoint
	stateChan := client.Continue()
	var state *api.DebuggerState
	select {
	case state = <-stateChan:
	case <-timeoutCtx.Done():
		_, _ = client.Halt()
		return nil, fmt.Errorf("timed out waiting to hit breakpoint at %s:%d", session.File, session.Line)
	}

	if state == nil {
		return nil, fmt.Errorf("received nil debugger state after continue")
	}

	if state.Exited {
		return &RuntimeSnapshot{
			File:  session.File,
			Line:  session.Line,
			Error: fmt.Sprintf("target process exited with code %d before hitting breakpoint", state.ExitStatus),
		}, nil
	}

	// 6. Inspect Stack and Variables
	evalCfg := api.LoadConfig{
		MaxStringLen:      120,
		MaxArrayValues:    8,
		MaxStructFields:   10,
		MaxVariableRecurse: 1,
	}

	snapshot := &RuntimeSnapshot{
		File: session.File,
		Line: session.Line,
	}

	var goroutineID int64 = -1
	if state.SelectedGoroutine != nil {
		goroutineID = state.SelectedGoroutine.ID
	}

	if state.CurrentThread != nil {
		if state.CurrentThread.Function != nil {
			snapshot.Function = state.CurrentThread.Function.Name()
		}
		if state.CurrentThread.File != "" {
			snapshot.File = filepath.Base(state.CurrentThread.File)
			snapshot.Line = state.CurrentThread.Line
		}
		if goroutineID == -1 {
			goroutineID = state.CurrentThread.GoroutineID
		}
	}

	// Grab Stacktrace
	frames, err := client.Stacktrace(goroutineID, 5, 0, &evalCfg)
	if err == nil {
		for _, frame := range frames {
			fnName := "unknown"
			if frame.Function != nil {
				fnName = frame.Function.Name()
			}
			snapshot.CallStack = append(snapshot.CallStack, fmt.Sprintf("%s (%s:%d)", fnName, filepath.Base(frame.File), frame.Line))
		}
	}

	scope := api.EvalScope{
		GoroutineID: goroutineID,
		Frame:       0,
	}

	// Extract Function Arguments
	funcArgs, err := client.ListFunctionArgs(scope, evalCfg)
	if err == nil {
		for _, arg := range funcArgs {
			snapshot.Arguments = append(snapshot.Arguments, VariableSnapshot{
				Name:  arg.Name,
				Type:  arg.Type,
				Value: arg.SinglelineString(),
			})
		}
	}

	// Extract Local Variables
	locals, err := client.ListLocalVariables(scope, evalCfg)
	if err == nil {
		for _, local := range locals {
			snapshot.Locals = append(snapshot.Locals, VariableSnapshot{
				Name:  local.Name,
				Type:  local.Type,
				Value: local.SinglelineString(),
			})
		}
	}

	return snapshot, nil
}

// FormatSnapshotPrompt formats a runtime snapshot into a concise markdown/text block for Qwen-Coder
func (s *RuntimeSnapshot) FormatSnapshotPrompt() string {
	if s == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("🔍 [RUNTIME DEBUG SNAPSHOT at %s:%d - %s]\n", s.File, s.Line, s.Function))
	if s.Error != "" {
		sb.WriteString(fmt.Sprintf("Notice: %s\n", s.Error))
		return sb.String()
	}

	if len(s.Arguments) > 0 {
		sb.WriteString("Arguments:\n")
		for _, arg := range s.Arguments {
			sb.WriteString(fmt.Sprintf("  • %s (%s) = %s\n", arg.Name, arg.Type, arg.Value))
		}
	}

	if len(s.Locals) > 0 {
		sb.WriteString("Local Variables:\n")
		for _, loc := range s.Locals {
			sb.WriteString(fmt.Sprintf("  • %s (%s) = %s\n", loc.Name, loc.Type, loc.Value))
		}
	}

	if len(s.CallStack) > 0 {
		sb.WriteString("Call Stack:\n")
		for i, cs := range s.CallStack {
			sb.WriteString(fmt.Sprintf("  [%d] %s\n", i, cs))
		}
	}

	return sb.String()
}
