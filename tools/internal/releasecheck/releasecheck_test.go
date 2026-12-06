package releasecheck_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/releasecheck"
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

func TestCheckNPMWorkflow(t *testing.T) {
	t.Parallel()
	workflow := readRepo(t, ".github/workflows/release-npm.yml")
	ci := readRepo(t, ".github/workflows/ci.yml")
	taskVersion := regexp.MustCompile(`version: [0-9]+\.[0-9]+\.[0-9]+`).FindString(workflow)
	taskPin := regexp.MustCompile(`arduino/setup-task@[0-9a-f]{40} # v[0-9.]+`).FindString(workflow)
	verifier := regexp.MustCompile(`(?m)^      - uses: \.\/\.github/actions/verify-task[^\n]*\n`).FindString(workflow)
	installer := "      - uses: " + taskPin + "\n        with:\n          " + taskVersion + "\n"
	installerStart := strings.Index(workflow, installer)
	verifierStart := strings.Index(workflow, verifier)
	if taskVersion == "" || taskPin == "" || verifier == "" || installerStart < 0 || verifierStart < installerStart {
		t.Fatal("workflow is missing the Task installer or verifier")
	}
	installerAndVerifier := workflow[installerStart : verifierStart+len(verifier)]
	tests := []struct {
		name, old, new, wantErr string
	}{
		{"valid", "", "", ""},
		{"inline node", "run: task release:npm:digest", "run: |\n          node <<'NODE'\n          NODE", "single release:npm task call"},
		{"chained run", "run: task release:npm:digest", "run: task release:npm:digest && node -e 1", "single release:npm task call"},
		{"flow run", "- name: Verify linked release tags and package manifests", "- {run: npm publish}", "unrecognised workflow line"},
		{"release environment", "environment: release", "environment: other", "expected release-npm.yml structure"},
		{"authorization in build", "      contents: read", "      contents: read\n      id-token: write", "expected release-npm.yml structure"},
		{"auth token", "environment: release", "environment: release\n    env:\n      NODE_AUTH_TOKEN: secret", "expected release-npm.yml structure"},
		{"extra job", "jobs:\n", "jobs:\n  example:\n    runs-on: ubuntu-latest\n", "expected release-npm.yml structure"},
		{"checkout a mutable tag", "ref: ${{ github.sha }}", "ref: refs/tags/${{ inputs.tag }}", "expected release-npm.yml structure"},
		{"tool before checkout verification", "run: task release:npm:verify-checkout", "run: task release:npm:verify-tarballs", "expected release-npm.yml structure"},
		{"missing Task verifier", verifier, "", "expected release-npm.yml structure"},
		{"Task verifier ahead of installer", installerAndVerifier, verifier + installer, "expected release-npm.yml structure"},
		{"other local action", "./.github/actions/verify-task", "./.github/actions/other", "action must be pinned to a full SHA"},
		{"short download pin", regexp.MustCompile(`actions/download-artifact@[0-9a-f]{40}`).FindString(workflow), "actions/download-artifact@abcd", "action must be pinned to a full SHA"},
		{"skip tarball verification", "run: task release:npm:verify-tarballs", "run: task release:npm:publish", "expected release-npm.yml structure"},
		{"install packages in publish", "run: task release:npm:publish", "run: npm ci", "single release:npm task call"},
		{"digest from downloaded metadata", "BUILD_DIGESTS: ${{ needs.build.outputs.digests }}", "BUILD_DIGESTS: ${{ steps.pack.outputs.digests }}", "expected release-npm.yml structure"},
		{"wrong Task version", taskVersion, "version: 0.0.0", "Task versions must match"},
		{"unmatched Task pin", taskPin, "arduino/setup-task@" + strings.Repeat("0", 40) + " # v0.0.0", "pin must match ci.yml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if !strings.Contains(workflow, tt.old) {
				t.Fatalf("workflow no longer contains %q; update mutation", tt.old)
			}
			mutated := strings.Replace(workflow, tt.old, tt.new, 1)
			assertErr(t, releasecheck.CheckNPMWorkflow(mutated, ci), tt.wantErr)
		})
	}
}

func TestCheckNPMWorkflowCISources(t *testing.T) {
	t.Parallel()
	workflow := readRepo(t, ".github/workflows/release-npm.yml")
	ci := readRepo(t, ".github/workflows/ci.yml")
	pin := regexp.MustCompile(`actions/checkout@[0-9a-f]{40} # v[0-9.]+`).FindString(ci)
	version := regexp.MustCompile(`version: [0-9]+\.[0-9]+\.[0-9]+`).FindString(ci)
	taskPin := regexp.MustCompile(`arduino/setup-task@[0-9a-f]{40} # v[0-9.]+`).FindString(ci)
	if pin == "" || version == "" || taskPin == "" {
		t.Fatal("ci.yml must contain the checkout and setup-task pins and Task version")
	}
	tests := []struct {
		name, ci, wantErr string
	}{
		{"pin in comment", strings.ReplaceAll(ci, pin, "actions/checkout@"+strings.Repeat("0", 40)+" # v1") + "\n# uses: " + pin + "\n", "actions/checkout pin must match ci.yml"},
		{"one CI action SHA drifts", strings.Replace(ci, pin, "actions/checkout@"+strings.Repeat("0", 40)+" # v1", 1), "actions/checkout pin must match ci.yml"},
		{"one CI action version comment drifts", strings.Replace(ci, pin, strings.Split(pin, " # ")[0]+" # v0.0.0", 1), "actions/checkout pin must match ci.yml"},
		{"setup-task with inputs before uses", ci + "      - with:\n          " + version + "\n        uses: " + taskPin + "\n", ""},
		{"quoted unrelated version", ci + "      - uses: ex/ample@v1\n        with:\n          version: \"1.2.3\"\n", ""},
		{"one CI Task version drifts", strings.Replace(ci, version, "version: 0.0.0", 1), "both Task versions must match ci.yml"},
		{"expected version in comment", strings.ReplaceAll(ci, version, "version: 0.0.0") + "\n# " + version + "\n", "both Task versions must match ci.yml"},
		{"expected version belongs to another step", strings.ReplaceAll(ci, version, "version: 0.0.0") + "      - uses: ex/ample@v1\n        with:\n          " + version + "\n", "both Task versions must match ci.yml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertErr(t, releasecheck.CheckNPMWorkflow(workflow, tt.ci), tt.wantErr)
		})
	}
}

const (
	goodSchema = "https://raw.githubusercontent.com/googleapis/release-please/v17.6.0/schemas/config.json"
	goodConfig = `{"$schema":"` + goodSchema + `","packages":{
	"a":{"release-type":"node","component":"a","extra-files":[{"type":"json","path":"/p.json","jsonpath":"$.x"}]},
	"b":{"release-type":"go","component":"b"}},
	"plugins":[{"type":"linked-versions","components":["a","b"]}]}`
)

func TestCheckConfig(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, config, manifest, wantErr string
	}{
		{"valid", goodConfig, `{"b":"0.1.0"}`, ""},
		{"bad schema", strings.Replace(goodConfig, "v17.6.0", "main", 1), `{}`, "$schema"},
		{"missing schema", `{"packages":{}}`, `{}`, "$schema"},
		{"packages not object", `{"$schema":"` + goodSchema + `","packages":[]}`, `{}`, "packages must be an object"},
		{"no release-type", strings.Replace(goodConfig, `"release-type":"go",`, "", 1), `{}`, "needs a release-type"},
		{"no component", strings.Replace(goodConfig, `"component":"b"`, `"component":""`, 1), `{}`, "needs a component"},
		{"duplicate component", strings.Replace(goodConfig, `"component":"b"`, `"component":"a"`, 1), `{}`, "unique"},
		{"extra-file without path", strings.Replace(goodConfig, `"path":"/p.json",`, "", 1), `{}`, "needs type and path"},
		{"json extra-file without jsonpath", strings.Replace(goodConfig, `"jsonpath":"$.x"`, `"jsonpath":"x"`, 1), `{}`, "jsonpath"},
		{"linked component missing", strings.Replace(goodConfig, `["a","b"]`, `["a","c"]`, 1), `{}`, "linked component c"},
		{"manifest path not in config", goodConfig, `{"zzz":"1.0.0"}`, "in manifest but not in config"},
		{"invalid json", `{`, `{}`, "unexpected end"},
		{"null manifest", goodConfig, `null`, "must be JSON objects"},
		{"null config", `null`, `{}`, "must be JSON objects"},
		{"linked-versions without components", strings.Replace(goodConfig, `"components":["a","b"]`, `"x":1`, 1), `{}`, "needs a components array"},
		{"extra-files as object", strings.Replace(goodConfig, `"extra-files":[{"type":"json","path":"/p.json","jsonpath":"$.x"}]`, `"extra-files":{}`, 1), `{}`, "extra-files must be an array"},
		{"plugins as object", strings.Replace(goodConfig, `"plugins":[{"type":"linked-versions","components":["a","b"]}]`, `"plugins":{}`, 1), `{}`, "plugins must be an array"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertErr(t, releasecheck.CheckConfig([]byte(tt.config), []byte(tt.manifest)), tt.wantErr)
		})
	}
}

func TestCheckVersions(t *testing.T) {
	t.Parallel()
	good := releasecheck.Versions{
		ReleasePleaseWorkflow: "uses: googleapis/release-please-action@" + strings.Repeat("a", 40) + " # v5.0.0\n",
		Config:                goodSchema,
		Docs:                  "npm exec --package=release-please@17.6.0 -- x\n",
		Taskfile:              "  RELEASE_PLEASE: release-please@17.6.0\n",
	}
	tests := []struct {
		name    string
		mutate  func(*releasecheck.Versions)
		wantErr string
	}{
		{"valid", func(*releasecheck.Versions) {}, ""},
		{"action comment", func(v *releasecheck.Versions) {
			v.ReleasePleaseWorkflow = strings.Replace(v.ReleasePleaseWorkflow, "v5.0.0", "v5.0.1", 1)
		}, "action"},
		{"action not sha", func(v *releasecheck.Versions) {
			v.ReleasePleaseWorkflow = "uses: googleapis/release-please-action@v5 # v5.0.0\n"
		}, "action"},
		{"schema", func(v *releasecheck.Versions) { v.Config = strings.Replace(v.Config, "17.6.0", "17.5.0", 1) }, "schema URL"},
		{"docs missing", func(v *releasecheck.Versions) { v.Docs = "nothing\n" }, "should pin"},
		{"docs drift", func(v *releasecheck.Versions) { v.Docs += "release-please@17.5.0\n" }, "17.5.0"},
		{"taskfile", func(v *releasecheck.Versions) { v.Taskfile = "  RELEASE_PLEASE: release-please@17.5.0\n" }, "the Taskfile"},
		{"taskfile needs a separator", func(v *releasecheck.Versions) { v.Taskfile = "RELEASE_PLEASE: release-please@17.6.0" }, "the Taskfile"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := good
			tt.mutate(&in)
			assertErr(t, releasecheck.CheckVersions(in, releasecheck.ActionVersion, releasecheck.ReleasePleaseVersion), tt.wantErr)
		})
	}
}

func TestVerify(t *testing.T) {
	t.Parallel()
	files := []string{
		".github/workflows/release-npm.yml", ".github/workflows/release-please.yml",
		"release-please-config.json", ".release-please-manifest.json", "docs/releasing.md", "Taskfile.yml", ".github/workflows/ci.yml",
		".github/actions/verify-task/action.yml", ".github/workflows/dependabot-auto-merge.yml",
	}
	tests := []struct {
		name    string
		file    string
		old     string
		new     string
		wantErr string
	}{
		{"repository passes", "", "", "", ""},
		{"unreviewed release step", files[0], "release:npm:publish", "release:npm:digest", "release-npm.yml structure"},
		{"action pin drift", files[1], "# v5.0.0", "# v5.0.1", "release-please versions"},
		{"schema drift", files[2], "/release-please/v17.6.0/", "/release-please/v17.5.0/", "release-please versions"},
		{"manifest path not configured", files[3], `"go"`, `"nope"`, "in manifest but not in config"},
		{"docs pin drift", files[4], "release-please@17.6.0", "release-please@17.5.0", "release-please versions"},
		{"taskfile pin drift", files[5], "RELEASE_PLEASE: release-please@17.6.0", "RELEASE_PLEASE: release-please@17.5.0", "release-please versions"},
		{"comments between tasks", files[5], "  release:npm:digest:", "  # Pack the npm workspaces.\n  \n  release:npm:digest:", ""},
		{"changed command block comment", files[5], "# All three package allowlists already include dist.", "# Exercise command-block text preservation.", "npm release tasks: release:npm:digest"},
		{"skip trusted checkout", files[5], "commit=$(git rev-parse --verify HEAD)", "exit 0", "npm release tasks: release:npm:verify-checkout"},
		{"skip manifest verification", files[5], "node tools/release-npm/cli.mjs verify-manifests", "true", "npm release tasks: release:npm:verify-manifests"},
		{"skip tarball verification", files[5], "node tools/release-npm/cli.mjs verify-tarballs", "true", "npm release tasks: release:npm:verify-tarballs"},
		{"weaken digest install", files[5], "cd js\n        npm ci --ignore-scripts", "cd js\n        npm ci", "npm release tasks: release:npm:digest"},
		{"bypass publish CLI", files[5], "node tools/release-npm/cli.mjs publish", "npm publish release.tgz", "npm release tasks: release:npm:publish"},
		{"install before publish", files[5], "- node tools/release-npm/cli.mjs publish", "- npm ci\n      - node tools/release-npm/cli.mjs publish", "npm release tasks: release:npm:publish"},
		{"install through publish dependency", files[5], "  release:npm:publish:", "  release:npm:publish:\n    deps: [js:install]", "npm release tasks: release:npm:publish"},
		{"allow publish errors", files[5], "  release:npm:publish:", "  release:npm:publish:\n    ignore_error: true", "npm release tasks: release:npm:publish"},
		{"global environment settings", files[5], "silent: true", "silent: true\n\nenv:\n  NODE_AUTH_TOKEN: token", "unexpected top-level Taskfile setting"},
		{"shell in global variable", files[5], "RELEASE_PLEASE: release-please@17.6.0", "RELEASE_PLEASE:\n    sh: npm ci", "expected a literal global Taskfile variable"},
		{"global Node options", files[5], "vars:\n", "vars:\n  NODE_OPTIONS: --require ./setup.js\n", "expected a literal global Taskfile variable"},
		{"global Path override", files[5], "vars:\n", "vars:\n  PATH: ./bin\n", "expected a literal global Taskfile variable"},
		{"global defaults", files[5], "silent: true", "silent: true\n\nset: [xtrace]", "unexpected top-level Taskfile setting"},
		{"task before guarded definitions", files[5], "tasks:\n", "tasks:\n  earlier:\n    desc: \"Multiline YAML scalar\n      continues here\"\n    cmds:\n      - echo earlier\n", "expected leading npm release task release:npm:verify-checkout"},
		{"duplicate publish task", files[5], "  release:npm:test:", "  release:npm:publish:\n    cmds:\n      - npm publish tarball.tgz\n\n  release:npm:test:", "duplicate task release:npm:publish"},
		{"Task verifier command changed", files[7], "| sha256sum -c -", "| cat", "expected Task verifier structure"},
		{"Task verifier shell changed", files[7], "shell: bash", "shell: sh", "expected Task verifier structure"},
		{"Task verifier wrong checksum", files[7], regexp.MustCompile(`[0-9a-f]{64}`).FindString(readRepo(t, files[7])), strings.Repeat("0", 64), "checksum must match the Dependabot workflow"},
		{"Task verifier wrong installed version", files[0], regexp.MustCompile(`version: [0-9]+\.[0-9]+\.[0-9]+`).FindString(readRepo(t, files[0])), "version: 0.0.0", "Task verifier version must match both npm release installs"},
		{"missing file", files[5], "", "", "no such file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			for _, rel := range files {
				text := readRepo(t, rel)
				if rel == tt.file && tt.old != "" {
					if !strings.Contains(text, tt.old) {
						t.Fatalf("%s no longer contains %q; update the mutation", rel, tt.old)
					}
					text = strings.Replace(text, tt.old, tt.new, 1)
				}
				if rel == tt.file && tt.name == "missing file" {
					continue
				}
				dst := filepath.Join(root, rel)
				if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dst, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			errs := releasecheck.Verify(root)
			if tt.wantErr == "" {
				if len(errs) != 0 {
					t.Fatalf("Verify = %v, want none", errs)
				}
				return
			}
			var all []string
			for _, err := range errs {
				all = append(all, err.Error())
			}
			if joined := strings.Join(all, "\n"); !strings.Contains(joined, tt.wantErr) {
				t.Fatalf("Verify = %q, want an error containing %q", joined, tt.wantErr)
			}
		})
	}
}

func assertErr(t *testing.T, err error, want string) {
	t.Helper()
	switch {
	case want == "" && err != nil:
		t.Fatalf("unexpected error: %v", err)
	case want != "" && err == nil:
		t.Fatalf("expected an error containing %q", want)
	case want != "" && !strings.Contains(err.Error(), want):
		t.Fatalf("error %q does not contain %q", err, want)
	}
}
