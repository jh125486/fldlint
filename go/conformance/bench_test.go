package conformance_test

import (
	"fmt"
	"go/ast"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/checker"
	"golang.org/x/tools/go/packages"

	"github.com/jh125486/fldlint/go/analyzer"
	"github.com/jh125486/fldlint/go/internal/detect"
	"github.com/jh125486/fldlint/go/internal/planner"
)

// Benchmarks for the detection, planning and analyzer paths. They never run
// in `go test` (a benchmark needs -bench) and are not part of `task check`;
// run them with `task bench:go`. Inputs are generated from a fixed seed, so
// every run measures the same text. The package is loaded once, outside the
// timed loop: type-checking is not what these measure (the conformance and
// fuzz paths check each input against a shared, once-loaded stub universe with go/types; see the performance doc).

// benchSeed fixes the generated inputs.
const benchSeed = 87

// callShape renders one flagged call for flag number i. Receiver `lc`, Go
// context `ctx` and a string `k` are parameters of the enclosing function.
type callShape struct {
	name string
	call func(i int) string
}

var callShapes = []callShape{
	{"static-key", func(i int) string { return fmt.Sprintf(`lc.BoolVariation("flag-%d", ldcontext.New("u"), false)`, i) }},
	{"dynamic-key", func(int) string { return `lc.BoolVariation(k, ldcontext.New("u"), false)` }},
	{"method-expression", func(i int) string {
		return fmt.Sprintf(`(*ldclient.LDClient).BoolVariation(lc, "flag-%d", ldcontext.New("u"), false)`, i)
	}},
	{"ctx-method", func(i int) string {
		return fmt.Sprintf(`lc.BoolVariationCtx(ctx, "flag-%d", ldcontext.New("u"), false)`, i)
	}},
	{"parenthesized-key", func(i int) string {
		return fmt.Sprintf(`lc.BoolVariation(("flag-%d"), ldcontext.New("u"), false)`, i)
	}},
}

// layout is how a generated package spreads its calls over functions.
type layout int

const (
	// oneFunc puts every call in one function: the package scope stays the same size.
	oneFunc layout = iota
	// funcPerCall gives each call its own top-level function: the package
	// scope grows with N.
	funcPerCall
)

// benchSource renders a package of n flagged calls. pick chooses the shape of
// call i.
func benchSource(n int, l layout, pick func(i int) callShape) string {
	var b strings.Builder
	b.WriteString(`package flags

import (
	"context"

	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"
	"github.com/launchdarkly/go-server-sdk/v7"
	"github.com/open-feature/go-sdk/openfeature"
)

var client = openfeature.NewClient("bench")

var _ context.Context
`)
	if l == oneFunc {
		b.WriteString("\nfunc F(lc *ldclient.LDClient, ctx context.Context, k string) {\n")
		for i := range n {
			fmt.Fprintf(&b, "\t_, _ = %s\n", pick(i).call(i))
		}
		b.WriteString("}\n")
		return b.String()
	}
	for i := range n {
		fmt.Fprintf(&b, "\nfunc F%d(lc *ldclient.LDClient, ctx context.Context, k string) {\n\t_, _ = %s\n}\n", i, pick(i).call(i))
	}
	return b.String()
}

// mixedShapes picks a shape per call from a seeded generator.
func mixedShapes(seed uint64) func(int) callShape {
	r := rand.New(rand.NewPCG(seed, seed)) //nolint:gosec // G404: a seeded generator keeps the benchmark input deterministic
	return func(int) callShape { return callShapes[r.IntN(len(callShapes))] }
}

// loadBench type-checks src as the "flags" package.
func loadBench(b *testing.B, src string) *packages.Package {
	b.Helper()
	return newWorkspace(b, "input.go", []byte(src), "").load(b)
}

// firstCall returns the first recognised SDK call in pkg, with its method and file.
func firstCall(b *testing.B, pkg *packages.Package) (*ast.CallExpr, string, detect.File) {
	b.Helper()
	for i, f := range pkg.Syntax {
		src, err := os.ReadFile(pkg.CompiledGoFiles[i])
		if err != nil {
			b.Fatal(err)
		}
		var call *ast.CallExpr
		var method string
		ast.Inspect(f, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || call != nil {
				return call == nil
			}
			if m, ok := detect.Method(pkg.TypesInfo, c); ok {
				call, method = c, m
			}
			return call == nil
		})
		if call != nil {
			return call, method, detect.File{AST: f, Src: src}
		}
	}
	b.Fatal("no SDK call found in the generated package")
	return nil, "", detect.File{}
}

var (
	sinkSite   planner.CallSite
	sinkResult planner.Result
)

// BenchmarkDetectSite measures detect.Env.Site for one call, per rule shape.
// Each iteration builds a fresh Env, so the per-file facts the Env caches are
// part of the cost, as they are for the first call of a file.
func BenchmarkDetectSite(b *testing.B) {
	for _, s := range callShapes {
		b.Run(s.name, func(b *testing.B) {
			pkg := loadBench(b, benchSource(1, oneFunc, func(int) callShape { return s }))
			call, method, f := firstCall(b, pkg)
			b.ReportAllocs()
			for b.Loop() {
				env := &detect.Env{Fset: pkg.Fset, Pkg: pkg.Types, Info: pkg.TypesInfo, Files: pkg.Syntax}
				sinkSite = env.Site(f, call, method)
			}
		})
	}
}

// BenchmarkPlan measures planner.Plan for one already-detected call, per rule shape.
func BenchmarkPlan(b *testing.B) {
	for _, s := range callShapes {
		b.Run(s.name, func(b *testing.B) {
			pkg := loadBench(b, benchSource(1, oneFunc, func(int) callShape { return s }))
			call, method, f := firstCall(b, pkg)
			env := &detect.Env{Fset: pkg.Fset, Pkg: pkg.Types, Info: pkg.TypesInfo, Files: pkg.Syntax}
			site := env.Site(f, call, method)
			b.ReportAllocs()
			for b.Loop() {
				sinkResult = planner.Plan(site)
			}
		})
	}
}

// analyzeOnce runs the analyzer over an already loaded package and returns
// the number of diagnostics.
func analyzeOnce(tb testing.TB, pkg *packages.Package) int {
	tb.Helper()
	g, err := checker.Analyze([]*analysis.Analyzer{analyzer.Analyzer}, []*packages.Package{pkg}, nil)
	if err != nil {
		tb.Fatal(err)
	}
	n := 0
	for _, act := range g.Roots {
		if act.Err != nil {
			tb.Fatalf("analysis failed: %v", act.Err)
		}
		n += len(act.Diagnostics)
	}
	return n
}

// callCounts are the input sizes of the package-level benchmarks.
var callCounts = []int{1, 10, 100, 1000}

// BenchmarkAnalyzerPackage runs the whole analyzer (detection, planning, fix
// construction) over a generated package of N flagged calls in mixed shapes.
// ns/call is ns/op divided by N: it is flat when cost grows linearly. The
// "calls" cases keep every call in one function; the "funcs" cases give each
// call its own top-level function, so the package scope grows with N.
func BenchmarkAnalyzerPackage(b *testing.B) {
	layouts := []struct {
		name string
		l    layout
	}{{"calls", oneFunc}, {"funcs", funcPerCall}}
	for _, l := range layouts {
		for _, n := range callCounts {
			b.Run(fmt.Sprintf("%s=%d", l.name, n), func(b *testing.B) {
				pkg := loadBench(b, benchSource(n, l.l, mixedShapes(benchSeed)))
				if got := analyzeOnce(b, pkg); got != n {
					b.Fatalf("expected %d diagnostics, got %d", n, got)
				}
				b.ReportAllocs()
				for b.Loop() {
					analyzeOnce(b, pkg)
				}
				b.ReportMetric(float64(n), "calls")
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/call")
			})
		}
	}
}

// TestAnalyzerScaling is the linear-scaling guard: the per-call cost of the
// analyzer at 1000 calls must stay within a small factor of the cost at 100.
// A quadratic walk makes the factor about 10. It measures wall time, so it is
// skipped unless FLDLINT_BENCH_GUARD=1 (set by `task bench:go`) and never runs
// in `task check`. The subtests run one after another on purpose (no
// t.Parallel inside): parallel runs would perturb each other's timings.
func TestAnalyzerScaling(t *testing.T) {
	t.Parallel()
	if os.Getenv("FLDLINT_BENCH_GUARD") != "1" {
		t.Skip("timing guard: set FLDLINT_BENCH_GUARD=1 (task bench:go)")
	}
	tests := []struct {
		name string
		l    layout
	}{
		{name: "one function", l: oneFunc},
		{name: "function per call", l: funcPerCall},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			perCall := func(n int) time.Duration {
				pkg := newWorkspace(t, "input.go", []byte(benchSource(n, tt.l, mixedShapes(benchSeed))), "").load(t)
				if got := analyzeOnce(t, pkg); got != n {
					t.Fatalf("expected %d diagnostics, got %d", n, got)
				}
				best := time.Duration(1<<63 - 1)
				for range 7 {
					start := time.Now()
					analyzeOnce(t, pkg)
					best = min(best, time.Since(start))
				}
				return best / time.Duration(n)
			}
			small, large := perCall(100), perCall(1000)
			factor := float64(large) / float64(small)
			t.Logf("scaling %s: factor=%.2f limit=%d per-call-100=%v per-call-1000=%v", t.Name(), factor, maxScalingFactor, small, large)
			if factor > maxScalingFactor {
				t.Errorf("analyzer cost per call grew %.1fx from 100 to 1000 calls (limit %dx): super-linear scaling", factor, maxScalingFactor)
			}
		})
	}
}

// maxScalingFactor is how much the per-call cost may grow from 100 to 1000 calls.
const maxScalingFactor = 3
