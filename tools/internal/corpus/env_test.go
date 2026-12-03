package corpus_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/corpus"
)

var secrets = []string{"GH_TOKEN", "GITHUB_TOKEN", "AWS_SECRET_ACCESS_KEY", "SSH_AUTH_SOCK", "NPM_TOKEN", "NODE_AUTH_TOKEN", "ACTIONS_RUNTIME_TOKEN"}

func baseEnv() map[string]string {
	return map[string]string{
		"PATH": "/bin", "HOME": "/h", "GH_TOKEN": "x", "GITHUB_TOKEN": "g", "AWS_SECRET_ACCESS_KEY": "y", "SSH_AUTH_SOCK": "/s",
		"NPM_TOKEN": "z", "NODE_AUTH_TOKEN": "w", "ACTIONS_RUNTIME_TOKEN": "r",
	}
}

func TestChildEnv(t *testing.T) {
	t.Parallel()
	caches, err := corpus.InitCaches(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	trustedBase := baseEnv()
	for k, v := range map[string]string{"GOPROXY": "https://p", "GOFLAGS": "-mod=mod", "GOMODCACHE": "/m", "GOCACHE": "/c", "GOPRIVATE": "x", "GOTOOLCHAIN": "go1.99", "MAVEN_OPTS": "-Xmx1g"} {
		trustedBase[k] = v
	}

	tests := []struct {
		name    string
		trusted bool
		extra   map[string]string
		base    map[string]string
		caches  *corpus.Caches
		want    map[string]string // exact values
		absent  []string
	}{
		{
			name: "third-party profile drops secrets and pins git", base: baseEnv(),
			want:   map[string]string{"PATH": "/bin", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1", "GIT_TERMINAL_PROMPT": "0", "CI": "1"},
			absent: secrets,
		},
		{
			name: "trusted profile drops secrets too", trusted: true, base: baseEnv(),
			want:   map[string]string{"PATH": "/bin", "HOME": "/h", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1"},
			absent: secrets,
		},
		{
			name: "third-party profile pins every setting", caches: caches, base: baseEnv(),
			want: map[string]string{
				"GOENV": "off", "GOTOOLCHAIN": "local", "GOFLAGS": "-modcacherw",
				"GOMODCACHE": caches.GoMod, "GOCACHE": caches.GoCache,
				"NPM_CONFIG_CACHE": caches.NPM, "NPM_CONFIG_GIT": "/nonexistent/git",
				"NPM_CONFIG_USERCONFIG": caches.NPMUser, "NPM_CONFIG_GLOBALCONFIG": caches.NPMGlobal,
				"NPM_CONFIG_REGISTRY": "https://registry.npmjs.org/", "NPM_CONFIG_IGNORE_SCRIPTS": "true",
				"NPM_CONFIG_AUDIT": "false", "NPM_CONFIG_FUND": "false",
				"HOME": caches.Home, "MAVEN_USER_HOME": "/h/.m2",
				"MISE_DATA_DIR": "/h/.local/share/mise", "MISE_CONFIG_DIR": "/h/.config/mise", "MISE_CACHE_DIR": "/h/.cache/mise",
			},
		},
		{
			name: "third-party profile ignores a Go setting of the parent", base: trustedBase,
			want:   map[string]string{"GOFLAGS": "-modcacherw", "GOTOOLCHAIN": "local", "GOENV": "off"},
			absent: []string{"GOPROXY", "GOPRIVATE", "MAVEN_OPTS"},
		},
		{
			name: "trusted profile keeps the real HOME and passes Go settings through, without GOTOOLCHAIN=local forced", trusted: true, caches: caches, base: trustedBase,
			want:   map[string]string{"HOME": "/h", "GOPROXY": "https://p", "GOFLAGS": "-mod=mod", "GOMODCACHE": "/m", "GOCACHE": "/c", "GOPRIVATE": "x", "GOTOOLCHAIN": "go1.99", "MAVEN_OPTS": "-Xmx1g"},
			absent: []string{"GOENV", "NPM_CONFIG_IGNORE_SCRIPTS", "NPM_CONFIG_REGISTRY", "MAVEN_USER_HOME"},
		},
		{
			name: "an allowlisted MISE directory of the parent is kept", caches: caches, base: map[string]string{"HOME": "/h", "MISE_DATA_DIR": "/data"},
			want: map[string]string{"MISE_DATA_DIR": "/data", "MISE_CONFIG_DIR": "/h/.config/mise"},
		},
		{
			name: "no HOME in the parent: no MISE or Maven home", caches: caches, base: map[string]string{"PATH": "/bin"},
			want:   map[string]string{"HOME": caches.Home},
			absent: []string{"MISE_DATA_DIR", "MAVEN_USER_HOME"},
		},
		{
			name: "extra wins over everything", base: baseEnv(), extra: map[string]string{"GOPROXY": "off", "GIT_CONFIG_GLOBAL": "x"},
			want: map[string]string{"GOPROXY": "off", "GIT_CONFIG_GLOBAL": "x"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := corpus.ChildEnv(tt.trusted, tt.extra, tt.base, tt.caches)
			for k, v := range tt.want {
				if env[k] != v {
					t.Errorf("%s = %q, want %q", k, env[k], v)
				}
			}
			for _, k := range tt.absent {
				if v, ok := env[k]; ok {
					t.Errorf("%s leaked into the child environment: %q", k, v)
				}
			}
		})
	}
}

func TestInitCaches(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c, err := corpus.InitCaches(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.NPMUser == c.NPMGlobal {
		t.Error("npm refuses the same file for user and global config")
	}
	if st, err := os.Stat(c.Home); err != nil || !st.IsDir() {
		t.Errorf("home: %v", err)
	}
	for _, p := range []string{c.NPMUser, c.NPMGlobal} {
		if b, err := os.ReadFile(p); err != nil || len(b) != 0 {
			t.Errorf("%s must be an empty file: %q %v", p, b, err)
		}
	}
	if b, err := os.ReadFile(c.Settings); err != nil || strings.TrimSpace(string(b)) != "<settings/>" {
		t.Errorf("settings: %q %v", b, err)
	}
	for _, p := range []string{c.GoMod, c.GoCache, c.M2, c.NPM, c.Home} {
		if !strings.HasPrefix(p, dir+string(filepath.Separator)) {
			t.Errorf("%s is outside the run's directory", p)
		}
	}
	file := filepath.Join(dir, "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := corpus.InitCaches(file); err == nil {
		t.Error("a layout under a regular file must fail")
	}
}

func TestEnvMap(t *testing.T) {
	t.Parallel()
	got := corpus.EnvMap([]string{"A=1", "B=", "C=x=y", "A=2", "=skipped", "NOEQUALS"})
	want := map[string]string{"A": "2", "B": "", "C": "x=y"}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}
