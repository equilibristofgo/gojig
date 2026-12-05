package pkgs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Searcher coordinates multi-source Go package discovery.
type Searcher struct {
	catalog *CuratedCatalog
	github  *GitHubSearchClient
	gitlab  *GitLabSearchClient
}

func NewSearcher() *Searcher {
	return &Searcher{
		catalog: GetCuratedCatalog(),
		github:  NewGitHubSearchClient(nil),
		gitlab:  NewGitLabSearchClient(nil),
	}
}

// Discover analyzes the workspace go.mod, standard library and queries multi-source catalogs.
func (s *Searcher) Discover(ctx context.Context, workspaceDir, query string, limit int) (*DiscoveryReport, error) {
	if limit <= 0 {
		limit = 5
	}

	report := &DiscoveryReport{
		Query: query,
	}

	// 1. Check workspace go.mod to see if an equivalent package is already installed
	installedMods := ReadWorkspaceModules(workspaceDir)
	qLower := strings.ToLower(query)

	for _, mod := range installedMods {
		if strings.Contains(strings.ToLower(mod), qLower) {
			report.AlreadyInstalled = true
			report.ExistingPackage = mod
			report.Summary = fmt.Sprintf("Module '%s' is already present in go.mod and covers query '%s'.", mod, query)
			return report, nil
		}
	}

	// 2. Query Curated Catalog (Stdlib + Awesome-Go with BM25)
	curatedMatches := s.catalog.Search(query, limit)

	// 3. Query Online Remotes in parallel / gracefully if context allows
	var onlineMatches []PackageInfo
	if ctx != nil && ctx.Err() == nil {
		// GitHub search (fast fallback)
		ghMatches, err := s.github.Search(ctx, query, limit)
		if err == nil {
			onlineMatches = append(onlineMatches, ghMatches...)
		}

		// GitLab search
		glMatches, err := s.gitlab.Search(ctx, query, limit)
		if err == nil {
			onlineMatches = append(onlineMatches, glMatches...)
		}
	}

	// Combine all candidates
	all := append(curatedMatches, onlineMatches...)

	// Mark which ones might already be in mod
	for i := range all {
		for _, mod := range installedMods {
			if strings.HasPrefix(all[i].ImportPath, mod) {
				all[i].AlreadyInMod = true
				break
			}
		}
	}

	// 4. Sanitize (Licenses + Deduplication + Scoring)
	clean := SanitizePackages(all)
	deduped := deduplicatePackages(clean)

	sort.Slice(deduped, func(i, j int) bool {
		return deduped[i].Score > deduped[j].Score
	})

	if len(deduped) > limit {
		deduped = deduped[:limit]
	}

	report.Packages = deduped
	if len(deduped) > 0 {
		report.Summary = fmt.Sprintf("Found %d suitable candidate packages for '%s' (Top choice: %s).",
			len(deduped), query, deduped[0].ImportPath)
	} else {
		report.Summary = fmt.Sprintf("No safe open source libraries found matching query '%s'.", query)
	}

	return report, nil
}

func deduplicatePackages(pkgs []PackageInfo) []PackageInfo {
	seen := make(map[string]bool)
	var res []PackageInfo
	for _, p := range pkgs {
		key := strings.ToLower(p.ImportPath)
		if !seen[key] {
			seen[key] = true
			res = append(res, p)
		}
	}
	return res
}

// ReadWorkspaceModules parses go.mod in the given workspace directory if it exists.
func ReadWorkspaceModules(workspaceDir string) []string {
	modPath := filepath.Join(workspaceDir, "go.mod")
	content, err := os.ReadFile(modPath)
	if err != nil {
		return nil
	}

	var mods []string
	lines := strings.Split(string(content), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "module ") {
			// main module
			continue
		}
		if strings.HasPrefix(trimmed, "require ") && !strings.Contains(trimmed, "(") {
			fields := strings.Fields(trimmed)
			if len(fields) >= 2 {
				mods = append(mods, fields[1])
			}
		} else if strings.HasPrefix(trimmed, "github.com/") || strings.HasPrefix(trimmed, "go.uber.org/") || strings.HasPrefix(trimmed, "golang.org/x/") {
			fields := strings.Fields(trimmed)
			if len(fields) >= 1 {
				mods = append(mods, fields[0])
			}
		}
	}
	return mods
}

