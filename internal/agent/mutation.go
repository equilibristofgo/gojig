package agent

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var gremlinsLivedRe = regexp.MustCompile(`Lived:\s*(\d+)`)

// RunMutationTesting executes 'gremlins unleash' in targetDir when gremlins is available in PATH.
// It returns (true, summary) if all covered mutants were killed (or gremlins is not installed),
// and (false, prescriptivePrompt) if one or more mutants survived (LIVED), indicating weak tests.
func RunMutationTesting(ctx context.Context, targetDir string) (bool, string) {
	if _, err := exec.LookPath("gremlins"); err != nil {
		return true, ""
	}

	cmdCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "gremlins", "unleash", "--output-statuses", "l", "--output-diff-statuses", "l", "./...")
	cmd.Dir = targetDir
	out, err := cmd.CombinedOutput()
	output := strings.TrimSpace(string(out))

	livedCount, livedDetails, summary := parseGremlinsOutput(output)
	if livedCount > 0 {
		prompt := fmt.Sprintf(
			"Mutation testing (gremlins) found %d surviving mutant(s) (LIVED). "+
				"Your unit tests passed even after mutating production code, which means the tests are missing assertions.\n"+
				"Strengthen the unit tests in *_test.go to kill these mutants (do NOT weaken production code):\n\n%s",
			livedCount,
			livedDetails,
		)
		return false, prompt
	}

	if err != nil && summary == "" {
		// Gremlins failed to run (e.g. non-module dir or no tests); treat as non-blocking warning.
		return true, ""
	}

	return true, summary
}

func parseGremlinsOutput(output string) (livedCount int, livedDetails string, summary string) {
	var detailLines []string
	var summaryLines []string

	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if m := gremlinsLivedRe.FindStringSubmatch(trimmed); len(m) == 2 {
			if n, err := strconv.Atoi(m[1]); err == nil {
				livedCount = n
			}
			summaryLines = append(summaryLines, trimmed)
			continue
		}
		if strings.HasPrefix(trimmed, "Test efficacy:") || strings.HasPrefix(trimmed, "Mutator coverage:") {
			summaryLines = append(summaryLines, trimmed)
			continue
		}
		if strings.HasPrefix(trimmed, "Starting...") ||
			strings.HasPrefix(trimmed, "Gathering coverage") ||
			strings.HasPrefix(trimmed, "Mutation testing completed") ||
			strings.HasPrefix(trimmed, "Timed out:") {
			continue
		}
		detailLines = append(detailLines, line)
	}

	if livedCount == 0 {
		for _, l := range detailLines {
			if strings.Contains(l, "LIVED") {
				livedCount++
			}
		}
	}

	return livedCount, strings.Join(detailLines, "\n"), strings.Join(summaryLines, " | ")
}

