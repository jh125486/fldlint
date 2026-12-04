package corpus_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/corpus"
)

// The cases are the ones of the Node implementation's compare.test.mjs, with the
// same expected failure and warning counts.

type (
	obj map[string]any
	// ropt overrides fields of a base repo result.
	ropt = obj
)

func counts(o obj) obj {
	c := obj{"total": 0, "rewrites": obj{}, "skips": obj{}, "noFix": obj{}}
	for k, v := range o {
		c[k] = v
	}
	return c
}

var (
	okBuild  = obj{"cmd": "go build ./...", "ok": true, "exit": 0}
	badBuild = obj{"cmd": "go build ./...", "ok": false, "exit": 1}
)

func repo(o ropt) obj {
	r := obj{
		"status": "ok",
		"sha":    strings.Repeat("a", 40),
		"counts": counts(obj{"total": 2, "skips": obj{"dynamic-key": 2}}),
		"build":  obj{"pre": okBuild, "post": obj{"skipped": "nothing changed"}},
	}
	for k, v := range o {
		r[k] = v
	}
	return r
}

func doc(t *testing.T, repos obj) *corpus.Doc {
	t.Helper()
	b, err := json.Marshal(obj{"repos": repos})
	if err != nil {
		t.Fatal(err)
	}
	var d corpus.Doc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return &d
}

func TestCompare(t *testing.T) {
	t.Parallel()
	snap := obj{"a": repo(nil)}
	big := obj{"a": repo(ropt{"counts": counts(obj{"total": 50, "skips": obj{"dynamic-key": 50}})})}
	one := counts(obj{"total": 1, "skips": obj{"dynamic-key": 1}})
	parse40 := counts(obj{"total": 2, "skips": obj{"dynamic-key": 2}, "parseErrors": obj{"parse-error": 40}})
	pkgErr := counts(obj{"total": 2, "skips": obj{"dynamic-key": 2}, "analysisErrors": obj{"pkg": 1}})
	goVetOK := obj{"cmd": "go build ./... && go vet ./...", "ok": true, "exit": 0}
	goVetBad := obj{"cmd": "go build ./... && go vet ./...", "ok": false, "exit": 1}
	skipped := obj{"skipped": "x"}
	rewriteOne := counts(obj{"total": 2, "rewrites": obj{"bool-variation": 1}, "skips": obj{"dynamic-key": 1}})
	infra := func(kind string) ropt { return ropt{"status": "error", "errorKind": kind, "error": "x"} }

	tests := []struct {
		name   string
		result obj
		snap   obj
		fail   int
		warn   int
		failIn string // a substring of one failure, when set
	}{
		{name: "identical result passes", result: obj{"a": repo(nil)}},
		{name: "tool crash fails", result: obj{"a": repo(ropt{"status": "error", "errorKind": "tool", "error": "boom"})}, fail: 2, failIn: "a: error (tool): boom"},
		{name: "error without a kind counts as a tool error", result: obj{"a": repo(ropt{"status": "error", "error": "boom"})}, fail: 2},
		{name: "infra error only warns, but then nothing ran ok", result: obj{"a": repo(ropt{"status": "error", "errorKind": "infra", "error": "clone"})}, fail: 1, warn: 1},
		{name: "infra error next to an ok repo warns", result: obj{"a": repo(nil), "b": repo(infra("infra"))}, warn: 1},
		{name: "timeout warns", result: obj{"a": repo(nil), "b": repo(ropt{"status": "timeout", "error": "t"})}, warn: 1},
		{name: "every repo errored fails", result: obj{"a": repo(infra("infra")), "b": repo(ropt{"status": "timeout", "error": "t"})}, fail: 1, warn: 2},
		{name: "empty result fails", result: obj{}, fail: 1},
		{name: "rewrite rise fails", result: obj{"a": repo(ropt{"counts": counts(obj{"total": 3, "rewrites": obj{"bool-variation": 1}, "skips": obj{"dynamic-key": 2}})})}, fail: 1, failIn: "rewrite count for bool-variation rose 0 -> 1"},
		{name: "new repo with rewrites fails", result: obj{"a": repo(nil), "n": repo(ropt{"counts": counts(obj{"total": 1, "rewrites": obj{"bool-variation": 1}})})}, fail: 1},
		{name: "new repo without rewrites passes", result: obj{"a": repo(nil), "n": repo(nil)}},
		{name: "post-fix build break fails", result: obj{"a": repo(ropt{"build": obj{"pre": okBuild, "post": badBuild}})}, fail: 1, failIn: "SAFETY BUG"},
		{name: "pre-fix build already broken warns", result: obj{"a": repo(ropt{"build": obj{"pre": badBuild, "post": badBuild}})}, warn: 1},
		{name: "post-fix build timeout warns", result: obj{"a": repo(ropt{"build": obj{"pre": okBuild, "post": obj{"cmd": "go build ./...", "ok": false, "exit": 1, "timedOut": true}}})}, warn: 1},
		{name: "total drop to zero fails", result: obj{"a": repo(ropt{"counts": counts(nil)})}, fail: 1},
		{name: "same SHA: total drop to non-zero fails", result: obj{"a": repo(ropt{"counts": one})}, fail: 1},
		{name: "no-fix rise fails (rewrite moved into noFix)", result: obj{"a": repo(ropt{"counts": counts(obj{"total": 2, "skips": obj{"dynamic-key": 1}, "noFix": obj{"bool-variation:comment": 1}})})}, fail: 1},
		{name: "analysis errors on a building repo fail", result: obj{"a": repo(ropt{"counts": pkgErr})}, fail: 2},
		{name: "same SHA: 50 -> 1 findings fails", snap: big, result: obj{"a": repo(ropt{"counts": one})}, fail: 1},
		{name: "same SHA, tidied (floating deps): 50 -> 1 is a note", snap: big, result: obj{"a": repo(ropt{"tidied": true, "counts": one})}},
		{name: "same SHA, tidied: 50 -> 0 still fails", snap: big, result: obj{"a": repo(ropt{"tidied": true, "counts": counts(nil)})}, fail: 1},
		{name: "changed SHA: 50 -> 1 is a note", snap: big, result: obj{"a": repo(ropt{"sha": strings.Repeat("b", 40), "counts": one})}},
		{name: "changed SHA: 50 -> 0 is a note", snap: big, result: obj{"a": repo(ropt{"sha": strings.Repeat("b", 40), "counts": counts(nil)})}},
		{name: "same SHA: parseErrors 0 -> 40 fails", result: obj{"a": repo(ropt{"counts": parse40})}, fail: 1},
		{name: "changed SHA: parseErrors 0 -> 40 is a note", result: obj{"a": repo(ropt{"sha": strings.Repeat("b", 40), "counts": parse40})}},
		{name: "same SHA: analysisErrors rise on a repo whose build is broken only warns", result: obj{"a": repo(ropt{"build": obj{"pre": badBuild, "post": skipped}, "counts": pkgErr})}, warn: 2},
		{name: "Go package that fails its type-check (go vet) with a failing pre-build is infra, a warning", result: obj{"a": repo(ropt{"build": obj{"pre": goVetBad, "post": skipped}, "counts": counts(obj{"total": 2, "skips": obj{"dynamic-key": 2}, "analysisErrors": obj{"pkg [pkg.test]": 1}})})}, warn: 2},
		{name: "Go analysis error although build and vet pass is a tool failure", result: obj{"a": repo(ropt{"build": obj{"pre": goVetOK, "post": skipped}, "counts": counts(obj{"total": 2, "skips": obj{"dynamic-key": 2}, "analysisErrors": obj{"pkg [pkg.test]": 1}})})}, fail: 2},
		{name: "unknown errorKind fails", result: obj{"a": repo(nil), "b": repo(infra("mystery"))}, fail: 1},
		{name: "timeout inside a tool step fails", result: obj{"a": repo(nil), "b": repo(ropt{"status": "timeout", "errorKind": "tool", "error": "t"})}, fail: 1},
		{name: "snapshot entry not ok but the repo has rewrites fails", snap: obj{"a": repo(ropt{"status": "error"})}, result: obj{"a": repo(ropt{"counts": counts(obj{"total": 1, "rewrites": obj{"bool-variation": 1}})})}, fail: 1},
		{name: "dependency install failure with no post build warns", result: obj{"a": repo(ropt{"deps": obj{"ok": false}, "build": obj{"pre": obj{"skipped": "no tsconfig.json"}}})}, warn: 1},
		{name: "pre build fails and there is no post build warns", result: obj{"a": repo(ropt{"build": obj{"pre": badBuild}})}, warn: 1},
		{name: "pre ok, files fixed, no post build fails", result: obj{"a": repo(ropt{"fixedFiles": 2, "build": obj{"pre": okBuild}})}, fail: 1},
		{name: "pre ok, no changes, no post build needs no warning", result: obj{"a": repo(ropt{"build": obj{"pre": okBuild}})}},
		{name: "pre skipped, rewrites, no post build warns", result: obj{"a": repo(ropt{"counts": rewriteOne, "build": obj{"pre": skipped}}), "n": repo(nil)}, snap: obj{"a": repo(ropt{"counts": rewriteOne})}, warn: 1},
		{name: "analysis errors on a broken repo warn", result: obj{"a": repo(ropt{"build": obj{"pre": badBuild, "post": skipped}, "counts": pkgErr})}, warn: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := tt.snap
			if s == nil {
				s = snap
			}
			v := corpus.Compare(doc(t, tt.result), doc(t, s))
			if len(v.Failures) != tt.fail || len(v.Warnings) != tt.warn {
				t.Fatalf("failures %d (want %d), warnings %d (want %d): %+v", len(v.Failures), tt.fail, len(v.Warnings), tt.warn, v)
			}
			if tt.failIn != "" && !strings.Contains(strings.Join(v.Failures, "\n"), tt.failIn) {
				t.Errorf("no failure contains %q: %v", tt.failIn, v.Failures)
			}
		})
	}

	t.Run("a missing snapshot treats every repo as new", func(t *testing.T) {
		t.Parallel()
		v := corpus.Compare(doc(t, obj{"a": repo(nil)}), nil)
		if len(v.Failures) != 0 || len(v.Notes) != 1 || !strings.Contains(v.Notes[0], "not in the snapshot") {
			t.Fatalf("%+v", v)
		}
	})
	t.Run("a nil result has no repositories", func(t *testing.T) {
		t.Parallel()
		if v := corpus.Compare(nil, nil); len(v.Failures) != 1 {
			t.Fatalf("%+v", v)
		}
	})
}

func TestSum(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   map[string]int
		want int
	}{
		{"nil", nil, 0},
		{"empty", map[string]int{}, 0},
		{"several", map[string]int{"a": 1, "b": 41}, 42},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := corpus.Sum(tt.in); got != tt.want {
				t.Errorf("got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestNewCounts(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(corpus.NewCounts())
	if err != nil {
		t.Fatal(err)
	}
	// Empty maps stay objects (never null) and the optional error maps stay absent.
	if want := `{"total":0,"rewrites":{},"skips":{},"noFix":{}}`; string(b) != want {
		t.Errorf("got %s, want %s", b, want)
	}
}

func TestBuildMarshalJSON(t *testing.T) {
	t.Parallel()
	yes, no, one := true, false, 1
	tests := []struct {
		name string
		in   corpus.Build
		want string
	}{
		{"skip", corpus.Build{Skipped: "nothing changed"}, `{"skipped":"nothing changed"}`},
		{"pass", corpus.Build{Cmd: "c", OK: &yes, Exit: new(int)}, `{"cmd":"c","ok":true,"exit":0}`},
		{"fail with log", corpus.Build{Cmd: "c", OK: &no, Exit: &one, Log: "boom"}, `{"cmd":"c","ok":false,"exit":1,"log":"boom"}`},
		{"killed: exit is null and timedOut is written", corpus.Build{Cmd: "c", OK: &no, TimedOut: true}, `{"cmd":"c","ok":false,"timedOut":true,"exit":null}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b, err := json.Marshal(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tt.want {
				t.Errorf("got %s, want %s", b, tt.want)
			}
		})
	}
}

func TestRepoSet(t *testing.T) {
	t.Parallel()
	t.Run("UnmarshalJSON keeps the file's key order", func(t *testing.T) {
		t.Parallel()
		var s corpus.RepoSet
		if err := json.Unmarshal([]byte(`{"z":{"status":"ok"},"a":{"status":"error"},"z":{"status":"timeout"}}`), &s); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(s.Names, ","); got != "z,a" {
			t.Errorf("order %s", got)
		}
		if s.Get("z").Status != "timeout" || s.Get("a").Status != "error" || s.Get("missing") != nil {
			t.Errorf("entries %+v", s.ByName)
		}
	})
	t.Run("UnmarshalJSON accepts null and rejects other types", func(t *testing.T) {
		t.Parallel()
		var s corpus.RepoSet
		if err := json.Unmarshal([]byte(`null`), &s); err != nil || len(s.Names) != 0 {
			t.Errorf("null: %v %v", err, s)
		}
		if err := json.Unmarshal([]byte(`[]`), &s); err == nil {
			t.Error("an array must be rejected")
		}
	})
	t.Run("Add replaces without reordering and Get on nil is nil", func(t *testing.T) {
		t.Parallel()
		var s corpus.RepoSet
		s.Add("a", &corpus.RepoResult{Status: "ok"})
		s.Add("b", &corpus.RepoResult{})
		s.Add("a", &corpus.RepoResult{Status: "error"})
		if strings.Join(s.Names, ",") != "a,b" || s.Get("a").Status != "error" {
			t.Errorf("%+v", s)
		}
		var nilSet *corpus.RepoSet
		if nilSet.Get("a") != nil {
			t.Error("nil set")
		}
	})
}
