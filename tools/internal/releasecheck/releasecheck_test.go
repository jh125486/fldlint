package releasecheck_test

import (
	"os"
	"path/filepath"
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

const heredoc = "      - run: |\n          node --input-type=module <<'NODE'\n          console.log(1);\n          NODE\n"

// validWorkflow is a minimal release-npm.yml with four heredocs and a
// provenance-enabled publish.
func validWorkflow() string {
	return "name: x\npermissions:\n  contents: read\n\njobs:\n" +
		"  build:\n    steps:\n" + heredoc + heredoc + heredoc +
		"  publish:\n    environment: release\n    permissions:\n      id-token: write\n    steps:\n" + heredoc +
		"      - run: |\n          execFileSync(\"npm\", [\"publish\", \"--provenance\"]);\n"
}

func TestHeredocBlocks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		workflow string
		want     []string
	}{
		{"none", "name: x\n", nil},
		{"one dedented", heredoc, []string{"console.log(1);"}},
		{"unterminated is ignored", "  node --input-type=module <<'NODE'\n  a\n", nil},
		{"terminator right after opener does not close", "  node --input-type=module <<'NODE'\n  NODE\n  x\n  NODE\n", []string{"NODE\nx"}},
		{"blank lines keep", "node --input-type=module <<'NODE'\na\n\nb\nNODE\n", []string{"a\n\nb"}},
		{"two blocks", heredoc + heredoc, []string{"console.log(1);", "console.log(1);"}},
		{"other heredoc is not matched", "cat <<'EOF'\nx\nEOF\n", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := releasecheck.HeredocBlocks(tt.workflow)
			if strings.Join(got, "\x00") != strings.Join(tt.want, "\x00") || len(got) != len(tt.want) {
				t.Fatalf("HeredocBlocks = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCheckHeredocs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mutate  func(string) string
		wantErr string
	}{
		{"valid", func(s string) string { return s }, ""},
		{"too few", func(s string) string { return strings.Replace(s, heredoc, "", 1) }, "expected at least 4 heredocs"},
		{"unmatched opener variant", func(s string) string { return s + "x <<-EOF\n" }, "opener variant"},
		{"unmatched input-type", func(s string) string { return s + "node --input-type=commonjs -e 1\n" }, "--input-type invocation"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertErr(t, releasecheck.CheckHeredocs(tt.mutate(validWorkflow())), tt.wantErr)
		})
	}
}

func TestCheckPublishInvariants(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mutate  func(string) string
		wantErr string
	}{
		{"valid", func(s string) string { return s }, ""},
		{"extra job", func(s string) string { return s + "  other:\n    steps: []\n" }, "jobs are"},
		{"no environment", func(s string) string { return strings.Replace(s, "    environment: release\n", "", 1) }, "environment: release"},
		{"no id-token", func(s string) string { return strings.Replace(s, "      id-token: write\n", "", 1) }, "id-token: write"},
		{"build id-token", func(s string) string {
			return strings.Replace(s, "  build:\n", "  build:\n    permissions:\n      id-token: write\n", 1)
		}, "build job"},
		{"workflow id-token", func(s string) string { return strings.Replace(s, "contents: read", "id-token: write", 1) }, "workflow level"},
		{"registry-url", func(s string) string { return s + "registry-url: x\n" }, "registry-url"},
		{"secrets", func(s string) string {
			return strings.Replace(s, "    environment: release\n", "    environment: release\n    env: ${{ secrets.X }}\n", 1)
		}, "secrets"},
		{"no provenance", func(s string) string { return strings.Replace(s, ", \"--provenance\"", "", 1) }, "without --provenance"},
		{"no publish", func(s string) string { return strings.Replace(s, "\"publish\", ", "\"view\", ", 1) }, "at least one npm publish"},
		{"unrecognised publish", func(s string) string { return s + "run: npm publish\n" }, "not recognised"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertErr(t, releasecheck.CheckPublishInvariants(tt.mutate(validWorkflow())), tt.wantErr)
		})
	}
}

func TestCheckNoTokens(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, workflow, wantErr string
	}{
		{"clean", validWorkflow(), ""},
		{"auth token", "env: NODE_AUTH_TOKEN\n", "NODE_AUTH_TOKEN"},
		{"npm token", "${{ secrets.NPM_TOKEN }}\n", "NPM_TOKEN"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertErr(t, releasecheck.CheckNoTokens(tt.workflow), tt.wantErr)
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
		"release-please-config.json", ".release-please-manifest.json", "docs/releasing.md", "Taskfile.yml",
	}
	tests := []struct {
		name    string
		file    string
		old     string
		new     string
		wantErr string
	}{
		{"repository passes", "", "", "", ""},
		{"publish without provenance", files[0], `"--provenance"`, `"--noop"`, "provenance"},
		{"token secret", files[0], "id-token: write", "id-token: write\n    env: NPM_TOKEN", "NPM_TOKEN"},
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
