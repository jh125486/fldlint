// Package e2e_test runs the checked-in Go end-to-end scenarios under
// ../../e2e/go through the real binaries (fldlint, fldlint-fix, fldlint-sarif),
// `go vet -vettool`, `go fix -fixtool` and `go build`, offline: the SDK
// packages are the stubs of go/golangci/testdata/stubs, wired in with replace
// directives. See docs/e2e.md for the scenario format and for how to add one.
//
// Update the expected files after an intended change:
//
//	go test ./e2e -run TestE2E -update
//
// (or `task e2e:update`), then review the diff.
package e2e_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/go/internal/cpuprofile"
)

var update = flag.Bool("update", false, "rewrite the expected files under e2e/go from the observed output")

// binDir holds the binaries built once for the whole test run.
var binDir string

// profileDir holds the isolated output directory for this test process.
var profileDir string

func TestMain(m *testing.M) {
	flag.Parse()
	code, err := run(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		code = 1
	}
	os.Exit(code)
}

func run(m *testing.M) (int, error) {
	if parent := os.Getenv("FLDLINT_E2E_PROFILE_DIR"); parent != "" {
		if !filepath.IsAbs(parent) {
			return 0, errors.New("FLDLINT_E2E_PROFILE_DIR must be an absolute path")
		}
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return 0, err
		}
		dir, err := os.MkdirTemp(parent, "run-*")
		if err != nil {
			return 0, err
		}
		profileDir = dir
	}
	dir, err := os.MkdirTemp("", "fldlint-e2e-bin-")
	if err != nil {
		return 0, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	binDir = dir
	build := exec.Command("go", "build", "-trimpath", "-o", dir, "./cmd/fldlint", "./cmd/fldlint-fix", "./cmd/fldlint-sarif") //nolint:gosec // fixed arguments; dir is our own temp dir
	build.Dir = ".."
	if out, err := build.CombinedOutput(); err != nil {
		return 0, fmt.Errorf("building the tools: %w\n%s", err, out)
	}
	return m.Run(), nil
}

// scenario is e2e/go/<name>/scenario.json.
type scenario struct {
	Description string `json:"description"`
	// ProjectFrom names another scenario whose project/ is reused.
	ProjectFrom string `json:"projectFrom"`
	Steps       []step `json:"steps"`
}

type edit struct {
	File    string `json:"file"`
	Prepend string `json:"prepend"`
}

type step struct {
	Name string `json:"name"`
	// Edit is applied to the project before Run.
	Edit []edit `json:"edit"`
	// Run is the command. Its first element is a built tool name (fldlint,
	// fldlint-fix, fldlint-sarif) or `go`. The tokens {fldlint-fix} and
	// {baseline} are replaced by the binary path and the baseline file path.
	Run []string `json:"run"`
	// Exit is the required exit code of Run (ignored when AnyExit is set).
	Exit    int   `json:"exit"`
	AnyExit []int `json:"anyExit"`
	// StdinFrom feeds the named earlier step's stdout to Run (its stderr with
	// StdinStream "stderr", both streams with "both": go vet -json prints to
	// stdout or stderr depending on the Go version).
	StdinFrom   string `json:"stdinFrom"`
	StdinStream string `json:"stdinStream"`
	// NoRecord keeps the output out of the expected files (output that is not
	// deterministic or differs across Go versions); Contains still applies.
	NoRecord bool `json:"noRecord"`
	// SortLines sorts the output lines before recording (go vet runs packages
	// in parallel).
	SortLines bool `json:"sortLines"`
	// Contains lists substrings the stdout+stderr must contain.
	Contains []string `json:"contains"`
	// Tree compares the project with the expected tree after the step: a name
	// (expected/<name>.tree holds the files that differ from the original),
	// `unchanged` (the project equals the original), or `<scenario>:<name>`
	// (another scenario's tree, never rewritten by -update).
	Tree string `json:"tree"`
	// SameOutputAs requires the recorded output to equal the named step's.
	SameOutputAs string `json:"sameOutputAs"`
	// SameFingerprintsAs requires the same SARIF fingerprints as the named step.
	SameFingerprintsAs string `json:"sameFingerprintsAs"`
	// WriteBaseline records the baseline built from the named step's SARIF
	// fingerprints (spec/contracts/baseline.md) and keeps it for {baseline}.
	WriteBaseline string `json:"writeBaseline"`
}

type result struct {
	stdout, stderr string
	exit           int
}

func TestE2E(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "e2e", "go")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		t.Fatalf("no scenarios under %s", root)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runScenario(t, root, name)
		})
	}
}

func loadScenario(t *testing.T, root, name string) scenario {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name, "scenario.json"))
	if err != nil {
		t.Fatal(err)
	}
	var sc scenario
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sc); err != nil {
		t.Fatalf("%s/scenario.json: %v", name, err)
	}
	return sc
}

func runScenario(t *testing.T, root, name string) {
	sc := loadScenario(t, root, name)
	projectName := name
	if sc.ProjectFrom != "" {
		projectName = sc.ProjectFrom
	}
	original := filepath.Join(root, projectName, "project")
	tmp, work := copyProject(t, original)

	results := map[string]result{}
	used := map[string]bool{}
	seen := map[string]map[string]entry{} // -update: the first tree observed per name
	var baselinePath string
	for _, s := range sc.Steps {
		t.Logf("step %s", s.Name)
		for _, e := range s.Edit {
			p := filepath.Join(work, e.File)
			old, err := os.ReadFile(p)
			if err != nil {
				t.Fatalf("step %s: %v", s.Name, err)
			}
			if err := os.WriteFile(p, append([]byte(e.Prepend), old...), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		var out string
		if s.WriteBaseline != "" {
			src, ok := results[s.WriteBaseline]
			if !ok {
				t.Fatalf("step %s: unknown step %q", s.Name, s.WriteBaseline)
			}
			out = baselineFile(fingerprints(src.stdout))
			baselinePath = filepath.Join(tmp, "fldlint-baseline.json")
			if err := os.WriteFile(baselinePath, []byte(out), 0o644); err != nil {
				t.Fatal(err)
			}
			record(t, root, name, s, out, used)
		}
		if len(s.Run) > 0 {
			var stdin string
			if s.StdinFrom != "" {
				from, ok := results[s.StdinFrom]
				if !ok {
					t.Fatalf("step %s: unknown step %q", s.Name, s.StdinFrom)
				}
				stdin = from.stdout
				switch s.StdinStream {
				case "stderr":
					stdin = from.stderr
				case "both":
					stdin = from.stdout + from.stderr
				}
			}
			res := execStep(t, s, work, baselinePath, stdin)
			results[s.Name] = res
			checkExit(t, s, res)
			combined := res.stdout + res.stderr
			for _, c := range s.Contains {
				if !strings.Contains(combined, c) {
					t.Errorf("step %s: output does not contain %q:\n%s", s.Name, c, combined)
				}
			}
			if !s.NoRecord {
				out := render(s, res, tmp)
				record(t, root, name, s, out, used)
				if s.SameOutputAs != "" {
					other, ok := results[s.SameOutputAs]
					if !ok {
						t.Fatalf("step %s: unknown step %q", s.Name, s.SameOutputAs)
					}
					want := render(step{Run: s.Run, SortLines: s.SortLines}, other, tmp)
					if got := render(step{Run: s.Run, SortLines: s.SortLines}, res, tmp); got != want {
						t.Errorf("step %s: output differs from step %s:\n%s\nwant:\n%s", s.Name, s.SameOutputAs, got, want)
					}
				}
			}
			if s.SameFingerprintsAs != "" {
				other, ok := results[s.SameFingerprintsAs]
				if !ok {
					t.Fatalf("step %s: unknown step %q", s.Name, s.SameFingerprintsAs)
				}
				if got, want := fingerprints(res.stdout), fingerprints(other.stdout); !slices.Equal(got, want) {
					t.Errorf("step %s: fingerprints %v differ from step %s: %v", s.Name, got, s.SameFingerprintsAs, want)
				}
			}
		}
		if s.Tree != "" {
			checkTree(t, root, name, s, original, work, used, seen)
		}
	}
	sweepOrphans(t, root, name, used)
}

func copyProject(t *testing.T, original string) (tmp, work string) {
	t.Helper()
	tmp = t.TempDir()
	if resolved, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = resolved
	}
	work = filepath.Join(tmp, "project")
	copyTree(t, original, work)
	copyTree(t, filepath.Join("..", "golangci", "testdata", "stubs"), filepath.Join(tmp, "stubs"))
	return tmp, work
}

// sweepOrphans fails on (or with -update deletes) expected files that belong to no step.
func sweepOrphans(t *testing.T, root, name string, used map[string]bool) {
	t.Helper()
	dir := filepath.Join(root, name, "expected")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if used[e.Name()] {
			continue
		}
		if *update {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				t.Fatal(err)
			}
			continue
		}
		t.Errorf("expected/%s belongs to no step (run with -update to delete it)", e.Name())
	}
}

func checkExit(t *testing.T, s step, res result) {
	t.Helper()
	if len(s.AnyExit) > 0 {
		if !slices.Contains(s.AnyExit, res.exit) {
			t.Errorf("step %s: exit %d, want one of %v\nstdout:\n%s\nstderr:\n%s", s.Name, res.exit, s.AnyExit, res.stdout, res.stderr)
		}
		return
	}
	if res.exit != s.Exit {
		t.Errorf("step %s: exit %d, want %d\nstdout:\n%s\nstderr:\n%s", s.Name, res.exit, s.Exit, res.stdout, res.stderr)
	}
}

func execStep(t *testing.T, s step, work, baseline, stdin string) result {
	t.Helper()
	argv := make([]string, len(s.Run))
	for i, a := range s.Run {
		a = strings.ReplaceAll(a, "{fldlint-fix}", filepath.Join(binDir, "fldlint-fix"))
		a = strings.ReplaceAll(a, "{baseline}", baseline)
		argv[i] = a
	}
	bin := argv[0]
	switch bin {
	case "fldlint", "fldlint-fix", "fldlint-sarif":
		bin = filepath.Join(binDir, bin)
	}
	// Offline and reproducible: no toolchain download, no workspace, no proxy.
	env := append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off", "GOPROXY=off", "GOFLAGS=", "GOSUMDB=off", cpuprofile.Env+"=")
	if profileDir != "" && profilesTool(s.Run) {
		// A vet or fix step can launch several packages in parallel. The
		// tools receive a directory so each process can reserve its own file.
		prefix := strings.ReplaceAll(t.Name(), "/", "-") + "-" + s.Name + "-"
		dir, err := os.MkdirTemp(profileDir, prefix)
		if err != nil {
			t.Fatal(err)
		}
		env = append(env, cpuprofile.Env+"="+dir)
		if bin == "go" {
			// Make the invocation unique even if go vet or go fix could
			// otherwise reuse an earlier step's cached analyzer results.
			argv = append([]string{argv[0], argv[1], "-" + cpuprofile.VetFlag + "=" + dir}, argv[2:]...)
		}
	}
	cmd := exec.CommandContext(t.Context(), bin, argv[1:]...) //nolint:gosec // the argv comes from the checked-in scenario files or the fixed PGO workload
	cmd.Dir, cmd.Env = work, env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := result{stdout: stdout.String(), stderr: stderr.String()}
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("step %s: %v", s.Name, err)
		}
		res.exit = ee.ExitCode()
	}
	return res
}

func profilesTool(argv []string) bool {
	switch argv[0] {
	case "fldlint", "fldlint-fix", "fldlint-sarif":
		return true
	case "go":
		return slices.Contains(argv[1:], "-vettool={fldlint-fix}") || slices.Contains(argv[1:], "-fixtool={fldlint-fix}")
	}
	return false
}

// render builds the recorded text of a step: the command, the exit code and
// the normalized streams.
func render(s step, res result, tmp string) string {
	norm := func(text string) string {
		text = strings.ReplaceAll(text, tmp, "<tmp>")
		if s.SortLines {
			lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
			sort.Strings(lines)
			text = strings.Join(lines, "\n") + "\n"
		}
		return text
	}
	var b strings.Builder
	fmt.Fprintf(&b, "$ %s\nexit: %d\n", strings.Join(s.Run, " "), res.exit)
	if res.stdout != "" {
		fmt.Fprintf(&b, "--- stdout\n%s", ensureNL(norm(res.stdout)))
	}
	if res.stderr != "" {
		fmt.Fprintf(&b, "--- stderr\n%s", ensureNL(norm(res.stderr)))
	}
	return b.String()
}

func ensureNL(s string) string {
	if s != "" && !strings.HasSuffix(s, "\n") {
		return s + "\n"
	}
	return s
}

// record compares out with expected/<step>.txt, or rewrites it with -update.
func record(t *testing.T, root, name string, s step, out string, used map[string]bool) {
	t.Helper()
	used[s.Name+".txt"] = true
	path := filepath.Join(root, name, "expected", s.Name+".txt")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("step %s: %v (run with -update to create it)", s.Name, err)
		return
	}
	if string(want) != out {
		t.Errorf("step %s: output differs from %s (run with -update and review the diff)\ngot:\n%s\nwant:\n%s", s.Name, path, out, want)
	}
}

var fingerprintRE = regexp.MustCompile(`"fldlint/fingerprint": "([0-9a-f]+)"`)

// fingerprints returns the sorted, deduplicated SARIF fingerprints in text.
func fingerprints(text string) []string {
	var fps []string
	for _, m := range fingerprintRE.FindAllStringSubmatch(text, -1) {
		fps = append(fps, m[1])
	}
	sort.Strings(fps)
	return slices.Compact(fps)
}

// baselineFile renders the shared baseline format (spec/contracts/baseline.md):
// two-space indent, sorted unique fingerprints, trailing newline.
func baselineFile(fps []string) string {
	var sb strings.Builder
	sb.WriteString("{\n  \"version\": 1,\n  \"fingerprints\": [")
	for i, fp := range fps {
		if i > 0 {
			sb.WriteString(",")
		}
		fmt.Fprintf(&sb, "\n    %q", fp)
	}
	if len(fps) > 0 {
		sb.WriteString("\n  ")
	}
	sb.WriteString("]\n}\n")
	return sb.String()
}

// removedPaths lists the paths of orig that are missing from got, sorted.
func removedPaths(orig, got map[string]entry) []string {
	var out []string
	for rel := range orig {
		if _, ok := got[rel]; !ok {
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out
}

// entry is a file or symlink of a tree: the content, or the link target.
type entry struct {
	link    bool
	content string
}

func readTree(t *testing.T, dir string) map[string]entry {
	t.Helper()
	out := map[string]entry{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			out[rel] = entry{link: true, content: target}
		case d.Type().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			out[rel] = entry{content: string(b)}
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return out
}

// checkTree compares the project against the original plus the expected tree,
// or rewrites the expected tree with -update.
func checkTree(t *testing.T, root, name string, s step, original, work string, used map[string]bool, seen map[string]map[string]entry) {
	t.Helper()
	got := readTree(t, work)
	orig := readTree(t, original)
	treeName, foreign := name, false
	tree := s.Tree
	if scen, n, ok := strings.Cut(s.Tree, ":"); ok {
		treeName, tree, foreign = scen, n, true
	}
	dir := filepath.Join(root, treeName, "expected", tree+".tree")
	if tree == "unchanged" && !foreign {
		dir = ""
	}
	if dir != "" && !foreign {
		used[tree+".tree"] = true
	}
	if *update && foreign {
		return // verified by the next normal run; the owner scenario rewrites it
	}
	if *update && dir != "" {
		if removed := removedPaths(orig, got); len(removed) > 0 {
			t.Errorf("step %s: the step removed %s; expected trees record only added or changed files, so a deletion cannot be recorded", s.Name, strings.Join(removed, ", "))
			return
		}
		changed := map[string]entry{}
		for rel, e := range got {
			if o, ok := orig[rel]; ok && o == e {
				continue
			}
			if e.link {
				t.Fatalf("step %s: symlink %s differs from the original", s.Name, rel)
			}
			changed[rel] = e
		}
		// A tree name used by several steps (for example after a fixer run and
		// again after running it on its own output) must be the same each time.
		if first, ok := seen[tree]; ok {
			if !maps.Equal(first, changed) {
				t.Errorf("step %s: tree %q differs from the one recorded by an earlier step; use a different tree name", s.Name, tree)
			}
			return
		}
		seen[tree] = changed
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		for rel, e := range changed {
			p := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(e.content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	var expected map[string]entry
	if dir != "" {
		expected = readTree(t, dir)
	}
	for rel, e := range got {
		want, ok := expected[rel]
		if !ok {
			want, ok = orig[rel]
		}
		switch {
		case !ok:
			t.Errorf("step %s: unexpected new file %s", s.Name, rel)
		case want != e:
			t.Errorf("step %s: %s differs from the expected content\ngot:\n%q\nwant:\n%q", s.Name, rel, e.content, want.content)
		}
	}
	for rel := range orig {
		if _, ok := got[rel]; !ok {
			t.Errorf("step %s: file %s was removed", s.Name, rel)
		}
	}
	for rel := range expected {
		if _, ok := got[rel]; !ok {
			t.Errorf("step %s: expected file %s is missing", s.Name, rel)
		}
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		default:
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(target, b, 0o644)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRemovedPaths(t *testing.T) {
	t.Parallel()
	a, b := entry{content: "a"}, entry{link: true, content: "target"}
	tests := []struct {
		name      string
		orig, got map[string]entry
		want      []string
	}{
		{"nothing removed", map[string]entry{"x": a}, map[string]entry{"x": a}, nil},
		{"file removed", map[string]entry{"x": a, "y": a}, map[string]entry{"x": a}, []string{"y"}},
		{"symlink removed, sorted", map[string]entry{"z": b, "m": a, "k": a}, map[string]entry{"k": a}, []string{"m", "z"}},
		{"added files are not removals", map[string]entry{"x": a}, map[string]entry{"x": a, "n": a}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := removedPaths(tt.orig, tt.got); !slices.Equal(got, tt.want) {
				t.Errorf("removedPaths = %v, want %v", got, tt.want)
			}
		})
	}
}
