package embeddings

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// InspectedPackageReport holds the surgical inspection of an external library.
type InspectedPackageReport struct {
	ModulePath string        `json:"module_path"`
	Version    string        `json:"version"`
	Directory  string        `json:"directory"`
	Query      string        `json:"query"`
	TopSymbols []SearchMatch `json:"top_symbols"`
	UsageStub  string        `json:"usage_stub"`
	Summary    string        `json:"summary"`
}

// PackageInspector handles ephemeral download and semantic symbol extraction of Go modules.
type PackageInspector struct {
	embedIndex *Index
}

func NewPackageInspector(embedClient *Client) *PackageInspector {
	return &PackageInspector{
		embedIndex: NewIndex(embedClient),
	}
}

type goModDownloadJSON struct {
	Path    string `json:"Path"`
	Version string `json:"Version"`
	Dir     string `json:"Dir"`
	Error   string `json:"Error"`
}

// DownloadEphemeral fetches a Go package into the Go module cache using an isolated temp workspace.
func (pi *PackageInspector) DownloadEphemeral(ctx context.Context, modulePath string) (*goModDownloadJSON, error) {
	tmpDir, err := os.MkdirTemp("", "go-pkg-inspect-*")
	if err != nil {
		return nil, fmt.Errorf("failed to create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	// go mod init temp
	initCmd := exec.CommandContext(ctx, "go", "mod", "init", "temppkg")
	initCmd.Dir = tmpDir
	if out, err := initCmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("failed to init temp mod: %v (%s)", err, string(out))
	}

	target := modulePath
	if !strings.Contains(target, "@") {
		target = target + "@latest"
	}

	// go mod download -json <module>@latest
	dlCmd := exec.CommandContext(ctx, "go", "mod", "download", "-json", target)
	dlCmd.Dir = tmpDir
	out, err := dlCmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go mod download failed for %s: %w", modulePath, err)
	}

	var res goModDownloadJSON
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, fmt.Errorf("failed to parse download json: %w", err)
	}

	if res.Error != "" {
		return nil, fmt.Errorf("module error: %s", res.Error)
	}

	return &res, nil
}

// InspectAndExtract downloads the package efímeramente, analyzes its AST with embeddings/BM25,
// and returns the exact matching symbols and a ready-to-use usage stub.
func (pi *PackageInspector) InspectAndExtract(ctx context.Context, modulePath, query string, topK int) (*InspectedPackageReport, error) {
	if topK <= 0 {
		topK = 3
	}

	dlInfo, err := pi.DownloadEphemeral(ctx, modulePath)
	if err != nil {
		return nil, err
	}

	chunks, err := ExtractChunksFromDirectory(dlInfo.Dir)
	if err != nil {
		return nil, fmt.Errorf("failed to extract AST chunks from %s: %w", dlInfo.Dir, err)
	}

	// Filter down to exported symbols for external consumption
	var exported []CodeChunk
	for _, ch := range chunks {
		// Functions/interfaces/types are exported if they start with uppercase
		cleanName := strings.TrimPrefix(ch.Name, "(")
		parts := strings.Split(cleanName, ".")
		leaf := parts[len(parts)-1]
		if len(leaf) > 0 && leaf[0] >= 'A' && leaf[0] <= 'Z' {
			exported = append(exported, ch)
		}
	}

	if len(exported) == 0 {
		exported = chunks
	}

	// Index chunks with embeddings or BM25 fallback
	if err := pi.embedIndex.BuildIndexes(ctx, exported); err != nil {
		return nil, fmt.Errorf("failed to build symbol index: %w", err)
	}

	matches := pi.embedIndex.Search(ctx, query, topK)

	report := &InspectedPackageReport{
		ModulePath: dlInfo.Path,
		Version:    dlInfo.Version,
		Directory:  dlInfo.Dir,
		Query:      query,
		TopSymbols: matches,
	}

	var stubBuilder strings.Builder
	stubBuilder.WriteString(fmt.Sprintf("// === Contratos exportados de %s (%s) ===\n", dlInfo.Path, dlInfo.Version))
	for _, m := range matches {
		stubBuilder.WriteString(fmt.Sprintf("// Match: %s (Similitud: %.3f)\n", m.Chunk.Name, m.Similarity))
		if m.Chunk.Doc != "" {
			stubBuilder.WriteString(fmt.Sprintf("// %s\n", m.Chunk.Doc))
		}
		stubBuilder.WriteString(m.Chunk.Signature + "\n\n")
	}

	report.UsageStub = strings.TrimSpace(stubBuilder.String())
	report.Summary = fmt.Sprintf("Extracted %d relevant exported symbols from %s for query '%s'.",
		len(matches), dlInfo.Path, query)

	return report, nil
}
