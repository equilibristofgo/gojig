package agent

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"strings"
)

// SkeletonizeFileAST takes Go source code and collapses function/method bodies
// that do NOT contain or match targetSymbols, replacing their bodies with a comment `// ... omitted ...`.
// Struct definitions, interfaces, type declarations, imports, and function signatures remain 100% intact.
func SkeletonizeFileAST(src []byte, targetSymbols []string) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.ParseComments)
	if err != nil {
		return src, err
	}

	targetsMap := make(map[string]bool)
	for _, sym := range targetSymbols {
		trimmed := strings.TrimSpace(sym)
		if trimmed != "" {
			targetsMap[trimmed] = true
		}
	}

	// Inspect declarations
	for _, decl := range file.Decls {
		fnDecl, ok := decl.(*ast.FuncDecl)
		if !ok || fnDecl.Body == nil {
			continue
		}

		// Check if function name matches or receiver matches targetSymbols
		isTarget := false
		if targetsMap[fnDecl.Name.Name] {
			isTarget = true
		} else if fnDecl.Recv != nil && len(fnDecl.Recv.List) > 0 {
			recvType := extractTypeString(fnDecl.Recv.List[0].Type)
			if targetsMap[recvType] {
				isTarget = true
			}
		}

		// Also check if any target symbol is mentioned inside the function body
		if !isTarget && len(targetsMap) > 0 {
			ast.Inspect(fnDecl.Body, func(n ast.Node) bool {
				if isTarget {
					return false
				}
				if id, ok := n.(*ast.Ident); ok && targetsMap[id.Name] {
					isTarget = true
					return false
				}
				return true
			})
		}

		// If this function is not related to the target, collapse its body
		if !isTarget && len(targetsMap) > 0 {
			fnDecl.Body = &ast.BlockStmt{
				List: []ast.Stmt{
					&ast.ExprStmt{
						X: &ast.BasicLit{
							Kind:  token.STRING,
							Value: `"/* ... body omitted for context efficiency ... */"`,
						},
					},
				},
			}
		}
	}

	var buf bytes.Buffer
	if err := format.Node(&buf, fset, file); err != nil {
		return src, nil
	}

	// Clean up dummy string to clean comment
	res := strings.ReplaceAll(buf.String(), `"/* ... body omitted for context efficiency ... */"`, `/* ... body omitted ... */`)
	return []byte(res), nil
}

func extractTypeString(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return extractTypeString(t.X)
	default:
		return fmt.Sprintf("%v", expr)
	}
}

