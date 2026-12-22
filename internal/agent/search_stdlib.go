package agent

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/equilibristofgo/gojig/internal/pkgs"
)

type stdlibSearchDoc struct {
	Pkg    string
	Symbol string
	File   string
	Line   int
	Doc    string
}

var (
	stdlibIndexOnce sync.Once
	stdlibIndexDocs []stdlibSearchDoc
	stdlibBM25      *pkgs.BM25Index
)

func buildStdlibSearchIndex() {
	goroot := resolveGOROOT()
	srcDir := filepath.Join(goroot, "src")
	fset := token.NewFileSet()

	var docs []stdlibSearchDoc
	var tokenDocs [][]string

	// Focus on core stdlib packages that matter most for learning Go.
	roots := []string{
		"runtime", "sync", "context", "io", "net/http", "net",
		"errors", "fmt", "os", "time", "slices", "maps", "strings",
		"bytes", "database/sql", "encoding/json", "reflect", "testing",
	}

	for _, relPkg := range roots {
		pkgDir := filepath.Join(srcDir, filepath.FromSlash(relPkg))
		_ = filepath.WalkDir(pkgDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				base := d.Name()
				if base == "internal" || base == "testdata" || base == "vendor" {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			relFile, _ := filepath.Rel(srcDir, path)
			pkg := filepath.ToSlash(filepath.Dir(relFile))
			stem := strings.TrimSuffix(name, ".go")

			f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if err != nil {
				return nil
			}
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

				text := fmt.Sprintf("%s %s %s %s %s %s", pkg, stem, stem, sym, sym, doc)
				docs = append(docs, stdlibSearchDoc{
					Pkg:    pkg,
					Symbol: sym,
					File:   path,
					Line:   pos.Line,
					Doc:    doc,
				})
				tokenDocs = append(tokenDocs, pkgs.Tokenize(text))
			}
			return nil
		})
	}

	stdlibIndexDocs = docs
	stdlibBM25 = pkgs.NewBM25Index(tokenDocs)
}

// SearchStdlib searches core Go stdlib packages (including unexported runtime/ helpers
// like runtime.makechan / runtime.chansend) using BM25 at 0 LLM tokens.
func SearchStdlib(query string, limit int) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("query is required (e.g. 'channels', 'graceful shutdown', 'waitgroup')")
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 25 {
		limit = 25
	}

	stdlibIndexOnce.Do(buildStdlibSearchIndex)
	if len(stdlibIndexDocs) == 0 || stdlibBM25 == nil {
		return "", fmt.Errorf("stdlib index is empty (check go env GOROOT)")
	}

	qTokens := expandQueryTokens(query)
	type hit struct {
		idx   int
		score float64
	}
	var hits []hit
	for i := range stdlibIndexDocs {
		s := stdlibBM25.Score(i, qTokens)
		if s > 0 {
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
		return fmt.Sprintf("No stdlib matches found for %q.\n", query), nil
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## Go Stdlib Search (BM25): `%s`\n\n", query))
	for _, h := range hits {
		d := stdlibIndexDocs[h.idx]
		line := fmt.Sprintf("- **`%s.%s`** — [%s](vscode://file%s:%d) (`%s:%d`)",
			d.Pkg, d.Symbol, d.Symbol, filepath.ToSlash(d.File), d.Line, filepath.ToSlash(d.File), d.Line)
		if d.Doc != "" {
			line += " — " + d.Doc
		}
		sb.WriteString(line + "\n")
	}

	top := stdlibIndexDocs[hits[0].idx]
	sb.WriteString(fmt.Sprintf("\nNEXT_STEP: Call go_learn_stdlib(pkg=%q, symbol=%q, depth=2) to visualize the call hierarchy.\n", top.Pkg, top.Symbol))
	return sb.String(), nil
}

// expandQueryTokens adds a few common Go concept aliases so queries like "channels"
// also match runtime/chan.go ("chan", "makechan").
func expandQueryTokens(query string) []string {
	tokens := pkgs.Tokenize(query)
	extra := map[string]bool{}
	for _, t := range tokens {
		switch t {
		case "channel", "channels", "canales", "canal":
			extra["chan"] = true
			extra["makechan"] = true
			extra["chansend"] = true
			extra["chanrecv"] = true
		case "goroutine", "goroutines", "gorutine", "gorutines":
			extra["newproc"] = true
			extra["gopark"] = true
			extra["schedule"] = true
		case "graceful":
			extra["shutdown"] = true
		}
	}
	for e := range extra {
		tokens = append(tokens, e)
	}
	return tokens
}
