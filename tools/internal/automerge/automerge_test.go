package automerge_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/automerge"
)

// repoRoot is the repository under test: FLDLINT_REPO_ROOT, else this checkout.
func repoRoot(t *testing.T) string {
	t.Helper()
	if root := os.Getenv("FLDLINT_REPO_ROOT"); root != "" {
		return root
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func readRepo(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// files are the texts a Check reads.
type files struct {
	workflow, ci, releaseNpm, goMod string
}

func repoFiles(t *testing.T) files {
	t.Helper()
	return files{
		workflow:   readRepo(t, ".github/workflows/dependabot-auto-merge.yml"),
		ci:         readRepo(t, ".github/workflows/ci.yml"),
		releaseNpm: readRepo(t, ".github/workflows/release-npm.yml"),
		goMod:      readRepo(t, "tools/go.mod"),
	}
}

func (f files) check() error {
	return automerge.Check(f.workflow, automerge.Sources{CI: f.ci, ReleaseNpm: f.releaseNpm, ToolsGoMod: f.goMod})
}

// replace swaps the nth (0-based, -1 for the last) occurrence of old.
func replace(t *testing.T, s, old, repl string, nth int) string {
	t.Helper()
	at := -1
	if nth < 0 {
		at = strings.LastIndex(s, old)
	} else {
		from := 0
		for i := 0; i <= nth; i++ {
			j := strings.Index(s[from:], old)
			if j < 0 {
				at = -1
				break
			}
			at = from + j
			from = at + len(old)
		}
	}
	if at < 0 {
		t.Fatalf("the file no longer contains %q (occurrence %d); update the mutation", old, nth)
	}
	return s[:at] + repl + s[at+len(old):]
}

const (
	hashStep      = "      - name: Check the verifiers against the build job's hashes\n"
	verifyCommits = "      - name: Verify every commit is a verified Dependabot commit\n"
	enableStep    = "      - name: Enable squash auto-merge\n"
)

const (
	goStep    = "      - name: Install Go from go.dev\n"
	filesStep = "      - name: Check that the pull request leaves this workflow alone\n"
)

// betweenSteps returns the text of the workflow from start up to (not including) end.
func between(t *testing.T, s, start, end string) string {
	t.Helper()
	i := strings.Index(s, start)
	j := strings.Index(s[i+len(start):], end)
	if i < 0 || j < 0 {
		t.Fatalf("cannot find %q ... %q", start, end)
	}
	return s[i : i+len(start)+j]
}

func TestCheck(t *testing.T) {
	t.Parallel()
	const otherSHA = "0123456789abcdef0123456789abcdef01234567"
	tests := []struct {
		name    string
		mutate  func(t *testing.T, f *files)
		wantErr string // "" means Check must pass
	}{
		// The repository as it is, and edits that must keep passing.
		{"repository passes", func(*testing.T, *files) {}, ""},
		{"comments are free", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "# Requests squash auto-merge", "# Asks for squash auto-merge, reworded", 0)
		}, ""},
		{"fetch-metadata SHA bump", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "dependabot/fetch-metadata@25dd0e34f4fe68f24cc83900b1fe3fe149efef98 # v3.1.0", "dependabot/fetch-metadata@"+otherSHA+" # v3.2.0", 0)
		}, ""},
		{"checkout bump together with ci.yml", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1", "actions/checkout@"+otherSHA+" # v7.0.2", 0)
			f.ci = strings.ReplaceAll(f.ci, "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1", "actions/checkout@"+otherSHA+" # v7.0.2")
		}, ""},
		{"a spoofed comment before the real pin in ci.yml is not used", func(t *testing.T, f *files) {
			f.ci = replace(t, f.ci, "      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1", "      # uses: actions/checkout@"+otherSHA+" # v7.0.2\n      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1", 0)
			f.workflow = replace(t, f.workflow, "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1", "actions/checkout@"+otherSHA+" # v7.0.2", 0)
		}, "actions/checkout is pinned as"},
		{"a uses line inside a run block before the real pin is not used", func(t *testing.T, f *files) {
			f.releaseNpm = replace(t, f.releaseNpm, "        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2", "        run: |\n          uses: actions/upload-artifact@"+otherSHA+" # v7.0.3\n        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2", 0)
			f.workflow = replace(t, f.workflow, "actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2", "actions/upload-artifact@"+otherSHA+" # v7.0.3", 0)
		}, "actions/upload-artifact is pinned as"},
		{"artifact actions bump together with release-npm.yml", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2", "actions/upload-artifact@"+otherSHA+" # v7.0.3", 0)
			f.releaseNpm = strings.ReplaceAll(f.releaseNpm, "actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7.0.2", "actions/upload-artifact@"+otherSHA+" # v7.0.3")
		}, ""},

		// The mutations the owner listed.
		{"shell: true {0} on the hash step", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "        id: hash\n", "        id: hash\n        shell: true {0}\n", 0)
		}, "does not match the expected text"},
		{"job-level defaults", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "    permissions:\n      contents: read\n", "    permissions:\n      contents: read\n    defaults:\n      run:\n        shell: bash\n", 0)
		}, "has defaults"},
		{"defaults on the privileged job", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "      pull-requests: write\n    steps:\n", "      pull-requests: write\n    defaults:\n      run:\n        shell: bash\n    steps:\n", 0)
		}, "has defaults"},
		{"always() on the Enable step", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, enableStep+"        if: steps.gate.outputs.eligible == 'true'\n", enableStep+"        if: always() && steps.gate.outputs.eligible == 'true'\n", 0)
		}, "does not match the expected text"},
		{"a flow-style step", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "      - name: Build the verifiers\n        run: task verifiers:build\n", "      - {name: Build the verifiers, run: task verifiers:build}\n", 0)
		}, "unrecognised workflow line"},
		{"an extra step using GH_TOKEN before the verifiers", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, verifyCommits, "      - name: Look around\n        env:\n          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}\n        run: gh pr list\n"+verifyCommits, 0)
		}, "auto-merge steps are"},
		{"the hash check moved after the verifier steps", func(t *testing.T, f *files) {
			step := between(t, f.workflow, hashStep, verifyCommits)
			f.workflow = replace(t, f.workflow, step, "", 0)
			f.workflow = replace(t, f.workflow, enableStep, step+enableStep, 0)
		}, "must come before step"},
		{"the token passed to the build job", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "        run: task verifiers:build\n", "        env:\n          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}\n        run: task verifiers:build\n", 0)
		}, "holds no token"},
		{"the token passed to the build job's checkout", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "          persist-credentials: false\n", "          persist-credentials: true\n          token: ${{ github.token }}\n", 0)
		}, "holds no token"},
		{"the artifact name swapped", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "          name: dependabot-verifiers\n", "          name: other-verifiers\n", -1)
		}, "uploaded as"},
		{"needs dropped", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "    needs: build-verifier\n", "", 0)
		}, "auto-merge needs"},

		// The edits of the header, the top-level keys and the disarm job.
		{"write-all permissions on the privileged job", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "    permissions:\n      contents: write\n      pull-requests: write\n", "    permissions: write-all\n", 0)
		}, "auto-merge permissions are"},
		{"an added actions: write", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "      pull-requests: write\n    steps:\n", "      pull-requests: write\n      actions: write\n    steps:\n", 0)
		}, "auto-merge permissions are"},
		{"the build job's permissions raised", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "      contents: read\n", "      contents: write\n", 0)
		}, "build-verifier permissions are"},
		{"the build job gets pull-requests: read too", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "      contents: read\n", "      contents: read\n      pull-requests: read\n", 0)
		}, "build-verifier permissions are"},
		{"the sender id dropped from the privileged job's if", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "\n      && github.event.sender.id == 49699333", "", -1)
		}, "does not match the expected text"},
		{"the sender id dropped from the build job's if", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "\n      && github.event.sender.id == 49699333", "", 0)
		}, "does not match the expected text"},
		{"self-hosted runner", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "    runs-on: ubuntu-latest\n", "    runs-on: self-hosted\n", 1)
		}, "does not match the expected text"},
		{"pull_request_target trigger", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "  pull_request:\n", "  pull_request_target:\n", 0)
		}, "does not match the expected text"},
		{"top-level permissions widened", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "permissions: {}\n", "permissions: write-all\n", 0)
		}, "does not match the expected text"},
		{"top-level permissions removed", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "permissions: {}\n", "", 0)
		}, "does not match the expected text"},
		{"concurrency changed", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "  cancel-in-progress: true\n", "  cancel-in-progress: false\n", 0)
		}, "does not match the expected text"},
		{"concurrency group changed", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "dependabot-auto-merge-${{ github.event.pull_request.number }}", "dependabot-auto-merge", 0)
		}, "does not match the expected text"},
		{"a top-level defaults key", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "jobs:\n", "defaults:\n  run:\n    shell: bash\njobs:\n", 0)
		}, "does not match the expected text"},
		{"a top-level env key", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "jobs:\n", "env:\n  GH_TOKEN: x\njobs:\n", 0)
		}, "does not match the expected text"},
		{"disarm disabled", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "  disarm:\n    if: >-\n", "  disarm:\n    if: false\n    x: >-\n", 0)
		}, "does not match the expected text"},
		{"disarm no longer fails closed", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "            exit 1\n          fi\n", "            exit 0\n          fi\n", -1)
		}, "does not match the expected text"},
		{"disarm for every sender", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "github.event.sender.id != 49699333", "github.event.sender.id == 49699333", 0)
		}, "does not match the expected text"},
		{"a fourth job", func(_ *testing.T, f *files) {
			f.workflow += "  extra:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo hi\n"
		}, "jobs are"},

		// Steps, commands and pins.
		{"the hash comparison made non-fatal", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "\"$dir/verify-action-pins\" | sha256sum -c -\n", "\"$dir/verify-action-pins\" | sha256sum -c - || true\n", 0)
		}, "does not match the expected text"},
		{"the verifier run by a path from the workspace", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "| \"$RUNNER_TEMP/verifiers/verify-pr-commits\"", "| ./tmp/bin/verify-pr-commits", 0)
		}, "does not match the expected text"},
		{"pipefail dropped from a verifier step", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "          set -euo pipefail\n          gh pr diff", "          set -eu\n          gh pr diff", 0)
		}, "does not match the expected text"},
		{"the merge not pinned to the verified commit", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, " --match-head-commit \"$HEAD_SHA\"", "", 0)
		}, "does not match the expected text"},
		{"the checkout of the PR head", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "github.event.pull_request.base.sha", "github.event.pull_request.head.sha", 0)
		}, "does not match the expected text"},
		{"the whole repository checked out", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "            /tools/\n            /Taskfile.yml\n", "            /\n", 0)
		}, "does not match the expected text"},
		{"credentials persisted by the checkout", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "persist-credentials: false", "persist-credentials: true", 0)
		}, "does not match the expected text"},
		{"the Task hash step removed", func(t *testing.T, f *files) {
			step := between(t, f.workflow, "      - name: Verify the Task binary\n", "      - name: Build the verifiers\n")
			f.workflow = replace(t, f.workflow, step, "", 0)
		}, "build-verifier steps are"},
		{"the Go step removed", func(t *testing.T, f *files) {
			step := between(t, f.workflow, goStep, "      - name: Build the verifiers\n")
			f.workflow = replace(t, f.workflow, step, "", 0)
		}, "build-verifier steps are"},
		{"setup-go back in the build job", func(t *testing.T, f *files) {
			step := between(t, f.workflow, goStep, "      - name: Build the verifiers\n")
			f.workflow = replace(t, f.workflow, step, "      - name: Install Go from go.dev\n        uses: actions/setup-go@"+otherSHA+" # v7.1.0\n        with:\n          go-version-file: tools/go.mod\n", 0)
		}, "unexpected action"},
		{"the Go archive is not checked", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "$RUNNER_TEMP/go.tgz\" | sha256sum -c -\n", "$RUNNER_TEMP/go.tgz\" | sha256sum -c - || true\n", 0)
		}, "does not match the expected text"},
		{"the Go hash check dropped", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "          echo \"aac1b08a0fb0c4e0a7c1555beb7b59180b05dfc5a3d62e40e9de90cd42f88235  $RUNNER_TEMP/go.tgz\" | sha256sum -c -\n", "", 0)
		}, "does not match the expected text"},
		{"the Go step moved before the Task check", func(t *testing.T, f *files) {
			step := between(t, f.workflow, goStep, "      - name: Build the verifiers\n")
			f.workflow = replace(t, f.workflow, step, "", 0)
			f.workflow = replace(t, f.workflow, "      - name: Install Task\n", step+"      - name: Install Task\n", 0)
		}, "must come before step"},
		{"the Task hash check after the build", func(t *testing.T, f *files) {
			step := between(t, f.workflow, "      - name: Verify the Task binary\n", goStep)
			f.workflow = replace(t, f.workflow, step, "", 0)
			f.workflow = replace(t, f.workflow, "      - name: Hash the verifiers\n", step+"      - name: Hash the verifiers\n", 0)
		}, "must come before step"},
		{"the Go step after the build", func(t *testing.T, f *files) {
			step := between(t, f.workflow, goStep, "      - name: Build the verifiers\n")
			f.workflow = replace(t, f.workflow, step, "", 0)
			f.workflow = replace(t, f.workflow, "      - name: Hash the verifiers\n", step+"      - name: Hash the verifiers\n", 0)
		}, "must come before step"},
		{"the Go version in the URL differs from the comment", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "dl/go1.26.0.linux-amd64.tar.gz", "dl/go1.26.1.linux-amd64.tar.gz", 0)
		}, "the Go step names"},
		{"the hash check step removed", func(t *testing.T, f *files) {
			step := between(t, f.workflow, hashStep, verifyCommits)
			f.workflow = replace(t, f.workflow, step, "", 0)
		}, "auto-merge steps are"},

		// The file-list step.
		{"the file-list step removed", func(t *testing.T, f *files) {
			step := between(t, f.workflow, filesStep, "      - name: Fetch Dependabot metadata\n")
			f.workflow = replace(t, f.workflow, step, "", 0)
		}, "auto-merge steps are"},
		{"the file-list step moved after the download", func(t *testing.T, f *files) {
			step := between(t, f.workflow, filesStep, "      - name: Fetch Dependabot metadata\n")
			f.workflow = replace(t, f.workflow, step, "", 0)
			f.workflow = replace(t, f.workflow, hashStep, step+hashStep, 0)
		}, "must come before step"},
		{"the file-list condition inverted", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "if: steps.files.outputs.touched == 'false'", "if: steps.files.outputs.touched == 'true'", 0)
		}, "does not match the expected text"},
		{"the file-list condition dropped from fetch-metadata", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "        if: steps.files.outputs.touched == 'false'\n", "", 0)
		}, "does not match the expected text"},
		{"the file-list step made fail open", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "          touched=true\n", "          touched=false\n", 0)
		}, "does not match the expected text"},
		{"the file-list step ignores the workflow's name", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "'.github/workflows/dependabot-auto-merge.yml'", "'.github/workflows/other.yml'", 0)
		}, "does not match the expected text"},
		{"the file-list step without a pagination flag", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, " --paginate --jq", " --jq", 0)
		}, "does not match the expected text"},
		{"the Task version bumped without its hash", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "          version: 3.54.0\n", "          version: 3.54.1\n", 0)
		}, "Task"},
		{"the Go version bumped without its hash", func(t *testing.T, f *files) {
			f.goMod = replace(t, f.goMod, "go 1.26.0", "go 1.26.1", 0)
		}, "tools/go.mod needs"},
		{"checkout pin differs from ci.yml", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1", "actions/checkout@"+otherSHA, 0)
		}, "actions/checkout is pinned as"},
		{"setup-task pin differs from ci.yml", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "arduino/setup-task@c0bc642852239c2689f73f4ea6459c29405f3c52", "arduino/setup-task@"+otherSHA, 0)
		}, "arduino/setup-task is pinned as"},
		{"download-artifact pin differs from release-npm.yml", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "actions/download-artifact@9000827ccba6bdab643e8b6fd33ac0654aef8333", "actions/download-artifact@"+otherSHA, 0)
		}, "actions/download-artifact is pinned as"},
		{"upload-artifact version comment differs", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "# v7.0.2", "# v7.0.1", 0)
		}, "actions/upload-artifact is pinned as"},
		{"an action pinned by tag", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1", "actions/checkout@v7", 0)
		}, "uses is not"},
		{"an action pinned by a short SHA", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1", "actions/checkout@3d3c42e", 0)
		}, "uses is not"},
		{"an added third-party action", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "      - name: Build the verifiers\n", "      - name: Extra\n        uses: evil/action@"+otherSHA+" # v1.0.0\n      - name: Build the verifiers\n", 0)
		}, "build-verifier steps are"},

		// Shapes the reader refuses.
		{"a merge key", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "        id: hash\n", "        id: hash\n        <<: {continue-on-error: true}\n", 0)
		}, "unrecognised workflow line"},
		{"a flow mapping value", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "          path: tmp/bin/\n", "          path: {x: y}\n", 0)
		}, "YAML indicator"},
		{"an anchor", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "        id: hash\n", "        id: &hash hash\n", 0)
		}, "YAML indicator"},
		{"a quoted key", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "        run: task verifiers:build\n", "        \"run\": task verifiers:build\n", 0)
		}, "unrecognised workflow line"},
		{"a tab", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "        run: task verifiers:build\n", "\trun: task verifiers:build\n", 0)
		}, "tab character"},
		{"carriage returns", func(_ *testing.T, f *files) {
			f.workflow = strings.ReplaceAll(f.workflow, "\n", "\r\n")
		}, "carriage returns"},
		{"a second document", func(_ *testing.T, f *files) {
			f.workflow += "---\nname: x\n"
		}, "unrecognised workflow line"},
		{"an extra step without a name", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "        run: task verifiers:build\n", "        run: task verifiers:build\n      - run: echo hi\n", 0)
		}, "does not match the expected text"},
		{"a folded scalar hiding a command", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "        run: task verifiers:build\n", "        run: >\n          task verifiers:build\n", 0)
		}, "YAML indicator"},
		{"a multi-line plain scalar", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "        run: task verifiers:build\n", "        run: task verifiers:build\n          && gh pr merge\n", 0)
		}, "unrecognised workflow line"},
		{"a second value after a colon", func(t *testing.T, f *files) {
			f.workflow = replace(t, f.workflow, "        run: task verifiers:build\n", "        run: a: b\n", 0)
		}, "nested mapping"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := repoFiles(t)
			tt.mutate(t, &f)
			err := f.check()
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("Check failed: %v", err)
			case tt.wantErr != "" && err == nil:
				t.Fatalf("Check passed; want an error containing %q", tt.wantErr)
			case tt.wantErr != "" && !strings.Contains(err.Error(), tt.wantErr):
				t.Fatalf("Check error = %v\nwant it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestRead(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		text    string
		want    []automerge.Line
		wantErr string
	}{
		{"comments and blanks are skipped", "# c\n\na: b # note\n", []automerge.Line{{Num: 3, Key: "a", Value: "b", Comment: "note"}}, ""},
		{"a nested step", "x:\n  - name: s\n    run: |\n      echo 1\n\n      echo 2\n  - name: t\n", []automerge.Line{
			{Num: 1, Key: "x"},
			{Num: 2, Indent: 2, Dash: true, Key: "name", Value: "s"},
			{Num: 3, Indent: 4, Key: "run", Value: "|", Block: []string{"      echo 1", "", "      echo 2"}},
			{Num: 7, Indent: 2, Dash: true, Key: "name", Value: "t"},
		}, ""},
		{"a folded block", "if: >-\n  a\n  && b\nx: y\n", []automerge.Line{
			{Num: 1, Key: "if", Value: ">-", Block: []string{"  a", "  && b"}},
			{Num: 4, Key: "x", Value: "y"},
		}, ""},
		{"a block that looks like keys", "run: |\n  a: b\n  - c\nx: y\n", []automerge.Line{
			{Num: 1, Key: "run", Value: "|", Block: []string{"  a: b", "  - c"}},
			{Num: 4, Key: "x", Value: "y"},
		}, ""},
		{"a flow sequence of words", "types: [a, b]\n", []automerge.Line{{Num: 1, Key: "types", Value: "[a, b]"}}, ""},
		{"an empty flow mapping", "permissions: {}\n", []automerge.Line{{Num: 1, Key: "permissions", Value: "{}"}}, ""},
		{"flow mapping with content", "a: {b: c}\n", nil, "YAML indicator"},
		{"flow sequence with content", "a: [b, ${{ c }}]\n", nil, "YAML indicator"},
		{"quoted value", "a: 'b'\n", nil, "YAML indicator"},
		{"alias", "a: *b\n", nil, "YAML indicator"},
		{"tag", "a: !!str b\n", nil, "YAML indicator"},
		{"block indicator with keep", "a: |+\n  b\n", nil, "YAML indicator"},
		{"odd indent", " a: b\n", nil, "odd indentation"},
		{"double space after colon", "a:  b\n", nil, "unrecognised workflow line"},
		{"key without space", "a:b\n", nil, "unrecognised workflow line"},
		{"empty block", "a: |\nb: c\n", nil, "without content"},
		{"tab", "a:\n\tb: c\n", nil, "tab character"},
		{"carriage return", "a: b\r\n", nil, "carriage returns"},
		{"a dash with a scalar", "a:\n  - b\n", nil, "unrecognised workflow line"},
		{"a flow step", "a:\n  - {b: c}\n", nil, "unrecognised workflow line"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := automerge.Read(tt.text)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Read error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("Read = %+v, want %+v", got, tt.want)
			}
			for i := range got {
				g, w := got[i], tt.want[i]
				if g.Num != w.Num || g.Indent != w.Indent || g.Dash != w.Dash || g.Key != w.Key || g.Value != w.Value || g.Comment != w.Comment || strings.Join(g.Block, "\n") != strings.Join(w.Block, "\n") {
					t.Fatalf("line %d = %+v, want %+v", i, g, w)
				}
			}
		})
	}
}

func TestRender(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		lines []automerge.Line
		want  string
	}{
		{"nothing", nil, ""},
		{"scalars, a dash and a block", []automerge.Line{
			{Key: "a"},
			{Indent: 2, Dash: true, Key: "b", Value: "c", Comment: "dropped"},
			{Indent: 4, Key: "run", Value: "|", Block: []string{"      echo 1", "", "      echo 2"}},
		}, "a:\n  - b: c\n    run: |\n      echo 1\n\n      echo 2\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := automerge.Render(tt.lines); got != tt.want {
				t.Fatalf("Render = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCanonical(t *testing.T) {
	t.Parallel()
	const sha = "0123456789abcdef0123456789abcdef01234567"
	tests := []struct {
		name      string
		text      string
		want      string
		wantFacts automerge.Facts
		wantErr   string
	}{
		{"a pin", "uses: o/r@" + sha + " # v1.2.3\n", "uses: o/r@<sha>\n", automerge.Facts{Pins: []automerge.Pin{{Action: "o/r", SHA: sha, Version: "v1.2.3"}}}, ""},
		{"a pin without a version comment", "uses: o/r@" + sha + "\n", "", automerge.Facts{}, "uses is not"},
		{"a tag pin", "uses: o/r@v1 # v1\n", "", automerge.Facts{}, "uses is not"},
		{"the Task version", "version: 3.54.0\n", "version: <task-version>\n", automerge.Facts{TaskVersion: "3.54.0"}, ""},
		{"a partial version is left alone", "version: 3.x\n", "version: 3.x\n", automerge.Facts{}, ""},
		{"a read error", "a: {b: c}\n", "", automerge.Facts{}, "YAML indicator"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, facts, err := automerge.Canonical(tt.text)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Canonical error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Canonical: %v", err)
			}
			if got != tt.want {
				t.Fatalf("Canonical = %q, want %q", got, tt.want)
			}
			if len(facts.Pins) != len(tt.wantFacts.Pins) || facts.TaskVersion != tt.wantFacts.TaskVersion {
				t.Fatalf("facts = %+v, want %+v", facts, tt.wantFacts)
			}
			for i, p := range facts.Pins {
				if p != tt.wantFacts.Pins[i] {
					t.Fatalf("pin %d = %+v, want %+v", i, p, tt.wantFacts.Pins[i])
				}
			}
		})
	}
}
