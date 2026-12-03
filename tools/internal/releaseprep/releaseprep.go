// Package releaseprep materializes one Release Please candidate into the
// current release worktree so the maintainer can sign the commit with Git.
// It reads GitHub and writes local files only; it never releases.
package releaseprep

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Repository is the GitHub repository whose release candidates are prepared.
const Repository = "jh125486/fldlint"

// Exec runs a command in the current directory and returns its standard output.
type Exec func(ctx context.Context, name string, args ...string) (string, error)

// Options configures Run.
type Options struct {
	// Args are the release-please executable and the metadata directory.
	Args []string
	// Dir is the directory that must be the release worktree root ("." when empty).
	Dir string
	// Exec runs external commands (ExecCommand when nil).
	Exec Exec
	// Node runs node with the given arguments and the process's own standard
	// streams (RunNode when nil); a non-zero exit is reported as ErrReported.
	Node Node
}

// Node runs node with inherited standard streams.
type Node func(ctx context.Context, args ...string) error

// ErrReported means the failure was already printed (by node, to stderr), so
// the caller exits non-zero without printing it again.
var ErrReported = errors.New("release candidate lookup failed")

// RunNode is the production Node.
func RunNode(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "node", args...) //nolint:gosec // G204: the program is fixed, the arguments are built by Run
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return ErrReported
	}
	return err
}

// CommandError reports a failed external command the way Node's execFileSync does.
type CommandError struct {
	Command string
	Stderr  string
	Err     error
}

func (e *CommandError) Error() string {
	msg := "Command failed: " + e.Command
	if e.Stderr != "" {
		msg += "\n" + e.Stderr
	}
	return msg
}

// Unwrap returns the underlying process error.
func (e *CommandError) Unwrap() error { return e.Err }

// ExecCommand is the production Exec.
func ExecCommand(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // G204: callers pass fixed program names
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	// Like Node's execFileSync, the child's stderr is shown and kept for the error.
	cmd.Stderr = io.MultiWriter(&stderr, os.Stderr)
	if err := cmd.Run(); err != nil {
		return "", &CommandError{Command: strings.Join(append([]string{name}, args...), " "), Stderr: stderr.String(), Err: err}
	}
	return stdout.String(), nil
}

// candidateScript runs inside Node because Release Please only has a JS API.
// It receives the release-please executable, the candidate branch and the
// repository and an output path, and writes the candidate there as JSON (files
// as ordered [path, content] pairs). Errors are reported as their message on
// stderr, like the Node original.
const candidateScript = `
const { createRequire } = require('node:module');
const { execFileSync } = require('node:child_process');
const { realpathSync, writeFileSync } = require('node:fs');
(async () => {
  const [bin, branch, repository, out] = process.argv.slice(1);
  const { GitHub, Manifest } = createRequire(realpathSync(bin))('release-please');
  const [owner, repo] = repository.split('/');
  const token = execFileSync('gh', ['auth', 'token'], { encoding: 'utf8' }).trim();
  const github = await GitHub.create({ owner, repo, token });
  const manifest = await Manifest.fromManifest(github, 'main');
  const candidates = await manifest.buildPullRequests();
  const candidate = candidates.find(pr => pr.headRefName === branch);
  if (!candidate) { writeFileSync(out, JSON.stringify({ found: false })); return; }
  const changes = await github.buildChangeSet(candidate.updates, 'main');
  writeFileSync(out, JSON.stringify({
    found: true,
    files: [...changes].map(([path, change]) => {
      if (typeof change.content !== 'string') throw new Error('The release candidate has no string content for ' + path);
      return [path, change.content];
    }),
    title: candidate.title.toString(),
    body: candidate.body.toString(),
    labels: candidate.labels,
  }));
})().catch(error => {
  console.error(error.message);
  process.exitCode = 1;
});
`

type candidate struct {
	Found  bool        `json:"found"`
	Files  [][2]string `json:"files"`
	Title  string      `json:"title"`
	Body   string      `json:"body"`
	Labels []string    `json:"labels"`
}

// Run prepares the release candidate for the current branch. Its error text is
// what the program prints.
func Run(ctx context.Context, opts Options) error {
	run := opts.Exec
	if run == nil {
		run = ExecCommand
	}
	node := opts.Node
	if node == nil {
		node = RunNode
	}
	out := func(name string, args ...string) (string, error) {
		s, err := run(ctx, name, args...)
		return strings.TrimSpace(s), err
	}
	mainSha := func() (string, error) {
		return out("gh", "api", "repos/"+Repository+"/git/ref/heads/main", "--jq", ".object.sha")
	}

	if len(opts.Args) < 2 || opts.Args[0] == "" || opts.Args[1] == "" {
		return errors.New("Expected the release-please executable and a metadata directory")
	}
	releasePleaseBin, metadataDirectory := opts.Args[0], opts.Args[1]

	top, err := out("git", "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	root, err := realpath(top)
	if err != nil {
		return err
	}
	dir := opts.Dir
	if dir == "" {
		dir = "."
	}
	here, err := realpath(dir)
	if err != nil {
		return err
	}
	if here != root {
		return errors.New("Run from the release worktree root")
	}
	status, err := out("git", "status", "--porcelain")
	if err != nil {
		return err
	}
	if status != "" {
		return errors.New("The release worktree must be clean")
	}
	metadata, err := realpath(metadataDirectory)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, metadata)
	if err != nil || !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("Use a metadata directory outside the worktree")
	}
	branch, err := out("git", "branch", "--show-current")
	if err != nil {
		return err
	}
	sha, err := out("git", "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	current, err := mainSha()
	if err != nil {
		return err
	}
	if sha != current {
		return errors.New("Start the release branch from the current origin/main")
	}

	scratch, err := os.MkdirTemp("", "release-candidate-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	result := filepath.Join(scratch, "candidate.json")
	if err := node(ctx, "-e", candidateScript, "--", releasePleaseBin, branch, Repository, result); err != nil {
		return err
	}
	raw, err := os.ReadFile(result) //nolint:gosec // G304: a file this process just had node write
	if err != nil {
		return err
	}
	var c candidate
	if err := json.Unmarshal(raw, &c); err != nil {
		return fmt.Errorf("unreadable release candidate: %w", err)
	}
	if !c.Found {
		return fmt.Errorf("No release candidate for %s. Run release-pr --dry-run for candidate branch names.", branch)
	}
	if len(c.Files) == 0 {
		return errors.New("The release candidate has no file changes")
	}
	current, err = mainSha()
	if err != nil {
		return err
	}
	if sha != current {
		return errors.New("origin/main moved while preparing the candidate")
	}
	for _, f := range c.Files {
		path, content := f[0], f[1]
		file := filepath.Join(root, path)
		if filepath.IsAbs(path) {
			file = filepath.Clean(path)
		}
		if !strings.HasPrefix(file, root+string(filepath.Separator)) {
			return fmt.Errorf("Invalid release path: %s", path)
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil { //nolint:gosec // G301: same modes as the Node original; the umask applies
			return err
		}
		if err := os.WriteFile(file, []byte(content), 0o666); err != nil { //nolint:gosec // G306: same modes as the Node original; the umask applies
			return err
		}
	}
	for _, f := range [][2]string{
		{"title", c.Title + "\n"},
		{"body.md", c.Body + "\n"},
		{"labels", strings.Join(c.Labels, ",") + "\n"},
	} {
		if err := os.WriteFile(filepath.Join(metadata, f[0]), []byte(f[1]), 0o666); err != nil { //nolint:gosec // G306: same modes as the Node original; the umask applies
			return err
		}
	}
	return nil
}

// realpath resolves symlinks, reporting a missing path like Node's realpathSync.
func realpath(p string) (string, error) {
	// Node resolves relative paths against the physical cwd, not $PWD.
	abs := p
	if !filepath.IsAbs(p) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		if cwd, err = filepath.EvalSymlinks(cwd); err != nil {
			return "", err
		}
		abs = filepath.Join(cwd, p)
	}
	r, err := filepath.EvalSymlinks(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("ENOENT: no such file or directory, lstat '%s'", firstMissing(abs))
	}
	if err != nil {
		return "", err
	}
	return r, nil
}

// firstMissing returns the shortest prefix of p that does not exist, which is
// the path Node's realpathSync names in its ENOENT message.
func firstMissing(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	cur := string(filepath.Separator)
	for _, part := range strings.Split(abs, string(filepath.Separator)) {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		if _, err := os.Lstat(cur); err != nil {
			return cur
		}
	}
	return abs
}
