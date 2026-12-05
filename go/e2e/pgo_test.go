package e2e_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPGO supplements the normal scenarios with enough work per subprocess
// for the CPU profiler to sample the analyzer, fixer and SARIF conversion.
func TestPGO(t *testing.T) {
	t.Parallel()
	if profileDir == "" {
		t.Skip("set FLDLINT_E2E_PROFILE_DIR to collect PGO profiles")
	}
	_, work := copyProject(t, filepath.Join("..", "..", "e2e", "go", "mixed", "project"))
	for i := range 4 {
		writePGOPackage(t, work, fmt.Sprintf("flags%d", i))
	}

	const packages = "./pgo/..."
	report := step{Name: "json", Run: []string{"fldlint", "-json", packages}}
	reportResult := execStep(t, report, work, "", "")
	checkExit(t, report, reportResult)
	if reportResult.stdout == "" {
		t.Fatal("PGO workload produced no lint diagnostics")
	}
	sarif := step{Name: "sarif", Run: []string{"fldlint-sarif", "-root", "."}}
	checkExit(t, sarif, execStep(t, sarif, work, "", reportResult.stdout))
	vet := step{Name: "vet", Run: []string{"go", "vet", "-json", "-vettool={fldlint-fix}", packages}}
	checkExit(t, vet, execStep(t, vet, work, "", ""))
	fix := step{Name: "fix", Run: []string{"go", "fix", "-fixtool={fldlint-fix}", packages}}
	checkExit(t, fix, execStep(t, fix, work, "", ""))
}

func writePGOPackage(t *testing.T, work, name string) {
	t.Helper()
	dir := filepath.Join(work, "pgo", name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var src strings.Builder
	fmt.Fprintf(&src, `package %s

import (
	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"
	"github.com/open-feature/go-sdk/openfeature"
	"example.com/mixed/internal/ldx"
)

var client = openfeature.NewClient(%q)
`, name, name)
	// Give every site a distinct function and key. Two calls exercise both a
	// cross-package rewrite and a skip in each function.
	for i := range 2500 {
		fmt.Fprintf(&src, `
func flags%[1]d(user, key string) (bool, bool) {
	on, _ := ldx.Client.BoolVariation("static-%[1]d", ldcontext.New(user), false)
	other, _ := ldx.Client.BoolVariation(key, ldcontext.New(user), false)
	return on, other
}
`, i)
	}
	if err := os.WriteFile(filepath.Join(dir, "flags.go"), []byte(src.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}
