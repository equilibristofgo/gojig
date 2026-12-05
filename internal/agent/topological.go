package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// PackageNode represents a single Go package in a multi-package workspace DAG
type PackageNode struct {
	ImportPath  string   `json:"import_path"`
	Name        string   `json:"name"`
	Dir         string   `json:"dir"`
	GoFiles     []string `json:"go_files"`
	TestGoFiles []string `json:"test_go_files"`
	Imports     []string `json:"imports"` // Only internal imports within the workspace
}

type goListPackage struct {
	ImportPath  string   `json:"ImportPath"`
	Name        string   `json:"Name"`
	Dir         string   `json:"Dir"`
	GoFiles     []string `json:"GoFiles"`
	TestGoFiles []string `json:"TestGoFiles"`
	Imports     []string `json:"Imports"`
}

// DiscoverTopologicalPackages discovers all Go packages under rootDir and returns them
// sorted in topological order (leaf dependencies like 'domain' first, dependents like 'repo' and 'service' after).
func DiscoverTopologicalPackages(rootDir string) ([]*PackageNode, error) {
	cmd := exec.Command("go", "list", "-json", "./...")
	cmd.Dir = rootDir
	out, err := cmd.Output()
	if err != nil {
		return discoverPackagesByAST(rootDir)
	}

	decoder := json.NewDecoder(bytes.NewReader(out))
	var rawPkgs []goListPackage
	for decoder.More() {
		var p goListPackage
		if err := decoder.Decode(&p); err != nil {
			break
		}
		rawPkgs = append(rawPkgs, p)
	}

	if len(rawPkgs) == 0 {
		return discoverPackagesByAST(rootDir)
	}

	pkgMap := make(map[string]*PackageNode)
	for _, rp := range rawPkgs {
		var goFiles, testFiles []string
		for _, f := range rp.GoFiles {
			goFiles = append(goFiles, filepath.Join(rp.Dir, f))
		}
		for _, f := range rp.TestGoFiles {
			testFiles = append(testFiles, filepath.Join(rp.Dir, f))
		}
		pkgMap[rp.ImportPath] = &PackageNode{
			ImportPath:  rp.ImportPath,
			Name:        rp.Name,
			Dir:         rp.Dir,
			GoFiles:     goFiles,
			TestGoFiles: testFiles,
		}
	}

	// Filter imports to only those inside pkgMap (internal workspace DAG)
	for _, rp := range rawPkgs {
		node := pkgMap[rp.ImportPath]
		for _, imp := range rp.Imports {
			if _, exists := pkgMap[imp]; exists && imp != rp.ImportPath {
				node.Imports = append(node.Imports, imp)
			}
		}
		sort.Strings(node.Imports)
	}

	return topologicalSort(pkgMap)
}

// discoverPackagesByAST is a fallback if 'go list' fails due to broken syntax in a file
func discoverPackagesByAST(rootDir string) ([]*PackageNode, error) {
	fset := token.NewFileSet()
	dirMap := make(map[string]*PackageNode)

	err := filepath.Walk(rootDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			base := info.Name()
			if strings.HasPrefix(base, ".") || base == "vendor" || base == "bin" || base == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}

		dir := filepath.Dir(path)
		relDir, _ := filepath.Rel(rootDir, dir)
		relDir = filepath.ToSlash(relDir)

		node, exists := dirMap[relDir]
		if !exists {
			node = &PackageNode{
				ImportPath: relDir,
				Dir:        dir,
			}
			dirMap[relDir] = node
		}

		if strings.HasSuffix(path, "_test.go") {
			node.TestGoFiles = append(node.TestGoFiles, path)
		} else {
			node.GoFiles = append(node.GoFiles, path)
			if f, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly); parseErr == nil {
				if node.Name == "" {
					node.Name = f.Name.Name
				}
				for _, imp := range f.Imports {
					impVal := strings.Trim(imp.Path.Value, `"`)
					node.Imports = append(node.Imports, impVal)
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// Normalize internal imports matching suffix
	allKeys := make([]string, 0, len(dirMap))
	for k := range dirMap {
		allKeys = append(allKeys, k)
	}
	for _, node := range dirMap {
		var internalImps []string
		seen := make(map[string]bool)
		for _, rawImp := range node.Imports {
			for _, k := range allKeys {
				if k != "." && k != node.ImportPath && strings.HasSuffix(rawImp, "/"+k) && !seen[k] {
					seen[k] = true
					internalImps = append(internalImps, k)
				}
			}
		}
		sort.Strings(internalImps)
		node.Imports = internalImps
	}

	return topologicalSort(dirMap)
}

func topologicalSort(pkgMap map[string]*PackageNode) ([]*PackageNode, error) {
	visited := make(map[string]int) // 0 = unvisited, 1 = visiting, 2 = visited
	var sorted []*PackageNode

	keys := make([]string, 0, len(pkgMap))
	for k := range pkgMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var visit func(k string) error
	visit = func(k string) error {
		if visited[k] == 2 {
			return nil
		}
		if visited[k] == 1 {
			return fmt.Errorf("circular dependency detected involving package %s", k)
		}
		visited[k] = 1
		node := pkgMap[k]
		if node != nil {
			for _, dep := range node.Imports {
				if err := visit(dep); err != nil {
					return err
				}
			}
			visited[k] = 2
			sorted = append(sorted, node)
		}
		return nil
	}

	for _, k := range keys {
		if visited[k] == 0 {
			if err := visit(k); err != nil {
				return nil, err
			}
		}
	}

	return sorted, nil
}

// ExtractExportedPackageSkeleton parses all non-test Go files in a package and produces
// a compact API contract containing only exported types, structs, constants, errors,
// and function/method signatures (with bodies omitted).
func ExtractExportedPackageSkeleton(pkg *PackageNode) string {
	if pkg == nil || len(pkg.GoFiles) == 0 {
		return ""
	}

	var out strings.Builder
	out.WriteString(fmt.Sprintf("// === Exported API Contract of package '%s' (%s) ===\n", pkg.Name, pkg.ImportPath))

	fset := token.NewFileSet()
	for _, filePath := range pkg.GoFiles {
		src, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}
		file, err := parser.ParseFile(fset, filePath, src, 0)
		if err != nil {
			continue
		}

		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				// Include type, const, var declarations (skip imports)
				if d.Tok == token.IMPORT {
					continue
				}
				var buf bytes.Buffer
				if err := format.Node(&buf, fset, d); err == nil {
					out.WriteString(buf.String() + "\n\n")
				}
			case *ast.FuncDecl:
				if !d.Name.IsExported() {
					continue
				}
				dCopy := *d
				dCopy.Body = nil // Signature only!
				var buf bytes.Buffer
				if err := format.Node(&buf, fset, &dCopy); err == nil {
					out.WriteString(buf.String() + "\n")
				}
			}
		}
	}

	return out.String()
}

