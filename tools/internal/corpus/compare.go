// Package corpus is the real-repo corpus runner: it clones the pinned public
// repositories of spec/corpus.json, runs the fldlint tools over them in report
// mode, applies the fixes in a temp copy, builds, and compares the outcome with
// the committed snapshot. `task corpus` and friends run it; read
// scripts/corpus/README.md for the contract.
package corpus

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
)

// Sum adds up the values of a count map (a nil map sums to 0).
func Sum(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

// Build is the outcome of one build step: either a verdict (Cmd, OK, Exit,
// Log) or a skip reason. Exit is nil (JSON null) when the process was killed
// by a signal or by the deadline.
type Build struct {
	Cmd      string `json:"cmd,omitempty"`
	OK       *bool  `json:"ok,omitempty"`
	TimedOut bool   `json:"timedOut,omitempty"`
	Exit     *int   `json:"exit"`
	Log      string `json:"log,omitempty"`
	Skipped  string `json:"skipped,omitempty"`
}

// MarshalJSON writes a skip as {"skipped": why} and a verdict with the
// fields the Node runner wrote (cmd, ok, timedOut when set, exit, log when set).
func (b Build) MarshalJSON() ([]byte, error) {
	if b.Skipped != "" {
		return json.Marshal(struct {
			Skipped string `json:"skipped"`
		}{b.Skipped})
	}
	type plain Build
	return json.Marshal(plain(b))
}

// BuildPair holds the build checks before and after the fix.
type BuildPair struct {
	Pre  *Build `json:"pre,omitempty"`
	Post *Build `json:"post,omitempty"`
}

// Deps is the outcome of the dependency installation (npm install).
type Deps struct {
	OK  *bool  `json:"ok,omitempty"`
	Log string `json:"log,omitempty"`
}

// Counts are the findings of one repository. ParseErrors and AnalysisErrors
// stay nil unless something was counted: a present (even empty) map is truthy
// to the comparison, as in the Node runner.
type Counts struct {
	Total          int            `json:"total"`
	Rewrites       map[string]int `json:"rewrites"`
	Skips          map[string]int `json:"skips"`
	NoFix          map[string]int `json:"noFix"`
	ParseErrors    map[string]int `json:"parseErrors,omitempty"`
	AnalysisErrors map[string]int `json:"analysisErrors,omitempty"`
}

// NewCounts returns zero counts with non-nil maps.
func NewCounts() *Counts {
	return &Counts{Rewrites: map[string]int{}, Skips: map[string]int{}, NoFix: map[string]int{}}
}

// RepoResult is one repository's entry of result.json and of the snapshot.
type RepoResult struct {
	Name       string    `json:"name,omitempty"`
	Language   string    `json:"language,omitempty"`
	URL        string    `json:"url,omitempty"`
	SHA        string    `json:"sha"`
	License    string    `json:"license,omitempty"`
	Status     string    `json:"status"`
	ErrorKind  *string   `json:"errorKind,omitempty"`
	Error      *string   `json:"error,omitempty"`
	Deps       *Deps     `json:"deps,omitempty"`
	Tidied     bool      `json:"tidied,omitempty"`
	Counts     *Counts   `json:"counts,omitempty"`
	FixedFiles *int      `json:"fixedFiles,omitempty"`
	Build      BuildPair `json:"build"`
	DurationMs *int64    `json:"durationMs,omitempty"`
	patch      string    // the fix diff; never serialized
}

// RepoSet is the "repos" object of a result or snapshot, keeping the key order
// of the file (JavaScript iterates objects in insertion order).
type RepoSet struct {
	Names  []string
	ByName map[string]*RepoResult
}

// Add inserts or replaces an entry; the first insertion fixes the order.
func (s *RepoSet) Add(name string, r *RepoResult) {
	if s.ByName == nil {
		s.ByName = map[string]*RepoResult{}
	}
	if _, ok := s.ByName[name]; !ok {
		s.Names = append(s.Names, name)
	}
	s.ByName[name] = r
}

// Get returns the entry or nil.
func (s *RepoSet) Get(name string) *RepoResult {
	if s == nil {
		return nil
	}
	return s.ByName[name]
}

// UnmarshalJSON reads an object, remembering the key order.
func (s *RepoSet) UnmarshalJSON(b []byte) error {
	*s = RepoSet{}
	dec := json.NewDecoder(bytes.NewReader(b))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		return nil
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return fmt.Errorf("repos must be an object")
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return err
		}
		var r *RepoResult
		if err := dec.Decode(&r); err != nil {
			return err
		}
		if r == nil {
			r = &RepoResult{}
		}
		s.Add(k.(string), r)
	}
	return nil
}

// Doc is a result.json or snapshot document.
type Doc struct {
	Schema      int     `json:"schema"`
	GeneratedAt string  `json:"generatedAt,omitempty"`
	Repos       RepoSet `json:"repos"`
}

// Verdict is what Compare found: failures make the run fail, warnings and
// notes do not.
type Verdict struct {
	Failures []string
	Warnings []string
	Notes    []string
}

func str(p *string) string {
	if p == nil {
		return "undefined"
	}
	return *p
}

func prefix12(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func okIs(b *Build, want bool) bool { return b != nil && b.OK != nil && *b.OK == want }

func sortedUnion(a, b map[string]int) []string {
	seen := map[string]bool{}
	var keys []string
	for _, m := range []map[string]int{a, b} {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	sort.Strings(keys)
	return keys
}

// Compare applies the pass/fail rules documented in scripts/corpus/README.md
// ("Pass / fail") to a run's result and the committed snapshot (nil allowed).
func Compare(result, snapshot *Doc) Verdict {
	var v Verdict
	fail := func(f string, a ...any) { v.Failures = append(v.Failures, fmt.Sprintf(f, a...)) }
	warn := func(f string, a ...any) { v.Warnings = append(v.Warnings, fmt.Sprintf(f, a...)) }
	note := func(f string, a ...any) { v.Notes = append(v.Notes, fmt.Sprintf(f, a...)) }

	var repos RepoSet
	if result != nil {
		repos = result.Repos
	}
	anyOK := false
	for _, n := range repos.Names {
		if repos.ByName[n].Status == "ok" {
			anyOK = true
		}
	}
	if len(repos.Names) == 0 {
		fail("the result has no repositories")
	} else if !anyOK {
		fail("no repository ran ok (nothing was verified)")
	}

	for _, name := range repos.Names {
		r := repos.ByName[name]
		var s *RepoResult
		if snapshot != nil {
			s = snapshot.Repos.Get(name)
		}
		if r.Status != "ok" {
			// "tool" errors are fldlint (or this runner) misbehaving and fail; "infra" errors (clone, fetch,
			// dependencies, timeouts) are the network or the third-party repo and only warn.
			// An unknown or missing kind is treated as a tool error: only a known infra kind may warn.
			kind := "tool"
			switch {
			case r.ErrorKind != nil:
				kind = *r.ErrorKind
			case r.Status == "timeout":
				kind = "infra"
			}
			if kind == "infra" {
				warn("%s: %s (%s): %s", name, r.Status, kind, str(r.Error))
			} else {
				fail("%s: %s (%s): %s", name, r.Status, kind, str(r.Error))
			}
			continue
		}
		pre, post := r.Build.Pre, r.Build.Post
		counts := r.Counts
		if counts == nil {
			counts = NewCounts()
		}
		fixed := 0
		if r.FixedFiles != nil {
			fixed = *r.FixedFiles
		}
		// The build checks are the safety net, so say loudly whenever one did not run or could not give a verdict.
		if r.Deps != nil && r.Deps.OK != nil && !*r.Deps.OK {
			warn("%s: installing dependencies failed (npm install), so the build check did not run", name)
		}
		if okIs(pre, false) {
			warn("%s: the build already fails before fixing (%s), so there is no safety verdict", name, pre.Cmd)
		}
		if okIs(post, false) {
			if post.TimedOut {
				warn("%s: %s timed out after the fixes were applied; no safety verdict", name, post.Cmd)
			} else if !okIs(pre, false) {
				fail("%s: SAFETY BUG: %s fails after the fixes were applied (it passed before)", name, post.Cmd)
			}
		}
		if post == nil && (fixed > 0 || Sum(counts.Rewrites) > 0) {
			if okIs(pre, true) && fixed > 0 {
				fail("%s: %d file(s) were fixed but the post-fix build did not run (the safety check was skipped)", name, fixed)
			} else {
				warn("%s: rewrites were found but there is no post-fix build result (the safety check did not run)", name)
			}
		}
		if counts.AnalysisErrors != nil {
			msg := fmt.Sprintf("%s: the analysis reported errors for %d package(s)", name, len(counts.AnalysisErrors))
			if okIs(pre, true) {
				fail("%s although the repo builds", msg)
			} else {
				warn("%s", msg)
			}
		}
		if counts.ParseErrors != nil {
			note("%s: %d file(s) failed to parse", name, Sum(counts.ParseErrors))
		}

		if s == nil || s.Status != "ok" {
			if n := Sum(counts.Rewrites); n > 0 {
				who := "new repo"
				if s != nil {
					who = "snapshot entry is not ok and the repo"
				}
				fail("%s: %s has %d rewrite(s)", name, who, n)
			}
			if s == nil {
				note("%s: not in the snapshot; run `task corpus:update` after review", name)
			}
			continue
		}
		sc := s.Counts
		if sc == nil {
			sc = NewCounts()
		}
		if r.SHA != s.SHA {
			note("%s: pinned SHA changed (%s -> %s)", name, prefix12(s.SHA), prefix12(r.SHA))
		}
		// With the same SHA the code is identical, so (unless dependencies float, `tidied`) the findings
		// must not shrink and no new parse or analysis errors may appear. A changed SHA only notes them.
		sameSha := r.SHA == s.SHA
		stable := sameSha && !r.Tidied
		switch {
		case sc.Total > 0 && counts.Total == 0 && sameSha:
			fail("%s: findings dropped from %d to 0 (the tool may have silently stopped finding calls)", name, sc.Total)
		case counts.Total < sc.Total && stable:
			fail("%s: findings dropped from %d to %d at the same SHA", name, sc.Total, counts.Total)
		case counts.Total != sc.Total:
			note("%s: findings %d -> %d", name, sc.Total, counts.Total)
		}
		for _, kind := range []string{"parseErrors", "analysisErrors"} {
			now, was := Sum(counts.ParseErrors), Sum(sc.ParseErrors)
			if kind == "analysisErrors" {
				now, was = Sum(counts.AnalysisErrors), Sum(sc.AnalysisErrors)
			}
			if now > was && stable && (kind != "analysisErrors" || !okIs(pre, false)) {
				fail("%s: %s rose %d -> %d at the same SHA", name, kind, was, now)
			} else if now != was {
				note("%s: %s %d -> %d", name, kind, was, now)
			}
		}
		for _, rule := range sortedUnion(counts.Rewrites, sc.Rewrites) {
			now, was := counts.Rewrites[rule], sc.Rewrites[rule]
			if now > was {
				fail("%s: rewrite count for %s rose %d -> %d (add a fixture, then `task corpus:update`)", name, rule, was, now)
			} else if now < was {
				note("%s: rewrite count for %s fell %d -> %d", name, rule, was, now)
			}
		}
		for _, k := range sortedUnion(counts.NoFix, sc.NoFix) {
			now, was := counts.NoFix[k], sc.NoFix[k]
			if now > was {
				fail("%s: no-fix count for %s rose %d -> %d (a rewrite may have been withheld)", name, k, was, now)
			} else if now < was {
				note("%s: no-fix %s %d -> %d", name, k, was, now)
			}
		}
		for _, k := range sortedUnion(counts.Skips, sc.Skips) {
			if now, was := counts.Skips[k], sc.Skips[k]; now != was {
				note("%s: skips %s %d -> %d", name, k, was, now)
			}
		}
	}
	return v
}
