package dependabot

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const (
	botAuthor = "dependabot[bot]"
	webFlow   = "web-flow"
)

// lookup is the optional chain v?.k1?.k2 on a decoded JSON value: it yields nil
// (JavaScript's undefined and null alike) as soon as a step is not an object.
func lookup(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// orUnknown is `v ?? "unknown"` inside a template literal.
func orUnknown(v any) string {
	if v == nil {
		return "unknown"
	}
	return jsString(v)
}

// VerifyCommits returns the problems found in a list of pull request commits:
// every commit must be authored by dependabot[bot], committed by dependabot[bot]
// or GitHub's web-flow, and carry a verified signature. commits is the decoded
// JSON of `gh api repos/<repo>/pulls/<n>/commits`, either the array of commits
// or an array of such pages (what `--paginate --slurp` prints); an empty list,
// or anything that is not an array, is a problem. dependabot/fetch-metadata
// only inspects the first commit, so a later human or agent push must not ride
// on a Dependabot pull request's auto-merge.
func VerifyCommits(commits any) []string {
	var flat []any
	if list, ok := commits.([]any); ok {
		for _, e := range list {
			if page, ok := e.([]any); ok {
				flat = append(flat, page...)
			} else {
				flat = append(flat, e)
			}
		}
	}
	if len(flat) == 0 {
		return []string{"no commits found on the pull request"}
	}
	var problems []string
	for _, c := range flat {
		sha := lookup(c, "sha")
		if sha == nil {
			sha = "?"
		}
		id := jsSlice(jsString(sha), 12)
		if lookup(c, "author", "login") != botAuthor {
			problems = append(problems, fmt.Sprintf("%s: author is %s, not %s", id, orUnknown(lookup(c, "author", "login")), botAuthor))
		}
		committer := lookup(c, "committer", "login")
		if committer != botAuthor && committer != webFlow {
			problems = append(problems, fmt.Sprintf("%s: committer is %s", id, orUnknown(committer)))
		}
		if lookup(c, "commit", "verification", "verified") != true {
			problems = append(problems, id+": signature is not verified")
		}
	}
	return problems
}

// RunCommits is the verify-pr-commits program: it reads the commit list from
// stdin, prints one `::error::` line per problem to stderr and returns 1, or
// prints a confirmation to stdout and returns 0.
func RunCommits(stdin io.Reader, stdout, stderr io.Writer) int {
	problems := commitProblems(stdin)
	if len(problems) > 0 {
		writeProblems(stderr, problems)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, "every commit is a verified Dependabot commit")
	return 0
}

func commitProblems(stdin io.Reader) []string {
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return []string{"cannot parse commit list: " + err.Error()}
	}
	text := decodeUTF8(raw)
	var commits any
	if strings.Trim(text, " \t\n\r") == "" {
		// V8's wording; the other parse errors keep Go's own text.
		return []string{"cannot parse commit list: Unexpected end of JSON input"}
	}
	if err := json.Unmarshal([]byte(text), &commits); err != nil {
		return []string{"cannot parse commit list: " + err.Error()}
	}
	return VerifyCommits(commits)
}
