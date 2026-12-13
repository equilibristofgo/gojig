package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// TestCLIFlagsDocumentedInHelp enforces that every CLI flag registered in cmd/gojig/main.go
// has a non-empty help description and appears in one of printCLIUsage's explicit groups.
func TestCLIFlagsDocumentedInHelp(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("failed to parse main.go: %v", err)
	}

	registeredFlags := map[string]string{}
	groupedFlags := map[string]bool{}

	ast.Inspect(file, func(n ast.Node) bool {
		// 1. Collect flag.*Var(&x, "name", default, "usage") calls
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "flag" && strings.HasSuffix(sel.Sel.Name, "Var") && len(call.Args) >= 4 {
					nameLit, ok1 := call.Args[1].(*ast.BasicLit)
					usageLit, ok2 := call.Args[3].(*ast.BasicLit)
					if ok1 && ok2 {
						name, _ := strconv.Unquote(nameLit.Value)
						usage, _ := strconv.Unquote(usageLit.Value)
						registeredFlags[name] = usage
					}
				}
			}
		}

		// 2. Collect flag names listed in printCLIUsage's groups slice
		if fn, ok := n.(*ast.FuncDecl); ok && fn.Name.Name == "printCLIUsage" {
			ast.Inspect(fn.Body, func(inner ast.Node) bool {
				kv, ok := inner.(*ast.KeyValueExpr)
				if !ok {
					return true
				}
				if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "names" {
					if comp, ok := kv.Value.(*ast.CompositeLit); ok {
						for _, elt := range comp.Elts {
							if lit, ok := elt.(*ast.BasicLit); ok {
								name, _ := strconv.Unquote(lit.Value)
								groupedFlags[name] = true
							}
						}
					}
				}
				return true
			})
		}
		return true
	})

	if len(registeredFlags) == 0 {
		t.Fatalf("expected to discover CLI flags in main.go")
	}

	for name, usage := range registeredFlags {
		if strings.TrimSpace(usage) == "" {
			t.Errorf("CLI flag -%s has an empty help description", name)
		}
		if !groupedFlags[name] {
			t.Errorf("CLI flag -%s is registered in main() but missing from printCLIUsage() groups", name)
		}
	}
	for name := range groupedFlags {
		if _, exists := registeredFlags[name]; !exists {
			t.Errorf("printCLIUsage() lists flag -%s which is not registered in main()", name)
		}
	}
}
