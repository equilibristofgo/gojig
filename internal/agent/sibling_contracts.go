package agent

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// BuildSiblingPackageContracts inspects all Go files in targetFile's directory
// (including *_test.go), finds internal module imports (e.g. petclinic/domain,
// petclinic/pricing, petclinic/repo), and returns their compact exported API
// skeletons so the SLM never hallucinates cross-package method names.
func BuildSiblingPackageContracts(targetFile string) string {
	targetDir := filepath.Dir(targetFile)
	modRoot, modPath := findGoModuleRoot(targetDir)
	if modRoot == "" || modPath == "" {
		return ""
	}

	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return ""
	}

	fset := token.NewFileSet()
	seen := make(map[string]bool)
	var siblingRelPaths []string
	prefix := modPath + "/"

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(targetDir, e.Name()), nil, parser.ImportsOnly)
		if err != nil {
			continue
		}
		for _, imp := range f.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			if !strings.HasPrefix(impPath, prefix) {
				continue
			}
			rel := strings.TrimPrefix(impPath, prefix)
			pkgDir := filepath.Join(modRoot, filepath.FromSlash(rel))
			if filepath.Clean(pkgDir) == filepath.Clean(targetDir) || seen[pkgDir] {
				continue
			}
			seen[pkgDir] = true
			siblingRelPaths = append(siblingRelPaths, rel)
		}
	}

	if len(siblingRelPaths) == 0 {
		return ""
	}
	sort.Strings(siblingRelPaths)

	var sb strings.Builder
	for _, rel := range siblingRelPaths {
		pkgDir := filepath.Join(modRoot, filepath.FromSlash(rel))
		var goFiles []string
		if pkgEntries, err := os.ReadDir(pkgDir); err == nil {
			for _, pe := range pkgEntries {
				if !pe.IsDir() && strings.HasSuffix(pe.Name(), ".go") && !strings.HasSuffix(pe.Name(), "_test.go") {
					goFiles = append(goFiles, filepath.Join(pkgDir, pe.Name()))
				}
			}
		}
		sort.Strings(goFiles)
		skel := ExtractExportedPackageSkeleton(&PackageNode{
			Name:       filepath.Base(rel),
			ImportPath: modPath + "/" + rel,
			Dir:        pkgDir,
			GoFiles:    goFiles,
		})
		if strings.TrimSpace(skel) != "" {
			sb.WriteString(skel)
			sb.WriteString("\n")
		}
	}
	return strings.TrimSpace(sb.String())
}

// BuildSamePackageTestContext reads *_test.go files in the same directory as targetFile
// so Phase 2 sees the exact expected public signatures and behavioral contracts (TDD).
// Truncated at maxBytes to keep prompt budgets predictable for local SLMs.
func BuildSamePackageTestContext(targetFile string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = 4096
	}
	targetDir := filepath.Dir(targetFile)
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return ""
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), "_test.go") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)

	var sb strings.Builder
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(targetDir, name))
		if err != nil {
			continue
		}
		sb.WriteString("// === ")
		sb.WriteString(name)
		sb.WriteString(" ===\n")
		sb.Write(data)
		sb.WriteString("\n")
		if sb.Len() >= maxBytes {
			break
		}
	}
	res := strings.TrimSpace(sb.String())
	if len(res) > maxBytes {
		res = res[:maxBytes] + "\n// ... [truncated]"
	}
	return res
}

// findGoModuleRoot walks upward from startDir looking for go.mod and extracts
// its module path.
func findGoModuleRoot(startDir string) (string, string) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", ""
	}
	for {
		goModPath := filepath.Join(dir, "go.mod")
		if data, err := os.ReadFile(goModPath); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "module ") {
					return dir, strings.TrimSpace(strings.TrimPrefix(line, "module "))
				}
			}
			return dir, ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ""
		}
		dir = parent
	}
}

// stagnationTracker detects when the verification loop repeats the exact same
// error signature consecutively so we can abort early and save SLM tokens.
type stagnationTracker struct {
	lastSig string
	repeats int
	limit   int
}

func newStagnationTracker(limit int) *stagnationTracker {
	if limit < 2 {
		limit = 2
	}
	return &stagnationTracker{limit: limit}
}

// Record returns true when the same normalized error signature has occurred
// limit times in a row.
func (s *stagnationTracker) Record(kind, report string) bool {
	sig := kind + ":" + strings.TrimSpace(report)
	if sig == s.lastSig {
		s.repeats++
	} else {
		s.lastSig = sig
		s.repeats = 1
	}
	return s.repeats >= s.limit
}
