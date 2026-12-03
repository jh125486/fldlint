package corpus

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const fixture = "spec/fixtures/bool-variation/aliased-import"

var (
	copySkipLocal = regexp.MustCompile(`[\\/](target|node_modules|go\.sum)$`)
	copySkipJs    = regexp.MustCompile(`[\\/](node_modules|dist)$`)
)

// copyTree copies src to dst (files, directories and symlinks, modes kept),
// skipping every path for which skip returns true.
func copyTree(src, dst string, skip func(string) bool) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if skip(p) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(to, info.Mode().Perm()|0o700)
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(target, to) //nolint:gosec // G122: copies a symlink of this checkout into a fresh temp tree
		default:
			return copyFile(p, to, info.Mode().Perm())
		}
	})
}

func copyFile(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src) //nolint:gosec // G304: a path inside this checkout
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // read-only
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode) //nolint:gosec // G304: a path inside the temp dir
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// localRepo makes a throwaway repo out of files copied from this checkout
// (never a third-party repo): [from, to] pairs relative to the checkout and the repo.
func (r *Runner) localRepo(tmp string, copies [][2]string, deadline time.Time) (string, error) {
	top := filepath.Join(tmp, "work")
	if err := os.MkdirAll(top, 0o750); err != nil {
		return "", err
	}
	for _, c := range copies {
		if err := copyTree(filepath.Join(r.Root, c[0]), filepath.Join(top, c[1]), func(p string) bool { return copySkipLocal.MatchString(p) }); err != nil {
			return "", err
		}
	}
	if _, err := must(r.git([]string{"init", "-q", top}, shOpts{deadline: deadline}), "repo init", "infra"); err != nil {
		return "", err
	}
	return top, r.commitBaseline(top, deadline)
}

func readFile(p string) (string, error) {
	b, err := os.ReadFile(p) //nolint:gosec // G304: a path inside this checkout or the temp dir
	return string(b), err
}

// selftest runs the apply-fix-then-build path on a local project through the
// same analyzer functions as the corpus.
func (r *Runner) selftest(lang, tmp string, deadline time.Time, out *RepoResult) error {
	switch lang {
	case "go":
		// Smoke module of the golangci plugin: fixture input and golden plus SDK stubs (offline).
		top, err := r.localRepo(tmp, [][2]string{{"go/golangci/testdata/smoke", "smoke"}, {"go/golangci/testdata/stubs", "stubs"}}, deadline)
		if err != nil {
			return err
		}
		if err := r.prepareGo(tmp); err != nil {
			return err
		}
		// GOPROXY=off proves the module needs no network (the stubs are replace directives).
		if err := r.analyzeGo(Repo{Env: map[string]string{"GOPROXY": "off"}}, filepath.Join(top, "smoke"), deadline, out); err != nil {
			return err
		}
		want, err := readFile(filepath.Join(r.Root, "go/golangci/testdata/smoke/flags/flags.go.golden"))
		if err != nil {
			return err
		}
		got, err := readFile(filepath.Join(top, "smoke/flags/flags.go"))
		if err != nil {
			return err
		}
		if got != want {
			return &StepError{"fixed flags.go differs from flags.go.golden", "tool"}
		}
	case "js":
		return r.selftestJs(tmp, deadline, out)
	default:
		// java/smoke: real LaunchDarkly and OpenFeature jars from Maven (needs network or a warm local repo).
		top, err := r.localRepo(tmp, [][2]string{{"java/smoke", "smoke"}}, deadline)
		if err != nil {
			return err
		}
		if err := r.prepareJava(); err != nil {
			return err
		}
		return r.analyzeJava(filepath.Join(top, "smoke"), deadline, out)
	}
	return nil
}

// The shared aliased-import fixture; real SDK packages from npm (needs network).
func (r *Runner) selftestJs(tmp string, deadline time.Time, out *RepoResult) error {
	top, err := r.localRepo(tmp, [][2]string{{fixture + "/js/input.ts", "src/darkmode.ts"}}, deadline)
	if err != nil {
		return err
	}
	files := map[string]string{
		"package.json":  `{"name":"selftest","private":true,"type":"module","dependencies":{"@launchdarkly/node-server-sdk":"^9.0.0","@openfeature/server-sdk":"^1.0.0"}}`,
		"tsconfig.json": `{"compilerOptions":{"target":"ES2022","module":"NodeNext","moduleResolution":"NodeNext","strict":true,"skipLibCheck":true,"noEmit":true},"include":["src"]}`,
		// Hostile .npmrc files (default and scoped registry): the runner must not honour them.
		".npmrc": "registry=http://127.0.0.1:9/\n@launchdarkly:registry=http://127.0.0.1:9/\n@openfeature:registry=http://127.0.0.1:9/\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(top, name), []byte(content), 0o600); err != nil {
			return err
		}
	}
	// A truly clean build in a COPY of the checkout (js/ and spec/ without node_modules or dist/), so
	// the self-test never deletes build output in the checkout that runs it and a build that only
	// works from stale output (for example with lifecycle scripts disabled) cannot pass.
	ckout := filepath.Join(tmp, "checkout")
	for _, d := range []string{"js", "spec"} {
		err := copyTree(filepath.Join(r.Root, d), filepath.Join(ckout, d), func(p string) bool {
			return copySkipJs.MatchString(p) || strings.HasSuffix(p, ".tsbuildinfo")
		})
		if err != nil {
			return err
		}
	}
	ci := r.sh("npm", []string{"ci", "--no-audit", "--no-fund", "--loglevel=error"}, shOpts{cwd: filepath.Join(ckout, "js"), deadline: deadline, trusted: true})
	if _, err := must(ci, "npm ci (checkout copy)", "infra"); err != nil {
		return err
	}
	original := r.jsDir
	r.jsDir = filepath.Join(ckout, "js")
	defer func() { r.jsDir = original }()
	if err := r.prepareJs(); err != nil {
		return err
	}
	for _, pkg := range []string{"eslint-plugin", "core", "spec"} {
		if !exists(filepath.Join(r.jsDir, "packages", pkg, "dist")) {
			return &StepError{fmt.Sprintf("clean build did not produce packages/%s/dist", pkg), "tool"}
		}
	}
	if err := r.analyzeJs(top, tmp, deadline, out); err != nil {
		return err
	}
	want, err := readFile(filepath.Join(r.Root, fixture, "js/output.ts"))
	if err != nil {
		return err
	}
	got, err := readFile(filepath.Join(top, "src/darkmode.ts"))
	if err != nil {
		return err
	}
	if got != want {
		return &StepError{"fixed darkmode.ts differs from output.ts", "tool"}
	}
	return nil
}

func jsonText(v any) string {
	if v == nil {
		return "undefined"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return string(b)
}

// verdict is the self-test's check of the analyzed result ("" is a pass).
func selftestProblem(out *RepoResult) string {
	rewrites := 0
	if out.Counts != nil {
		rewrites = Sum(out.Counts.Rewrites)
	}
	switch {
	case rewrites <= 0:
		var counts any
		if out.Counts != nil {
			counts = out.Counts
		}
		return fmt.Sprintf("expected rewrites > 0, got %d: %s", rewrites, jsonText(counts))
	case out.FixedFiles == nil || *out.FixedFiles <= 0:
		return "the fix changed no files"
	case !okIs(out.Build.Pre, true):
		return "build before the fix: " + buildJSON(out.Build.Pre)
	case !okIs(out.Build.Post, true):
		return "post-fix build: " + buildJSON(out.Build.Post)
	}
	return ""
}

func buildJSON(b *Build) string {
	if b == nil {
		return "undefined"
	}
	return jsonText(b)
}

func (r *Runner) cmdSelftest(argv []string) (int, error) {
	only := arg(argv, "--lang", "all")
	var langs []string
	for _, l := range Langs {
		if only == "all" || only == l {
			langs = append(langs, l)
		}
	}
	if len(langs) == 0 {
		return 0, fmt.Errorf("unknown --lang %s", only)
	}
	defer r.handleSignals(os.Exit)()
	failed := 0
	for _, lang := range langs {
		tmp, err := r.makeTmp("fldlint-corpus-self-" + lang + "-")
		if err != nil {
			return 0, err
		}
		if r.caches, err = InitCaches(tmp); err != nil {
			return 0, err
		}
		out := &RepoResult{}
		t0 := time.Now()
		problem := ""
		if err := r.selftest(lang, tmp, time.Now().Add(900*time.Second), out); err != nil {
			problem = err.Error()
		} else {
			problem = selftestProblem(out)
		}
		r.removeTmp(tmp)
		secs := toFixed1(time.Since(t0).Seconds())
		if problem != "" {
			failed++
			r.logf(r.Stdout, "selftest %s: FAIL (%ss): %s\n", lang, secs, problem)
			continue
		}
		rw, _ := json.Marshal(out.Counts.Rewrites)
		r.logf(r.Stdout, "selftest %s: ok (%ss): rewrites %s, %d file(s) fixed, post-fix build ok\n", lang, secs, rw, *out.FixedFiles)
	}
	if failed > 0 {
		return 1, nil
	}
	return 0, nil
}
