package corpus

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const mavenPlugin = "org.openrewrite.maven:rewrite-maven-plugin:6.46.1"

// recipesAll is Find only: run together with Migrate (as java/smoke does) it sees the already rewritten
// tree and exports no rows for the rewritable calls, so the report pass is a separate, Find-only dryRun.
const (
	recipesAll = "io.github.jh125486.fldlint.FindLaunchDarklyUsage"
	recipeFix  = "io.github.jh125486.fldlint.MigrateLaunchDarklyToOpenFeature"
)

var (
	networkRe     = regexp.MustCompile(`Could not (resolve|transfer)|Connection (refused|reset|timed out)|UnknownHostException|Non-resolvable|Failed to read artifact descriptor`)
	ldUsageHeader = []string{"sourcePath", "line", "col", "ruleId", "skip", "noFix", "message", "fingerprint"}
)

func (r *Runner) prepareJava() error {
	javaDir := filepath.Join(r.Root, "java")
	mvnw := filepath.Join(javaDir, "mvnw")
	// The recipes (and everything Maven fetches for them) go into the per-run local repo that the
	// third-party builds also use, so no persisted ~/.m2 is touched by third-party code.
	repo := "-Dmaven.repo.local=" + r.caches.M2
	o := shOpts{cwd: javaDir, trusted: true}
	x := r.sh(mvnw, []string{"-B", "-q", "-DskipTests", repo, "install"}, o)
	if !x.exitIs(0) {
		return fmt.Errorf("installing the recipes failed: %s", tail2000(or(x.Stderr, x.Stdout)))
	}
	// Resolve the rewrite plugin (and its dependencies) now, with trusted settings, so a later
	// "could not resolve" in a third-party run can only be the network or the repo.
	x = r.sh(mvnw, []string{"-B", "-q", repo, mavenPlugin + ":help"}, o)
	if !x.exitIs(0) {
		return fmt.Errorf("resolving the rewrite plugin failed: %s", tail2000(or(x.Stderr, x.Stdout)))
	}
	x = r.sh(mvnw, []string{"-q", "-B", repo, "org.apache.maven.plugins:maven-help-plugin:3.6.0:evaluate", "-Dexpression=project.version", "-DforceStdout"}, o)
	if !x.exitIs(0) {
		return fmt.Errorf("reading the recipe version failed: %s", tail2000(x.Stderr))
	}
	r.javaVersion = strings.TrimSpace(x.Stdout)
	r.javaCoords = "io.github.jh125486:fldlint-rewrite:" + r.javaVersion
	return nil
}

// parseCsv is a minimal RFC 4180 reader: quoted fields, doubled quotes, embedded newlines.
func parseCsv(text string) [][]string {
	var rows [][]string
	var row []string
	var f strings.Builder
	q := false
	rs := []rune(text)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case q:
			switch {
			case c == '"' && i+1 < len(rs) && rs[i+1] == '"':
				f.WriteRune('"')
				i++
			case c == '"':
				q = false
			default:
				f.WriteRune(c)
			}
		case c == '"':
			q = true
		case c == ',':
			row = append(row, f.String())
			f.Reset()
		case c == '\n' || c == '\r':
			if c == '\r' && i+1 < len(rs) && rs[i+1] == '\n' {
				i++
			}
			row = append(row, f.String())
			f.Reset()
			if len(row) > 1 || row[0] != "" {
				rows = append(rows, row)
			}
			row = nil
		default:
			f.WriteRune(c)
		}
	}
	if f.Len() > 0 || len(row) > 0 {
		row = append(row, f.String())
		rows = append(rows, row)
	}
	return rows
}

// findFiles lists regular files whose name ends with name, never following
// symlinks: a cloned repo could plant one where a result file is expected.
func findFiles(dir, name string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var acc []string
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		st, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		switch {
		case st.Mode()&os.ModeSymlink != 0:
		case st.IsDir():
			sub, err := findFiles(p, name)
			if err != nil {
				return nil, err
			}
			acc = append(acc, sub...)
		case st.Mode().IsRegular() && strings.HasSuffix(e.Name(), name) && st.Size() < 32*1024*1024:
			acc = append(acc, p)
		}
	}
	return acc, nil
}

// field is a CSV cell the way JavaScript indexing saw it: a missing cell prints as "undefined".
func field(row []string, i int) string {
	if i < len(row) {
		return row[i]
	}
	return "undefined"
}

func notComment(rows [][]string) [][]string {
	var out [][]string
	for _, r := range rows {
		if !strings.HasPrefix(r[0], "#") { // OpenRewrite prefixes the CSV with `# @name ...` comment lines
			out = append(out, r)
		}
	}
	return out
}

func readCsv(path string) ([][]string, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: a regular file found by findFiles under the temp clone
	if err != nil {
		return nil, err
	}
	return notComment(parseCsv(string(b))), nil
}

func (r *Runner) analyzeJava(dir string, deadline time.Time, out *RepoResult) error {
	mvnw := filepath.Join(r.Root, "java", "mvnw")
	if !exists(filepath.Join(dir, "pom.xml")) {
		return &StepError{"no pom.xml at the repository root", "infra"}
	}
	// Per-run local repository and an empty settings.xml: the user's real settings (server credentials,
	// mirrors) never reach a third-party pom.
	base := []string{"-B", "-Dmaven.repo.local=" + r.caches.M2, "-s", r.caches.Settings, "-gs", r.caches.Settings}
	common := append(append([]string{}, base...), "-Drewrite.recipeArtifactCoordinates="+r.javaCoords, "-Dfldlint.version="+r.javaVersion)
	o := shOpts{cwd: dir, deadline: deadline}
	compile := func() *Build {
		return buildResult(r.sh(mvnw, append(append([]string{}, base...), "-q", "compile"), o), "mvn -q compile")
	}
	out.Build.Pre = compile()
	kind := "tool"
	if !*out.Build.Pre.OK {
		kind = "infra"
	}
	kindOf := func(x result) string {
		if networkRe.MatchString(x.Stderr + x.Stdout) {
			return "infra"
		}
		return kind
	}
	// A committed target/rewrite must not be mistaken for this run's output.
	if err := os.RemoveAll(filepath.Join(dir, "target", "rewrite")); err != nil {
		return err
	}
	dry := r.sh(mvnw, append(append([]string{}, common...), mavenPlugin+":dryRun", "-Drewrite.activeRecipes="+recipesAll, "-Drewrite.exportDatatables=true"), o)
	if _, err := must(dry, "rewrite:dryRun", kindOf(dry)); err != nil {
		return err
	}
	counts := NewCounts()
	// A successful dry run always exports the datatables directory (RecipeRunStats, even with zero
	// findings); without it the export silently broke. No LaunchDarklyUsage table means no findings.
	tables := filepath.Join(dir, "target", "rewrite", "datatables")
	if !exists(tables) {
		return &StepError{"dryRun succeeded but exported no datatables directory", kind}
	}
	seen := map[string]bool{}
	usage, err := findFiles(tables, "LaunchDarklyUsage.csv")
	if err != nil {
		return err
	}
	for _, csv := range usage {
		rows, err := readCsv(csv)
		if err != nil {
			return err
		}
		if len(rows) == 0 || strings.Join(rows[0], ",") != strings.Join(ldUsageHeader, ",") {
			return &StepError{"unexpected LaunchDarklyUsage data table header", "tool"}
		}
		for _, row := range rows[1:] {
			key := field(row, 0) + ":" + field(row, 1) + ":" + field(row, 2) + ":" + field(row, 7)
			if seen[key] {
				continue
			}
			seen[key] = true
			skip, noFix := "", ""
			if len(row) > 4 {
				skip = row[4]
			}
			if len(row) > 5 {
				noFix = row[5]
			}
			counts.addFinding(field(row, 3), skip, noFix)
		}
	}
	// Files OpenRewrite could not parse are analysis errors (the calls in them were never seen).
	errs, err := findFiles(tables, "SourcesFileErrors.csv")
	if err != nil {
		return err
	}
	for _, csv := range errs {
		rows, err := readCsv(csv)
		if err != nil {
			return err
		}
		for i := 1; i < len(rows); i++ {
			counts.bumpAnalysisError("sources-file-error")
		}
	}
	out.Counts = counts
	run := r.sh(mvnw, append(append([]string{}, common...), mavenPlugin+":run", "-Drewrite.activeRecipes="+recipeFix), o)
	if _, err := must(run, "rewrite:run", kindOf(run)); err != nil {
		return err
	}
	return r.afterFix(dir, deadline, out, compile)
}
