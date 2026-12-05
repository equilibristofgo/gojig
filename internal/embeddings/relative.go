package embeddings

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// WorkspaceRelativeSearcher scans the current workspace recursively and finds
// functions, interfaces, or structs related by semantic query, target types, or signatures.
type WorkspaceRelativeSearcher struct {
	workspaceDir string
	embedIndex   *Index
}

func NewWorkspaceRelativeSearcher(workspaceDir string, client *Client) *WorkspaceRelativeSearcher {
	return &WorkspaceRelativeSearcher{
		workspaceDir: workspaceDir,
		embedIndex:   NewIndex(client),
	}
}

// RelativeSearchResult encapsulates relative code matches in the workspace.
type RelativeSearchResult struct {
	Query           string        `json:"query"`
	TargetType      string        `json:"target_type,omitempty"`
	Matches         []SearchMatch `json:"matches"`
	SiblingPackages []string      `json:"sibling_packages,omitempty"`
	Summary         string        `json:"summary"`
}

// SearchRelative scans all Go files in the workspace, indexes symbols, and returns the top relevant neighbors.
func (wrs *WorkspaceRelativeSearcher) SearchRelative(ctx context.Context, query, targetType string, limit int) (*RelativeSearchResult, error) {
	if limit <= 0 {
		limit = 5
	}

	var allChunks []CodeChunk
	var packagesFound []string

	// Walk workspace directory
	err := filepath.Walk(wrs.workspaceDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if info.IsDir() {
			base := filepath.Base(path)
			if strings.HasPrefix(base, ".") || base == "vendor" || base == "bin" {
				return filepath.SkipDir
			}
			return nil
		}

		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			dir := filepath.Dir(path)
			// Avoid parsing same dir multiple times
			for _, p := range packagesFound {
				if p == dir {
					return nil
				}
			}
			packagesFound = append(packagesFound, dir)
			chunks, err := ExtractChunksFromDirectory(dir)
			if err == nil {
				allChunks = append(allChunks, chunks...)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to walk workspace: %w", err)
	}

	if len(allChunks) == 0 {
		return &RelativeSearchResult{
			Query:   query,
			Summary: "No Go source symbols found in workspace.",
		}, nil
	}

	// If targetType is provided, filter or boost chunks that mention it
	if targetType != "" {
		for i := range allChunks {
			if strings.Contains(allChunks[i].Signature, targetType) || strings.Contains(allChunks[i].Doc, targetType) {
				allChunks[i].FullText = targetType + " " + allChunks[i].FullText
			}
		}
	}

	if err := wrs.embedIndex.BuildIndexes(ctx, allChunks); err != nil {
		return nil, fmt.Errorf("failed to index workspace chunks: %w", err)
	}

	effectiveQuery := query
	if targetType != "" && !strings.Contains(query, targetType) {
		effectiveQuery = targetType + " " + query
	}

	matches := wrs.embedIndex.Search(ctx, effectiveQuery, limit)

	return &RelativeSearchResult{
		Query:           query,
		TargetType:      targetType,
		Matches:         matches,
		SiblingPackages: packagesFound,
		Summary:         fmt.Sprintf("Found %d relative code symbols in workspace.", len(matches)),
	}, nil
}

