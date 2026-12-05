package embeddings_test

import (
	"context"
	"testing"
	"time"

	"github.com/equilibristofgo/gojig/internal/embeddings"
)

func TestPackageInspectorEphemeral(t *testing.T) {
	inspector := embeddings.NewPackageInspector(nil)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Inspect uber-go/ratelimit for "take rate limit token"
	report, err := inspector.InspectAndExtract(ctx, "go.uber.org/ratelimit", "take rate limit token", 3)
	if err != nil {
		t.Fatalf("InspectAndExtract failed: %v", err)
	}

	if report.ModulePath != "go.uber.org/ratelimit" {
		t.Errorf("expected module path 'go.uber.org/ratelimit', got: %s", report.ModulePath)
	}

	if len(report.TopSymbols) == 0 {
		t.Fatalf("expected extracted symbols from ratelimit package")
	}

	foundLimiter := false
	for _, m := range report.TopSymbols {
		if m.Chunk.Name == "Limiter" || m.Chunk.Name == "New" || m.Chunk.Name == "NewUnlimited" {
			foundLimiter = true
			break
		}
	}

	if !foundLimiter {
		t.Errorf("expected Limiter or New constructor in top symbols, got: %+v", report.TopSymbols)
	}

	if report.UsageStub == "" {
		t.Errorf("expected non-empty usage stub")
	}
}
