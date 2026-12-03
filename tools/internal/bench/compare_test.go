package bench_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/bench"
)

func TestCompareReports(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		a, b string
		want bench.Comparison
	}{
		{
			name: "rows, and the names only one side has",
			a:    `{"results": [{"name": "x", "ns_per_op": 100}, {"name": "only-a", "ns_per_op": 1}, {"name": "skipped"}]}`,
			b:    `{"results": [{"name": "x", "ns_per_op": 150}, {"name": "only-b", "ns_per_op": 1}]}`,
			want: bench.Comparison{Rows: []bench.Row{{Name: "x", Before: 100, After: 150, Ratio: 1.5}}, OnlyBefore: []string{"only-a"}, OnlyAfter: []string{"only-b"}},
		},
		{
			name: "a later duplicate wins and keeps the first position",
			a:    `{"results": [{"name": "d", "ns_per_op": 1}, {"name": "e", "ns_per_op": 1}, {"name": "d", "ns_per_op": 4}]}`,
			b:    `{"results": [{"name": "e", "ns_per_op": 2}, {"name": "d", "ns_per_op": 2}]}`,
			want: bench.Comparison{Rows: []bench.Row{{Name: "d", Before: 4, After: 2, Ratio: 0.5}, {Name: "e", Before: 1, After: 2, Ratio: 2}}},
		},
		{
			name: "sorted like localeCompare",
			a:    `{"results": [{"name": "b", "ns_per_op": 1}, {"name": "B", "ns_per_op": 1}, {"name": "a", "ns_per_op": 1}, {"name": "A", "ns_per_op": 1}, {"name": "a-1", "ns_per_op": 1}, {"name": "a=1", "ns_per_op": 1}, {"name": "a1", "ns_per_op": 1}]}`,
			b:    `{"results": [{"name": "b", "ns_per_op": 1}, {"name": "B", "ns_per_op": 1}, {"name": "a", "ns_per_op": 1}, {"name": "A", "ns_per_op": 1}, {"name": "a-1", "ns_per_op": 1}, {"name": "a=1", "ns_per_op": 1}, {"name": "a1", "ns_per_op": 1}]}`,
			want: bench.Comparison{Rows: []bench.Row{
				{Name: "a", Before: 1, After: 1, Ratio: 1}, {Name: "A", Before: 1, After: 1, Ratio: 1},
				{Name: "a-1", Before: 1, After: 1, Ratio: 1}, {Name: "a=1", Before: 1, After: 1, Ratio: 1}, {Name: "a1", Before: 1, After: 1, Ratio: 1},
				{Name: "b", Before: 1, After: 1, Ratio: 1}, {Name: "B", Before: 1, After: 1, Ratio: 1},
			}},
		},
		{name: "empty reports", a: `{"results": []}`, b: `{"results": []}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := bench.CompareReports(mustObj(t, tt.a), mustObj(t, tt.b))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("CompareReports() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFmtNs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   float64
		want string
	}{
		{12, "12 ns"}, {0.5, "0.5 ns"}, {583, "583 ns"}, {1500, "1.50 us"}, {1125, "1.13 us"}, {2_500_000, "2.50 ms"}, {3_000_000_000, "3.00 s"}, {999.999, "999.999 ns"}, {1e3, "1.00 us"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			if got := bench.FmtNs(tt.in); got != tt.want {
				t.Errorf("FmtNs(%v) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestWriteComparison(t *testing.T) {
	t.Parallel()
	// Pairs of testdata/reports; the golden text is what compare.mjs printed.
	for _, pair := range [][2]string{
		{"full", "slower"}, {"slower", "full"}, {"sort-a", "sort-b"}, {"sort-b", "sort-a"},
		{"red-guards", "full"}, {"empty-results", "empty-results"}, {"full", "full"}, {"emoji-a", "emoji-b"},
	} {
		t.Run(pair[0]+" vs "+pair[1], func(t *testing.T) {
			t.Parallel()
			before, err := bench.LoadReport("testdata/reports/" + pair[0] + ".json")
			if err != nil {
				t.Fatal(err)
			}
			after, err := bench.LoadReport("testdata/reports/" + pair[1] + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			bench.WriteComparison(&out, before, after)
			want := readFile(t, "golden/compare-"+pair[0]+"__"+pair[1]+".txt")
			if out.String() != want {
				t.Errorf("WriteComparison() differs from compare.mjs\n got:\n%s\nwant:\n%s", out.String(), want)
			}
		})
	}
}
