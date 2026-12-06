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
	taskPin := regexp.MustCompile(`arduino/setup-task@[0-9a-f]{40}`).FindString(workflow)
	if taskVersion == "" || taskPin == "" {
		t.Fatal("workflow is missing the Task version or action pin")
	}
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
		{"skip tarball verification", "run: task release:npm:verify-tarballs", "run: task release:npm:publish", "expected release-npm.yml structure"},
		{"install packages in publish", "run: task release:npm:publish", "run: npm ci", "single release:npm task call"},
		{"digest from downloaded metadata", "BUILD_DIGESTS: ${{ needs.build.outputs.digests }}", "BUILD_DIGESTS: ${{ steps.pack.outputs.digests }}", "expected release-npm.yml structure"},
		{"wrong Task version", taskVersion, "version: 0.0.0", "Task versions must match"},
		{"unmatched Task pin", taskPin, "arduino/setup-task@" + strings.Repeat("0", 40), "pin must match ci.yml"},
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
