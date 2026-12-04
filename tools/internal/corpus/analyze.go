package corpus

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// clone fetches exactly the pinned commit, shallow, with hooks and protocols locked down.
func (r *Runner) clone(repo Repo, dir string, deadline time.Time) error {
	o := shOpts{deadline: deadline}
	in := shOpts{cwd: dir, deadline: deadline}
	if _, err := must(r.git([]string{"init", "-q", dir}, o), "git init", "infra"); err != nil {
		return err
	}
	if _, err := must(r.git([]string{"remote", "add", "origin", repo.URL}, in), "git remote add", "infra"); err != nil {
		return err
	}
	fetch := []string{"-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "fetch", "-q", "--depth", strconv.Itoa(repo.Depth), "origin", repo.SHA}
	if _, err := must(r.git(fetch, in), "git fetch", "infra"); err != nil {
		return err
	}
	if _, err := must(r.git([]string{"checkout", "-q", "FETCH_HEAD"}, in), "git checkout", "infra"); err != nil {
		return err
	}
	head := strings.TrimSpace(r.git([]string{"rev-parse", "HEAD"}, in).Stdout)
	if head != repo.SHA {
		return &StepError{fmt.Sprintf("checked out %s, expected %s", head, repo.SHA), "infra"}
	}
	return nil
}

// commitBaseline commits the dependency prep so later diffs show only
// fldlint's own edits. It must succeed, or the prep would leak into the fix.
func (r *Runner) commitBaseline(dir string, deadline time.Time) error {
	in := shOpts{cwd: dir, deadline: deadline}
	if _, err := must(r.git([]string{"add", "-A"}, in), "git add (baseline)", "infra"); err != nil {
		return err
	}
	_, err := must(r.git([]string{"-c", "user.name=corpus", "-c", "user.email=corpus@invalid", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "prep"}, in), "git commit (baseline)", "infra")
	return err
}

func (r *Runner) changedFiles(dir string, deadline time.Time) (int, error) {
	x, err := must(r.git([]string{"status", "--porcelain", "--untracked-files=no"}, shOpts{cwd: dir, deadline: deadline}), "git status", "infra")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, l := range strings.Split(x.Stdout, "\n") {
		if l != "" {
			n++
		}
	}
	return n, nil
}

func (r *Runner) fixPatch(dir string, deadline time.Time) (string, error) {
	x, err := must(r.git([]string{"diff", "--no-ext-diff", "--no-textconv"}, shOpts{cwd: dir, deadline: deadline}), "git diff", "infra")
	return x.Stdout, err
}

// recordFix stores the number of fixed files and the patch in out.
func (r *Runner) recordFix(dir string, deadline time.Time, out *RepoResult) error {
	n, err := r.changedFiles(dir, deadline)
	if err != nil {
		return err
	}
	out.FixedFiles = &n
	out.patch, err = r.fixPatch(dir, deadline)
	return err
}

func buildResult(x result, cmd string) *Build {
	ok := !x.TimedOut && x.exitIs(0)
	b := &Build{Cmd: cmd, OK: &ok, TimedOut: x.TimedOut, Exit: x.exitPtr()}
	if !x.exitIs(0) || x.TimedOut {
		b.Log = tail2000(or(x.Stderr, x.Stdout))
	}
	return b
}

func skippedBuild(why string) *Build { return &Build{Skipped: why} }

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// afterFix records the fix and runs the post-fix build when files changed.
func (r *Runner) afterFix(dir string, deadline time.Time, out *RepoResult, build func() *Build) error {
	if err := r.recordFix(dir, deadline, out); err != nil {
		return err
	}
	if *out.FixedFiles == 0 {
		out.Build.Post = skippedBuild("nothing changed")
	} else {
		out.Build.Post = build()
	}
	return nil
}

// ---------------------------------------------------------------------- Go

// prepareGo builds fldlint from this checkout's go/ into tmp/bin.
func (r *Runner) prepareGo(tmp string) error {
	r.fldlintBin = filepath.Join(tmp, "bin", "fldlint")
	x := r.sh("go", []string{"build", "-o", r.fldlintBin, "./cmd/fldlint"}, shOpts{cwd: filepath.Join(r.Root, "go"), trusted: true})
	if !x.exitIs(0) {
		return fmt.Errorf("building fldlint failed: %s", tail2000(x.Stderr))
	}
	return nil
}

var vetRe = regexp.MustCompile(`(?m)^vet: `)

// goBuild runs `go build` and then `go vet`: `go build` alone passes while
// _test.go files fail to type-check. Only vet's type-check failures (printed
// as "vet: file:line: message") count; ordinary vet findings do not.
func (r *Runner) goBuild(dir string, deadline time.Time, env map[string]string) *Build {
	const cmd = "go build ./... && go vet ./..."
	o := shOpts{cwd: dir, deadline: deadline, env: env}
	b := r.sh("go", []string{"build", "./..."}, o)
	if b.TimedOut || !b.exitIs(0) {
		return buildResult(b, cmd)
	}
	v := r.sh("go", []string{"vet", "./..."}, o)
	if v.TimedOut {
		return buildResult(v, cmd)
	}
	if !v.exitIs(0) && vetRe.MatchString(v.Stderr) {
		return buildResult(v, cmd)
	}
	ok := true
	zero := 0
	return &Build{Cmd: cmd, OK: &ok, Exit: &zero}
}

type goDiag struct {
	Category string `json:"category"`
	Message  string `json:"message"`
}

func (r *Runner) analyzeGo(repo Repo, dir string, deadline time.Time, out *RepoResult) error {
	env := map[string]string{}
	for k, v := range repo.Env {
		env[k] = v
	}
	if !exists(filepath.Join(dir, "go.mod")) {
		return &StepError{"no go.mod at the repository root", "infra"}
	}
	o := shOpts{cwd: dir, deadline: deadline, env: env}
	if exists(filepath.Join(dir, "go.sum")) {
		if _, err := must(r.sh("go", []string{"mod", "download"}, o), "go mod download", "infra"); err != nil {
			return err
		}
	} else {
		// Some samples commit no go.sum; tidy fills it (temp copy only).
		if _, err := must(r.sh("go", []string{"mod", "tidy"}, o), "go mod tidy", "infra"); err != nil {
			return err
		}
		out.Tidied = true
	}
	if err := r.commitBaseline(dir, deadline); err != nil {
		return err
	}
	out.Build.Pre = r.goBuild(dir, deadline, env)
	// If the repo (including its tests) does not type-check on its own, fldlint failing on it is the repo's problem (infra).
	kind := "tool"
	if !*out.Build.Pre.OK {
		kind = "infra"
	}
	x := r.sh(r.fldlintBin, []string{"-json", "./..."}, o)
	if x.TimedOut {
		return &TimeoutError{"fldlint -json", kind}
	}
	counts := NewCounts()
	text := strings.TrimSpace(x.Stdout)
	doc := map[string]json.RawMessage{}
	if text != "" {
		if err := json.Unmarshal([]byte(text), &doc); err != nil {
			return &StepError{fmt.Sprintf("fldlint -json exit %s and no JSON: %s", x.exitText(), tail(or(x.Stderr, x.Stdout), 600)), kind}
		}
	}
	// Exit 1 with JSON means some packages were skipped ({"pkg": {"fldlint": {"error": ...}}}); count them.
	if !x.exitIs(0) && !x.exitIs(1) {
		return &StepError{fmt.Sprintf("fldlint -json exit %s: %s", x.exitText(), tail(x.Stderr, 600)), kind}
	}
	for pkg, raw := range doc {
		var analyzers map[string]json.RawMessage
		if json.Unmarshal(raw, &analyzers) != nil {
			continue
		}
		res := analyzers["fldlint"]
		if jsFalsy(res) {
			continue
		}
		if !strings.HasPrefix(strings.TrimSpace(string(res)), "[") {
			counts.bumpAnalysisError(pkg)
			continue
		}
		var diags []goDiag
		if err := json.Unmarshal(res, &diags); err != nil {
			return err
		}
		for _, d := range diags {
			counts.addFromMessage(d.Category, d.Message)
		}
	}
	if x.exitIs(1) && counts.AnalysisErrors == nil {
		return &StepError{fmt.Sprintf("fldlint -json exit 1 without a reported package error: %s", tail(x.Stderr, 600)), kind}
	}
	out.Counts = counts
	fix := r.sh(r.fldlintBin, []string{"-fix", "./..."}, o)
	if fix.TimedOut {
		return &TimeoutError{"fldlint -fix", kind}
	}
	if !fix.exitIs(0) && (!fix.exitIs(1) || counts.AnalysisErrors == nil) {
		return &StepError{fmt.Sprintf("fldlint -fix failed (exit %s): %s", fix.exitText(), tail(or(fix.Stderr, fix.Stdout), 600)), kind}
	}
	return r.afterFix(dir, deadline, out, func() *Build { return r.goBuild(dir, deadline, env) })
}

// jsFalsy reports whether a raw JSON value is absent or JavaScript-falsy.
func jsFalsy(raw json.RawMessage) bool {
	switch strings.TrimSpace(string(raw)) {
	case "", "null", "false", "0", `""`:
		return true
	}
	return false
}
