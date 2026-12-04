package automerge

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Sources are the files the workflow's pins are tied to.
type Sources struct {
	// CI is .github/workflows/ci.yml (checkout, setup-task and Task).
	CI string
	// ReleaseNpm is .github/workflows/release-npm.yml (upload and download artifact).
	ReleaseNpm string
	// ToolsGoMod is tools/go.mod (the Go version the build job installs).
	ToolsGoMod string
}

// Pin is a `uses: owner/repo@<sha> # <version>` line of the workflow.
type Pin struct {
	Action, SHA, Version string
}

// Facts are the values Canonical replaces by placeholders.
type Facts struct {
	Pins []Pin
	// TaskVersion is the version setup-task installs; TaskHashVersion the one the
	// hash step's comment names.
	TaskVersion, TaskHashVersion string
	TaskSHA256                   string
	// GoVersion is the version the Go step's comment names, GoArchiveVersion the
	// one in the archive URL, GoSHA256 the recorded sha256 of that archive.
	GoVersion, GoArchiveVersion string
	GoSHA256                    string
}

var (
	pinRe       = regexp.MustCompile(`^([A-Za-z0-9._-]+/[A-Za-z0-9._/-]+)@([0-9a-f]{40})$`)
	versionRe   = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	taskVerRe   = regexp.MustCompile(`^(\s*)# Task (\S+) linux_amd64 binary \(task_linux_amd64\.tar\.gz\)$`)
	taskHashRe  = regexp.MustCompile(`^(\s*)echo "([0-9a-f]{64})  \$\(command -v task\)" \| sha256sum -c -$`)
	goVerRe     = regexp.MustCompile(`^(\s*)# Go (\S+) linux_amd64 \(sha256 as published at https://go\.dev/dl/\)$`)
	goURLRe     = regexp.MustCompile(`^(\s*)curl -fsSLo "\$RUNNER_TEMP/go\.tgz" https://go\.dev/dl/go(\S+)\.linux-amd64\.tar\.gz$`)
	goHashRe    = regexp.MustCompile(`^(\s*)echo "([0-9a-f]{64})  \$RUNNER_TEMP/go\.tgz" \| sha256sum -c -$`)
	commentSHAs = regexp.MustCompile(`^v\d+(\.\d+)*$`)
)

// Canonical returns the workflow text in the form the expected text is written
// in, and the values it replaced.
func Canonical(text string) (string, Facts, error) {
	lines, err := Read(text)
	if err != nil {
		return "", Facts{}, err
	}
	var f Facts
	var errs []error
	for i := range lines {
		l := &lines[i]
		switch {
		case l.Key == "uses" && l.Value != "":
			m := pinRe.FindStringSubmatch(l.Value)
			if m == nil || !commentSHAs.MatchString(l.Comment) {
				errs = append(errs, fmt.Errorf("line %d: uses is not `owner/repo@<40 hex> # vX.Y.Z`: %s # %s", l.Num, l.Value, l.Comment))
				continue
			}
			f.Pins = append(f.Pins, Pin{Action: m[1], SHA: m[2], Version: l.Comment})
			l.Value = m[1] + "@<sha>"
		case l.Key == "version" && versionRe.MatchString(l.Value):
			f.TaskVersion = l.Value
			l.Value = "<task-version>"
		}
		for j, b := range l.Block {
			switch {
			case taskVerRe.MatchString(b):
				m := taskVerRe.FindStringSubmatch(b)
				f.TaskHashVersion = m[2]
				l.Block[j] = m[1] + "# Task <task-version> linux_amd64 binary (task_linux_amd64.tar.gz)"
			case taskHashRe.MatchString(b):
				m := taskHashRe.FindStringSubmatch(b)
				f.TaskSHA256 = m[2]
				l.Block[j] = m[1] + `echo "<task-sha256>  $(command -v task)" | sha256sum -c -`
			case goVerRe.MatchString(b):
				m := goVerRe.FindStringSubmatch(b)
				f.GoVersion = m[2]
				l.Block[j] = m[1] + "# Go <go-version> linux_amd64 (sha256 as published at https://go.dev/dl/)"
			case goURLRe.MatchString(b):
				m := goURLRe.FindStringSubmatch(b)
				f.GoArchiveVersion = m[2]
				l.Block[j] = m[1] + `curl -fsSLo "$RUNNER_TEMP/go.tgz" https://go.dev/dl/go<go-version>.linux-amd64.tar.gz`
			case goHashRe.MatchString(b):
				m := goHashRe.FindStringSubmatch(b)
				f.GoSHA256 = m[2]
				l.Block[j] = m[1] + `echo "<go-sha256>  $RUNNER_TEMP/go.tgz" | sha256sum -c -`
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return "", Facts{}, err
	}
	return Render(lines), f, nil
}

// jobs returns the lines of each job, by name, in file order.
func jobs(lines []Line) (names []string, byName map[string][]Line) {
	byName = map[string][]Line{}
	in, cur := false, ""
	for _, l := range lines {
		switch {
		case l.Indent == 0 && !l.Dash:
			in = l.Key == "jobs"
			cur = ""
		case in && l.Indent == 2 && !l.Dash:
			cur = l.Key
			names = append(names, cur)
		case in && cur != "":
			byName[cur] = append(byName[cur], l)
		}
	}
	return names, byName
}

// stepNames returns the names of a job's steps, in order.
func stepNames(job []Line) []string {
	var names []string
	for _, l := range job {
		if l.Indent == 6 && l.Dash && l.Key == "name" {
			names = append(names, l.Value)
		}
	}
	return names
}

// stepWith returns the `with:` map of the named step.
func stepWith(job []Line, step string) map[string]string {
	with := map[string]string{}
	in, inWith := false, false
	for _, l := range job {
		if l.Indent == 6 && l.Dash {
			in, inWith = l.Key == "name" && l.Value == step, false
			continue
		}
		if !in {
			continue
		}
		switch {
		case l.Indent == 8:
			inWith = l.Key == "with"
		case l.Indent == 10 && inWith:
			with[l.Key] = l.Value
		}
	}
	return with
}

const (
	buildJob   = "build-verifier"
	mergeJob   = "auto-merge"
	disarmJob  = "disarm"
	stepHashes = "Check the verifiers against the build job's hashes"
	stepFiles  = "Check that the pull request leaves this workflow alone"
)

// The ordered step names of the two jobs. Any added, removed or reordered step
// fails here, and its content fails the expected text below.
var (
	buildSteps = []string{
		"Check out the verifier sources",
		"Install Task",
		"Verify the Task binary",
		"Install Go from go.dev",
		"Build the verifiers",
		"Hash the verifiers",
		"Upload the verifiers",
	}
	mergeSteps = []string{
		stepFiles,
		"Fetch Dependabot metadata",
		"Decide eligibility",
		"Download the verifiers",
		stepHashes,
		"Verify every commit is a verified Dependabot commit",
		"Verify action pins match upstream tags",
		"Enable squash auto-merge",
		"Disable auto-merge when ineligible or failed",
	}
)

// tokenMarks must not appear anywhere in the build job: it holds no token and
// no secret.
var tokenMarks = []string{"secrets.", "GITHUB_TOKEN", "GH_TOKEN", "github.token", "repo-token", "github-token", "token:"}

// Check verifies the workflow text against the whitelist and the sources its
// pins are tied to. It returns every deviation it finds.
func Check(workflow string, src Sources) error {
	canon, facts, err := Canonical(workflow)
	if err != nil {
		return err
	}
	lines, err := Read(workflow)
	if err != nil {
		return err
	}
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	names, byName := jobs(lines)
	if got, want := strings.Join(names, ","), strings.Join([]string{buildJob, mergeJob, disarmJob}, ","); got != want {
		add("jobs are %q, want %q", got, want)
	}
	checkBuild(byName[buildJob], add)
	checkMerge(byName[mergeJob], add)
	checkPins(facts, src, byName, add)

	if diff := firstDifference(canon, strings.TrimPrefix(expected, "\n")); diff != "" {
		add("the workflow does not match the expected text (comments aside): %s", diff)
	}
	return errors.Join(errs...)
}

func checkBuild(job []Line, add func(string, ...any)) {
	for _, l := range job {
		text := l.Key + ": " + l.Value + "\n" + strings.Join(l.Block, "\n")
		for _, mark := range tokenMarks {
			if strings.Contains(text, mark) {
				add("build-verifier line %d mentions %q: the build job holds no token and no secret", l.Num, mark)
			}
		}
		if l.Indent == 4 && l.Key == "defaults" {
			add("build-verifier has defaults (line %d)", l.Num)
		}
	}
	if got := jobPermissions(job); got != "contents: read" {
		add("build-verifier permissions are %q, want exactly %q", got, "contents: read")
	}
	if got := stepNames(job); strings.Join(got, "|") != strings.Join(buildSteps, "|") {
		add("build-verifier steps are %q, want %q", got, buildSteps)
	}
	// Both toolchain checks sit right before the build, after every
	// third-party step, so nothing can swap a tool after it was checked.
	checkOrder(stepNames(job), []string{"Install Task", "Verify the Task binary", "Install Go from go.dev", "Build the verifiers", "Hash the verifiers", "Upload the verifiers"}, add)
}

func checkMerge(job []Line, add func(string, ...any)) {
	var needs string
	for _, l := range job {
		if l.Indent == 4 && l.Key == "needs" {
			needs = l.Value
		}
		if l.Indent == 4 && l.Key == "defaults" {
			add("auto-merge has defaults (line %d)", l.Num)
		}
	}
	if needs != buildJob {
		add("auto-merge needs %q, want %q", needs, buildJob)
	}
	if got := jobPermissions(job); got != "contents: write, pull-requests: write" {
		add("auto-merge permissions are %q", got)
	}
	got := stepNames(job)
	if strings.Join(got, "|") != strings.Join(mergeSteps, "|") {
		add("auto-merge steps are %q, want %q", got, mergeSteps)
	}
	// The file-list step comes first; the hash check comes after the download
	// and before every step that runs a verifier or arms auto-merge.
	checkOrder(got, []string{stepFiles, "Fetch Dependabot metadata", "Download the verifiers", stepHashes, "Verify every commit is a verified Dependabot commit", "Verify action pins match upstream tags", "Enable squash auto-merge"}, add)
}

// checkOrder reports every pair of consecutive names of order that is missing
// from names or out of order.
func checkOrder(names, order []string, add func(string, ...any)) {
	index := map[string]int{}
	for i, n := range names {
		index[n] = i
	}
	for i := 1; i < len(order); i++ {
		a, aok := index[order[i-1]]
		b, bok := index[order[i]]
		if !aok || !bok || a >= b {
			add("step %q must come before step %q", order[i-1], order[i])
		}
	}
}

// jobPermissions renders the entries of a job's `permissions:` map.
func jobPermissions(job []Line) string {
	var entries []string
	in := false
	for _, l := range job {
		switch {
		case l.Indent == 4:
			in = l.Key == "permissions"
			if in && l.Value != "" {
				entries = append(entries, l.Value)
			}
		case in && l.Indent == 6:
			entries = append(entries, l.Key+": "+l.Value)
		}
	}
	return strings.Join(entries, ", ")
}

// Pins are tied to the workflows that already pin the same actions, and the
// Task and Go hashes to the versions they name.
func checkPins(f Facts, src Sources, byName map[string][]Line, add func(string, ...any)) {
	pinned := func(text, action string) string {
		re := regexp.MustCompile(`uses: (` + regexp.QuoteMeta(action) + `@[0-9a-f]{40} # v[0-9.]+)\s*$`)
		if m := re.FindStringSubmatch(text); m != nil {
			return m[1]
		}
		return ""
	}
	seen := map[string]bool{}
	for _, p := range f.Pins {
		seen[p.Action] = true
		var ref string
		switch p.Action {
		case "actions/checkout", "arduino/setup-task":
			ref = lineWith(src.CI, p.Action)
		case "actions/upload-artifact", "actions/download-artifact":
			ref = lineWith(src.ReleaseNpm, p.Action)
		case "dependabot/fetch-metadata":
			continue
		default:
			add("the workflow uses an unexpected action: %s", p.Action)
			continue
		}
		if want, got := pinned(ref, p.Action), fmt.Sprintf("%s@%s # %s", p.Action, p.SHA, p.Version); want != got {
			add("%s is pinned as %q, but the workflow it is tied to has %q", p.Action, got, want)
		}
	}
	for _, a := range []string{"actions/checkout", "arduino/setup-task", "actions/upload-artifact", "actions/download-artifact", "dependabot/fetch-metadata"} {
		if !seen[a] {
			add("the workflow does not use %s", a)
		}
	}
	if m := regexp.MustCompile(`(?m)^ *version: (\d+\.\d+\.\d+)\n *repo-token:`).FindStringSubmatch(src.CI); m == nil {
		add("ci.yml has no setup-task version to compare with")
	} else if m[1] != f.TaskVersion {
		add("setup-task installs Task %q, ci.yml installs %q", f.TaskVersion, m[1])
	}
	if f.TaskHashVersion != f.TaskVersion {
		add("the Task hash comment names Task %q, but %q is installed", f.TaskHashVersion, f.TaskVersion)
	}
	if f.GoVersion == "" || f.GoVersion != f.GoArchiveVersion {
		add("the Go step names Go %q in its comment and %q in its URL", f.GoVersion, f.GoArchiveVersion)
	}
	if want := goModVersion(src.ToolsGoMod); want == "" || want != f.GoVersion {
		add("the Go toolchain hash is for Go %q, tools/go.mod needs %q", f.GoVersion, want)
	}
	if !versionRe.MatchString(f.GoVersion) || !versionRe.MatchString(f.TaskVersion) {
		add("versions must be exact X.Y.Z (Go %q, Task %q)", f.GoVersion, f.TaskVersion)
	}
	up := stepWith(byName[buildJob], "Upload the verifiers")["name"]
	down := stepWith(byName[mergeJob], "Download the verifiers")["name"]
	if up == "" || up != down {
		add("the artifact is uploaded as %q and downloaded as %q", up, down)
	}
}

var (
	blockStartRe = regexp.MustCompile(`^( *)(?:- )?[A-Za-z_][A-Za-z0-9_-]*: [|>][-+]?\s*(?:#.*)?$`)
	usesLineRe   = regexp.MustCompile(`^ *(?:- )?uses: (\S+)`)
)

// lineWith returns the first line of a workflow that is a real `uses:` entry
// for the action: not a comment, and not inside a block scalar (a `run: |`
// script, say).
func lineWith(text, action string) string {
	block := -1 // indent of the key that opened the block scalar being skipped
	for _, l := range strings.Split(text, "\n") {
		indent := len(l) - len(strings.TrimLeft(l, " "))
		if block >= 0 {
			if strings.TrimSpace(l) == "" || indent > block {
				continue
			}
			block = -1
		}
		if m := blockStartRe.FindStringSubmatch(l); m != nil {
			block = len(m[1])
			if strings.HasPrefix(strings.TrimLeft(l, " "), "- ") {
				block += 2
			}
			continue
		}
		if m := usesLineRe.FindStringSubmatch(l); m != nil && strings.HasPrefix(m[1], action+"@") {
			return l
		}
	}
	return ""
}

// goModVersion is the Go version a go.mod asks for: the toolchain
// directive when there is one, else the go directive.
func goModVersion(gomod string) string {
	if m := regexp.MustCompile(`(?m)^toolchain go(\d+\.\d+\.\d+)\s*$`).FindStringSubmatch(gomod); m != nil {
		return m[1]
	}
	if m := regexp.MustCompile(`(?m)^go (\d+\.\d+\.\d+)\s*$`).FindStringSubmatch(gomod); m != nil {
		return m[1]
	}
	return ""
}

// firstDifference describes where two texts first differ, or "" when equal.
func firstDifference(got, want string) string {
	if got == want {
		return ""
	}
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var a, b string
		if i < len(g) {
			a = g[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b || i >= len(g) || i >= len(w) {
			return fmt.Sprintf("line %d of the canonical text is %q, want %q", i+1, a, b)
		}
	}
	return "texts differ"
}
