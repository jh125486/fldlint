package bench_test

import (
	"os"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/bench"
)

func TestLoadBudgets(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, content string) string {
		p := dir + "/" + name
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	tests := []struct {
		name    string
		path    string
		wantErr string
	}{
		{name: "the real file", path: "testdata/budgets.json"},
		{name: "missing", path: dir + "/missing.json", wantErr: "cannot read " + dir + "/missing.json: ENOENT"},
		{name: "invalid JSON", path: write("bad.json", "{"), wantErr: " is not valid JSON: "},
		{name: "not an object", path: write("list.json", "[]"), wantErr: " is not a budgets file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := bench.LoadBudgets(tt.path)
			if tt.wantErr == "" {
				if err != nil || cfg == nil {
					t.Fatalf("LoadBudgets() = %v, %v", cfg, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("LoadBudgets() error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadBudgets_repoFile(t *testing.T) {
	t.Parallel()
	// The real file (the testdata copy stands in elsewhere), found from this
	// package directory, tools/internal/bench.
	cfg, err := bench.LoadBudgets("../../../" + bench.BudgetsFile)
	if err != nil {
		t.Fatal(err)
	}
	if tol, _ := cfg.Get("tolerance"); tol == nil || tol.(float64) < 1 {
		t.Errorf("tolerance = %v, want a number of at least 1", tol)
	}
	v, _ := cfg.Get("budgets")
	budgets, ok := v.(*bench.Obj)
	if !ok || budgets.Len() == 0 {
		t.Fatalf("budgets = %v, want a non-empty object", v)
	}
	for _, name := range budgets.Keys() {
		if b, _ := budgets.Get(name); b == nil || b.(float64) <= 0 {
			t.Errorf("budget %q = %v, want a positive number", name, b)
		}
	}
}

func TestBudgetSummary(t *testing.T) {
	t.Parallel()
	cfg, err := bench.LoadBudgets("testdata/budgets.json")
	if err != nil {
		t.Fatal(err)
	}
	// The golden Markdown is what `task bench:budget` printed with the inline jq,
	// for the same report and BENCH_TOLERANCE; the .code file holds the exit
	// status, non-zero where jq failed and the new code returns an error.
	tests := []struct {
		name      string
		report    string
		tolerance string
		golden    string
	}{
		{"full", "full", "", "budget-full"},
		{"java skipped", "java-skipped", "", "budget-java-skipped"},
		{"report from before environments", "java-old-no-env", "", "budget-java-old-no-env"},
		{"dryRun skipped", "java-dryrun-skipped", "", "budget-java-dryrun-skipped"},
		{"red guards", "red-guards", "", "budget-red-guards"},
		{"only js", "only-js", "", "budget-only-js"},
		{"no environments", "none", "", "budget-none"},
		{"empty results", "empty-results", "", "budget-empty-results"},
		{"slower rerun", "slower", "", "budget-slower"},
		{"sort fixture", "sort-a", "", "budget-sort-a"},
		{"tolerance 2", "full", "2", "budgettol-2"},
		{"tolerance 0.5", "full", "0.5", "budgettol-0.5"},
		{"tolerance +1", "full", "+1", "budgettol-plus1"},
		{"tolerance 0", "full", "0", "budgettol-0"},
		{"tolerance negative", "full", "-1", "budgettol-minus1"},
		{"tolerance .5", "full", ".5", "budgettol-.5"},
		{"tolerance not a number", "full", "abc", "budgettol-abc"},
		{"tolerance with a space", "full", " 2", "budgettol-space2"},
		{"tolerance with trailing text", "full", "1.5x", "budgettol-1.5x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rep, err := bench.LoadReport("testdata/reports/" + tt.report + ".json")
			if err != nil {
				t.Fatal(err)
			}
			got, err := bench.BudgetSummary(rep, cfg, tt.tolerance)
			code := strings.TrimSpace(readFile(t, "golden/"+tt.golden+".code"))
			if code != "0" {
				if err == nil {
					t.Fatalf("BudgetSummary() succeeded, but jq failed (task exit %s)", code)
				}
				return
			}
			if err != nil {
				t.Fatalf("BudgetSummary() error = %v, but jq succeeded", err)
			}
			if want := readFile(t, "golden/"+tt.golden+".md"); got != want {
				t.Errorf("BudgetSummary() differs from the jq output\n got:\n%s\nwant:\n%s", got, want)
			}
		})
	}

	// Inputs jq also rejects, but where only the new code's message is specified.
	errTests := []struct {
		name    string
		report  string
		cfg     string
		wantErr string
	}{
		{"result without a name", `{"results": [{"ns_per_op": 1}]}`, "", "has no string name"},
		{"result that is not an object", `{"results": [1]}`, "", "is not an object"},
		{"non-numeric ns_per_op", `{"results": [{"name": "a", "ns_per_op": "x"}]}`, "", "non-numeric ns_per_op"},
		{"meta that is not an object", `{"results": [], "meta": 3}`, "", "meta is not an object"},
		{"environments that is not an object", `{"results": [], "meta": {"environments": 3}}`, "", "environments is not an object"},
		{"an environment that is not an object", `{"results": [], "meta": {"environments": {"go": 3}}}`, "", "go environment is not an object"},
		{"guards that is not a list", `{"results": [], "guards": 3}`, "", "guards is not a list"},
		{"a guard that is not an object", `{"results": [], "guards": [3]}`, "", "guard in the report is not an object"},
		{"budgets file without budgets", `{"results": []}`, `{"tolerance": 1.5}`, `no "budgets" object`},
		{"budgets file without tolerance", `{"results": []}`, `{"budgets": {}}`, "numeric \"tolerance\""},
		{"budget that is not a number", `{"results": []}`, `{"tolerance": 1, "budgets": {"a": "x"}}`, `budget "a" is not a number`},
	}
	for _, tt := range errTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := cfg
			if tt.cfg != "" {
				c = mustObj(t, tt.cfg)
			}
			_, err := bench.BudgetSummary(mustObj(t, tt.report), c, "")
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("BudgetSummary() error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}

	t.Run("a later result with the same name wins, a missing ns_per_op is not measured", func(t *testing.T) {
		t.Parallel()
		c := mustObj(t, `{"tolerance": 2, "budgets": {"a": 1000, "b": 1000, "c": 1000}}`)
		r := mustObj(t, `{"results": [{"name": "a", "ns_per_op": 9000}, {"name": "a", "ns_per_op": 500}, {"name": "b", "ns_per_op": 1500}, {"name": "b"}, {"name": "c", "ns_per_op": 2001}], "guards": [{"name": "g", "ok": false}, {"name": "h"}, null, {"ok": false}]}`)
		got, err := bench.BudgetSummary(r, c, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"| `a` | 500 ns | 1 us | 2 us | ok |",
			"| `b` | - | 1 us | 2 us | not measured |",
			"| `c` | 2 us | 1 us | 2 us | OVER |",
			"1 over the limit, 1 not measured, of 3 budgets.",
			"Scaling guards red: g, \n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("BudgetSummary() lacks %q in\n%s", want, got)
			}
		}
	})
}
