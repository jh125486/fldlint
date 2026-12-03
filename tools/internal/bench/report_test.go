package bench_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/bench"
)

func mustObj(t *testing.T, json string) *bench.Obj {
	t.Helper()
	v, err := bench.ParseJSON([]byte(json))
	if err != nil {
		t.Fatal(err)
	}
	o, ok := v.(*bench.Obj)
	if !ok {
		t.Fatalf("%s is not an object", json)
	}
	return o
}

func TestLoadReport(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	tests := []struct {
		name    string
		path    string
		wantErr string // a prefix of the message, with %s standing for the path
	}{
		{name: "report", path: write("ok.json", `{"results": []}`)},
		{name: "missing file", path: filepath.Join(dir, "missing.json"), wantErr: "cannot read %s: ENOENT"},
		{name: "a directory", path: dir, wantErr: "cannot read %s: EISDIR"},
		{name: "invalid JSON", path: write("bad.json", "{nope"), wantErr: "%s is not valid JSON: "},
		{name: "empty file", path: write("empty.json", ""), wantErr: "%s is not valid JSON: "},
		{name: "object without results", path: write("none.json", "{}"), wantErr: `%s is not a benchmark report (no "results" array)`},
		{name: "results not a list", path: write("obj.json", `{"results": {}}`), wantErr: `%s is not a benchmark report (no "results" array)`},
		{name: "a list", path: write("list.json", "[]"), wantErr: `%s is not a benchmark report (no "results" array)`},
		{name: "null", path: write("null.json", "null"), wantErr: `%s is not a benchmark report (no "results" array)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rep, err := bench.LoadReport(tt.path)
			if tt.wantErr == "" {
				if err != nil || rep == nil {
					t.Fatalf("LoadReport() = %v, %v; want a report", rep, err)
				}
				return
			}
			want := strings.ReplaceAll(tt.wantErr, "%s", tt.path)
			if err == nil || !strings.HasPrefix(err.Error(), want) {
				t.Errorf("LoadReport() error = %v, want prefix %q", err, want)
			}
		})
	}
}

func TestFailedGuards(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		rep  string
		want []string
	}{
		{"only the red ones", `{"results": [], "guards": [{"name": "a", "ok": true}, {"name": "b", "ok": false, "detail": "factor=7"}]}`, []string{"b"}},
		{"no guards", `{"results": []}`, nil},
		{"null guards", `{"results": [], "guards": null}`, nil},
		{"a falsy ok is red", `{"guards": [{"name": "a"}, {"name": "b", "ok": 0}, {"name": "c", "ok": "yes"}]}`, []string{"a", "b"}},
		{"entries that are not objects are skipped", `{"guards": [1, null, {"name": "x", "ok": false}]}`, []string{"x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, g := range bench.FailedGuards(mustObj(t, tt.rep)) {
				n, _ := g.Get("name")
				got = append(got, n.(string))
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Errorf("FailedGuards() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMergeReports(t *testing.T) {
	t.Parallel()
	// Each case merges the per-language files in testdata/parts/<case>; the
	// golden report is what the JavaScript mergeReports wrote for the same files.
	for _, name := range []string{"full", "java-skipped", "java-old-no-env", "java-dryrun-skipped", "red-guards", "only-js", "none"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			parts := map[string]*bench.Obj{}
			for _, lang := range bench.Langs {
				data, err := os.ReadFile(filepath.Join("testdata", "parts", name, lang+".json"))
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				parts[lang] = mustObj(t, string(data))
			}
			merged, err := bench.MergeReports(parts)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := string(bench.Render(merged)), readFile(t, "golden/merge-"+name+".json"); got != want {
				t.Errorf("MergeReports() differs from the JS merge\n got: %.800s\nwant: %.800s", got, want)
			}
		})
	}

	errTests := []struct {
		name    string
		parts   map[string]*bench.Obj
		wantErr string
	}{
		{"results not a list", map[string]*bench.Obj{"go": mustObj(t, `{"results": 3}`)}, "go results is not a list"},
		{"guards not a list", map[string]*bench.Obj{"js": mustObj(t, `{"results": [], "guards": 3}`)}, "js guards is not a list"},
	}
	for _, tt := range errTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := bench.MergeReports(tt.parts); err == nil || err.Error() != tt.wantErr {
				t.Errorf("MergeReports() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
