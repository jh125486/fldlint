package sarif_test

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jh125486/fldlint/go/internal/sarif"
)

// Benchmarks for the `fldlint-sarif` conversion (sarif.Convert), which is the
// whole of the command's work besides flag parsing. They never run in
// `go test` (a benchmark needs -bench) and are not part of `task check`; run
// them with `task bench:go`. Inputs are generated, deterministic and served
// from memory, so disk speed is not measured.

// callsPerFile is how many flagged calls each generated file holds in the
// "files" layout.
const callsPerFile = 100

// benchInput builds a `fldlint -json` document with n diagnostics and the
// sources they point into. With perFile > 0 the calls are spread over files of
// perFile calls; with perFile == 0 they all sit in one file.
func benchInput(root string, n, perFile int) (doc string, read func(string) ([]byte, error)) {
	if perFile <= 0 {
		perFile = n
	}
	files := map[string][]byte{}
	var diags []string
	for first := 0; first < n; first += perFile {
		path := fmt.Sprintf("%s/f%d.go", root, first/perFile)
		var src strings.Builder
		src.WriteString("package p\n\nfunc f() {\n")
		for i := first; i < min(n, first+perFile); i++ {
			// The call starts at line 4+(i-first), column 6 (a tab counts as 1).
			fmt.Fprintf(&src, "\t_ = c.BoolVariation(\"flag-%d\", c, false)\n", i)
			diags = append(diags, fmt.Sprintf(`{"category": "bool-variation", "posn": "%s:%d:6", "message": "Migrate boolean flag"}`, path, 4+i-first))
		}
		src.WriteString("}\n")
		files[path] = []byte(src.String())
	}
	read = func(p string) ([]byte, error) {
		if b, ok := files[p]; ok {
			return b, nil
		}
		return nil, os.ErrNotExist
	}
	return `{"p": {"fldlint": [` + strings.Join(diags, ",") + `]}}`, read
}

// benchLayouts are the shapes of generated input.
var benchLayouts = []struct {
	name    string
	perFile func(n int) int
}{
	{"files", func(int) int { return callsPerFile }},
	{"onefile", func(int) int { return 0 }},
}

// benchSizes are the diagnostic counts.
var benchSizes = []int{100, 1000, 10000}

func convertOnce(tb testing.TB, root, doc string, read func(string) ([]byte, error)) int {
	tb.Helper()
	out, err := sarif.Convert(strings.NewReader(doc), sarif.Options{Root: root, ReadFile: read})
	if err != nil {
		tb.Fatal(err)
	}
	if got := bytes.Count(out, []byte(`"ruleId"`)); got == 0 {
		tb.Fatal("the converted document has no results")
	}
	return len(out)
}

// BenchmarkConvert converts a large `-json` input. ns/diag is ns/op divided by
// the number of diagnostics: it is flat when cost grows linearly.
func BenchmarkConvert(b *testing.B) {
	for _, l := range benchLayouts {
		for _, n := range benchSizes {
			b.Run(fmt.Sprintf("%s=%d", l.name, n), func(b *testing.B) {
				root := b.TempDir()
				doc, read := benchInput(root, n, l.perFile(n))
				convertOnce(b, root, doc, read)
				b.SetBytes(int64(len(doc)))
				b.ReportAllocs()
				for b.Loop() {
					convertOnce(b, root, doc, read)
				}
				b.ReportMetric(float64(n), "diags")
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(n), "ns/diag")
			})
		}
	}
}

// TestConvertScaling is the linear-scaling guard for the converter (the
// quadratic walk fixed earlier must not return): the per-diagnostic cost at
// 10000 diagnostics must stay within a small factor of the cost at 1000. It
// measures wall time, so it is skipped unless FLDLINT_BENCH_GUARD=1 (set by
// `task bench:go`) and never runs in `task check`. The subtests run one after
// another on purpose (no t.Parallel inside): parallel runs would perturb each
// other's timings.
func TestConvertScaling(t *testing.T) {
	t.Parallel()
	if os.Getenv("FLDLINT_BENCH_GUARD") != "1" {
		t.Skip("timing guard: set FLDLINT_BENCH_GUARD=1 (task bench:go)")
	}
	const maxFactor = 3
	for _, l := range benchLayouts {
		t.Run(l.name, func(t *testing.T) {
			perDiag := func(n int) time.Duration {
				root := t.TempDir()
				doc, read := benchInput(root, n, l.perFile(n))
				convertOnce(t, root, doc, read)
				best := time.Duration(1<<63 - 1)
				for range 5 {
					start := time.Now()
					convertOnce(t, root, doc, read)
					best = min(best, time.Since(start))
				}
				return best / time.Duration(n)
			}
			small, large := perDiag(1000), perDiag(10000)
			factor := float64(large) / float64(small)
			t.Logf("scaling %s: factor=%.2f limit=%d per-diag-1000=%v per-diag-10000=%v", t.Name(), factor, maxFactor, small, large)
			if factor > maxFactor {
				t.Errorf("converter cost per diagnostic grew %.1fx from 1000 to 10000 diagnostics (limit %dx): super-linear scaling", factor, maxFactor)
			}
		})
	}
}
