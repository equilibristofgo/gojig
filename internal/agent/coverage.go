package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// UncoveredBlock represents a contiguous code block with 0 executions
type UncoveredBlock struct {
	File      string `json:"file"`
	StartLine int    `json:"start_line"`
	StartCol  int    `json:"start_col"`
	EndLine   int    `json:"end_line"`
	EndCol    int    `json:"end_col"`
	NumStmt   int    `json:"num_stmt"`
	Snippet   string `json:"snippet,omitempty"`
}

// FileCoverageSummary aggregates statement coverage for a single Go source file.
type FileCoverageSummary struct {
	File        string  `json:"file"`
	CoveredStmt int     `json:"covered_stmt"`
	TotalStmt   int     `json:"total_stmt"`
	CoveragePct float64 `json:"coverage_pct"`
}

// CoverageReport aggregates module/package statement coverage and top uncovered blocks.
type CoverageReport struct {
	WorkspaceDir   string                `json:"workspace_dir"`
	PackagePattern string                `json:"package_pattern"`
	TotalStmt      int                   `json:"total_stmt"`
	CoveredStmt    int                   `json:"covered_stmt"`
	CoveragePct    float64               `json:"coverage_pct"`
	Files          []FileCoverageSummary `json:"files"`
	TopUncovered   []UncoveredBlock      `json:"top_uncovered"`
}

// AnalyzeCoverage runs 'go test -coverprofile' on '.' and returns uncovered blocks.
func AnalyzeCoverage(ctx context.Context, targetDir string) ([]UncoveredBlock, error) {
	rep, err := AnalyzeCoverageReport(ctx, targetDir, ".")
	if err != nil {
		return nil, err
	}
	return rep.TopUncovered, nil
}

// AnalyzeCoverageReport runs `go test -coverprofile` on pkgPattern (default `./...`)
// using the streaming idle-timeout runner so large multi-package repos never hit a 10s wall.
func AnalyzeCoverageReport(ctx context.Context, targetDir, pkgPattern string) (*CoverageReport, error) {
	if strings.TrimSpace(pkgPattern) == "" {
		pkgPattern = "./..."
	}
	absRoot, err := filepath.Abs(targetDir)
	if err != nil {
		return nil, err
	}

	// Determine Go module path so coverage profile paths map cleanly to workspace-relative paths.
	modPath := ""
	if modOut, merr := exec.CommandContext(ctx, "go", "list", "-m").Output(); merr == nil {
		// Re-run with cmd.Dir set below
		_ = modOut
	}
	modCmd := exec.CommandContext(ctx, "go", "list", "-m")
	modCmd.Dir = absRoot
	if modOut, merr := modCmd.Output(); merr == nil {
		modPath = strings.TrimSpace(string(modOut))
	}

	covFile := filepath.Join(absRoot, ".clef_coverage.out")
	defer func() {
		_ = os.Remove(covFile)
	}()

	cmdCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	// Respect .clef/ignore and default sandboxes/ exclusion when expanding ./...
	covPkgs := []string{pkgPattern}
	if pkgPattern == "./..." {
		if expanded := listWorkspacePackages(cmdCtx, absRoot, "./...", false); len(expanded) > 0 {
			covPkgs = expanded
		}
	}

	runCov := func(localToolchain bool, extraArgs ...string) ([]byte, error) {
		args := append([]string{"test"}, extraArgs...)
		args = append(args, "-coverprofile="+covFile)
		args = append(args, covPkgs...)
		c := exec.CommandContext(cmdCtx, "go", args...)
		c.Dir = absRoot
		if localToolchain {
			var cleanEnv []string
			for _, kv := range os.Environ() {
				if strings.HasPrefix(kv, "GOROOT=") || strings.HasPrefix(kv, "GOTOOLCHAIN=") {
					continue
				}
				cleanEnv = append(cleanEnv, kv)
			}
			c.Env = append(cleanEnv, "GOTOOLCHAIN=auto")
		}
		return c.CombinedOutput()
	}

	out, err := runCov(false)
	if err != nil && strings.Contains(string(out), "does not match go tool version") {
		// Retry with GOTOOLCHAIN=local + clean GOROOT mismatch guard across Go toolchain versions
		out, err = runCov(true)
	}
	if err != nil {
		return nil, fmt.Errorf("coverage run failed: %w, output: %s", err, compactStepFailureOutput("go test", strings.TrimSpace(string(out)), 2000))
	}

	data, err := os.ReadFile(covFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read coverage profile: %w", err)
	}

	lines := strings.Split(string(data), "\n")
	var uncovered []UncoveredBlock
	fileStats := map[string]*FileCoverageSummary{}
	totalStmt := 0
	coveredStmt := 0

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) < 3 {
			continue
		}

		numStmt, _ := strconv.Atoi(parts[1])
		count, _ := strconv.Atoi(parts[2])

		locParts := strings.Split(parts[0], ":")
		if len(locParts) < 2 {
			continue
		}
		rawFile := locParts[0]
		relFile := rawFile
		if modPath != "" && strings.HasPrefix(rawFile, modPath+"/") {
			relFile = strings.TrimPrefix(rawFile, modPath+"/")
		} else {
			relFile = filepath.Base(rawFile)
		}
		// Skip generated files from coverage accounting
		if strings.HasSuffix(relFile, "generated.go") {
			continue
		}

		st, ok := fileStats[relFile]
		if !ok {
			st = &FileCoverageSummary{File: relFile}
			fileStats[relFile] = st
		}
		st.TotalStmt += numStmt
		totalStmt += numStmt
		if count > 0 {
			st.CoveredStmt += numStmt
			coveredStmt += numStmt
			continue
		}

		rangeParts := strings.Split(locParts[1], ",")
		if len(rangeParts) < 2 {
			continue
		}
		startParts := strings.Split(rangeParts[0], ".")
		endParts := strings.Split(rangeParts[1], ".")
		startLine, _ := strconv.Atoi(startParts[0])
		startCol, _ := strconv.Atoi(startParts[1])
		endLine, _ := strconv.Atoi(endParts[0])
		endCol, _ := strconv.Atoi(endParts[1])

		fullPath := filepath.Join(absRoot, filepath.FromSlash(relFile))
		snippet := ""
		if fileBytes, rerr := os.ReadFile(fullPath); rerr == nil {
			fLines := strings.Split(string(fileBytes), "\n")
			sIdx := startLine - 1
			if sIdx < 0 {
				sIdx = 0
			}
			eIdx := endLine
			if eIdx > len(fLines) {
				eIdx = len(fLines)
			}
			if sIdx <= eIdx && sIdx < len(fLines) {
				snippet = strings.Join(fLines[sIdx:eIdx], "\n")
			}
		}

		uncovered = append(uncovered, UncoveredBlock{
			File:      relFile,
			StartLine: startLine,
			StartCol:  startCol,
			EndLine:   endLine,
			EndCol:    endCol,
			NumStmt:   numStmt,
			Snippet:   snippet,
		})
	}

	files := make([]FileCoverageSummary, 0, len(fileStats))
	for _, st := range fileStats {
		if st.TotalStmt > 0 {
			st.CoveragePct = float64(st.CoveredStmt) * 100.0 / float64(st.TotalStmt)
		}
		files = append(files, *st)
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].CoveragePct != files[j].CoveragePct {
			return files[i].CoveragePct < files[j].CoveragePct
		}
		return files[i].TotalStmt > files[j].TotalStmt
	})

	sort.Slice(uncovered, func(i, j int) bool {
		return uncovered[i].NumStmt > uncovered[j].NumStmt
	})
	if len(uncovered) > 25 {
		uncovered = uncovered[:25]
	}

	pct := 0.0
	if totalStmt > 0 {
		pct = float64(coveredStmt) * 100.0 / float64(totalStmt)
	}
	return &CoverageReport{
		WorkspaceDir:   absRoot,
		PackagePattern: pkgPattern,
		TotalStmt:      totalStmt,
		CoveredStmt:    coveredStmt,
		CoveragePct:    pct,
		Files:          files,
		TopUncovered:   uncovered,
	}, nil
}

// FormatUncoveredPrompt formats the uncovered blocks into a concise instruction for Qwen-Coder
func FormatUncoveredPrompt(blocks []UncoveredBlock) string {
	if len(blocks) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("🎯 UNCOVERED CODE BRANCHES (0% Coverage):\n")
	for _, b := range blocks {
		sb.WriteString(fmt.Sprintf("• %s:%d-%d (%d statements):\n", b.File, b.StartLine, b.EndLine, b.NumStmt))
		if b.Snippet != "" {
			sb.WriteString(fmt.Sprintf("  ```go\n%s\n  ```\n", b.Snippet))
		}
	}
	sb.WriteString("Write unit tests that specifically trigger and exercise these uncovered branches.\n")
	return sb.String()
}

