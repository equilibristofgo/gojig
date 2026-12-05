package pkgs_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/equilibristofgo/gojig/internal/pkgs"
)

func TestBM25AndTokenize(t *testing.T) {
	doc1 := pkgs.Tokenize("RateLimiter blocking leaky-bucket algorithm")
	doc2 := pkgs.Tokenize("JWT token authentication RS256")
	doc3 := pkgs.Tokenize("SQLite3 database driver database/sql")

	idx := pkgs.NewBM25Index([][]string{doc1, doc2, doc3})

	query := pkgs.Tokenize("leaky bucket rate limiter")
	score1 := idx.Score(0, query)
	score2 := idx.Score(1, query)

	if score1 <= score2 {
		t.Fatalf("expected doc1 (rate limiter) to score higher than doc2 (jwt), got %f vs %f", score1, score2)
	}
}

func TestCatalogSearchBM25(t *testing.T) {
	catalog := pkgs.GetCuratedCatalog()

	results := catalog.Search("rate limit", 3)
	if len(results) == 0 {
		t.Fatalf("expected at least 1 match for 'rate limit'")
	}

	foundUber := false
	foundStdX := false
	for _, res := range results {
		if res.ImportPath == "go.uber.org/ratelimit" {
			foundUber = true
		}
		if res.ImportPath == "golang.org/x/time/rate" {
			foundStdX = true
		}
	}

	if !foundUber && !foundStdX {
		t.Errorf("expected either uber ratelimit or golang.org/x/time/rate in top results, got %+v", results)
	}
}

func TestSanitizePermissiveLicenses(t *testing.T) {
	if !pkgs.IsPermissiveLicense("MIT") {
		t.Errorf("MIT should be permissive")
	}
	if !pkgs.IsPermissiveLicense("Apache-2.0") {
		t.Errorf("Apache-2.0 should be permissive")
	}
	if pkgs.IsPermissiveLicense("GPL-3.0") {
		t.Errorf("GPL-3.0 should not be permissive")
	}
	if pkgs.IsPermissiveLicense("AGPL-3.0") {
		t.Errorf("AGPL-3.0 should not be permissive")
	}
}

func TestSearcherDiscover(t *testing.T) {
	// Create a temp workspace with a mock go.mod
	tmpDir := t.TempDir()
	modContent := `module example.com/mytest

go 1.22

require (
	github.com/google/uuid v1.6.0
)
`
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte(modContent), 0644); err != nil {
		t.Fatalf("failed to write mock go.mod: %v", err)
	}

	searcher := pkgs.NewSearcher()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// 1. Search for something already installed: uuid
	repAlready, err := searcher.Discover(ctx, tmpDir, "uuid", 5)
	if err != nil {
		t.Fatalf("Discover failed: %v", err)
	}
	if !repAlready.AlreadyInstalled {
		t.Errorf("expected 'uuid' to be detected as already installed")
	}

	// 2. Search for new feature: jwt
	repNew, err := searcher.Discover(ctx, tmpDir, "jwt authentication", 3)
	if err != nil {
		t.Fatalf("Discover failed: %v", err)
	}
	if repNew.AlreadyInstalled {
		t.Errorf("expected 'jwt' to NOT be detected as already installed")
	}
	if len(repNew.Packages) == 0 {
		t.Fatalf("expected candidate packages for jwt, got none")
	}
	if repNew.Packages[0].ImportPath != "github.com/golang-jwt/jwt/v5" {
		t.Errorf("expected top package to be golang-jwt/jwt/v5, got %s", repNew.Packages[0].ImportPath)
	}
}

