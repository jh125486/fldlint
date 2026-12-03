package corpus

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// prepareJs builds this checkout's js/ workspace. It is trusted: lifecycle
// scripts must run (the workspaces build through pre-hooks).
func (r *Runner) prepareJs() error {
	x := r.sh("npm", []string{"run", "build", "--silent"}, shOpts{cwd: r.js(), trusted: true})
	if !x.exitIs(0) {
		return fmt.Errorf("building js/ failed: %s", tail2000(or(x.Stderr, x.Stdout)))
	}
	return nil
}

func fileURL(p string) string {
	return (&url.URL{Scheme: "file", Path: p}).String()
}

func jsString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// eslintConfig writes the flat config used for the report and the fix.
func (r *Runner) eslintConfig(tmp string) (string, error) {
	plugin := fileURL(filepath.Join(r.js(), "packages/eslint-plugin/dist/index.js"))
	// Resolve the parser the way Node does from js/package.json.
	x := r.sh("node", []string{"-p", "require.resolve('@typescript-eslint/parser')"}, shOpts{cwd: r.js(), trusted: true})
	if !x.exitIs(0) {
		return "", fmt.Errorf("resolving @typescript-eslint/parser failed: %s", tail(or(x.Stderr, x.Stdout), 600))
	}
	parser := fileURL(strings.TrimSpace(x.Stdout))
	file := filepath.Join(tmp, "eslint.config.mjs")
	cfg := `import fldlint from ` + jsString(plugin) + `;
import * as tsParser from ` + jsString(parser) + `;
export default [
  { ignores: ["**/node_modules/**", "**/dist/**", "**/build/**", "**/coverage/**", "**/.next/**"] },
  fldlint.configs.recommended,
  { files: ["**/*.{js,jsx,mjs,cjs,ts,tsx,mts,cts}"], languageOptions: { parser: tsParser } },
];
`
	return file, os.WriteFile(file, []byte(cfg), 0o600)
}

type eslintFile struct {
	Messages []struct {
		RuleID  *string `json:"ruleId"`
		Fatal   bool    `json:"fatal"`
		Message string  `json:"message"`
	} `json:"messages"`
}

func (r *Runner) runEslint(dir, cfg string, deadline time.Time, fix bool) ([]eslintFile, error) {
	eslint := filepath.Join(r.js(), "node_modules/.bin/eslint")
	args := []string{"--config", cfg, "--format", "json", "--no-warn-ignored"}
	if fix {
		args = append(args, "--fix")
	}
	args = append(args, ".")
	x := r.sh(eslint, args, shOpts{cwd: dir, deadline: deadline})
	if x.TimedOut {
		return nil, &TimeoutError{"eslint", "tool"}
	}
	if !x.exitIs(0) && !x.exitIs(1) {
		return nil, &StepError{fmt.Sprintf("eslint exit %s: %s", x.exitText(), tail(or(x.Stderr, x.Stdout), 600)), "tool"}
	}
	var files []eslintFile
	if err := json.Unmarshal([]byte(x.Stdout), &files); err != nil {
		return nil, &StepError{fmt.Sprintf("eslint did not print JSON: %s", tail(or(x.Stdout, x.Stderr), 600)), "tool"}
	}
	return files, nil
}

// tscBuild runs this checkout's tsc, never the repo's node_modules/.bin/tsc,
// so no repo-chosen binary runs.
func (r *Runner) tscBuild(dir string, deadline time.Time) *Build {
	if !exists(filepath.Join(dir, "tsconfig.json")) {
		return skippedBuild("no tsconfig.json")
	}
	tsc := filepath.Join(r.js(), "node_modules/.bin/tsc")
	return buildResult(r.sh(tsc, []string{"--noEmit", "-p", "tsconfig.json"}, shOpts{cwd: dir, deadline: deadline}), "tsc --noEmit")
}

// removeNpmrc removes every .npmrc outside node_modules (and .git, and symlinks):
// a repo's scoped registries would otherwise redirect installs.
func removeNpmrc(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		switch {
		case e.Name() == "node_modules" || e.Name() == ".git":
		case e.Name() == ".npmrc":
			// Also a symlink (Remove deletes the link, not its target) or a directory (RemoveAll
			// does not follow symlinks inside it).
			if err := os.RemoveAll(p); err != nil {
				return err
			}
		case e.Type()&os.ModeSymlink != 0:
		case e.IsDir():
			if err := removeNpmrc(p); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Runner) analyzeJs(dir, tmp string, deadline time.Time, out *RepoResult) error {
	cfg, err := r.eslintConfig(tmp)
	if err != nil {
		return err
	}
	if exists(filepath.Join(dir, "package.json")) && exists(filepath.Join(dir, "tsconfig.json")) {
		if err := removeNpmrc(dir); err != nil {
			return err
		}
		x := r.sh("npm", []string{"install", "--ignore-scripts", "--no-audit", "--no-fund", "--loglevel=error"}, shOpts{cwd: dir, deadline: deadline})
		if x.TimedOut {
			return &TimeoutError{"npm install", "infra"}
		}
		ok := x.exitIs(0)
		out.Deps = &Deps{OK: &ok}
		if !ok {
			out.Deps.Log = tail2000(x.Stderr)
		}
	}
	if err := r.commitBaseline(dir, deadline); err != nil {
		return err
	}
	out.Build.Pre = r.tscBuild(dir, deadline)
	counts := NewCounts()
	files, err := r.runEslint(dir, cfg, deadline, false)
	if err != nil {
		return err
	}
	for _, f := range files {
		for _, m := range f.Messages {
			if m.RuleID == nil && m.Fatal {
				counts.bumpParseError("parse-error")
				continue
			}
			if m.RuleID != nil && strings.HasPrefix(*m.RuleID, "fldlint/") {
				counts.addFromMessage((*m.RuleID)[len("fldlint/"):], m.Message)
			}
		}
	}
	out.Counts = counts
	if _, err := r.runEslint(dir, cfg, deadline, true); err != nil {
		return err
	}
	return r.afterFix(dir, deadline, out, func() *Build { return r.tscBuild(dir, deadline) })
}
