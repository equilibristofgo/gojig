package agent

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"strings"
)

// RenameSymbolLocation locates the declaration line and column for targetSymbol in filePath
func RenameSymbolLocation(filePath, targetSymbol string) (int, int, error) {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, filePath, nil, 0)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to parse %s: %w", filePath, err)
	}

	var line, col int
	ast.Inspect(node, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == targetSymbol {
			pos := fset.Position(id.Pos())
			line = pos.Line
			col = pos.Column
			return false
		}
		return true
	})

	if line == 0 {
		return 0, 0, fmt.Errorf("symbol '%s' not found in %s", targetSymbol, filepath.Base(filePath))
	}
	return line, col, nil
}

// ExecuteDeterministicRename runs 'gopls rename -w <file>:<line>:<col> <newName>' across the workspace
func ExecuteDeterministicRename(ctx context.Context, workspaceDir, targetFile, oldName, newName string) ([]string, error) {
	line, col, err := RenameSymbolLocation(targetFile, oldName)
	if err != nil {
		return nil, err
	}

	posArg := fmt.Sprintf("%s:%d:%d", targetFile, line, col)
	cmd := exec.CommandContext(ctx, "gopls", "rename", "-w", "-l", posArg, newName)
	cmd.Dir = workspaceDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("gopls rename failed: %v (output: %s)", err, string(out))
	}

	var modifiedFiles []string
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if trimmed != "" {
			modifiedFiles = append(modifiedFiles, trimmed)
		}
	}

	return modifiedFiles, nil
}

