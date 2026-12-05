package agent

import (
	"context"
	"fmt"
	"go/format"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

// MissingInterfaceMethod represents a method required by an interface but missing on a concrete type.
type MissingInterfaceMethod struct {
	ConcreteTypeName string
	ReceiverIsPtr    bool
	InterfaceName    string
	MethodName       string
	MethodSignature  string
	WrongType        bool
	TargetFile       string
	StubCode         string
}

// CheckMissingInterfaceMethods analyzes the packages in targetDir or workspace and detects
// any concrete struct types intended or declared to implement interfaces that are missing methods.
func CheckMissingInterfaceMethods(ctx context.Context, targetDir string) ([]MissingInterfaceMethod, error) {
	cfg := &packages.Config{
		Context: ctx,
		Mode:    packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles | packages.NeedImports | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedSyntax,
		Dir:     targetDir,
	}

	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("failed to load packages for interface check: %w", err)
	}

	var missingMethods []MissingInterfaceMethod

	// Collect all interfaces defined in these packages
	type ifaceInfo struct {
		Name     string
		Pkg      *types.Package
		Iface    *types.Interface
		TypeName *types.TypeName
	}

	var interfaces []ifaceInfo
	type concreteInfo struct {
		Name       string
		Named      *types.Named
		Pkg        *types.Package
		TargetFile string
	}
	var concretes []concreteInfo

	for _, pkg := range pkgs {
		if pkg.Types == nil || pkg.Types.Scope() == nil {
			continue
		}
		scope := pkg.Types.Scope()
		for _, name := range scope.Names() {
			obj := scope.Lookup(name)
			tn, ok := obj.(*types.TypeName)
			if !ok {
				continue
			}
			named, ok := tn.Type().(*types.Named)
			if !ok {
				continue
			}

			if iface, ok := named.Underlying().(*types.Interface); ok {
				if iface.NumMethods() > 0 {
					interfaces = append(interfaces, ifaceInfo{
						Name:     name,
						Pkg:      pkg.Types,
						Iface:    iface,
						TypeName: tn,
					})
				}
			} else if _, isStruct := named.Underlying().(*types.Struct); isStruct {
				// Find target file for concrete struct
				var targetFile string
				if pos := tn.Pos(); pos.IsValid() && pkg.Fset != nil {
					targetFile = pkg.Fset.Position(pos).Filename
				}
				concretes = append(concretes, concreteInfo{
					Name:       name,
					Named:      named,
					Pkg:        pkg.Types,
					TargetFile: targetFile,
				})
			}
		}
	}

	// For each concrete struct, check if it partially matches any interface (e.g., has common name prefix/suffix or implements >= 50% of methods)
	for _, c := range concretes {
		ptrType := types.NewPointer(c.Named)

		for _, iface := range interfaces {
			// Heuristic: check if this concrete struct was intended to implement this interface.
			// Criteria:
			// 1. Name relationship (e.g. MemoryProductRepo vs ProductRepository, OrderService vs OrderServicer)
			// 2. Or shares at least 1 method name with the interface
			if !isLikelyImplementation(c.Name, iface.Name, ptrType, iface.Iface) {
				continue
			}

			// Check pointer receiver first (standard in Go)
			method, wrongType := types.MissingMethod(ptrType, iface.Iface, true)
			if method == nil {
				continue // Fully implements the interface!
			}

			sig, ok := method.Type().(*types.Signature)
			if !ok {
				continue
			}

			receiverName := strings.ToLower(string(c.Name[0]))
			methodSigStr := formatSignature(sig, c.Pkg)
			stub := generateMethodStub(receiverName, c.Name, true, method.Name(), sig, c.Pkg)

			missingMethods = append(missingMethods, MissingInterfaceMethod{
				ConcreteTypeName: c.Name,
				ReceiverIsPtr:    true,
				InterfaceName:    iface.Name,
				MethodName:       method.Name(),
				MethodSignature:  methodSigStr,
				WrongType:        wrongType,
				TargetFile:       c.TargetFile,
				StubCode:         stub,
			})
		}
	}

	return missingMethods, nil
}

func isLikelyImplementation(structName, ifaceName string, ptrType *types.Pointer, iface *types.Interface) bool {
	// Name similarity
	cleanStruct := strings.TrimSuffix(strings.TrimPrefix(structName, "Memory"), "Repo")
	cleanStruct = strings.TrimSuffix(cleanStruct, "Service")
	cleanIface := strings.TrimSuffix(ifaceName, "Repository")
	cleanIface = strings.TrimSuffix(cleanIface, "Service")

	if cleanStruct != "" && cleanIface != "" && (strings.Contains(cleanStruct, cleanIface) || strings.Contains(cleanIface, cleanStruct)) {
		return true
	}

	// Method overlap: if struct implements at least one method with the exact same name
	numMethods := iface.NumMethods()
	if numMethods == 0 {
		return false
	}
	mset := types.NewMethodSet(ptrType)
	shared := 0
	for i := 0; i < numMethods; i++ {
		m := iface.Method(i)
		for j := 0; j < mset.Len(); j++ {
			if mset.At(j).Obj().Name() == m.Name() {
				shared++
				break
			}
		}
	}
	return shared > 0
}

func formatSignature(sig *types.Signature, currentPkg *types.Package) string {
	qualifier := func(pkg *types.Package) string {
		if pkg == nil || pkg == currentPkg {
			return ""
		}
		return pkg.Name()
	}
	return types.TypeString(sig, qualifier)
}

func generateMethodStub(recvName, typeName string, isPtr bool, methodName string, sig *types.Signature, currentPkg *types.Package) string {
	var sb strings.Builder
	recv := fmt.Sprintf("(%s %s)", recvName, typeName)
	if isPtr {
		recv = fmt.Sprintf("(%s *%s)", recvName, typeName)
	}

	qualifier := func(pkg *types.Package) string {
		if pkg == nil || pkg == currentPkg {
			return ""
		}
		return pkg.Name()
	}

	// Parameters
	var params []string
	if sig.Params() != nil {
		for i := 0; i < sig.Params().Len(); i++ {
			p := sig.Params().At(i)
			pName := p.Name()
			if pName == "" {
				pName = fmt.Sprintf("arg%d", i)
			}
			pType := types.TypeString(p.Type(), qualifier)
			params = append(params, fmt.Sprintf("%s %s", pName, pType))
		}
	}

	// Results
	var results []string
	var defaultReturns []string
	if sig.Results() != nil {
		for i := 0; i < sig.Results().Len(); i++ {
			r := sig.Results().At(i)
			rType := types.TypeString(r.Type(), qualifier)
			results = append(results, rType)
			defaultReturns = append(defaultReturns, defaultValueForType(rType))
		}
	}

	retStr := ""
	if len(results) == 1 {
		retStr = " " + results[0]
	} else if len(results) > 1 {
		retStr = " (" + strings.Join(results, ", ") + ")"
	}

	sb.WriteString(fmt.Sprintf("\nfunc %s %s(%s)%s {\n", recv, methodName, strings.Join(params, ", "), retStr))
	if len(defaultReturns) > 0 {
		sb.WriteString(fmt.Sprintf("\t// TODO: implement %s\n\treturn %s\n", methodName, strings.Join(defaultReturns, ", ")))
	} else {
		sb.WriteString(fmt.Sprintf("\t// TODO: implement %s\n", methodName))
	}
	sb.WriteString("}\n")

	formatted, err := format.Source([]byte(sb.String()))
	if err == nil {
		return string(formatted)
	}
	return sb.String()
}

func defaultValueForType(typeName string) string {
	switch typeName {
	case "error":
		return "nil"
	case "string":
		return `""`
	case "bool":
		return "false"
	case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "float32", "float64":
		return "0"
	default:
		if strings.HasPrefix(typeName, "*") || strings.HasPrefix(typeName, "[]") || strings.HasPrefix(typeName, "map[") {
			return "nil"
		}
		return "nil"
	}
}

// FormatMissingMethodsPrompt formats missing methods into a targeted instruction prompt for Qwen-Coder
func FormatMissingMethodsPrompt(missing []MissingInterfaceMethod) string {
	if len(missing) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("⚠️ [INTERFACE CONTRACT GAP] The following method(s) from interfaces are missing on concrete types:\n")
	for _, m := range missing {
		sb.WriteString(fmt.Sprintf("• Type '*%s' does not implement interface '%s': missing method '%s%s'\n",
			m.ConcreteTypeName, m.InterfaceName, m.MethodName, m.MethodSignature))
		sb.WriteString("  Generated exact method stub to implement:\n```go" + m.StubCode + "```\n")
	}
	return sb.String()
}
