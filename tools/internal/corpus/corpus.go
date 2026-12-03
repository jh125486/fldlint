package corpus

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Langs are the corpus languages in run order.
var Langs = []string{"js", "go", "java"}

// Repo is one validated entry of spec/corpus.json.
type Repo struct {
	Name, URL, SHA, Language, License, Note string
	Timeout, Depth                          int
	// Env is extra environment for the Go steps (the self-test sets GOPROXY=off).
	Env map[string]string
}

var (
	nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	shaRe  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	urlRe  = regexp.MustCompile(`^https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

// jsText renders a value the way a JavaScript template literal would.
func jsText(v any) string {
	if v == nil {
		return "undefined"
	}
	return fmt.Sprint(v)
}

// LoadCorpus reads and validates spec/corpus.json under root. It is the only
// source of names, URLs and SHAs, so everything is checked here.
func LoadCorpus(root string) ([]Repo, error) {
	b, err := os.ReadFile(filepath.Join(root, "spec/corpus.json")) //nolint:gosec // G304: fixed path under the repository root
	if err != nil {
		return nil, err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	var repos []Repo
	seen := map[string]bool{}
	isInt := func(v any, limit float64) bool {
		f, ok := v.(float64)
		return ok && f == math.Trunc(f) && f > 0 && f <= limit
	}
	for _, lang := range Langs {
		var entries []map[string]any
		if raw, ok := doc[lang]; ok {
			if err := json.Unmarshal(raw, &entries); err != nil {
				return nil, fmt.Errorf("corpus.json: %s: %w", lang, err)
			}
		}
		for _, r := range entries {
			for _, k := range []string{"name", "url", "sha", "language", "license", "note"} {
				if s, ok := r[k].(string); !ok || s == "" {
					return nil, fmt.Errorf("corpus.json: %s/%s: %s must be a non-empty string", lang, jsText(r["name"]), k)
				}
			}
			s := func(k string) string { return r[k].(string) }
			name := s("name")
			if !nameRe.MatchString(name) {
				q, _ := json.Marshal(name)
				return nil, fmt.Errorf("corpus.json: bad name %s", q)
			}
			if s("language") != lang {
				return nil, fmt.Errorf("corpus.json: %s: language %s under %s", name, s("language"), lang)
			}
			if !shaRe.MatchString(s("sha")) {
				return nil, fmt.Errorf("corpus.json: %s: sha must be 40 hex chars", name)
			}
			if u := s("url"); !urlRe.MatchString(u) || strings.HasSuffix(u, "/.") || strings.Contains(u, "/..") {
				return nil, fmt.Errorf("corpus.json: %s: url must be https://github.com/<owner>/<repo>", name)
			}
			if !isInt(r["timeout"], 7200) {
				return nil, fmt.Errorf("corpus.json: %s: timeout must be 1..7200 seconds", name)
			}
			if !isInt(r["depth"], 50) {
				return nil, fmt.Errorf("corpus.json: %s: depth must be 1..50", name)
			}
			if seen[name] {
				return nil, fmt.Errorf("corpus.json: duplicate name %s", name)
			}
			seen[name] = true
			repo := Repo{
				Name: name, URL: s("url"), SHA: s("sha"), Language: lang, License: s("license"), Note: s("note"),
				Timeout: int(r["timeout"].(float64)), Depth: int(r["depth"].(float64)),
			}
			if env, ok := r["env"].(map[string]any); ok {
				repo.Env = map[string]string{}
				for k, v := range env {
					repo.Env[k] = jsText(v)
				}
			}
			repos = append(repos, repo)
		}
	}
	return repos, nil
}

var (
	skipRe  = regexp.MustCompile(`\[skip: ([a-z-]+)\]`)
	noFixRe = regexp.MustCompile(`\[no-fix: ([a-z-]+)\]`)
)

func bump(m map[string]int, k string) { m[k]++ }

// addFinding counts one finding: a rewrite is neither skipped nor withheld.
func (c *Counts) addFinding(rule, skip, noFix string) {
	c.Total++
	switch {
	case skip != "":
		bump(c.Skips, skip)
	case noFix != "":
		bump(c.NoFix, rule+":"+noFix)
	default:
		bump(c.Rewrites, rule)
	}
}

func (c *Counts) addFromMessage(rule, message string) {
	var skip, noFix string
	if m := skipRe.FindStringSubmatch(message); m != nil {
		skip = m[1]
	}
	if m := noFixRe.FindStringSubmatch(message); m != nil {
		noFix = m[1]
	}
	c.addFinding(rule, skip, noFix)
}

func (c *Counts) bumpAnalysisError(k string) {
	if c.AnalysisErrors == nil {
		c.AnalysisErrors = map[string]int{}
	}
	bump(c.AnalysisErrors, k)
}

func (c *Counts) bumpParseError(k string) {
	if c.ParseErrors == nil {
		c.ParseErrors = map[string]int{}
	}
	bump(c.ParseErrors, k)
}
