package embeddings

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// ExtractChunksFromDirectory parses all non-test Go source files in a directory
// and extracts exported and unexported declarations (funcs, methods, interfaces, structs).
func ExtractChunksFromDirectory(dir string) ([]CodeChunk, error) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(fi os.FileInfo) bool {
		// Include go files, skip _test.go
		return strings.HasSuffix(fi.Name(), ".go") && !strings.HasSuffix(fi.Name(), "_test.go")
	}, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("failed to parse directory %s: %w", dir, err)
	}

	var chunks []CodeChunk

	for pkgName, pkg := range pkgs {
		for fileName, file := range pkg.Files {
			relFile := filepath.Base(fileName)
			for _, decl := range file.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					chunk := extractFuncChunk(fset, d, pkgName, relFile)
					if chunk != nil {
						chunks = append(chunks, *chunk)
					}
				case *ast.GenDecl:
					typeChunks := extractGenDeclChunks(fset, d, pkgName, relFile)
					chunks = append(chunks, typeChunks...)
				}
			}
		}
	}

	return chunks, nil
}

func extractFuncChunk(fset *token.FileSet, fn *ast.FuncDecl, pkgName, fileName string) *CodeChunk {
	if fn == nil || fn.Name == nil {
		return nil
	}

	pos := fset.Position(fn.Pos())
	doc := strings.TrimSpace(fn.Doc.Text())

	// Build signature without body
	fnCopy := *fn
	fnCopy.Body = nil
	fnCopy.Doc = nil
	var sigBuf bytes.Buffer
	_ = format.Node(&sigBuf, fset, &fnCopy)
	sig := strings.TrimSpace(sigBuf.String())

	chunkType := ChunkFunc
	fullName := fn.Name.Name
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		chunkType = ChunkMethod
		recvStr := extractTypeString(fn.Recv.List[0].Type)
		fullName = fmt.Sprintf("(%s).%s", recvStr, fn.Name.Name)
	}

	fullText := fmt.Sprintf("// %s\n%s", doc, sig)
	if doc == "" {
		fullText = sig
	}

	id := fmt.Sprintf("%s:%d:%s", fileName, pos.Line, fullName)

	return &CodeChunk{
		ID:        id,
		Type:      chunkType,
		Name:      fullName,
		Package:   pkgName,
		File:      fileName,
		Line:      pos.Line,
		Signature: sig,
		Doc:       doc,
		FullText:  fullText,
	}
}

func extractGenDeclChunks(fset *token.FileSet, gen *ast.GenDecl, pkgName, fileName string) []CodeChunk {
	if gen.Tok != token.TYPE {
		return nil
	}

	var res []CodeChunk
	doc := strings.TrimSpace(gen.Doc.Text())

	for _, spec := range gen.Specs {
		ts, ok := spec.(*ast.TypeSpec)
		if !ok || ts.Name == nil {
			continue
		}

		pos := fset.Position(ts.Pos())
		typeName := ts.Name.Name

		var typeBuf bytes.Buffer
		_ = format.Node(&typeBuf, fset, ts)
		sig := strings.TrimSpace(typeBuf.String())

		chunkType := ChunkTypeDecl
		switch ts.Type.(type) {
		case *ast.InterfaceType:
			chunkType = ChunkInterface
		case *ast.StructType:
			chunkType = ChunkStruct
		}

		fullText := fmt.Sprintf("// %s\n%s", doc, sig)
		if doc == "" {
			fullText = sig
		}

		id := fmt.Sprintf("%s:%d:%s", fileName, pos.Line, typeName)

		res = append(res, CodeChunk{
			ID:        id,
			Type:      chunkType,
			Name:      typeName,
			Package:   pkgName,
			File:      fileName,
			Line:      pos.Line,
			Signature: sig,
			Doc:       doc,
			FullText:  fullText,
		})
	}

	return res
}

func extractTypeString(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + extractTypeString(t.X)
	case *ast.SelectorExpr:
		return extractTypeString(t.X) + "." + t.Sel.Name
	default:
		return ""
	}
}

