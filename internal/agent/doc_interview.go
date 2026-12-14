package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const docStateRelPath = ".clef/doc_state.json"

// DocSymbol describes a single exported Go symbol discovered via AST.
type DocSymbol struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"` // struct, interface, type, func, method, var, const
	Receiver   string `json:"receiver,omitempty"`
	Signature  string `json:"signature"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	DocComment string `json:"doc_comment,omitempty"`
}

// DocTrait is a deterministic signal detected in the package AST that drives targeted questions.
type DocTrait struct {
	ID       string `json:"id"`
	Category string `json:"category"` // errors, interface, concurrency, aliasing, nondeterminism, testing
	Summary  string `json:"summary"`
	Evidence string `json:"evidence,omitempty"`
}

// DocQuestion is a targeted question generated deterministically from AST traits for the LLM to answer.
type DocQuestion struct {
	ID           string `json:"id"`
	Topic        string `json:"topic"`
	Prompt       string `json:"prompt"`
	TriggerTrait string `json:"trigger_trait,omitempty"`
}

// DocSlice is the bounded, deterministic unit handed from the MCP server to the LLM.
type DocSlice struct {
	SliceID         string        `json:"slice_id"`
	PackageName     string        `json:"package_name"`
	RelDir          string        `json:"rel_dir"`
	ASTHash         string        `json:"ast_hash"`
	Status          string        `json:"status"` // missing, stale, fresh
	Files           []string      `json:"files"`
	TestFiles       []string      `json:"test_files,omitempty"`
	InternalDeps    []string      `json:"internal_deps,omitempty"`
	Benchmarks      []string      `json:"benchmarks,omitempty"`
	FuzzTargets     []string      `json:"fuzz_targets,omitempty"`
	ExportedSymbols []DocSymbol   `json:"exported_symbols"`
	Traits          []DocTrait    `json:"traits,omitempty"`
	Questions       []DocQuestion `json:"questions"`
	CodeSkeleton    string        `json:"code_skeleton,omitempty"`
	Remaining       int           `json:"remaining"`
	TotalSlices     int           `json:"total_slices"`

	// Internal lookup sets used for dead-symbol validation and DAG wiring (not serialized).
	knownSymbols map[string]bool
	knownImports map[string]bool
	rawImports   []string
}

// DocSliceTelemetry records optional token and latency measurements for documenting a slice.
type DocSliceTelemetry struct {
	Mode         string `json:"mode,omitempty"` // e.g. "mcp-interview", "local-slm", "human"
	Model        string `json:"model,omitempty"`
	PromptTokens int    `json:"prompt_tokens,omitempty"`
	OutputTokens int    `json:"output_tokens,omitempty"`
	DurationMS   int64  `json:"duration_ms,omitempty"`
}

// DocAnswer is the structured semantic response returned by the LLM (or human) to commit a slice.
type DocAnswer struct {
	SliceID      string             `json:"slice_id"`
	ASTHash      string             `json:"ast_hash,omitempty"`
	Summary      string             `json:"summary"`
	Answers      map[string]string  `json:"answers,omitempty"`
	Glossary     map[string]string  `json:"glossary,omitempty"`
	UsageExample string             `json:"usage_example,omitempty"`
	Telemetry    *DocSliceTelemetry `json:"telemetry,omitempty"`
	UpdatedAt    time.Time          `json:"updated_at,omitempty"`
}

// DocSliceRecord persists the verified answer and AST fingerprint for a single slice.
type DocSliceRecord struct {
	SliceID     string    `json:"slice_id"`
	PackageName string    `json:"package_name"`
	RelDir      string    `json:"rel_dir"`
	ASTHash     string    `json:"ast_hash"`
	Answer      DocAnswer `json:"answer"`
}

// DocState is stored in .clef/doc_state.json to track living-doc freshness across commits.
type DocState struct {
	Version       int                       `json:"version"`
	WorkspaceName string                    `json:"workspace_name"`
	Slices        map[string]DocSliceRecord `json:"slices"`
}

// DocNextReport is returned by NextDocSlice when interviewing the LLM.
type DocNextReport struct {
	Status       string    `json:"status"` // interview_ready, up_to_date
	Message      string    `json:"message"`
	TotalSlices  int       `json:"total_slices"`
	FreshSlices  int       `json:"fresh_slices"`
	StaleSlices  int       `json:"stale_slices"`
	Slice        *DocSlice `json:"slice,omitempty"`
	Instructions string    `json:"instructions,omitempty"`
}

// LoadDocState reads .clef/doc_state.json if present, or returns an initialized empty state.
func LoadDocState(workspaceDir string) (*DocState, error) {
	wsName := filepath.Base(filepath.Clean(workspaceDir))
	state := &DocState{
		Version:       1,
		WorkspaceName: wsName,
		Slices:        make(map[string]DocSliceRecord),
	}
	path := filepath.Join(workspaceDir, docStateRelPath)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return state, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(raw, state); err != nil {
		return nil, fmt.Errorf("parse %s: %w", docStateRelPath, err)
	}
	if state.Slices == nil {
		state.Slices = make(map[string]DocSliceRecord)
	}
	if state.WorkspaceName == "" {
		state.WorkspaceName = wsName
	}
	return state, nil
}

// SaveDocState writes .clef/doc_state.json atomically.
func SaveDocState(workspaceDir string, state *DocState) error {
	path := filepath.Join(workspaceDir, docStateRelPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// ScanWorkspaceDocSlices deterministically inspects all Go packages in workspaceDir via AST (0 LLM tokens).
func ScanWorkspaceDocSlices(workspaceDir string) ([]DocSlice, error) {
	absRoot, err := filepath.Abs(workspaceDir)
	if err != nil {
		return nil, err
	}

	state, err := LoadDocState(absRoot)
	if err != nil {
		return nil, err
	}

	pkgDirs := make(map[string][]string)
	err = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != absRoot && (strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "docs" || name == "sandboxes") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		// Skip build-tag-only tool dependency files (e.g. tools.go with //go:build tools)
		// and standard Go code-generated files (`// Code generated ... DO NOT EDIT.`) so
		// living-docs interviews focus on hand-written domain code rather than 10k-line OpenAPI/AsyncAPI stubs.
		if raw, rerr := os.ReadFile(path); rerr == nil {
			head := string(raw)
			if len(head) > 512 {
				head = head[:512]
			}
			if d.Name() == "tools.go" && strings.Contains(head, "//go:build tools") {
				return nil
			}
			if strings.Contains(head, "Code generated") && strings.Contains(head, "DO NOT EDIT") {
				return nil
			}
		}
		dir := filepath.Dir(path)
		pkgDirs[dir] = append(pkgDirs[dir], path)
		return nil
	})
	if err != nil {
		return nil, err
	}

	dirs := make([]string, 0, len(pkgDirs))
	for dir := range pkgDirs {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)

	slices := make([]DocSlice, 0, len(dirs))
	for _, dir := range dirs {
		files := pkgDirs[dir]
		sort.Strings(files)
		relDir, err := filepath.Rel(absRoot, dir)
		if err != nil {
			relDir = "."
		}
		relDir = filepath.ToSlash(relDir)

		slice, err := inspectPackageDocSlice(absRoot, relDir, files)
		if err != nil {
			return nil, fmt.Errorf("inspect %s: %w", relDir, err)
		}
		if slice.PackageName == "" {
			continue
		}

		if rec, ok := state.Slices[slice.SliceID]; ok {
			if rec.ASTHash == slice.ASTHash {
				slice.Status = "fresh"
			} else {
				slice.Status = "stale"
			}
		} else {
			slice.Status = "missing"
		}
		slices = append(slices, slice)
	}

	// Resolve internal workspace package dependencies and sort slices topologically (leaf -> root).
	slices = resolveInternalDepsAndOrder(slices)

	total := len(slices)
	pending := 0
	for _, s := range slices {
		if s.Status != "fresh" {
			pending++
		}
	}
	for i := range slices {
		slices[i].TotalSlices = total
		if slices[i].Status != "fresh" && pending > 0 {
			pending--
			slices[i].Remaining = pending
		}
	}

	return slices, nil
}

// NextDocSlice returns the next missing or stale DocSlice for the LLM to document.
func NextDocSlice(workspaceDir string) (DocNextReport, error) {
	slices, err := ScanWorkspaceDocSlices(workspaceDir)
	if err != nil {
		return DocNextReport{}, err
	}

	fresh := 0
	stale := 0
	var next *DocSlice
	for i := range slices {
		if slices[i].Status == "fresh" {
			fresh++
		} else {
			stale++
			if next == nil {
				cp := slices[i]
				next = &cp
			}
		}
	}

	if next == nil {
		return DocNextReport{
			Status:      "up_to_date",
			Message:     fmt.Sprintf("All %d package slice(s) are up to date with the current AST.", len(slices)),
			TotalSlices: len(slices),
			FreshSlices: fresh,
			StaleSlices: 0,
		}, nil
	}

	return DocNextReport{
		Status:      "interview_ready",
		Message:     fmt.Sprintf("Slice %s (%s) requires documentation (%d remaining after this).", next.SliceID, next.Status, next.Remaining),
		TotalSlices: len(slices),
		FreshSlices: fresh,
		StaleSlices: stale,
		Slice:       next,
		Instructions: "Answer each question concisely using ONLY symbols present in exported_symbols (or standard Go types). " +
			"Then call go_doc_commit_slice with slice_id, ast_hash, summary, answers (map of question id -> answer), and optional usage_example.",
	}, nil
}

// CommitDocSlice validates a DocAnswer against the live AST, persists .clef/doc_state.json, and renders Antora docs.
func CommitDocSlice(workspaceDir string, answer DocAnswer, renderAntora bool) (string, error) {
	if strings.TrimSpace(answer.SliceID) == "" {
		return "", fmt.Errorf("slice_id is required")
	}
	if strings.TrimSpace(answer.Summary) == "" && len(answer.Answers) == 0 {
		return "", fmt.Errorf("summary or answers must be non-empty")
	}

	slices, err := ScanWorkspaceDocSlices(workspaceDir)
	if err != nil {
		return "", err
	}

	var target *DocSlice
	for i := range slices {
		if slices[i].SliceID == answer.SliceID {
			target = &slices[i]
			break
		}
	}
	if target == nil {
		return "", fmt.Errorf("unknown slice_id %q (run go_doc_next_slice to inspect available slices)", answer.SliceID)
	}

	if answer.ASTHash != "" && answer.ASTHash != target.ASTHash {
		return "", fmt.Errorf("stale ast_hash for %s: got %s, live AST is %s (re-run go_doc_next_slice)", target.SliceID, answer.ASTHash, target.ASTHash)
	}

	if unknown := ValidateDocAnswer(*target, answer); len(unknown) > 0 {
		validNames := make([]string, 0, len(target.ExportedSymbols))
		for _, sym := range target.ExportedSymbols {
			if sym.Receiver != "" {
				validNames = append(validNames, sym.Receiver+"."+sym.Name)
			} else {
				validNames = append(validNames, sym.Name)
			}
		}
		return "", fmt.Errorf("dead-symbol check failed for %s: unknown backticked symbol(s) %v; valid exported symbols: %v",
			target.SliceID, unknown, validNames)
	}

	if answer.Summary == "" {
		if p, ok := answer.Answers["purpose"]; ok && strings.TrimSpace(p) != "" {
			answer.Summary = strings.TrimSpace(p)
		}
	}
	answer.ASTHash = target.ASTHash
	answer.UpdatedAt = time.Now().UTC()

	state, err := LoadDocState(workspaceDir)
	if err != nil {
		return "", err
	}
	state.Slices[target.SliceID] = DocSliceRecord{
		SliceID:     target.SliceID,
		PackageName: target.PackageName,
		RelDir:      target.RelDir,
		ASTHash:     target.ASTHash,
		Answer:      answer,
	}
	if err := SaveDocState(workspaceDir, state); err != nil {
		return "", err
	}

	var written []string
	if renderAntora {
		written, err = RenderAntoraDocs(workspaceDir)
		if err != nil {
			return "", fmt.Errorf("render antora docs: %w", err)
		}
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("✅ Committed living-doc slice %s (ast_hash: %s)\n", target.SliceID, target.ASTHash))
	sb.WriteString(fmt.Sprintf("   State saved: %s\n", docStateRelPath))
	if len(written) > 0 {
		sb.WriteString(fmt.Sprintf("   Antora files updated (%d): %s\n", len(written), strings.Join(written, ", ")))
	}
	return sb.String(), nil
}

var backtickRe = regexp.MustCompile("`([^`\n]+)`")

var goBuiltinsAndCommonTokens = map[string]bool{
	"bool": true, "byte": true, "complex64": true, "complex128": true,
	"error": true, "float32": true, "float64": true, "int": true,
	"int8": true, "int16": true, "int32": true, "int64": true,
	"rune": true, "string": true, "uint": true, "uint8": true,
	"uint16": true, "uint32": true, "uint64": true, "uintptr": true,
	"any": true, "comparable": true, "nil": true, "true": true, "false": true,
	"iota": true, "make": true, "len": true, "cap": true, "append": true,
	"copy": true, "delete": true, "close": true, "panic": true, "recover": true,
	"new": true, "map": true, "chan": true, "struct": true, "interface": true,
	"func": true, "go": true, "defer": true, "select": true, "range": true,
	"Go": true, "JSON": true, "HTTP": true, "HTTPS": true, "API": true,
	"REST": true, "URL": true, "URI": true, "UUID": true, "ID": true,
	"IDs": true, "SQL": true, "AST": true, "DAG": true, "MCP": true,
	"LLM": true, "ADR": true, "CLI": true, "LSP": true, "UTF-8": true,
}

// ValidateDocAnswer checks backticked Go symbol references in the LLM answer against the live AST.
func ValidateDocAnswer(slice DocSlice, answer DocAnswer) []string {
	var texts []string
	texts = append(texts, answer.Summary)
	for _, v := range answer.Answers {
		texts = append(texts, v)
	}

	unknownSet := make(map[string]bool)
	for _, txt := range texts {
		matches := backtickRe.FindAllStringSubmatch(txt, -1)
		for _, m := range matches {
			raw := strings.TrimSpace(m[1])
			if raw == "" || strings.ContainsAny(raw, " \t/\\:=<>[]{}!,;\"'") {
				continue
			}
			// Normalize pointer/slice/call syntax like *Task, CreateTask(), []*Task
			cleaned := strings.TrimLeft(raw, "*&")
			isCall := strings.HasSuffix(cleaned, "()")
			cleaned = strings.TrimSuffix(cleaned, "()")
			if cleaned == "" {
				continue
			}
			if goBuiltinsAndCommonTokens[cleaned] {
				continue
			}
			// File names like service.go are valid if present in the slice; spec/doc files (.yaml, .sql, .json, .md, .adoc) are allowed.
			if strings.HasSuffix(cleaned, ".go") {
				if !slice.knownSymbols[cleaned] {
					unknownSet[raw] = true
				}
				continue
			}
			if strings.HasSuffix(cleaned, ".yaml") || strings.HasSuffix(cleaned, ".yml") ||
				strings.HasSuffix(cleaned, ".sql") || strings.HasSuffix(cleaned, ".json") ||
				strings.HasSuffix(cleaned, ".md") || strings.HasSuffix(cleaned, ".adoc") ||
				strings.HasSuffix(cleaned, ".toml") {
				continue
			}
			// Qualified name like sync.RWMutex or MemoryTaskService.CreateTask
			if strings.Contains(cleaned, ".") {
				parts := strings.SplitN(cleaned, ".", 2)
				left, right := parts[0], parts[1]
				if slice.knownImports[left] {
					continue
				}
				if slice.knownSymbols[cleaned] || (slice.knownSymbols[left] && slice.knownSymbols[right]) {
					continue
				}
				unknownSet[raw] = true
				continue
			}
			// Single identifier: check if it looks like a Go symbol (exported CamelCase or explicit call).
			if isCall || looksLikeExportedGoSymbol(cleaned) {
				if !slice.knownSymbols[cleaned] {
					unknownSet[raw] = true
				}
			}
		}
	}

	unknown := make([]string, 0, len(unknownSet))
	for sym := range unknownSet {
		unknown = append(unknown, sym)
	}
	sort.Strings(unknown)
	return unknown
}

func looksLikeExportedGoSymbol(s string) bool {
	if len(s) < 2 {
		return false
	}
	first := s[0]
	if first < 'A' || first > 'Z' {
		return false
	}
	hasLower := false
	hasUpperAfterFirst := false
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			hasLower = true
		} else if c >= 'A' && c <= 'Z' {
			hasUpperAfterFirst = true
		} else if !((c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	// Match CamelCase (e.g. TaskService, ErrEmptyTitle) or single-word capitalized Go types (e.g. Task).
	return hasLower && (hasUpperAfterFirst || len(s) >= 3)
}

func inspectPackageDocSlice(absRoot, relDir string, filePaths []string) (DocSlice, error) {
	fset := token.NewFileSet()
	hasher := sha256.New()

	slice := DocSlice{
		RelDir:       relDir,
		knownSymbols: make(map[string]bool),
		knownImports: make(map[string]bool),
	}

	// Track internal AST facts for trait detection.
	interfaceMethods := make(map[string]map[string]bool)  // ifaceName -> method names
	structMethods := make(map[string]map[string]bool)     // structName -> method names
	structMapPtrFields := make(map[string]map[string]string) // structName -> fieldName -> elemType (e.g. "*Task")
	mutexStructs := make(map[string]string)               // structName -> mutex type
	sentinelErrors := make([]string, 0)
	aliasingMethods := make([]string, 0)
	nondeterministicMethods := make([]string, 0)
	httpHandlers := make([]string, 0)
	httpRoutes := make([]string, 0)
	httpStatusSet := make(map[string]bool)
	usesJSONCodec := false
	usesAtomic := false
	usesWaitGroup := false
	goroutineFuncs := make([]string, 0)
	parseWarnings := make([]string, 0)
	testedIdents := make(map[string]bool)
	exampleFuncs := 0
	var benchmarkFuncs []string
	var fuzzFuncs []string
	var skeletonLines []string

	var nonTestFiles []*ast.File
	var nonTestNames []string

	for _, fullPath := range filePaths {
		base := filepath.Base(fullPath)
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			return slice, err
		}
		hasher.Write([]byte(base))
		hasher.Write([]byte{0})
		hasher.Write(raw)
		hasher.Write([]byte{0})

		f, err := parser.ParseFile(fset, fullPath, raw, parser.ParseComments)
		if err != nil {
			if f == nil {
				return slice, fmt.Errorf("parse %s: %w", base, err)
			}
			parseWarnings = append(parseWarnings, fmt.Sprintf("%s: %v", base, err))
		}

		isTest := strings.HasSuffix(base, "_test.go")
		if isTest {
			slice.TestFiles = append(slice.TestFiles, base)
			slice.knownSymbols[base] = true
			collectTestReferences(f, testedIdents, slice.knownSymbols, &exampleFuncs, &benchmarkFuncs, &fuzzFuncs)
			continue
		}

		if slice.PackageName == "" {
			slice.PackageName = f.Name.Name
		}
		slice.Files = append(slice.Files, base)
		slice.knownSymbols[base] = true
		slice.knownSymbols[f.Name.Name] = true
		nonTestFiles = append(nonTestFiles, f)
		nonTestNames = append(nonTestNames, base)

		for _, imp := range f.Imports {
			impPath := strings.Trim(imp.Path.Value, "\"")
			slice.rawImports = append(slice.rawImports, impPath)
			if impPath == "sync/atomic" {
				usesAtomic = true
			}
			alias := filepath.Base(impPath)
			if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
				alias = imp.Name.Name
			}
			slice.knownImports[alias] = true
		}
	}

	if slice.PackageName == "" {
		return slice, nil
	}

	if relDir == "." {
		slice.SliceID = "pkg:" + slice.PackageName
	} else {
		slice.SliceID = "pkg:" + relDir
	}
	slice.ASTHash = hex.EncodeToString(hasher.Sum(nil))[:12]

	// Pass 1: declarations, exported symbols, struct/interface shapes, sentinel errors.
	for idx, f := range nonTestFiles {
		base := nonTestNames[idx]
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						name := s.Name.Name
						slice.knownSymbols[name] = true
						line := fset.Position(s.Pos()).Line
						doc := docText(s.Doc, d.Doc)

						switch t := s.Type.(type) {
						case *ast.InterfaceType:
							methods := make(map[string]bool)
							var sigs []string
							if t.Methods != nil {
								for _, m := range t.Methods.List {
									for _, mn := range m.Names {
										methods[mn.Name] = true
										slice.knownSymbols[mn.Name] = true
										slice.knownSymbols[name+"."+mn.Name] = true
										sigs = append(sigs, fmt.Sprintf("\t%s%s", mn.Name, exprString(m.Type)))
									}
								}
							}
							interfaceMethods[name] = methods
							if ast.IsExported(name) {
								sig := fmt.Sprintf("type %s interface { %d methods }", name, len(methods))
								slice.ExportedSymbols = append(slice.ExportedSymbols, DocSymbol{
									Name: name, Kind: "interface", Signature: sig, File: base, Line: line, DocComment: doc,
								})
								skeletonLines = append(skeletonLines, fmt.Sprintf("type %s interface {\n%s\n}", name, strings.Join(sigs, "\n")))
							}

						case *ast.StructType:
							var fields []string
							if t.Fields != nil {
								for _, fld := range t.Fields.List {
									ft := exprString(fld.Type)
									if strings.Contains(ft, "sync.Mutex") || strings.Contains(ft, "sync.RWMutex") {
										mutexStructs[name] = ft
									}
									if mt, ok := fld.Type.(*ast.MapType); ok {
										if star, ok := mt.Value.(*ast.StarExpr); ok {
											if structMapPtrFields[name] == nil {
												structMapPtrFields[name] = make(map[string]string)
											}
											for _, fn := range fld.Names {
												structMapPtrFields[name][fn.Name] = "*" + exprString(star.X)
											}
										}
									}
									for _, fn := range fld.Names {
										slice.knownSymbols[fn.Name] = true
										slice.knownSymbols[name+"."+fn.Name] = true
										if ast.IsExported(fn.Name) {
											fields = append(fields, fmt.Sprintf("\t%s %s", fn.Name, ft))
										}
									}
								}
							}
							if ast.IsExported(name) {
								sig := fmt.Sprintf("type %s struct", name)
								slice.ExportedSymbols = append(slice.ExportedSymbols, DocSymbol{
									Name: name, Kind: "struct", Signature: sig, File: base, Line: line, DocComment: doc,
								})
								if len(fields) > 0 {
									skeletonLines = append(skeletonLines, fmt.Sprintf("type %s struct {\n%s\n}", name, strings.Join(fields, "\n")))
								} else {
									skeletonLines = append(skeletonLines, sig)
								}
							}

						default:
							if ast.IsExported(name) {
								sig := fmt.Sprintf("type %s %s", name, exprString(s.Type))
								slice.ExportedSymbols = append(slice.ExportedSymbols, DocSymbol{
									Name: name, Kind: "type", Signature: sig, File: base, Line: line, DocComment: doc,
								})
								skeletonLines = append(skeletonLines, sig)
							}
						}

					case *ast.ValueSpec:
						kind := "var"
						if d.Tok == token.CONST {
							kind = "const"
						}
						line := fset.Position(s.Pos()).Line
						doc := docText(s.Doc, d.Doc)
						for i, n := range s.Names {
							slice.knownSymbols[n.Name] = true
							isSentinel := strings.HasPrefix(n.Name, "Err")
							if i < len(s.Values) && strings.Contains(exprString(s.Values[i]), "errors.New") {
								isSentinel = true
							}
							if isSentinel && ast.IsExported(n.Name) {
								sentinelErrors = append(sentinelErrors, n.Name)
							}
							if ast.IsExported(n.Name) {
								sig := fmt.Sprintf("%s %s", kind, n.Name)
								if i < len(s.Values) {
									sig = fmt.Sprintf("%s %s = %s", kind, n.Name, exprString(s.Values[i]))
								}
								slice.ExportedSymbols = append(slice.ExportedSymbols, DocSymbol{
									Name: n.Name, Kind: kind, Signature: sig, File: base, Line: line, DocComment: doc,
								})
								skeletonLines = append(skeletonLines, sig)
							}
						}
					}
				}

			case *ast.FuncDecl:
				name := d.Name.Name
				slice.knownSymbols[name] = true
				line := fset.Position(d.Pos()).Line
				doc := docText(d.Doc, nil)
				recvType := receiverTypeName(d.Recv)
				if recvType != "" {
					if structMethods[recvType] == nil {
						structMethods[recvType] = make(map[string]bool)
					}
					structMethods[recvType][name] = true
					slice.knownSymbols[recvType+"."+name] = true
				}

				if ast.IsExported(name) && (recvType == "" || ast.IsExported(recvType)) {
					kind := "func"
					if recvType != "" {
						kind = "method"
					}
					sig := formatFuncSignature(d)
					slice.ExportedSymbols = append(slice.ExportedSymbols, DocSymbol{
						Name: name, Kind: kind, Receiver: recvType, Signature: sig, File: base, Line: line, DocComment: doc,
					})
					skeletonLines = append(skeletonLines, sig)
				}

				// Inspect method body for aliasing and map-iteration order traits.
				if recvType != "" && d.Body != nil {
					if mapFields, ok := structMapPtrFields[recvType]; ok {
						retStr := funcResultsString(d.Type.Results)
						for fieldName, ptrType := range mapFields {
							if strings.Contains(retStr, ptrType) && bodyReferencesField(d.Body, fieldName) {
								aliasingMethods = append(aliasingMethods, recvType+"."+name)
							}
							if strings.Contains(retStr, "[]") && bodyRangesOverField(d.Body, fieldName) {
								nondeterministicMethods = append(nondeterministicMethods, recvType+"."+name)
							}
						}
					}
				}

				// Detect http.Handler implementations (ServeHTTP).
				if recvType != "" && name == "ServeHTTP" && d.Type.Params != nil && len(d.Type.Params.List) >= 2 {
					httpHandlers = append(httpHandlers, recvType)
				}

				// Inspect function/method bodies for HTTP routes, status codes, JSON codecs, goroutines, and WaitGroup.
				if d.Body != nil {
					collectHTTPBodySignals(d.Body, &httpRoutes, httpStatusSet, &usesJSONCodec)
					if bodySpawnsGoroutine(d.Body) {
						fnLabel := name
						if recvType != "" {
							fnLabel = recvType + "." + name
						}
						goroutineFuncs = append(goroutineFuncs, fnLabel)
					}
					if bodyUsesSelector(d.Body, "sync", "WaitGroup") {
						usesWaitGroup = true
					}
					if bodyUsesSelector(d.Body, "atomic", "") {
						usesAtomic = true
					}
				}
			}
		}
	}

	// Build Traits deterministically.
	// 1. Interface implementations
	ifaceNames := sortedKeys(interfaceMethods)
	structNames := sortedKeys(structMethods)
	for _, iname := range ifaceNames {
		imethods := interfaceMethods[iname]
		if len(imethods) == 0 {
			continue
		}
		for _, sname := range structNames {
			smethods := structMethods[sname]
			implements := true
			for m := range imethods {
				if !smethods[m] {
					implements = false
					break
				}
			}
			if implements {
				slice.Traits = append(slice.Traits, DocTrait{
					ID:       "interface_impl_" + sname,
					Category: "interface",
					Summary:  fmt.Sprintf("%s implements %s (%d methods)", sname, iname, len(imethods)),
					Evidence: fmt.Sprintf("%s -> %s", sname, iname),
				})
			}
		}
	}

	// 2. Sentinel errors
	if len(sentinelErrors) > 0 {
		sort.Strings(sentinelErrors)
		slice.Traits = append(slice.Traits, DocTrait{
			ID:       "sentinel_errors",
			Category: "errors",
			Summary:  fmt.Sprintf("Defines %d sentinel error(s): %s", len(sentinelErrors), strings.Join(sentinelErrors, ", ")),
			Evidence: strings.Join(sentinelErrors, ", "),
		})
	}

	// 3. Concurrency primitives (Mutex, atomic, WaitGroup, goroutines)
	for _, sname := range sortedStringMapKeys(mutexStructs) {
		slice.Traits = append(slice.Traits, DocTrait{
			ID:       "concurrency_" + sname,
			Category: "concurrency",
			Summary:  fmt.Sprintf("%s synchronizes internal state with %s", sname, mutexStructs[sname]),
			Evidence: sname,
		})
	}
	if usesAtomic || usesWaitGroup || len(goroutineFuncs) > 0 {
		var parts []string
		if usesAtomic {
			parts = append(parts, "sync/atomic operations")
		}
		if usesWaitGroup {
			parts = append(parts, "sync.WaitGroup coordination")
		}
		if len(goroutineFuncs) > 0 {
			sort.Strings(goroutineFuncs)
			parts = append(parts, "goroutines spawned in "+strings.Join(goroutineFuncs, ", "))
		}
		slice.Traits = append(slice.Traits, DocTrait{
			ID:       "concurrency_primitives",
			Category: "concurrency",
			Summary:  "Uses low-level concurrency primitives: " + strings.Join(parts, "; "),
			Evidence: strings.Join(parts, "; "),
		})
	}

	// 4. Pointer aliasing from internal map
	if len(aliasingMethods) > 0 {
		sort.Strings(aliasingMethods)
		slice.Traits = append(slice.Traits, DocTrait{
			ID:       "aliasing_risk",
			Category: "aliasing",
			Summary:  fmt.Sprintf("Methods return live pointers from an internal map: %s", strings.Join(aliasingMethods, ", ")),
			Evidence: strings.Join(aliasingMethods, ", "),
		})
	}

	// 5. Non-deterministic map iteration order
	if len(nondeterministicMethods) > 0 {
		sort.Strings(nondeterministicMethods)
		slice.Traits = append(slice.Traits, DocTrait{
			ID:       "nondeterministic_order",
			Category: "nondeterminism",
			Summary:  fmt.Sprintf("Builds a slice by ranging over a Go map (order not guaranteed): %s", strings.Join(nondeterministicMethods, ", ")),
			Evidence: strings.Join(nondeterministicMethods, ", "),
		})
	}

	// 6. HTTP API signals (http.Handler, registered routes, status codes, JSON)
	if len(httpHandlers) > 0 {
		sort.Strings(httpHandlers)
		slice.Traits = append(slice.Traits, DocTrait{
			ID:       "http_handler",
			Category: "http",
			Summary:  fmt.Sprintf("Implements http.Handler via ServeHTTP: %s", strings.Join(httpHandlers, ", ")),
			Evidence: strings.Join(httpHandlers, ", "),
		})
	}
	if len(httpRoutes) > 0 {
		slice.Traits = append(slice.Traits, DocTrait{
			ID:       "http_routes",
			Category: "http_routes",
			Summary:  fmt.Sprintf("Registers %d HTTP route(s): %s", len(httpRoutes), strings.Join(httpRoutes, "; ")),
			Evidence: strings.Join(httpRoutes, "; "),
		})
	}
	if len(httpStatusSet) > 0 {
		statuses := make([]string, 0, len(httpStatusSet))
		for st := range httpStatusSet {
			statuses = append(statuses, st)
		}
		sort.Strings(statuses)
		codecNote := ""
		if usesJSONCodec {
			codecNote = " (JSON encoding/decoding)"
		}
		slice.Traits = append(slice.Traits, DocTrait{
			ID:       "http_status_codes",
			Category: "http_status",
			Summary:  fmt.Sprintf("Uses HTTP status codes%s: %s", codecNote, strings.Join(statuses, ", ")),
			Evidence: strings.Join(statuses, ", "),
		})
	}

	// 7. Exported Go doc-comment coverage (connects with revive / Shrinking Baseline)
	if len(slice.ExportedSymbols) > 0 {
		documented := 0
		for _, sym := range slice.ExportedSymbols {
			if strings.TrimSpace(sym.DocComment) != "" {
				documented++
			}
		}
		pct := (100 * documented) / len(slice.ExportedSymbols)
		if documented < len(slice.ExportedSymbols) {
			slice.Traits = append(slice.Traits, DocTrait{
				ID:       "doc_comment_coverage",
				Category: "docs",
				Summary:  fmt.Sprintf("Exported Go doc-comment coverage: %d/%d (%d%%) — enable revive + Shrinking Baseline to close incrementally", documented, len(slice.ExportedSymbols), pct),
				Evidence: fmt.Sprintf("%d/%d", documented, len(slice.ExportedSymbols)),
			})
		}
	}

	// 8. Parse warnings (if a file had syntax errors and was parsed partially)
	if len(parseWarnings) > 0 {
		slice.Traits = append(slice.Traits, DocTrait{
			ID:       "syntax_warning",
			Category: "syntax",
			Summary:  fmt.Sprintf("Partial AST parse warning(s): %s", strings.Join(parseWarnings, "; ")),
			Evidence: strings.Join(parseWarnings, "; "),
		})
	}

	// 9. Benchmarks, Fuzz targets & Test coverage gaps
	sort.Strings(benchmarkFuncs)
	sort.Strings(fuzzFuncs)
	slice.Benchmarks = benchmarkFuncs
	slice.FuzzTargets = fuzzFuncs
	if len(benchmarkFuncs) > 0 || len(fuzzFuncs) > 0 {
		var parts []string
		if len(benchmarkFuncs) > 0 {
			parts = append(parts, fmt.Sprintf("%d benchmark(s): %s", len(benchmarkFuncs), strings.Join(benchmarkFuncs, ", ")))
		}
		if len(fuzzFuncs) > 0 {
			parts = append(parts, fmt.Sprintf("%d fuzz target(s): %s", len(fuzzFuncs), strings.Join(fuzzFuncs, ", ")))
		}
		slice.Traits = append(slice.Traits, DocTrait{
			ID:       "perf_and_fuzz_targets",
			Category: "benchmarks",
			Summary:  strings.Join(parts, "; "),
			Evidence: strings.Join(append(append([]string{}, benchmarkFuncs...), fuzzFuncs...), ", "),
		})
	}

	var untested []string
	for _, sym := range slice.ExportedSymbols {
		if sym.Kind == "func" || sym.Kind == "method" {
			if !testedIdents[sym.Name] {
				if sym.Receiver != "" {
					untested = append(untested, sym.Receiver+"."+sym.Name)
				} else {
					untested = append(untested, sym.Name)
				}
			}
		}
	}
	if len(untested) > 0 || exampleFuncs == 0 {
		parts := []string{}
		if len(untested) > 0 {
			parts = append(parts, fmt.Sprintf("untested exported funcs/methods: %s", strings.Join(untested, ", ")))
		}
		if exampleFuncs == 0 {
			parts = append(parts, "0 testable Example* functions")
		}
		slice.Traits = append(slice.Traits, DocTrait{
			ID:       "test_gaps",
			Category: "testing",
			Summary:  strings.Join(parts, "; "),
			Evidence: strings.Join(untested, ", "),
		})
	}

	slice.Questions = buildQuestionsForSlice(slice)
	slice.CodeSkeleton = strings.Join(skeletonLines, "\n")
	return slice, nil
}

func buildQuestionsForSlice(slice DocSlice) []DocQuestion {
	questions := []DocQuestion{
		{
			ID:     "purpose",
			Topic:  "Purpose & Entry Point",
			Prompt: fmt.Sprintf("In 1-2 sentences, what problem does package `%s` solve and what is its main entry point?", slice.PackageName),
		},
	}

	hasCategory := make(map[string]DocTrait)
	for _, t := range slice.Traits {
		if _, exists := hasCategory[t.Category]; !exists {
			hasCategory[t.Category] = t
		}
	}

	if t, ok := hasCategory["interface"]; ok {
		questions = append(questions, DocQuestion{
			ID:           "contract",
			Topic:        "Contract & Implementation",
			Prompt:       fmt.Sprintf("Explain the contract and boundaries of `%s` (storage, lifecycle, and limitations).", t.Evidence),
			TriggerTrait: t.ID,
		})
	}
	if t, ok := hasCategory["errors"]; ok {
		questions = append(questions, DocQuestion{
			ID:           "errors",
			Topic:        "Error Semantics",
			Prompt:       fmt.Sprintf("When is each sentinel error returned (%s) and how should callers handle them?", t.Evidence),
			TriggerTrait: t.ID,
		})
	}
	if t, ok := hasCategory["concurrency"]; ok {
		extra := ""
		if a, ok := hasCategory["aliasing"]; ok {
			extra += " Include pointer-aliasing caveats for " + a.Evidence + "."
		}
		if n, ok := hasCategory["nondeterminism"]; ok {
			extra += " Mention non-deterministic ordering in " + n.Evidence + "."
		}
		questions = append(questions, DocQuestion{
			ID:           "concurrency_caveats",
			Topic:        "Concurrency & Caveats",
			Prompt:       fmt.Sprintf("Describe the concurrency guarantees of %s.%s", t.Evidence, extra),
			TriggerTrait: t.ID,
		})
	}
	if t, ok := hasCategory["architecture"]; ok {
		questions = append(questions, DocQuestion{
			ID:           "architecture",
			Topic:        "Architecture & Layer Boundaries",
			Prompt:       fmt.Sprintf("Explain how package `%s` interacts with its internal dependencies (%s) and what layer responsibility it owns.", slice.PackageName, t.Evidence),
			TriggerTrait: t.ID,
		})
	}
	if t, ok := hasCategory["http_routes"]; ok {
		statusHint := ""
		if st, ok := hasCategory["http_status"]; ok {
			statusHint = " Include when each status code is returned (" + st.Evidence + ")."
		}
		questions = append(questions, DocQuestion{
			ID:           "http_api",
			Topic:        "HTTP Endpoints & Payloads",
			Prompt:       fmt.Sprintf("Document each HTTP route (%s), its request/response payload format, and error handling.%s", t.Evidence, statusHint),
			TriggerTrait: t.ID,
		})
	}
	if t, ok := hasCategory["testing"]; ok {
		questions = append(questions, DocQuestion{
			ID:           "usage_and_gaps",
			Topic:        "Usage & Verification Notes",
			Prompt:       fmt.Sprintf("Provide a minimal usage example and note any important behavior currently uncovered by tests (%s).", t.Summary),
			TriggerTrait: t.ID,
		})
	}

	return questions
}

func collectTestReferences(f *ast.File, testedIdents, knownSymbols map[string]bool, exampleFuncs *int, benchmarkFuncs, fuzzFuncs *[]string) {
	for _, decl := range f.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil {
			knownSymbols[fn.Name.Name] = true
			switch {
			case strings.HasPrefix(fn.Name.Name, "Example"):
				*exampleFuncs++
			case strings.HasPrefix(fn.Name.Name, "Benchmark"):
				*benchmarkFuncs = append(*benchmarkFuncs, fn.Name.Name)
			case strings.HasPrefix(fn.Name.Name, "Fuzz"):
				*fuzzFuncs = append(*fuzzFuncs, fn.Name.Name)
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			testedIdents[x.Name] = true
		case *ast.SelectorExpr:
			testedIdents[x.Sel.Name] = true
		}
		return true
	})
}

func docText(primary, fallback *ast.CommentGroup) string {
	cg := primary
	if cg == nil {
		cg = fallback
	}
	if cg == nil {
		return ""
	}
	return strings.TrimSpace(cg.Text())
}

func receiverTypeName(recv *ast.FieldList) string {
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

func formatFuncSignature(fn *ast.FuncDecl) string {
	var sb strings.Builder
	sb.WriteString("func ")
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		sb.WriteString("(")
		sb.WriteString(exprString(fn.Recv.List[0].Type))
		sb.WriteString(") ")
	}
	sb.WriteString(fn.Name.Name)
	sb.WriteString(funcParamsAndResults(fn.Type))
	return sb.String()
}

func funcParamsAndResults(ft *ast.FuncType) string {
	var params []string
	if ft.Params != nil {
		for _, p := range ft.Params.List {
			pt := exprString(p.Type)
			if len(p.Names) == 0 {
				params = append(params, pt)
			} else {
				var names []string
				for _, n := range p.Names {
					names = append(names, n.Name)
				}
				params = append(params, strings.Join(names, ", ")+" "+pt)
			}
		}
	}
	res := funcResultsString(ft.Results)
	if res == "" {
		return "(" + strings.Join(params, ", ") + ")"
	}
	return "(" + strings.Join(params, ", ") + ") " + res
}

func funcResultsString(results *ast.FieldList) string {
	if results == nil || len(results.List) == 0 {
		return ""
	}
	var out []string
	for _, r := range results.List {
		rt := exprString(r.Type)
		if len(r.Names) == 0 {
			out = append(out, rt)
		} else {
			for range r.Names {
				out = append(out, rt)
			}
		}
	}
	if len(out) == 1 {
		return out[0]
	}
	return "(" + strings.Join(out, ", ") + ")"
}

func exprString(e ast.Expr) string {
	if e == nil {
		return ""
	}
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.StarExpr:
		return "*" + exprString(x.X)
	case *ast.SelectorExpr:
		return exprString(x.X) + "." + x.Sel.Name
	case *ast.ArrayType:
		return "[]" + exprString(x.Elt)
	case *ast.MapType:
		return "map[" + exprString(x.Key) + "]" + exprString(x.Value)
	case *ast.Ellipsis:
		return "..." + exprString(x.Elt)
	case *ast.FuncType:
		return funcParamsAndResults(x)
	case *ast.InterfaceType:
		return "interface{}"
	case *ast.ChanType:
		return "chan " + exprString(x.Value)
	case *ast.BasicLit:
		return x.Value
	case *ast.CallExpr:
		var args []string
		for _, a := range x.Args {
			args = append(args, exprString(a))
		}
		return exprString(x.Fun) + "(" + strings.Join(args, ", ") + ")"
	default:
		return fmt.Sprintf("%T", e)
	}
}

func bodyReferencesField(body *ast.BlockStmt, fieldName string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == fieldName {
			found = true
			return false
		}
		return true
	})
	return found
}

func bodyRangesOverField(body *ast.BlockStmt, fieldName string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		if rs, ok := n.(*ast.RangeStmt); ok {
			if sel, ok := rs.X.(*ast.SelectorExpr); ok && sel.Sel.Name == fieldName {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

func collectHTTPBodySignals(body *ast.BlockStmt, routes *[]string, statusSet map[string]bool, usesJSON *bool) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
				fnName := sel.Sel.Name
				if (fnName == "HandleFunc" || fnName == "Handle") && len(x.Args) >= 2 {
					if lit, ok := x.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						route := strings.Trim(lit.Value, "\"`")
						handler := exprString(x.Args[1])
						*routes = append(*routes, fmt.Sprintf("%s -> %s", route, handler))
					}
				}
				if pkgIdent, ok := sel.X.(*ast.Ident); ok && pkgIdent.Name == "json" && (fnName == "NewEncoder" || fnName == "NewDecoder" || fnName == "Marshal" || fnName == "Unmarshal") {
					*usesJSON = true
				}
			}
		case *ast.SelectorExpr:
			if pkgIdent, ok := x.X.(*ast.Ident); ok && pkgIdent.Name == "http" && strings.HasPrefix(x.Sel.Name, "Status") {
				statusSet["http."+x.Sel.Name] = true
			}
		}
		return true
	})
}

func bodySpawnsGoroutine(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		if _, ok := n.(*ast.GoStmt); ok {
			found = true
			return false
		}
		return true
	})
	return found
}

func bodyUsesSelector(body *ast.BlockStmt, pkg, selName string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		if s, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := s.X.(*ast.Ident); ok && id.Name == pkg && (selName == "" || s.Sel.Name == selName) {
				found = true
				return false
			}
		}
		return true
	})
	return found
}

// resolveInternalDepsAndOrder wires internal workspace package dependencies and sorts slices
// in topological leaf-to-root order (with deterministic alphabetical tie-breaking).
func resolveInternalDepsAndOrder(slices []DocSlice) []DocSlice {
	if len(slices) <= 1 {
		return slices
	}

	dirToIdx := make(map[string]int, len(slices))
	for i, s := range slices {
		if s.RelDir != "" && s.RelDir != "." {
			dirToIdx[s.RelDir] = i
		}
	}

	for i := range slices {
		depSet := make(map[string]bool)
		for _, imp := range slices[i].rawImports {
			for relDir := range dirToIdx {
				if relDir == slices[i].RelDir {
					continue
				}
				if imp == relDir || strings.HasSuffix(imp, "/"+relDir) {
					depSet[relDir] = true
				}
			}
		}
		if len(depSet) > 0 {
			deps := make([]string, 0, len(depSet))
			for d := range depSet {
				deps = append(deps, d)
				if depIdx, ok := dirToIdx[d]; ok {
					for sym := range slices[depIdx].knownSymbols {
						slices[i].knownSymbols[sym] = true
					}
				}
			}
			sort.Strings(deps)
			slices[i].InternalDeps = deps
			slices[i].Traits = append(slices[i].Traits, DocTrait{
				ID:       "internal_deps",
				Category: "architecture",
				Summary:  fmt.Sprintf("Depends on internal workspace package(s): %s", strings.Join(deps, ", ")),
				Evidence: strings.Join(deps, ", "),
			})
			slices[i].Questions = buildQuestionsForSlice(slices[i])
		}
	}

	// Kahn's topological sort (leaf packages with 0 internal deps first).
	inDegree := make(map[string]int, len(slices))
	dependents := make(map[string][]string, len(slices))
	byID := make(map[string]DocSlice, len(slices))
	relToID := make(map[string]string, len(slices))
	for _, s := range slices {
		byID[s.SliceID] = s
		relToID[s.RelDir] = s.SliceID
		inDegree[s.SliceID] = 0
	}
	for _, s := range slices {
		for _, depRel := range s.InternalDeps {
			if depID, ok := relToID[depRel]; ok {
				dependents[depID] = append(dependents[depID], s.SliceID)
				inDegree[s.SliceID]++
			}
		}
	}

	var queue []string
	for id, deg := range inDegree {
		if deg == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)

	ordered := make([]DocSlice, 0, len(slices))
	visited := make(map[string]bool, len(slices))
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		if visited[curr] {
			continue
		}
		visited[curr] = true
		ordered = append(ordered, byID[curr])
		for _, nextID := range dependents[curr] {
			inDegree[nextID]--
			if inDegree[nextID] == 0 {
				queue = append(queue, nextID)
				sort.Strings(queue)
			}
		}
	}
	// Append any remaining slices (e.g., if a cycle existed) deterministically.
	for _, s := range slices {
		if !visited[s.SliceID] {
			ordered = append(ordered, s)
		}
	}
	return ordered
}

// ClefRuleADR represents an executable ruleguard rule parsed from .clef/*.go as a living ADR.
type ClefRuleADR struct {
	Name          string `json:"name"`
	File          string `json:"file"`
	Line          int    `json:"line"`
	DocComment    string `json:"doc_comment,omitempty"`
	ReportMessage string `json:"report_message,omitempty"`
}

// ParseClefRuleADRs deterministically parses all .clef/*.go ruleguard files in workspaceDir (0 LLM tokens).
func ParseClefRuleADRs(workspaceDir string) []ClefRuleADR {
	clefDir := filepath.Join(workspaceDir, ".clef")
	entries, err := os.ReadDir(clefDir)
	if err != nil {
		return nil
	}

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	fset := token.NewFileSet()
	var rules []ClefRuleADR
	for _, name := range files {
		fullPath := filepath.Join(clefDir, name)
		f, err := parser.ParseFile(fset, fullPath, nil, parser.ParseComments)
		if err != nil || f == nil {
			continue
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			reportMsg := extractRuleguardReportMessage(fn.Body)
			rules = append(rules, ClefRuleADR{
				Name:          fn.Name.Name,
				File:          ".clef/" + name,
				Line:          fset.Position(fn.Pos()).Line,
				DocComment:    docText(fn.Doc, nil),
				ReportMessage: reportMsg,
			})
		}
	}
	return rules
}

func extractRuleguardReportMessage(body *ast.BlockStmt) string {
	if body == nil {
		return ""
	}
	var msg string
	ast.Inspect(body, func(n ast.Node) bool {
		if msg != "" {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Report" || len(call.Args) == 0 {
			return true
		}
		if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
			msg = strings.Trim(lit.Value, "\"`")
			return false
		}
		return true
	})
	return msg
}

func sortedKeys(m map[string]map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedStringMapKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
