package agent

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/equilibristofgo/gojig/internal/pkgs"
)

// EnsureCachedRepo clones a GitHub repository with --depth 1 into ~/.cache/gojig/repos/<owner>/<repo>
// (or returns the existing local directory if already cached).
func EnsureCachedRepo(repo string) (string, error) {
	norm := strings.TrimSpace(repo)
	norm = strings.TrimPrefix(norm, "https://")
	norm = strings.TrimPrefix(norm, "http://")
	norm = strings.TrimSuffix(norm, ".git")
	norm = strings.TrimSuffix(norm, "/")
	norm = strings.TrimPrefix(norm, "github.com/")

	parts := strings.Split(norm, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("invalid GitHub repo %q (expected owner/repo or https://github.com/owner/repo)", repo)
	}
	owner, name := parts[0], parts[1]

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot resolve home dir: %w", err)
	}
	cacheDir := filepath.Join(home, ".cache", "gojig", "repos", owner, name)
	if fi, err := os.Stat(cacheDir); err == nil && fi.IsDir() {
		return cacheDir, nil
	}

	if err := os.MkdirAll(filepath.Dir(cacheDir), 0o755); err != nil {
		return "", fmt.Errorf("cannot create cache dir: %w", err)
	}
	cloneURL := fmt.Sprintf("https://github.com/%s/%s.git", owner, name)
	cmd := exec.Command("git", "clone", "--depth", "1", cloneURL, cacheDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git clone %s failed: %w\n%s", cloneURL, err, string(out))
	}
	return cacheDir, nil
}

// SearchRepo runs a 0-token BM25 search across .go (including *_test.go) and .md files
// inside a cached GitHub repository, returning clickable vscode://file links.
func SearchRepo(repo, query string, limit int) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("query is required")
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 25 {
		limit = 25
	}

	repoDir, err := EnsureCachedRepo(repo)
	if err != nil {
		return "", err
	}

	fset := token.NewFileSet()
	var docs []stdlibSearchDoc
	var tokenDocs [][]string

	_ = filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			base := d.Name()
			if base == ".git" || base == "vendor" || base == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		relPath, _ := filepath.Rel(repoDir, path)
		relDir := filepath.ToSlash(filepath.Dir(relPath))

		switch {
		case strings.HasSuffix(name, ".go"):
			f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if err != nil {
				return nil
			}
			stem := strings.TrimSuffix(name, ".go")
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Name == nil {
					continue
				}
				recv := stdlibReceiverType(fn.Recv)
				sym := fn.Name.Name
				if recv != "" {
					sym = recv + "." + sym
				}
				doc := firstDocLine(fn.Doc)
				pos := fset.Position(fn.Pos())
				text := fmt.Sprintf("%s %s %s %s %s", relDir, stem, sym, sym, doc)
				docs = append(docs, stdlibSearchDoc{
					Pkg:    filepath.Dir(path),
					Symbol: sym,
					File:   path,
					Line:   pos.Line,
					Doc:    doc,
				})
				tokenDocs = append(tokenDocs, pkgs.Tokenize(text))
			}

		case strings.HasSuffix(name, ".md"):
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			lines := strings.Split(string(raw), "\n")
			for i, l := range lines {
				trimmed := strings.TrimSpace(l)
				if strings.HasPrefix(trimmed, "#") {
					heading := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
					if heading == "" {
						continue
					}
					text := fmt.Sprintf("%s %s %s", relDir, name, heading)
					docs = append(docs, stdlibSearchDoc{
						Pkg:    filepath.Dir(path),
						Symbol: heading,
						File:   path,
						Line:   i + 1,
						Doc:    "markdown section",
					})
					tokenDocs = append(tokenDocs, pkgs.Tokenize(text))
				}
			}
		}
		return nil
	})

	if len(docs) == 0 {
		return fmt.Sprintf("No .go or .md entries indexed in %s.\n", repoDir), nil
	}

	idx := pkgs.NewBM25Index(tokenDocs)
	qTokens := expandQueryTokens(query)
	type hit struct {
		idx   int
		score float64
	}
	var hits []hit
	for i := range docs {
		if s := idx.Score(i, qTokens); s > 0 {
			hits = append(hits, hit{idx: i, score: s})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		return hits[i].score > hits[j].score
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	if len(hits) == 0 {
		return fmt.Sprintf("No matches found for %q in %s (cached at %s).\n", query, repo, repoDir), nil
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## Repo Search (BM25): `%s` in `%s`\n", query, repo))
	sb.WriteString(fmt.Sprintf("- **Local cache:** `%s`\n\n", repoDir))
	for _, h := range hits {
		d := docs[h.idx]
		line := fmt.Sprintf("- **`%s`** — [%s](vscode://file%s:%d) (`%s:%d`)",
			d.Symbol, d.Symbol, filepath.ToSlash(d.File), d.Line, filepath.ToSlash(d.File), d.Line)
		if d.Doc != "" {
			line += " — " + d.Doc
		}
		sb.WriteString(line + "\n")
	}

	// Point NEXT_STEP at the first .go hit if one exists
	for _, h := range hits {
		d := docs[h.idx]
		if strings.HasSuffix(d.File, ".go") {
			sb.WriteString(fmt.Sprintf("\nNEXT_STEP: Call go_learn_stdlib(pkg=%q, symbol=%q, depth=2) to visualize the call hierarchy.\n", d.Pkg, d.Symbol))
			break
		}
	}
	return sb.String(), nil
}
