package corpus

import (
	"os"
	"path/filepath"
	"strings"
)

// envAllow is the allowlist of the child environment: nothing like GH_TOKEN,
// AWS_*, SSH_AUTH_SOCK or npm tokens reaches a process, whatever the parent
// has. Per-run caches (see InitCaches) keep third-party builds from touching
// the caches a workflow may persist.
var envAllow = []string{
	"PATH", "HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "TERM", "TMPDIR", "TMP", "TEMP", "RUNNER_TEMP",
	"JAVA_HOME", "GOROOT", "GOPATH", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS", "MISE_DATA_DIR", "MISE_CONFIG_DIR", "MISE_CACHE_DIR",
}

// trustedAllow are the extra variables only this checkout's own (trusted)
// builds may inherit.
var trustedAllow = []string{"GOPROXY", "GOFLAGS", "GOMODCACHE", "GOCACHE", "GOPRIVATE", "GONOSUMDB", "GOSUMDB", "GOTOOLCHAIN", "MAVEN_OPTS"}

// Caches are the per-run directories and files of third-party steps.
type Caches struct {
	GoMod   string
	GoCache string
	M2      string
	NPM     string
	// Home is a throwaway HOME for third-party steps: ~/.netrc, ~/.m2/settings.xml, ~/.npmrc stay unreachable.
	Home string
	// NPMUser and NPMGlobal: npm refuses the same file for the user and global config, so each gets its own empty one.
	NPMUser   string
	NPMGlobal string
	// Settings is an empty Maven settings file: no <server> credentials, mirrors or profiles from the user's real one.
	Settings string
}

// InitCaches lays out the per-run caches under dir and creates the throwaway
// HOME and the empty npm and Maven config files.
func InitCaches(dir string) (*Caches, error) {
	c := &Caches{
		GoMod:     filepath.Join(dir, "gomod"),
		GoCache:   filepath.Join(dir, "gocache"),
		M2:        filepath.Join(dir, "m2"),
		NPM:       filepath.Join(dir, "npm"),
		Home:      filepath.Join(dir, "home"),
		NPMUser:   filepath.Join(dir, "npmrc-user"),
		NPMGlobal: filepath.Join(dir, "npmrc-global"),
		Settings:  filepath.Join(dir, "settings.xml"),
	}
	if err := os.MkdirAll(c.Home, 0o750); err != nil {
		return nil, err
	}
	for path, content := range map[string]string{c.NPMUser: "", c.NPMGlobal: "", c.Settings: "<settings/>\n"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// ChildEnv builds a child's complete environment from base (normally the
// parent's) through the allowlist, never by inheriting. trusted is true for
// builds of this checkout and false (the default profile) for third-party
// code; extra wins over everything. c may be nil (no per-run caches).
func ChildEnv(trusted bool, extra map[string]string, base map[string]string, c *Caches) map[string]string {
	env := map[string]string{}
	for _, k := range envAllow {
		if v, ok := base[k]; ok {
			env[k] = v
		}
	}
	if trusted {
		for _, k := range trustedAllow {
			if v, ok := base[k]; ok {
				env[k] = v
			}
		}
	}
	env["CI"] = "1"
	env["GIT_TERMINAL_PROMPT"] = "0"
	env["GIT_CONFIG_NOSYSTEM"] = "1"
	env["GIT_CONFIG_GLOBAL"] = "/dev/null"
	if !trusted {
		// Third-party code. Environment variables beat a project .npmrc for the default registry, but not
		// for scoped registries or lockfile "resolved" URLs; the .npmrc files are removed from the clone
		// and the lockfile remains repo-controlled (see the README).
		for k, v := range map[string]string{
			"GOTOOLCHAIN":               "local",
			"NPM_CONFIG_REGISTRY":       "https://registry.npmjs.org/",
			"NPM_CONFIG_IGNORE_SCRIPTS": "true",
			"NPM_CONFIG_GIT":            "/nonexistent/git",
			"NPM_CONFIG_AUDIT":          "false",
			"NPM_CONFIG_FUND":           "false",
			"GOENV":                     "off",
			"GOFLAGS":                   "-modcacherw",
		} {
			env[k] = v
		}
		if c != nil {
			// Tool managers (mise shims) find their installs through HOME; keep pointing them at the real one.
			if home := base["HOME"]; home != "" {
				setDefault(env, "MISE_DATA_DIR", filepath.Join(home, ".local/share/mise"))
				setDefault(env, "MISE_CONFIG_DIR", filepath.Join(home, ".config/mise"))
				setDefault(env, "MISE_CACHE_DIR", filepath.Join(home, ".cache/mise"))
				env["MAVEN_USER_HOME"] = filepath.Join(home, ".m2") // only the wrapper's Maven distribution lives here
			}
			for k, v := range map[string]string{
				"HOME":                    c.Home,
				"GOMODCACHE":              c.GoMod,
				"GOCACHE":                 c.GoCache,
				"NPM_CONFIG_CACHE":        c.NPM,
				"NPM_CONFIG_USERCONFIG":   c.NPMUser,
				"NPM_CONFIG_GLOBALCONFIG": c.NPMGlobal,
			} {
				env[k] = v
			}
		}
	}
	for k, v := range extra {
		env[k] = v
	}
	return env
}

func setDefault(env map[string]string, k, v string) {
	if _, ok := env[k]; !ok {
		env[k] = v
	}
}

// EnvMap parses os.Environ()-style KEY=VALUE entries (later entries win).
func EnvMap(environ []string) map[string]string {
	m := make(map[string]string, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			m[k] = v
		}
	}
	return m
}
