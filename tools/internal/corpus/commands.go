package corpus

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const usage = "usage: corpus run|compare|snapshot|selftest|summary ..."

// Main dispatches one corpus command and returns the process exit code: 0 ok,
// 1 a failed comparison or self-test, 2 a usage or runtime error.
func (r *Runner) Main(args []string) int {
	if len(args) == 0 {
		r.logf(r.Stderr, "%s\n", usage)
		return 2
	}
	rest := args[1:]
	var code int
	var err error
	switch args[0] {
	case "run":
		err = r.cmdRun(rest)
	case "compare":
		code, err = r.cmdCompare(rest)
	case "snapshot":
		err = r.cmdSnapshot(rest)
	case "selftest":
		code, err = r.cmdSelftest(rest)
	case "summary":
		err = r.cmdSummary(rest)
	default:
		r.logf(r.Stderr, "%s\n", usage)
		return 2
	}
	if r.signaled.Load() {
		// A signal arrived: the handler is cleaning up and exits 130 or 143 itself; returning
		// here would exit with another code while the temp dirs are still being removed.
		select {}
	}
	if err != nil {
		r.logf(r.Stderr, "corpus: %s\n", err)
		return 2
	}
	return code
}

// handleSignals kills the children and removes the temp dirs on SIGINT and
// SIGTERM, then exits 130 or 143 (the children run in their own process groups,
// so a terminal's Ctrl-C does not reach them). The returned func removes the handler.
func (r *Runner) handleSignals(exit func(int)) func() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-ch:
			r.signaled.Store(true)
			r.KillAll()
			if sig == syscall.SIGINT {
				exit(130)
			} else {
				exit(143)
			}
		case <-done:
		}
	}()
	return func() { signal.Stop(ch); close(done) }
}

// arg returns the value after name in argv, or dflt when the flag is absent.
func arg(argv []string, name, dflt string) string {
	for i, a := range argv {
		if a == name {
			if i+1 < len(argv) {
				return argv[i+1]
			}
			return ""
		}
	}
	return dflt
}

func abs(p string) (string, error) { return filepath.Abs(p) }

func (r *Runner) defaultResult() string { return filepath.Join(r.Root, "tmp/corpus/result.json") }

func (r *Runner) snapshotPath() string { return filepath.Join(r.Root, "spec/corpus-snapshot.json") }

// ---------------------------------------------------------------- run

func (r *Runner) runRepo(repo Repo, outDir string) (*RepoResult, error) {
	started := time.Now()
	deadline := started.Add(time.Duration(repo.Timeout) * time.Second)
	tmp, err := r.makeTmp("fldlint-corpus-" + repo.Name + "-")
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(tmp, "repo")
	out := &RepoResult{Name: repo.Name, Language: repo.Language, URL: repo.URL, SHA: repo.SHA, License: repo.License, Status: "ok"}
	err = r.clone(repo, dir, deadline)
	if err == nil {
		err = r.analyze(repo, dir, tmp, deadline, out)
	}
	if err != nil {
		kind, timeout := classify(err)
		msg := tail(err.Error(), 1500)
		out.Status = "error"
		if timeout {
			out.Status = "timeout"
			msg = fmt.Sprintf("timed out after %ds in: %s", repo.Timeout, err.Error())
		}
		out.ErrorKind, out.Error = &kind, &msg
	}
	var werr error
	if out.patch != "" && outDir != "" && ((out.Build.Post != nil && out.Build.Post.OK != nil && !*out.Build.Post.OK) || r.Env["CORPUS_KEEP_PATCHES"] == "1") {
		if werr = os.MkdirAll(outDir, 0o750); werr == nil {
			werr = os.WriteFile(filepath.Join(outDir, repo.Name+".fix.patch"), []byte(out.patch), 0o600)
		}
	}
	out.patch = ""
	r.removeTmp(tmp)
	ms := time.Since(started).Milliseconds()
	out.DurationMs = &ms
	return out, werr
}

func (r *Runner) analyze(repo Repo, dir, tmp string, deadline time.Time, out *RepoResult) error {
	switch repo.Language {
	case "js":
		return r.analyzeJs(dir, tmp, deadline, out)
	case "go":
		return r.analyzeGo(repo, dir, deadline, out)
	default:
		return r.analyzeJava(dir, deadline, out)
	}
}

func writeResult(outFile string, results map[string]*RepoResult) error {
	if err := os.MkdirAll(filepath.Dir(outFile), 0o750); err != nil {
		return err
	}
	repos := map[string]any{}
	for name, res := range results {
		g, err := toGeneric(res)
		if err != nil {
			return err
		}
		repos[name] = g
	}
	doc := ordered{
		{"schema", 1},
		{"generatedAt", time.Now().UTC().Format("2006-01-02T15:04:05.000Z")},
		{"repos", repos},
	}
	return os.WriteFile(outFile, []byte(stringify(doc)+"\n"), 0o600)
}

func buildWord(b *Build) string {
	switch {
	case b == nil:
		return "-"
	case b.Skipped != "":
		return "skip"
	case b.OK != nil && *b.OK:
		return "ok"
	}
	return "FAIL"
}

// toFixed0 is JavaScript's (x).toFixed(0): halves round up.
func toFixed0(x float64) string { return strconv.FormatFloat(math.Floor(x+0.5), 'f', 0, 64) }

// toFixed1 is JavaScript's (x).toFixed(1): the exactly representable ties (x.25, x.75) round up.
func toFixed1(x float64) string {
	if q := x * 4; q == math.Floor(q) && math.Mod(q, 2) == 1 {
		x = (math.Floor(x*10) + 1) / 10
	}
	return strconv.FormatFloat(x, 'f', 1, 64)
}

func (r *Runner) cmdRun(argv []string) error {
	lang := arg(argv, "--lang", "all")
	var only []string
	for _, n := range strings.Split(arg(argv, "--only", ""), ",") {
		if n != "" {
			only = append(only, n)
		}
	}
	outFile, err := abs(arg(argv, "--out", r.defaultResult()))
	if err != nil {
		return err
	}
	outDir := filepath.Dir(outFile)
	all, err := LoadCorpus(r.Root)
	if err != nil {
		return err
	}
	var repos []Repo
	for _, repo := range all {
		if (lang == "all" || repo.Language == lang) && (len(only) == 0 || contains(only, repo.Name)) {
			repos = append(repos, repo)
		}
	}
	if len(repos) == 0 {
		return errors.New("no repositories selected")
	}
	prep, err := r.makeTmp("fldlint-corpus-prep-")
	if err != nil {
		return err
	}
	defer r.handleSignals(r.exit)()
	defer r.KillAll()
	if r.caches, err = InitCaches(prep); err != nil {
		return err
	}
	results := map[string]*RepoResult{}
	langs := map[string]bool{}
	for _, repo := range repos {
		langs[repo.Language] = true
	}
	// A failed preparation is written as an error result for each repo, so result.json always exists.
	if err := r.prepare(langs, prep); err != nil {
		kind := "tool"
		msg := tail(err.Error(), 1500)
		for _, repo := range repos {
			results[repo.Name] = &RepoResult{Name: repo.Name, Language: repo.Language, URL: repo.URL, SHA: repo.SHA, License: repo.License, Status: "error", ErrorKind: &kind, Error: &msg}
		}
		if werr := writeResult(outFile, results); werr != nil {
			return werr
		}
		return err
	}
	for _, repo := range repos {
		r.logf(r.Stderr, "corpus: %s/%s @ %s ...\n", repo.Language, repo.Name, repo.SHA[:12])
		res, err := r.runRepo(repo, outDir)
		if res != nil {
			results[repo.Name] = res
			if werr := writeResult(outFile, results); werr != nil {
				return werr
			}
			count := "-"
			if res.Counts != nil {
				count = strconv.Itoa(res.Counts.Total)
			}
			errLine := ""
			if res.Error != nil {
				errLine = ", " + strings.SplitN(*res.Error, "\n", 2)[0]
			}
			r.logf(r.Stderr, "corpus:   %s in %ss, findings %s, build pre/post %s/%s%s\n", res.Status, toFixed1(float64(*res.DurationMs)/1000), count, buildWord(res.Build.Pre), buildWord(res.Build.Post), errLine)
		}
		if err != nil {
			return err
		}
	}
	rel, err := filepath.Rel(r.Root, outFile)
	if err != nil {
		rel = outFile
	}
	r.logf(r.Stderr, "corpus: wrote %s\n", rel)
	return nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func (r *Runner) prepare(langs map[string]bool, prep string) error {
	if langs["js"] {
		if err := r.prepareJs(); err != nil {
			return err
		}
	}
	if langs["go"] {
		if err := r.prepareGo(prep); err != nil {
			return err
		}
	}
	if langs["java"] {
		return r.prepareJava()
	}
	return nil
}

// ------------------------------------------------- compare, summary, snapshot

// readDoc reads a result or snapshot; a missing file is (nil, nil).
func readDoc(p string) (*Doc, error) {
	b, err := os.ReadFile(p) //nolint:gosec // G304: the path is a command-line argument by design
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var d Doc
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

func argPath(argv []string, i int, dflt string) (string, error) {
	if i < len(argv) {
		return abs(argv[i])
	}
	return abs(dflt)
}

func (r *Runner) loadPair(argv []string) (result, snapshot *Doc, err error) {
	rp, err := argPath(argv, 0, "tmp/corpus/result.json")
	if err != nil {
		return nil, nil, err
	}
	if result, err = readDoc(rp); err != nil {
		return nil, nil, err
	}
	sp, err := argPath(argv, 1, r.snapshotPath())
	if err != nil {
		return nil, nil, err
	}
	if result != nil {
		snapshot, err = readDoc(sp)
	}
	return result, snapshot, err
}

func (r *Runner) cmdCompare(argv []string) (int, error) {
	result, snapshot, err := r.loadPair(argv)
	if err != nil {
		return 0, err
	}
	if result == nil {
		return 0, errors.New("no result.json to compare")
	}
	v := Compare(result, snapshot)
	for _, w := range v.Warnings {
		r.logf(r.Stdout, "warning: %s\n", w)
	}
	for _, n := range v.Notes {
		r.logf(r.Stdout, "note: %s\n", n)
	}
	for _, f := range v.Failures {
		r.logf(r.Stdout, "FAIL: %s\n", f)
	}
	if len(v.Failures) > 0 {
		r.logf(r.Stdout, "corpus: FAILED (%d)\n", len(v.Failures))
		return 1, nil
	}
	r.logf(r.Stdout, "corpus: ok\n")
	return 0, nil
}

func fmtCounts(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %d", k, m[k]))
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ", ")
}

func (r *Runner) cmdSummary(argv []string) error {
	result, snapshot, err := r.loadPair(argv)
	if err != nil {
		return err
	}
	if result == nil {
		r.logf(r.Stdout, "## fldlint corpus\n\nNo result.json was written.\n")
		return nil
	}
	v := Compare(result, snapshot)
	verdict := "ok"
	if len(v.Failures) > 0 {
		verdict = "FAILED"
	}
	lines := []string{"## fldlint corpus", "", fmt.Sprintf("Verdict: **%s**", verdict), "",
		"| Repo | Lang | Status | Rewrites | Skips | No-fix | Build pre/post | Time |", "|---|---|---|---|---|---|---|---|"}
	for _, name := range result.Repos.Names {
		x := result.Repos.ByName[name]
		c := x.Counts
		if c == nil {
			c = &Counts{}
		}
		ms := 0.0
		if x.DurationMs != nil {
			ms = float64(*x.DurationMs)
		}
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s/%s | %ss |", name, orUndefined(x.Language), orUndefined(x.Status),
			fmtCounts(c.Rewrites), fmtCounts(c.Skips), fmtCounts(c.NoFix), buildWord(x.Build.Pre), buildWord(x.Build.Post), toFixed0(ms/1000)))
	}
	for _, s := range []struct {
		title string
		items []string
	}{{"Failures", v.Failures}, {"Warnings", v.Warnings}, {"Notes", v.Notes}} {
		if len(s.items) > 0 {
			lines = append(lines, "", "### "+s.title, "")
			for _, i := range s.items {
				lines = append(lines, "- "+i)
			}
		}
	}
	r.logf(r.Stdout, "%s\n", strings.Join(lines, "\n"))
	return nil
}

// orUndefined prints a field the input left out the way JavaScript's template literal did.
func orUndefined(s string) string {
	if s == "" {
		return "undefined"
	}
	return s
}

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }

// stripBuild drops the log of a build entry (a missing or null entry is kept as is).
func stripBuild(v any) any {
	m := asMap(v)
	if m == nil {
		return v
	}
	out := map[string]any{}
	for k, x := range m {
		if k != "log" {
			out[k] = x
		}
	}
	return out
}

// cmdSnapshot turns a result into the committed snapshot: it drops the
// volatile fields (times, logs) and refuses a partial or failed run.
func (r *Runner) cmdSnapshot(argv []string) error {
	rp, err := argPath(argv, 0, "tmp/corpus/result.json")
	if err != nil {
		return err
	}
	b, err := os.ReadFile(rp) //nolint:gosec // G304: the path is a command-line argument by design
	if err != nil {
		return err
	}
	g, err := decodeGeneric(b)
	if err != nil {
		return err
	}
	repos := asMap(asMap(g)["repos"])
	all, err := LoadCorpus(r.Root)
	if err != nil {
		return err
	}
	var bad []string
	for _, c := range all {
		if asMap(repos[c.Name])["status"] != "ok" {
			bad = append(bad, c.Name)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("cannot snapshot: not every repo ran ok (%s)", strings.Join(bad, ", "))
	}
	snap := map[string]any{}
	for _, c := range all {
		entry := map[string]any{}
		for k, v := range asMap(repos[c.Name]) {
			switch k {
			case "durationMs", "error", "errorKind", "deps":
			default:
				entry[k] = v
			}
		}
		build := map[string]any{}
		src := asMap(asMap(repos[c.Name])["build"])
		for _, k := range []string{"pre", "post"} {
			if v, ok := src[k]; ok {
				build[k] = stripBuild(v)
			}
		}
		entry["build"] = build
		snap[c.Name] = entry
	}
	out, err := argPath(argv, 1, r.snapshotPath())
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, []byte(stringify(map[string]any{"schema": json.Number("1"), "repos": snap})+"\n"), 0o600); err != nil {
		return err
	}
	rel, err := filepath.Rel(r.Root, out)
	if err != nil {
		rel = out
	}
	r.logf(r.Stdout, "corpus: wrote %s\n", rel)
	return nil
}
