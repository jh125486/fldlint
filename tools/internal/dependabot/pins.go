package dependabot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
)

var (
	shaRe = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// usesRe matches an added `uses:` line of a unified diff; the character
	// classes are JavaScript's \s and \S so the parse is the one the Node
	// verifier did.
	usesRe = regexp.MustCompile(`^\+[` + jsSpace + `]*(?:-[` + jsSpace + `]+)?uses:[` + jsSpace + `]*([^` + jsSpace + `]+?)[` + jsSpace + `]*(?:#[` + jsSpace + `]*([^` + jsSpace + `]+))?[` + jsSpace + `]*$`)
	// looseUsesRe is anything that looks like a `uses` key (flow style, quoted
	// key, trailing text) but did not parse strictly: that is an error (fail closed).
	looseUsesRe = regexp.MustCompile(`\buses[` + jsSpace + `]*["']?[` + jsSpace + `]*:`)
	ownerRe     = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	repoRe      = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	versionRe   = regexp.MustCompile(`^v?\d+(\.\d+)*[-+.\w]*$`)
)

// Entry is one pin an added `uses: owner/repo@<sha> # <tag>` line asks for.
type Entry struct {
	Owner, Repo, SHA, Tag string
}

// ParseChangedUses returns the pins and the errors of the added `uses:` lines
// of a unified diff. Removed and context lines are ignored, local actions are
// skipped, and an added line that mentions `uses` but does not parse is an
// error rather than a skipped line.
func ParseChangedUses(diff string) (entries []Entry, errs []string) {
	for line := range strings.SplitSeq(diff, "\n") {
		if !strings.HasPrefix(line, "+") {
			continue
		}
		m := usesRe.FindStringSubmatchIndex(line)
		if m == nil {
			if looseUsesRe.MatchString(line) {
				errs = append(errs, "unparsable uses line: "+jsTrim(line[1:]))
			}
			continue
		}
		ref := line[m[2]:m[3]]
		comment := ""
		if m[4] >= 0 {
			comment = line[m[4]:m[5]]
		}
		if strings.HasPrefix(ref, "./") {
			continue
		}
		if strings.HasPrefix(ref, "docker://") {
			errs = append(errs, "unsupported docker reference: "+ref)
			continue
		}
		at := strings.LastIndex(ref, "@")
		if at < 0 {
			errs = append(errs, "no @ref in: "+ref)
			continue
		}
		parts := strings.Split(ref[:at], "/")
		owner, repo := parts[0], ""
		if len(parts) > 1 {
			repo = parts[1]
		}
		sha := ref[at+1:]
		if !ownerRe.MatchString(owner) || !repoRe.MatchString(repo) || repo == "." || repo == ".." {
			errs = append(errs, "invalid owner/repo in: "+ref)
			continue
		}
		if !shaRe.MatchString(sha) {
			errs = append(errs, "not pinned to a full 40-char lowercase SHA: "+ref)
			continue
		}
		if comment == "" || !versionRe.MatchString(comment) {
			errs = append(errs, "missing or unparsable version comment for "+ref)
			continue
		}
		entries = append(entries, Entry{Owner: owner, Repo: repo, SHA: sha, Tag: comment})
	}
	return entries, errs
}

// Object is the `object` of a git ref or tag API response. Fields hold the
// decoded JSON value (a missing key is the undefined value).
type Object struct {
	Type, SHA any
}

// API reads the two GitHub git endpoints the pin check needs.
type API interface {
	// GetRef reads repos/<owner>/<repo>/git/ref/tags/<tag>.
	GetRef(ctx context.Context, owner, repo, tag string) (Object, error)
	// GetTag reads repos/<owner>/<repo>/git/tags/<sha>.
	GetTag(ctx context.Context, owner, repo, sha string) (Object, error)
}

// maxTagDepth bounds how many annotated tags are followed to a commit.
const maxTagDepth = 5

// ResolveTagCommit returns the lowercase SHA of the commit the tag points at,
// dereferencing annotated tags. A tag that resolves to anything but a commit
// is an error.
func ResolveTagCommit(ctx context.Context, e Entry, api API) (string, error) {
	obj, err := api.GetRef(ctx, e.Owner, e.Repo, e.Tag)
	if err != nil {
		return "", err
	}
	for i := 0; i < maxTagDepth && obj.Type == "tag"; i++ {
		if obj, err = api.GetTag(ctx, e.Owner, e.Repo, jsString(obj.SHA)); err != nil {
			return "", err
		}
	}
	if obj.Type != "commit" {
		return "", fmt.Errorf("tag %s of %s/%s resolves to %s", e.Tag, e.Owner, e.Repo, jsString(obj.Type))
	}
	sha, ok := obj.SHA.(string)
	if !ok {
		return "", toLowerCaseError(obj.SHA)
	}
	return strings.ToLower(sha), nil
}

// VerifyDiff returns the problems of a pull request diff: every added pin must
// be a commit SHA that the upstream tag named in its comment points at. A diff
// without any pin is a problem too.
func VerifyDiff(ctx context.Context, diff string, api API) []string {
	entries, errs := ParseChangedUses(diff)
	problems := errs
	if len(entries) == 0 && len(errs) == 0 {
		problems = append(problems, "no changed `uses:` pins found in the diff")
	}
	for _, e := range entries {
		want, err := ResolveTagCommit(ctx, e, api)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s/%s # %s: %s", e.Owner, e.Repo, e.Tag, err.Error()))
			continue
		}
		if want != e.SHA {
			problems = append(problems, fmt.Sprintf("%s/%s@%s # %s: tag %s is commit %s", e.Owner, e.Repo, e.SHA, e.Tag, e.Tag, want))
		}
	}
	return problems
}

// RunPins is the verify-action-pins program: it reads a pull request diff from
// stdin, prints one `::error::` line per problem to stderr and returns 1, or
// prints a confirmation to stdout and returns 0.
func RunPins(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, api API) int {
	raw, err := io.ReadAll(stdin)
	if err != nil {
		writeProblems(stderr, []string{"cannot read the diff: " + err.Error()})
		return 1
	}
	if problems := VerifyDiff(ctx, decodeUTF8(raw), api); len(problems) > 0 {
		writeProblems(stderr, problems)
		return 1
	}
	_, _ = fmt.Fprintln(stdout, "all changed action pins match their upstream tags")
	return 0
}

// Runner runs `gh` with the given arguments and returns its standard output and
// standard error.
type Runner func(ctx context.Context, args ...string) (stdout, stderr []byte, err error)

// ExecRunner is the production Runner: it runs the `gh` found on the PATH with
// the environment of the process (GH_TOKEN included).
func ExecRunner(ctx context.Context, args ...string) (stdout, stderr []byte, err error) {
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, "gh", args...) //nolint:gosec // G204: the program is fixed and the arguments are built from validated owner, repo and tag
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	return out.Bytes(), errOut.Bytes(), err
}

// GH is the API backed by `gh api`.
type GH struct {
	// Run runs gh (ExecRunner when nil).
	Run Runner
}

// GetRef implements API.
func (g GH) GetRef(ctx context.Context, owner, repo, tag string) (Object, error) {
	return g.get(ctx, "repos/"+owner+"/"+repo+"/git/ref/tags/"+encodeURIComponent(tag))
}

// GetTag implements API.
func (g GH) GetTag(ctx context.Context, owner, repo, sha string) (Object, error) {
	return g.get(ctx, "repos/"+owner+"/"+repo+"/git/tags/"+sha)
}

// toLowerCaseError is the TypeError the Node verifier raised for a commit
// object without a string sha.
func toLowerCaseError(v any) error {
	switch v.(type) {
	case nil, undefinedValue:
		return jsError("Cannot read properties of " + jsString(v) + " (reading 'toLowerCase')")
	}
	return jsError("obj.sha.toLowerCase is not a function")
}

func (g GH) get(ctx context.Context, path string) (Object, error) {
	run := g.Run
	if run == nil {
		run = ExecRunner
	}
	out, errOut, err := run(ctx, "api", path)
	if err != nil {
		return Object{}, commandError(path, errOut, err)
	}
	text := decodeUTF8(out)
	if strings.Trim(text, " \t\n\r") == "" {
		return Object{}, jsError("Unexpected end of JSON input")
	}
	var body any
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		return Object{}, err
	}
	// gh(path).object, then obj.type and obj.sha, as the Node verifier read them.
	raw, err := property(body, "object")
	if err != nil {
		return Object{}, err
	}
	typ, err := property(raw, "type")
	if err != nil {
		return Object{}, err
	}
	sha, err := property(raw, "sha")
	if err != nil {
		return Object{}, err
	}
	return Object{Type: typ, SHA: sha}, nil
}

// commandError words a failed gh run the way Node's execFileSync did.
func commandError(path string, stderr []byte, err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return jsError("spawnSync gh ENOENT")
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return jsError("Command failed: gh api " + path + "\n" + decodeUTF8(stderr))
	}
	return err
}
