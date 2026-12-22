package agent

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type stdlibFuncInfo struct {
	Key       string // e.g. "Server.Shutdown" or "ListenAndServe"
	ShortName string // e.g. "Shutdown"
	Receiver  string // e.g. "Server"
	File      string
	Line      int
	Doc       string
	Calls     []string
}

var noisyBuiltins = map[string]bool{
	"append": true, "cap": true, "clear": true, "close": true, "complex": true,
	"copy": true, "delete": true, "imag": true, "len": true, "make": true,
	"max": true, "min": true, "new": true, "panic": true, "print": true,
	"println": true, "real": true, "recover": true, "string": true, "byte": true,
	"int": true, "int64": true, "uint64": true, "bool": true, "error": true,
}

// LearnStdlib parses a Go standard library package from GOROOT/src using go/ast
// and returns a compact Mermaid call-hierarchy diagram plus clickable vscode://file links.
// direction can be "down" (default, callees), "up" (callers), or "both".
func LearnStdlib(pkgPath, symbol string, depth int, direction ...string) (string, error) {
	dir := "down"
	if len(direction) > 0 {
		switch strings.ToLower(strings.TrimSpace(direction[0])) {
		case "up", "callers":
			dir = "up"
		case "both":
			dir = "both"
		}
	}
	pkgPath = strings.TrimSpace(pkgPath)
	symbol = strings.TrimSpace(symbol)
	if pkgPath == "" {
		return "", fmt.Errorf("pkg is required (e.g. 'net/http', 'context', 'io')")
	}
	if depth <= 0 {
		depth = 2
	}
	if depth > 3 {
		depth = 3
	}

	var pkgDir string
	if fi, err := os.Stat(pkgPath); err == nil && fi.IsDir() {
		if abs, absErr := filepath.Abs(pkgPath); absErr == nil {
			pkgDir = abs
		} else {
			pkgDir = pkgPath
		}
	} else {
		goroot := resolveGOROOT()
		pkgDir = filepath.Join(goroot, "src", filepath.FromSlash(pkgPath))
	}
	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		return "", fmt.Errorf("package %q not found in %s: %w", pkgPath, pkgDir, err)
	}

	fset := token.NewFileSet()
	funcs := map[string]*stdlibFuncInfo{}
	byShort := map[string][]string{}

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		fullPath := filepath.Join(pkgDir, name)
		f, err := parser.ParseFile(fset, fullPath, nil, parser.ParseComments)
		if err != nil {
			continue
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name == nil {
				continue
			}
			recv := stdlibReceiverType(fn.Recv)
			short := fn.Name.Name
			key := short
			if recv != "" {
				key = recv + "." + short
			}
			pos := fset.Position(fn.Pos())
			doc := firstDocLine(fn.Doc)

			info := &stdlibFuncInfo{
				Key:       key,
				ShortName: short,
				Receiver:  recv,
				File:      fullPath,
				Line:      pos.Line,
				Doc:       doc,
				Calls:     extractCalls(fn.Body),
			}
			funcs[key] = info
			byShort[short] = append(byShort[short], key)
		}
	}

	// Resolve target symbol (if empty, list exported entry points so the LLM can discover the package)
	if symbol == "" {
		return formatPackageOverview(pkgPath, funcs), nil
	}
	target, ok := resolveTarget(funcs, byShort, symbol)
	if !ok {
		return formatNotFound(pkgPath, symbol, funcs), nil
	}

	// Build reverse caller map when direction includes "up"
	callers := map[string][]string{}
	if dir == "up" || dir == "both" {
		for callerKey, info := range funcs {
			seenCall := map[string]bool{}
			for _, rawCall := range info.Calls {
				if seenCall[rawCall] {
					continue
				}
				seenCall[rawCall] = true
				calleeKey, exists := resolveCallee(funcs, byShort, info.Receiver, rawCall)
				if exists && calleeKey != callerKey {
					callers[calleeKey] = append(callers[calleeKey], callerKey)
				}
			}
		}
		for k := range callers {
			sort.Strings(callers[k])
		}
	}

	// BFS call graph bounded by depth and node count
	const maxNodes = 25
	visited := map[string]bool{target.Key: true}
	type edge struct{ from, to string }
	var edges []edge
	edgeSeen := map[edge]bool{}
	order := []string{target.Key}

	addEdge := func(from, to string) {
		e := edge{from: from, to: to}
		if !edgeSeen[e] {
			edgeSeen[e] = true
			edges = append(edges, e)
		}
	}

	type queueItem struct {
		key   string
		level int
	}

	// Downward traversal (callees)
	if dir == "down" || dir == "both" {
		queue := []queueItem{{key: target.Key, level: 0}}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if cur.level >= depth {
				continue
			}
			info := funcs[cur.key]
			if info == nil {
				continue
			}
			seenCall := map[string]bool{}
			for _, rawCall := range info.Calls {
				if seenCall[rawCall] {
					continue
				}
				seenCall[rawCall] = true

				calleeKey, exists := resolveCallee(funcs, byShort, info.Receiver, rawCall)
				if !exists || calleeKey == cur.key {
					continue
				}
				addEdge(cur.key, calleeKey)
				if !visited[calleeKey] && len(order) < maxNodes {
					visited[calleeKey] = true
					order = append(order, calleeKey)
					queue = append(queue, queueItem{key: calleeKey, level: cur.level + 1})
				}
			}
		}
	}

	// Upward traversal (callers)
	if dir == "up" || dir == "both" {
		queue := []queueItem{{key: target.Key, level: 0}}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if cur.level >= depth {
				continue
			}
			for _, callerKey := range callers[cur.key] {
				addEdge(callerKey, cur.key)
				if !visited[callerKey] && len(order) < maxNodes {
					visited[callerKey] = true
					order = append(order, callerKey)
					queue = append(queue, queueItem{key: callerKey, level: cur.level + 1})
				}
			}
		}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## Go Stdlib: `%s.%s` (direction: `%s`)\n\n", pkgPath, target.Key, dir))
	sb.WriteString(fmt.Sprintf("- **Entry point:** [%s](vscode://file%s:%d) (`%s:%d`)\n", target.Key, filepath.ToSlash(target.File), target.Line, filepath.ToSlash(target.File), target.Line))
	if target.Doc != "" {
		sb.WriteString(fmt.Sprintf("- **Doc:** %s\n", target.Doc))
	}
	sb.WriteString(fmt.Sprintf("- **Depth:** %d (%d nodes, %d edges)\n\n", depth, len(order), len(edges)))

	sb.WriteString("```mermaid\nflowchart TD\n")
	sb.WriteString(fmt.Sprintf("    %s[\"%s\"]\n", sanitizeMermaidID(target.Key), escapeMermaidLabel(target.Key)))
	for _, k := range order[1:] {
		sb.WriteString(fmt.Sprintf("    %s[\"%s\"]\n", sanitizeMermaidID(k), escapeMermaidLabel(k)))
	}
	for _, e := range edges {
		if visited[e.from] && visited[e.to] {
			sb.WriteString(fmt.Sprintf("    %s --> %s\n", sanitizeMermaidID(e.from), sanitizeMermaidID(e.to)))
		}
	}
	sb.WriteString("```\n\n")

	sb.WriteString("### Nodos y enlaces\n\n")
	for _, k := range order {
		info := funcs[k]
		if info == nil {
			continue
		}
		line := fmt.Sprintf("- [%s](vscode://file%s:%d) (`%s:%d`)", info.Key, filepath.ToSlash(info.File), info.Line, filepath.ToSlash(info.File), info.Line)
		if info.Doc != "" {
			line += " — " + info.Doc
		}
		sb.WriteString(line + "\n")
	}

	sb.WriteString(fmt.Sprintf("\nNEXT_STEP: Call go_learn_stdlib(pkg=%q, symbol=<node>, depth=2) to drill deeper into any node above.\n", pkgPath))
	return sb.String(), nil
}

func stdlibReceiverType(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	t := recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	if ident, ok := t.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

func firstDocLine(cg *ast.CommentGroup) string {
	if cg == nil {
		return ""
	}
	for _, line := range strings.Split(cg.Text(), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			if len(line) > 120 {
				return line[:117] + "..."
			}
			return line
		}
	}
	return ""
}

func extractCalls(body *ast.BlockStmt) []string {
	if body == nil {
		return nil
	}
	var calls []string
	ast.Inspect(body, func(n ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fn := ce.Fun.(type) {
		case *ast.Ident:
			if !noisyBuiltins[fn.Name] {
				calls = append(calls, fn.Name)
			}
		case *ast.SelectorExpr:
			if fn.Sel != nil && !noisyBuiltins[fn.Sel.Name] {
				// Prefix with "." to mark it as a selector/method call
				calls = append(calls, "."+fn.Sel.Name)
			}
		}
		return true
	})
	return calls
}

func resolveTarget(funcs map[string]*stdlibFuncInfo, byShort map[string][]string, symbol string) (*stdlibFuncInfo, bool) {
	if symbol == "" {
		return nil, false
	}
	if info, ok := funcs[symbol]; ok {
		return info, true
	}
	if keys, ok := byShort[symbol]; ok && len(keys) > 0 {
		sort.Strings(keys)
		return funcs[keys[0]], true
	}
	low := strings.ToLower(symbol)
	var keys []string
	for k := range funcs {
		if strings.Contains(strings.ToLower(k), low) {
			keys = append(keys, k)
		}
	}
	if len(keys) > 0 {
		sort.Strings(keys)
		return funcs[keys[0]], true
	}
	return nil, false
}

func resolveCallee(funcs map[string]*stdlibFuncInfo, _ map[string][]string, currentRecv, rawCall string) (string, bool) {
	if strings.HasPrefix(rawCall, ".") {
		// Selector/method call: only follow methods on the same receiver type
		// to avoid false positives like sync.Mutex.Lock -> fakeLocker.Lock or ctx.Done -> http2pipe.Done.
		if currentRecv == "" {
			return "", false
		}
		candidate := currentRecv + rawCall
		if _, ok := funcs[candidate]; ok {
			return candidate, true
		}
		return "", false
	}
	// Bare call: match package-level functions only.
	if info, ok := funcs[rawCall]; ok && info.Receiver == "" {
		return rawCall, true
	}
	return "", false
}

func resolveGOROOT() string {
	if out, err := exec.Command("go", "env", "GOROOT").Output(); err == nil {
		if g := strings.TrimSpace(string(out)); g != "" {
			return g
		}
	}
	return runtime.GOROOT()
}

func formatPackageOverview(pkgPath string, funcs map[string]*stdlibFuncInfo) string {
	var exported []string
	for k, v := range funcs {
		if len(v.ShortName) > 0 && v.ShortName[0] >= 'A' && v.ShortName[0] <= 'Z' {
			exported = append(exported, k)
		}
	}
	sort.Strings(exported)
	if len(exported) > 30 {
		exported = exported[:30]
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## Go Stdlib Package: `%s`\n\nExported entry points (sample of %d):\n", pkgPath, len(exported)))
	for _, k := range exported {
		info := funcs[k]
		line := fmt.Sprintf("- [%s](vscode://file%s:%d)", k, filepath.ToSlash(info.File), info.Line)
		if info.Doc != "" {
			line += " — " + info.Doc
		}
		sb.WriteString(line + "\n")
	}
	sb.WriteString(fmt.Sprintf("\nNEXT_STEP: Call go_learn_stdlib(pkg=%q, symbol=<entry_point>, depth=2) to visualize its call hierarchy.\n", pkgPath))
	return sb.String()
}

func formatNotFound(pkgPath, symbol string, funcs map[string]*stdlibFuncInfo) string {
	var exported []string
	for k, v := range funcs {
		if len(v.ShortName) > 0 && v.ShortName[0] >= 'A' && v.ShortName[0] <= 'Z' {
			exported = append(exported, k)
		}
	}
	sort.Strings(exported)
	if len(exported) > 30 {
		exported = exported[:30]
	}
	return fmt.Sprintf("Symbol %q not found in stdlib package %q.\nExported sample:\n- %s\n", symbol, pkgPath, strings.Join(exported, "\n- "))
}
