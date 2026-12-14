package sqltrace

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"
)

// NPlusOneAlert flags a normalized SQL pattern executed repeatedly during a test flow.
type NPlusOneAlert struct {
	NormalizedSQL string  `json:"normalized_sql"`
	Count         int     `json:"count"`
	TotalMs       float64 `json:"total_ms"`
}

// TraceAnalysis summarizes captured SQL queries, errors, N+1 patterns, slow queries, and transactions.
type TraceAnalysis struct {
	TotalQueries     int             `json:"total_queries"`
	TotalErrors      int             `json:"total_errors"`
	TotalDurationMs  float64         `json:"total_duration_ms"`
	BeginCount       int             `json:"begin_count"`
	CommitCount      int             `json:"commit_count"`
	RollbackCount    int             `json:"rollback_count"`
	UncommittedTx    int             `json:"uncommitted_tx"`
	Errors           []QueryEvent    `json:"errors,omitempty"`
	SlowQueries      []QueryEvent    `json:"slow_queries,omitempty"`
	NPlusOneAlerts   []NPlusOneAlert `json:"n_plus_one,omitempty"`
	RecentQueries    []QueryEvent    `json:"recent_queries,omitempty"`
	SlowThresholdMs  float64         `json:"slow_threshold_ms"`
	NPlusOneMinCount int             `json:"n_plus_one_min_count"`
}

// TraceRunReport combines `go test` results with the deterministic SQL wire analysis.
type TraceRunReport struct {
	WorkspaceDir string        `json:"workspace_dir"`
	Upstream     string        `json:"upstream"`
	ProxyAddr    string        `json:"proxy_addr"`
	TestPassed   bool          `json:"test_passed"`
	TestOutput   string        `json:"test_output,omitempty"`
	Analysis     TraceAnalysis `json:"analysis"`
}

var (
	singleQuotedRe = regexp.MustCompile(`'[^']*'`)
	numericLitRe   = regexp.MustCompile(`\b\d+\b`)
	whitespaceRe   = regexp.MustCompile(`\s+`)
)

// NormalizeSQL replaces string/numeric literals and collapses whitespace for N+1 grouping.
func NormalizeSQL(sql string) string {
	s := singleQuotedRe.ReplaceAllString(sql, "?")
	s = numericLitRe.ReplaceAllString(s, "?")
	s = whitespaceRe.ReplaceAllString(strings.TrimSpace(s), " ")
	return s
}

// AnalyzeEvents inspects captured QueryEvents for errors, slow queries, N+1 loops, and rollbacks.
func AnalyzeEvents(events []QueryEvent, slowThresholdMs float64, nPlusOneMin int) TraceAnalysis {
	if slowThresholdMs <= 0 {
		slowThresholdMs = 100.0
	}
	if nPlusOneMin <= 0 {
		nPlusOneMin = 5
	}

	a := TraceAnalysis{
		TotalQueries:     len(events),
		SlowThresholdMs:  slowThresholdMs,
		NPlusOneMinCount: nPlusOneMin,
	}

	type groupStat struct {
		count   int
		totalMs float64
	}
	groups := make(map[string]*groupStat)

	for _, ev := range events {
		a.TotalDurationMs += ev.DurationMs
		upper := strings.ToUpper(strings.TrimSpace(ev.SQL))
		switch {
		case strings.HasPrefix(upper, "BEGIN"):
			a.BeginCount++
		case strings.HasPrefix(upper, "COMMIT"):
			a.CommitCount++
		case strings.HasPrefix(upper, "ROLLBACK"):
			a.RollbackCount++
		}

		if ev.ErrorMsg != "" || ev.SQLState != "" {
			a.TotalErrors++
			a.Errors = append(a.Errors, ev)
		}
		if ev.DurationMs >= slowThresholdMs {
			a.SlowQueries = append(a.SlowQueries, ev)
		}

		// Skip transaction control statements from N+1 grouping
		if strings.HasPrefix(upper, "BEGIN") || strings.HasPrefix(upper, "COMMIT") || strings.HasPrefix(upper, "ROLLBACK") || strings.HasPrefix(upper, "SET ") {
			continue
		}
		norm := NormalizeSQL(ev.SQL)
		if norm == "" {
			continue
		}
		g, ok := groups[norm]
		if !ok {
			g = &groupStat{}
			groups[norm] = g
		}
		g.count++
		g.totalMs += ev.DurationMs
	}

	if diff := a.BeginCount - (a.CommitCount + a.RollbackCount); diff > 0 {
		a.UncommittedTx = diff
	}

	for sql, g := range groups {
		if g.count >= nPlusOneMin {
			a.NPlusOneAlerts = append(a.NPlusOneAlerts, NPlusOneAlert{
				NormalizedSQL: sql,
				Count:         g.count,
				TotalMs:       g.totalMs,
			})
		}
	}
	sort.Slice(a.NPlusOneAlerts, func(i, j int) bool {
		return a.NPlusOneAlerts[i].Count > a.NPlusOneAlerts[j].Count
	})

	// Keep the last 12 queries for surgical SLM context around E2E failures
	if len(events) > 12 {
		a.RecentQueries = events[len(events)-12:]
	} else {
		a.RecentQueries = events
	}

	return a
}

// FormatCompact renders a compact, SLM-friendly diagnostic receipt.
func (a TraceAnalysis) FormatCompact() string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("🗄️ [SQL TRACE] %d queries | %d error(s) | %.1fms total | tx: %d BEGIN / %d COMMIT / %d ROLLBACK",
		a.TotalQueries, a.TotalErrors, a.TotalDurationMs, a.BeginCount, a.CommitCount, a.RollbackCount))
	if a.UncommittedTx > 0 {
		sb.WriteString(fmt.Sprintf(" (⚠️ %d uncommitted)", a.UncommittedTx))
	}
	sb.WriteString("\n")

	if len(a.Errors) > 0 {
		sb.WriteString("\n❌ SQL ERRORS:\n")
		for _, e := range a.Errors {
			sb.WriteString(fmt.Sprintf("  • [%s] %s", e.SQLState, e.ErrorMsg))
			if e.Constraint != "" {
				sb.WriteString(fmt.Sprintf(" (constraint=%s)", e.Constraint))
			}
			if e.Detail != "" {
				sb.WriteString(fmt.Sprintf(" — %s", e.Detail))
			}
			sb.WriteString(fmt.Sprintf("\n    SQL: %s", e.SQL))
			if len(e.Params) > 0 {
				sb.WriteString(fmt.Sprintf(" | params=%v", e.Params))
			}
			sb.WriteString("\n")
		}
	}

	if len(a.NPlusOneAlerts) > 0 {
		sb.WriteString("\n⚠️ N+1 QUERY PATTERNS:\n")
		for _, n := range a.NPlusOneAlerts {
			sb.WriteString(fmt.Sprintf("  • %dx (%.1fms): %s\n", n.Count, n.TotalMs, n.NormalizedSQL))
		}
	}

	if len(a.SlowQueries) > 0 {
		sb.WriteString(fmt.Sprintf("\n🐢 SLOW QUERIES (>=%.0fms):\n", a.SlowThresholdMs))
		for _, s := range a.SlowQueries {
			sb.WriteString(fmt.Sprintf("  • %.1fms (%d rows): %s\n", s.DurationMs, s.Rows, s.SQL))
		}
	}

	return sb.String()
}

// RewriteDatabaseURL replaces the host:port of a postgres:// URL with proxyAddr and sets sslmode=disable.
func RewriteDatabaseURL(rawURL, proxyAddr string) (rewritten string, upstreamAddr string, err error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", "", err
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "5432"
	}
	upstreamAddr = host + ":" + port
	u.Host = proxyAddr
	q := u.Query()
	q.Set("sslmode", "disable")
	u.RawQuery = q.Encode()
	return u.String(), upstreamAddr, nil
}

// RunTestWithSQLTrace starts an ephemeral Postgres v3 proxy, injects the rewritten
// DATABASE_URL into `go test`, executes the target test(s), tears down the proxy,
// and returns the deterministic TraceRunReport.
func RunTestWithSQLTrace(ctx context.Context, workspaceDir, upstreamAddr, pkgPattern, testRun, outPath string) (*TraceRunReport, error) {
	if strings.TrimSpace(pkgPattern) == "" {
		pkgPattern = "./..."
	}
	env := os.Environ()
	dbURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if upstreamAddr == "" && dbURL != "" {
		if _, parsedUp, err := RewriteDatabaseURL(dbURL, "127.0.0.1:0"); err == nil {
			upstreamAddr = parsedUp
		}
	}
	if upstreamAddr == "" {
		upstreamAddr = "127.0.0.1:5432"
	}

	proxy, err := StartProxy("127.0.0.1:0", upstreamAddr, outPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = proxy.Close() }()

	proxyAddr := proxy.Addr()
	if dbURL != "" {
		if rewritten, _, rerr := RewriteDatabaseURL(dbURL, proxyAddr); rerr == nil {
			env = setOrReplaceEnv(env, "DATABASE_URL", rewritten)
		}
	} else {
		env = setOrReplaceEnv(env, "DATABASE_URL", fmt.Sprintf("postgres://postgres:postgres@%s/postgres?sslmode=disable", proxyAddr))
	}
	env = setOrReplaceEnv(env, "GOJIG_SQL_PROXY_ADDR", proxyAddr)

	args := []string{"test", "-v", "-count=1"}
	if strings.TrimSpace(testRun) != "" {
		args = append(args, "-run", strings.TrimSpace(testRun))
	}
	args = append(args, pkgPattern)

	cmdCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, "go", args...)
	cmd.Dir = workspaceDir
	cmd.Env = env
	out, testErr := cmd.CombinedOutput()

	_ = proxy.Close()
	analysis := AnalyzeEvents(proxy.Events(), 100.0, 5)
	trimmedOut := strings.TrimSpace(string(out))
	if len(trimmedOut) > 3000 {
		trimmedOut = "... [truncated]\n" + trimmedOut[len(trimmedOut)-3000:]
	}

	return &TraceRunReport{
		WorkspaceDir: workspaceDir,
		Upstream:     upstreamAddr,
		ProxyAddr:    proxyAddr,
		TestPassed:   testErr == nil,
		TestOutput:   trimmedOut,
		Analysis:     analysis,
	}, nil
}

func setOrReplaceEnv(env []string, key, val string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			out = append(out, prefix+val)
			replaced = true
		} else {
			out = append(out, kv)
		}
	}
	if !replaced {
		out = append(out, prefix+val)
	}
	return out
}
