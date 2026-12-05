package gofgeneric

import (
	"os/exec"
	"strings"
	"testing"
)

func TestGoFGenericRules_PrecisionAndRecall(t *testing.T) {
	if _, err := exec.LookPath("ruleguard"); err != nil {
		t.Skip("ruleguard not in PATH")
	}

	cmd := exec.Command("ruleguard", "-rules", ".clef/gof_generic.go", "./...")
	outBytes, _ := cmd.CombinedOutput()
	out := string(outBytes)

	// 1. Recall: todos los anti-patrones en anti_patterns.go DEBEN saltar.
	wantMatches := []string{
		"anti_patterns.go:10:",  // NaiveDuck switch d.Kind
		"anti_patterns.go:27:",  // NaiveMachine switch m.StateName
		"anti_patterns.go:45:",  // NaiveOrder range []string + switch
		"anti_patterns.go:61:",  // GetUnsafeConfig lazy singleton without sync.Once
		"anti_patterns.go:77:",  // NaivePublisher hardcoded Update(v) calls
		"anti_patterns.go:82:",  // NaiveDispatch switch action (Command)
		"anti_patterns.go:95:",  // NaiveFactory switch style + ":" + kind (Factory Method)
		"anti_patterns.go:106:", // NaiveTypeSwitch switch v := x.(type) (Adapter/Composite)
	}
	for _, want := range wantMatches {
		if !strings.Contains(out, want) {
			t.Errorf("FALSO NEGATIVO: esperaba diagnóstico en %q, salida:\n%s", want, out)
		}
	}

	// 2. Precision: CERO falsos positivos en valid_cases.go, parser.go, factory.go, cli.go, codec.go.
	forbiddenFiles := []string{
		"valid_cases.go:",
		"parser.go:",
		"factory.go:",
		"cli.go:",
		"codec.go:",
	}
	for _, f := range forbiddenFiles {
		if strings.Contains(out, f) {
			t.Errorf("FALSO POSITIVO en archivo válido %q:\n%s", f, out)
		}
	}
}

