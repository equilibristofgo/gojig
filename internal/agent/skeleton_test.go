package agent_test

import (
	"strings"
	"testing"

	"github.com/equilibristofgo/gojig/internal/agent"
)

func TestSkeletonizeFileAST(t *testing.T) {
	code := `package sample

type User struct {
	ID string
}

func TargetFunc(u *User) string {
	return u.ID
}

func IrrelevantHeavyFunc(a, b int) int {
	x := a * 100
	y := b * 200
	return x + y
}
`
	skeletonBytes, err := agent.SkeletonizeFileAST([]byte(code), []string{"User", "TargetFunc"})
	if err != nil {
		t.Fatalf("SkeletonizeFileAST failed: %v", err)
	}

	res := string(skeletonBytes)
	t.Logf("Skeleton output:\n%s", res)

	if !strings.Contains(res, "type User struct") {
		t.Errorf("expected User struct to be preserved")
	}
	if !strings.Contains(res, "return u.ID") {
		t.Errorf("expected TargetFunc body to be preserved")
	}
	if strings.Contains(res, "x := a * 100") {
		t.Errorf("expected IrrelevantHeavyFunc body to be omitted")
	}
	if !strings.Contains(res, "/* ... body omitted ... */") {
		t.Errorf("expected omitted comment placeholder")
	}
}

