package embeddings

import (
	"context"
	"encoding/json"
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

	// Also index verified living documentation (.clef/doc_state.json, .clef/repo-map.md)
	// so semantic queries match domain intent, glossary terms, and layer boundaries.
	docChunks := extractLivingDocChunks(wrs.workspaceDir)
	allChunks = append(allChunks, docChunks...)

	if len(allChunks) == 0 {
		return &RelativeSearchResult{
			Query:   query,
			Summary: "No Go source symbols or living docs found in workspace.",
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
		Summary:         fmt.Sprintf("Found %d relative code & living-doc matches in workspace (indexed %d doc chunk(s)).", len(matches), len(docChunks)),
	}, nil
}

type docStateIndexPayload struct {
	Slices map[string]struct {
		SliceID     string `json:"slice_id"`
		PackageName string `json:"package_name"`
		RelDir      string `json:"rel_dir"`
		Answer      struct {
			Summary  string            `json:"summary"`
			Answers  map[string]string `json:"answers"`
			Glossary map[string]string `json:"glossary"`
		} `json:"answer"`
	} `json:"slices"`
}

func extractLivingDocChunks(workspaceDir string) []CodeChunk {
	var chunks []CodeChunk

	statePath := filepath.Join(workspaceDir, ".clef", "doc_state.json")
	if raw, err := os.ReadFile(statePath); err == nil {
		var st docStateIndexPayload
		if err := json.Unmarshal(raw, &st); err == nil {
			for _, rec := range st.Slices {
				var docParts []string
				if strings.TrimSpace(rec.Answer.Summary) != "" {
					docParts = append(docParts, rec.Answer.Summary)
				}
				for k, v := range rec.Answer.Answers {
					if strings.TrimSpace(v) != "" {
						docParts = append(docParts, k+": "+v)
					}
				}
				if len(docParts) > 0 {
					full := strings.Join(docParts, "\n")
					chunks = append(chunks, CodeChunk{
						ID:        "doc:" + rec.SliceID,
						Package:   rec.PackageName,
						Name:      rec.SliceID,
						Type:      ChunkLivingDoc,
						Signature: fmt.Sprintf("living-doc %s (%s)", rec.PackageName, rec.RelDir),
						Doc:       rec.Answer.Summary,
						File:      statePath,
						FullText:  rec.PackageName + " " + rec.RelDir + " " + full,
					})
				}
				for term, def := range rec.Answer.Glossary {
					if strings.TrimSpace(term) == "" || strings.TrimSpace(def) == "" {
						continue
					}
					chunks = append(chunks, CodeChunk{
						ID:        "glossary:" + rec.SliceID + ":" + term,
						Package:   rec.PackageName,
						Name:      term,
						Type:      ChunkGlossary,
						Signature: fmt.Sprintf("glossary %s (%s)", term, rec.PackageName),
						Doc:       def,
						File:      filepath.Join(workspaceDir, "docs", "modules", "ROOT", "pages", "glossary.adoc"),
						FullText:  term + " " + rec.PackageName + " " + def,
					})
				}
			}
		}
	}

	repoMapPath := filepath.Join(workspaceDir, ".clef", "repo-map.md")
	if raw, err := os.ReadFile(repoMapPath); err == nil && strings.TrimSpace(string(raw)) != "" {
		text := string(raw)
		if len(text) > 4000 {
			text = text[:4000]
		}
		chunks = append(chunks, CodeChunk{
			ID:        "doc:repo-map",
			Package:   "workspace",
			Name:      "repo-map",
			Type:      ChunkRepoMap,
			Signature: ".clef/repo-map.md",
			Doc:       "Deterministic workspace package map and active .clef rules",
			File:      repoMapPath,
			FullText:  text,
		})
	}

	return chunks
}

