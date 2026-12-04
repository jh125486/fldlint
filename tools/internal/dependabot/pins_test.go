package dependabot_test

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/dependabot"
)

var (
	shaA = strings.Repeat("a", 40)
	shaB = strings.Repeat("b", 40)
	shaC = strings.Repeat("c", 40)
)

func diffOf(lines ...string) string {
	return strings.Join(append([]string{"--- a/x.yml", "+++ b/x.yml", "@@ -1 +1 @@"}, lines...), "\n")
}

// fakeAPI answers from maps: refs by "owner/repo@tag", tags by sha.
type fakeAPI struct {
	refs map[string]dependabot.Object
	tags map[string]dependabot.Object
}

func (f fakeAPI) GetRef(_ context.Context, o, r, tag string) (dependabot.Object, error) {
	v, ok := f.refs[o+"/"+r+"@"+tag]
	if !ok {
		return dependabot.Object{}, errors.New("404")
	}
	return v, nil
}

func (f fakeAPI) GetTag(_ context.Context, _, _, sha string) (dependabot.Object, error) {
	v, ok := f.tags[sha]
	if !ok {
		return dependabot.Object{}, errors.New("404 " + sha)
	}
	return v, nil
}

func commit(sha string) dependabot.Object { return dependabot.Object{Type: "commit", SHA: sha} }

func TestParseChangedUses(t *testing.T) {
	t.Parallel()
	co := dependabot.Entry{Owner: "actions", Repo: "checkout", SHA: shaA, Tag: "v7.0.1"}
	tests := []struct {
		name    string
		diff    string
		entries []dependabot.Entry
		errs    []string
	}{
		{"added pin with comment", diffOf("+      - uses: actions/checkout@" + shaA + " # v7.0.1"), []dependabot.Entry{co}, nil},
		{"subpath action", diffOf("+        uses: github/codeql-action/init@" + shaA + " # v4.1.0"),
			[]dependabot.Entry{{Owner: "github", Repo: "codeql-action", SHA: shaA, Tag: "v4.1.0"}}, nil},
		{"removed and context lines ignored", diffOf("-      - uses: actions/checkout@"+shaB+" # v7.0.0", "       - uses: actions/checkout@"+shaB+" # v7.0.0"), nil, nil},
		{"local action skipped", diffOf("+      - uses: ./.github/actions/x"), nil, nil},
		{"tag pin rejected", diffOf("+      - uses: actions/checkout@v7"), nil, []string{"not pinned to a full 40-char lowercase SHA: actions/checkout@v7"}},
		{"short sha rejected", diffOf("+      - uses: actions/checkout@abc123 # v7.0.1"), nil, []string{"not pinned to a full 40-char lowercase SHA: actions/checkout@abc123"}},
		{"uppercase sha rejected", diffOf("+      - uses: actions/checkout@" + strings.Repeat("A", 40) + " # v7.0.1"), nil,
			[]string{"not pinned to a full 40-char lowercase SHA: actions/checkout@" + strings.Repeat("A", 40)}},
		{"missing comment rejected", diffOf("+      - uses: actions/checkout@" + shaA), nil, []string{"missing or unparsable version comment for actions/checkout@" + shaA}},
		{"docker rejected", diffOf("+      - uses: docker://alpine:3"), nil, []string{"unsupported docker reference: docker://alpine:3"}},
		{"text after version comment", diffOf("+      - uses: actions/checkout@" + shaA + " # v7.0.1 extra"), nil,
			[]string{"unparsable uses line: - uses: actions/checkout@" + shaA + " # v7.0.1 extra"}},
		{"flow style mapping", diffOf("+      - {uses: actions/checkout@" + shaA + ", name: x}"), nil,
			[]string{"unparsable uses line: - {uses: actions/checkout@" + shaA + ", name: x}"}},
		{"quoted key", diffOf(`+      - "uses": actions/checkout@` + shaA + " # v7.0.1"), nil,
			[]string{`unparsable uses line: - "uses": actions/checkout@` + shaA + " # v7.0.1"}},
		{"single-quoted key", diffOf("+      - 'uses' : actions/checkout@" + shaA + " # v7.0.1"), nil,
			[]string{"unparsable uses line: - 'uses' : actions/checkout@" + shaA + " # v7.0.1"}},
		{"no @ref", diffOf("+      - uses: actions/checkout # v1.0.0"), nil, []string{"no @ref in: actions/checkout"}},
		{"owner missing", diffOf("+      - uses: o@" + shaA + " # v1.0.0"), nil, []string{"invalid owner/repo in: o@" + shaA}},
		{"path traversal repo", diffOf("+      - uses: o/..@" + shaA + " # v1.0.0"), nil, []string{"invalid owner/repo in: o/..@" + shaA}},
		{"query in repo", diffOf("+      - uses: o/r?x=1@" + shaA + " # v1.0.0"), nil, []string{"invalid owner/repo in: o/r?x=1@" + shaA}},
		{"fragment in repo", diffOf("+      - uses: o/r#x@" + shaA + " # v1.0.0"), nil, []string{"invalid owner/repo in: o/r#x@" + shaA}},
		{"bad owner chars", diffOf("+      - uses: o.x/r@" + shaA + " # v1.0.0"), nil, []string{"invalid owner/repo in: o.x/r@" + shaA}},
		{"unparsable version", diffOf("+      - uses: o/r@" + shaA + " # latest"), nil, []string{"missing or unparsable version comment for o/r@" + shaA}},
		{"CRLF tolerated", diffOf("+      - uses: actions/checkout@" + shaA + " # v7.0.1\r"), []dependabot.Entry{co}, nil},
		{"a no-break space does not separate the tokens: fail closed", diffOf("+\u00a0\u00a0-\u00a0uses:\u00a0o/r@" + shaA + "\u00a0#\u00a0v1.0.0\u00a0"), nil,
			[]string{"unparsable uses line: -\u00a0uses:\u00a0o/r@" + shaA + "\u00a0#\u00a0v1.0.0"}},
		{"a no-break space before the ref: fail closed", diffOf("+      - uses:\u00a0o/r@" + shaA + " # v1.0.0"), nil,
			[]string{"invalid owner/repo in: \u00a0o/r@" + shaA}},
		{"U+0085 is part of the ref: fail closed", diffOf("+      - uses:\u0085o/r@" + shaA + " # v1.0.0"), nil,
			[]string{"invalid owner/repo in: \u0085o/r@" + shaA}},
		{"a vertical tab is not a separator: fail closed", diffOf("+      - uses:\vo/r@" + shaA + " # v1.0.0"), nil,
			[]string{"invalid owner/repo in: \vo/r@" + shaA}},
		{"extra path segments are ignored", diffOf("+      - uses: o/r/x/y@" + shaA + " # v1.0.0"), []dependabot.Entry{{Owner: "o", Repo: "r", SHA: shaA, Tag: "v1.0.0"}}, nil},
		{"only the last @ separates the ref", diffOf("+      - uses: o/r@x@" + shaA + " # v1.0.0"), nil, []string{"invalid owner/repo in: o/r@x@" + shaA}},
		{"a run line that mentions uses is not a uses key", diffOf("+        run: echo uses: foo"), nil, []string{"unparsable uses line: run: echo uses: foo"}},
		{"another word ending in uses", diffOf("+        reuses: foo"), nil, nil},
		{"the +++ header is not a pin but is not skipped silently", "+++ uses: o/r@" + shaA + " # v1.0.0", nil, []string{"unparsable uses line: ++ uses: o/r@" + shaA + " # v1.0.0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			entries, errs := dependabot.ParseChangedUses(tt.diff)
			if len(entries) != len(tt.entries) {
				t.Fatalf("entries = %+v, want %+v", entries, tt.entries)
			}
			for i := range entries {
				if entries[i] != tt.entries[i] {
					t.Fatalf("entries = %+v, want %+v", entries, tt.entries)
				}
			}
			if strings.Join(errs, "\n") != strings.Join(tt.errs, "\n") {
				t.Fatalf("errors = %q, want %q", errs, tt.errs)
			}
		})
	}
}

func TestResolveTagCommit(t *testing.T) {
	t.Parallel()
	e := dependabot.Entry{Owner: "o", Repo: "r", Tag: "v1"}
	chain := fakeAPI{refs: map[string]dependabot.Object{"o/r@v1": {Type: "tag", SHA: "t0"}}, tags: map[string]dependabot.Object{}}
	for i := 0; i < 6; i++ {
		chain.tags["t"+string(rune('0'+i))] = dependabot.Object{Type: "tag", SHA: "t" + string(rune('1'+i))}
	}
	tests := []struct {
		name    string
		api     fakeAPI
		want    string
		wantErr string
	}{
		{"lightweight tag", fakeAPI{refs: map[string]dependabot.Object{"o/r@v1": commit(shaA)}}, shaA, ""},
		{"API sha is lowercased", fakeAPI{refs: map[string]dependabot.Object{"o/r@v1": commit(strings.Repeat("A", 40))}}, shaA, ""},
		{"annotated tag is dereferenced", fakeAPI{
			refs: map[string]dependabot.Object{"o/r@v1": {Type: "tag", SHA: shaB}},
			tags: map[string]dependabot.Object{shaB: commit(shaA)},
		}, shaA, ""},
		{"two annotated tags", fakeAPI{
			refs: map[string]dependabot.Object{"o/r@v1": {Type: "tag", SHA: shaB}},
			tags: map[string]dependabot.Object{shaB: {Type: "tag", SHA: shaC}, shaC: commit(shaA)},
		}, shaA, ""},
		{"a chain of tags that does not end", chain, "", `tag v1 of o/r resolves to "tag"`},
		{"non-commit target rejected", fakeAPI{refs: map[string]dependabot.Object{"o/r@v1": {Type: "tree", SHA: shaA}}}, "", `tag v1 of o/r resolves to "tree"`},
		{"unknown tag", fakeAPI{}, "", "404"},
		{"annotated tag object missing", fakeAPI{refs: map[string]dependabot.Object{"o/r@v1": {Type: "tag", SHA: shaB}}}, "", "404 " + shaB},
		{"commit without a sha", fakeAPI{refs: map[string]dependabot.Object{"o/r@v1": {Type: "commit"}}}, "", "has no commit sha"},
		{"no type", fakeAPI{refs: map[string]dependabot.Object{"o/r@v1": {SHA: shaA}}}, "", `resolves to ""`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := dependabot.ResolveTagCommit(t.Context(), e, tt.api)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ResolveTagCommit error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("ResolveTagCommit = (%q, %v), want %q", got, err, tt.want)
			}
		})
	}
}

func TestVerifyDiff(t *testing.T) {
	t.Parallel()
	api := fakeAPI{refs: map[string]dependabot.Object{
		"o/r@v1.0.0": commit(shaA),
		"o/r@v2.0.0": commit(strings.Repeat("B", 40)),
	}}
	tests := []struct {
		name string
		diff string
		want []string
	}{
		{"match", diffOf("+      - uses: o/r@" + shaA + " # v1.0.0"), nil},
		{"mismatch", diffOf("+      - uses: o/r@" + shaC + " # v1.0.0"), []string{"o/r@" + shaC + " # v1.0.0: tag v1.0.0 is commit " + shaA}},
		{"unknown tag", diffOf("+      - uses: o/r@" + shaA + " # v9.9.9"), []string{"o/r # v9.9.9: 404"}},
		{"uppercase API sha still matches", diffOf("+      - uses: o/r@" + shaB + " # v2.0.0"), nil},
		{"no pins in diff", diffOf("+name: x"), []string{"no changed `uses:` pins found in the diff"}},
		{"empty diff", "", []string{"no changed `uses:` pins found in the diff"}},
		{"one bad of two", diffOf("+      - uses: o/r@"+shaA+" # v1.0.0", "+      - uses: o/r@"+shaC+" # v1.0.0"),
			[]string{"o/r@" + shaC + " # v1.0.0: tag v1.0.0 is commit " + shaA}},
		{"parse errors come first and keep the API quiet when alone", diffOf("+      - uses: actions/checkout@v7"),
			[]string{"not pinned to a full 40-char lowercase SHA: actions/checkout@v7"}},
		{"parse error and a bad pin", diffOf("+      - uses: actions/checkout@v7", "+      - uses: o/r@"+shaC+" # v1.0.0"),
			[]string{"not pinned to a full 40-char lowercase SHA: actions/checkout@v7", "o/r@" + shaC + " # v1.0.0: tag v1.0.0 is commit " + shaA}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := dependabot.VerifyDiff(t.Context(), tt.diff, api)
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Fatalf("VerifyDiff = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRunPins(t *testing.T) {
	t.Parallel()
	api := fakeAPI{refs: map[string]dependabot.Object{"o/r@v1.0.0": commit(shaA)}}
	tests := []struct {
		name       string
		stdin      string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"matching pin", diffOf("+      - uses: o/r@" + shaA + " # v1.0.0"), 0, "all changed action pins match their upstream tags\n", ""},
		{"mismatching pin", diffOf("+      - uses: o/r@" + shaC + " # v1.0.0"), 1, "",
			"::error::o/r@" + shaC + " # v1.0.0: tag v1.0.0 is commit " + shaA + "\n"},
		{"empty stdin", "", 1, "", "::error::no changed `uses:` pins found in the diff\n"},
		{"untrusted text cannot break out of the annotation", diffOf("+      - {uses: x}\rinjected"), 1, "",
			"::error::unparsable uses line: - {uses: x}%0Dinjected\n"},
		{"invalid UTF-8 prints as U+FFFD", diffOf("+      - 'uses' : \xff\xe2\x82 x"), 1, "",
			"::error::unparsable uses line: - 'uses' : \ufffd x\n"},
		{"a percent sequence cannot decode into a second command", diffOf("+      - {uses: x}%0A::warning::spoof 100%"), 1, "",
			"::error::unparsable uses line: - {uses: x}%250A::warning::spoof 100%25\n"},
		{"a line break in a tag comment", diffOf("+      - uses: o/r@" + shaA + " # v1.0.0\u2028x\u0085"), 1, "",
			"::error::missing or unparsable version comment for o/r@" + shaA + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := dependabot.RunPins(t.Context(), strings.NewReader(tt.stdin), &stdout, &stderr, api)
			if code != tt.wantCode || stdout.String() != tt.wantStdout || stderr.String() != tt.wantStderr {
				t.Fatalf("RunPins = (%d, %q, %q), want (%d, %q, %q)", code, stdout.String(), stderr.String(), tt.wantCode, tt.wantStdout, tt.wantStderr)
			}
		})
	}

	t.Run("a read error fails closed", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := dependabot.RunPins(t.Context(), errReader{}, &stdout, &stderr, api)
		if code != 1 || stdout.Len() != 0 || stderr.String() != "::error::cannot read the diff: boom\n" {
			t.Fatalf("RunPins = (%d, %q, %q)", code, stdout.String(), stderr.String())
		}
	})
}

// run answers gh calls: path -> (stdout, error).
type run map[string]struct {
	out string
	err error
	// stderr is what gh printed.
	stderr string
}

func (r run) run(_ context.Context, args ...string) (stdout, stderr []byte, err error) {
	if len(args) != 2 || args[0] != "api" {
		return nil, nil, errors.New("unexpected arguments " + strings.Join(args, " "))
	}
	v, ok := r[args[1]]
	if !ok {
		return nil, nil, errors.New("unexpected path " + args[1])
	}
	return []byte(v.out), []byte(v.stderr), v.err
}

func TestGH(t *testing.T) {
	t.Parallel()
	exit := exitError(t)
	tests := []struct {
		name    string
		calls   run
		call    func(g dependabot.GH) (dependabot.Object, error)
		want    dependabot.Object
		wantErr string
	}{
		{"ref of a lightweight tag", run{"repos/o/r/git/ref/tags/v1.0.0": {out: `{"object":{"type":"commit","sha":"` + shaA + `"}}`}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v1.0.0") },
			dependabot.Object{Type: "commit", SHA: shaA}, ""},
		{"the tag is path-escaped", run{"repos/o/r/git/ref/tags/v1.0.0+b%20c": {out: `{"object":{"type":"commit","sha":"` + shaA + `"}}`}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v1.0.0+b c") },
			dependabot.Object{Type: "commit", SHA: shaA}, ""},
		{"annotated tag object", run{"repos/o/r/git/tags/" + shaB: {out: `{"object":{"type":"commit","sha":"` + shaA + `"}}`}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetTag(t.Context(), "o", "r", shaB) },
			dependabot.Object{Type: "commit", SHA: shaA}, ""},
		{"gh exits non-zero", run{"repos/o/r/git/ref/tags/v9": {err: exit, stderr: "gh: Not Found (HTTP 404)\n"}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v9") }, dependabot.Object{},
			"gh api repos/o/r/git/ref/tags/v9 failed: exit status 1: gh: Not Found (HTTP 404)"},
		{"gh is missing", run{"repos/o/r/git/ref/tags/v9": {err: exec.ErrNotFound}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v9") }, dependabot.Object{}, "executable file not found"},
		{"another start error", run{"repos/o/r/git/ref/tags/v9": {err: errors.New("fork failed")}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v9") }, dependabot.Object{}, "fork failed"},
		{"empty output", run{"repos/o/r/git/ref/tags/v9": {out: " \n"}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v9") }, dependabot.Object{}, "unexpected end of JSON input"},
		{"invalid JSON", run{"repos/o/r/git/ref/tags/v9": {out: "[1"}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v9") }, dependabot.Object{}, "JSON"},
		{"null body", run{"repos/o/r/git/ref/tags/v9": {out: "null"}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v9") }, dependabot.Object{},
			"the response has no object"},
		{"no object", run{"repos/o/r/git/ref/tags/v9": {out: "{}"}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v9") }, dependabot.Object{},
			"the response has no object"},
		{"null object", run{"repos/o/r/git/ref/tags/v9": {out: `{"object":null}`}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v9") }, dependabot.Object{},
			"the response has no object"},
		{"an object that is a string", run{"repos/o/r/git/ref/tags/v9": {out: `{"object":"str"}`}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v9") }, dependabot.Object{}, "cannot unmarshal"},
		{"a numeric sha", run{"repos/o/r/git/ref/tags/v9": {out: `{"object":{"type":"commit","sha":5}}`}},
			func(g dependabot.GH) (dependabot.Object, error) { return g.GetRef(t.Context(), "o", "r", "v9") }, dependabot.Object{}, "cannot unmarshal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := tt.call(dependabot.GH{Run: tt.calls.run})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got (%+v, %v), want %+v", got, err, tt.want)
			}
		})
	}
}

// exitError returns a real *exec.ExitError.
func exitError(t *testing.T) error {
	t.Helper()
	err := exec.Command("sh", "-c", "exit 1").Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Skipf("cannot make an exit error: %v", err)
	}
	return err
}

func TestExecRunner(t *testing.T) {
	// Not parallel: the test replaces PATH so that `gh` is a stub.
	dir := t.TempDir()
	writeStub(t, dir, "#!/bin/sh\nprintf 'out:%s' \"$*\"\nprintf 'err' >&2\nexit \"${STUB_EXIT:-0}\"\n")
	t.Setenv("PATH", dir)

	t.Run("passes the arguments and splits the streams", func(t *testing.T) {
		stdout, stderr, err := dependabot.ExecRunner(t.Context(), "api", "repos/o/r")
		if err != nil || string(stdout) != "out:api repos/o/r" || string(stderr) != "err" {
			t.Fatalf("ExecRunner = (%q, %q, %v)", stdout, stderr, err)
		}
	})
}

func TestExecRunnerFailure(t *testing.T) {
	dir := t.TempDir()
	writeStub(t, dir, "#!/bin/sh\necho 'gh: Not Found (HTTP 404)' >&2\nexit 1\n")
	t.Setenv("PATH", dir)
	g := dependabot.GH{}
	_, err := g.GetRef(t.Context(), "o", "r", "v1")
	if err == nil || err.Error() != "gh api repos/o/r/git/ref/tags/v1 failed: exit status 1: gh: Not Found (HTTP 404)" {
		t.Fatalf("GetRef error = %q", err)
	}
}

func TestExecRunnerMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	g := dependabot.GH{}
	_, err := g.GetTag(t.Context(), "o", "r", shaA)
	if err == nil || !strings.Contains(err.Error(), "executable file not found") {
		t.Fatalf("GetTag error = %v", err)
	}
}
