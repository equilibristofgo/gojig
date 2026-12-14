package agent

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// RaceReportDetail encapsulates surgical data about a data race detected by 'go test -race'
type RaceReportDetail struct {
	WriteFunc    string
	WriteFile    string
	WriteLine    int
	ReadFunc     string
	ReadFile     string
	ReadLine     int
	SharedMemory string
}

var (
	raceHeaderRegex = regexp.MustCompile(`WARNING: DATA RACE`)
	writeOpRegex    = regexp.MustCompile(`(?m)^\s*Write at (0x[0-9a-fA-F]+) by goroutine (\d+):\s*\n\s*([^\s]+)\(\)\s*\n\s*([a-zA-Z0-9_\-\./]+\.go):(\d+)`)
	readOpRegex     = regexp.MustCompile(`(?m)^\s*Previous read at (0x[0-9a-fA-F]+) by goroutine (\d+):\s*\n\s*([^\s]+)\(\)\s*\n\s*([a-zA-Z0-9_\-\./]+\.go):(\d+)`)
)

// ParseRaceReport extracts surgical conflict locations from 'go test -race' output
func ParseRaceReport(output string) *RaceReportDetail {
	if !strings.Contains(output, "WARNING: DATA RACE") {
		return nil
	}

	detail := &RaceReportDetail{}

	lines := strings.Split(output, "\n")
	var currentOp string // "write" or "read"

	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "Write at ") || strings.HasPrefix(line, "Previous write at ") {
			currentOp = "write"
			parts := strings.Fields(line)
			if strings.HasPrefix(line, "Previous write at ") && len(parts) >= 4 {
				detail.SharedMemory = parts[3]
			} else if len(parts) >= 3 {
				detail.SharedMemory = parts[2]
			}
			continue
		} else if strings.HasPrefix(line, "Previous read at ") || strings.HasPrefix(line, "Read at ") {
			currentOp = "read"
			parts := strings.Fields(line)
			if strings.HasPrefix(line, "Previous read at ") && len(parts) >= 4 {
				detail.SharedMemory = parts[3]
			} else if len(parts) >= 3 {
				detail.SharedMemory = parts[2]
			}
			continue
		}

		if currentOp == "write" && detail.WriteFunc == "" && strings.Contains(line, "(") {
			detail.WriteFunc = line
			if i+1 < len(lines) {
				locLine := strings.TrimSpace(lines[i+1])
				parts := strings.Fields(locLine)
				if len(parts) > 0 {
					fileLine := parts[0]
					subParts := strings.Split(fileLine, ":")
					if len(subParts) >= 2 {
						detail.WriteFile = filepath.Base(subParts[0])
						detail.WriteLine, _ = strconv.Atoi(subParts[1])
					}
				}
			}
		} else if currentOp == "read" && detail.ReadFunc == "" && strings.Contains(line, "(") {
			detail.ReadFunc = line
			if i+1 < len(lines) {
				locLine := strings.TrimSpace(lines[i+1])
				parts := strings.Fields(locLine)
				if len(parts) > 0 {
					fileLine := parts[0]
					subParts := strings.Split(fileLine, ":")
					if len(subParts) >= 2 {
						detail.ReadFile = filepath.Base(subParts[0])
						detail.ReadLine, _ = strconv.Atoi(subParts[1])
					}
				}
			}
		}
	}

	return detail
}

// BuildRaceFixPrompt creates a compact prompt for Qwen-Coder to fix concurrency issues
func (r *RaceReportDetail) BuildRaceFixPrompt(sourceCode, fileName string) string {
	var sb strings.Builder
	sb.WriteString("🚨 DATA RACE DETECTED BY 'go test -race':\n")
	sb.WriteString(fmt.Sprintf("• Unsynchronized Write at %s:%d in %s\n", r.WriteFile, r.WriteLine, r.WriteFunc))
	sb.WriteString(fmt.Sprintf("• Concurrent Read at %s:%d in %s\n", r.ReadFile, r.ReadLine, r.ReadFunc))
	if r.SharedMemory != "" {
		sb.WriteString(fmt.Sprintf("• Conflicting memory address: %s\n", r.SharedMemory))
	}
	sb.WriteString("\nSynchronize the concurrent access using sync/atomic, sync.Mutex, sync.RWMutex, or channels.\n")
	sb.WriteString(fmt.Sprintf("File to protect: %s\n```go\n%s\n```\n", fileName, sourceCode))
	sb.WriteString(fmt.Sprintf("PREFER surgical <<<<<<< SEARCH / ======= / >>>>>>> REPLACE blocks targeting ONLY the racy lines in %s (do NOT rewrite the whole file if it is long). Output ONLY the patch blocks or valid Go code, without markdown fences:", fileName))
	return sb.String()
}
