package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

// writeDiagnosticEvent appends a sanitized JSONL diagnostic event when
// GOJIG_DIAGNOSTIC_LOG is set. It intentionally omits tool arguments, prompts,
// source code, and tool outputs.
func writeDiagnosticEvent(event string, fields map[string]any) {
	logPath := strings.TrimSpace(os.Getenv("GOJIG_DIAGNOSTIC_LOG"))
	if logPath == "" {
		return
	}

	payload := make(map[string]any, len(fields)+2)
	for k, v := range fields {
		payload[k] = v
	}
	payload["timestamp"] = time.Now().UTC().Format(time.RFC3339Nano)
	payload["event"] = event

	data, err := json.Marshal(payload)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[GOJIG_DIAGNOSTIC_LOG] Unable to marshal event: %v\n", err)
		return
	}

	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[GOJIG_DIAGNOSTIC_LOG] Unable to open log: %v\n", err)
		return
	}
	defer f.Close()

	if _, err := f.Write(append(data, '\n')); err != nil {
		fmt.Fprintf(os.Stderr, "[GOJIG_DIAGNOSTIC_LOG] Unable to write log: %v\n", err)
	}
}
