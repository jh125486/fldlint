package releasecheck_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/releasecheck"
)

func TestCheckSyntax(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		blocks  func(t *testing.T) []string
		wantErr string
	}{
		{"valid module", func(*testing.T) []string { return []string{"import { x } from 'node:fs';\nconsole.log(x);"} }, ""},
		{"top-level await", func(*testing.T) []string { return []string{"await Promise.resolve(1);"} }, ""},
		{"syntax error", func(*testing.T) []string { return []string{"const = ;"} }, "heredoc 0 failed node --check"},
		{"second block fails", func(*testing.T) []string { return []string{"1;", "function ("} }, "heredoc 1 failed"},
		{"release-npm.yml heredocs", func(t *testing.T) []string {
			return releasecheck.HeredocBlocks(readRepo(t, ".github/workflows/release-npm.yml"))
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertErr(t, releasecheck.CheckSyntax(t.Context(), tt.blocks(t)), tt.wantErr)
		})
	}
}

func TestLintUndefined(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		noJS    bool // lint under an empty root, where ESLint is not installed
		blocks  func(t *testing.T) []string
		wantErr string
	}{
		{"clean", false, func(*testing.T) []string {
			return []string{"import { readFileSync } from 'node:fs';\nconsole.log(readFileSync, process.env, fetch);"}
		}, ""},
		{"undefined identifier", false, func(*testing.T) []string { return []string{"console.log(missing);"} }, "'missing' is not defined"},
		{"unused variable", false, func(*testing.T) []string { return []string{"const unused = 1;"} }, "'unused' is assigned a value but never used"},
		{"undeclared global", false, func(*testing.T) []string { return []string{"console.log(require);"} }, "'require' is not defined"},
		{"second block fails", false, func(*testing.T) []string { return []string{"console.log(1);", "nope();"} }, "heredoc 1 has lint errors"},
		{"release-npm.yml heredocs", false, func(t *testing.T) []string {
			return releasecheck.HeredocBlocks(readRepo(t, ".github/workflows/release-npm.yml"))
		}, ""},
		{"eslint not installed", true, func(*testing.T) []string { return []string{"1;"} }, "js dependencies are not installed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := repoRoot(t)
			if tt.noJS {
				root = t.TempDir()
				err := releasecheck.LintUndefined(t.Context(), root, tt.blocks(t))
				if !errors.Is(err, releasecheck.ErrNoESLint) {
					t.Fatalf("err = %v, want ErrNoESLint", err)
				}
				assertErr(t, err, tt.wantErr)
				return
			}
			if _, err := os.Stat(filepath.Join(root, "js/node_modules/eslint/package.json")); err != nil {
				t.Skip("js dependencies are not installed (run `npm ci` in js/, as check:shared does)")
			}
			assertErr(t, releasecheck.LintUndefined(t.Context(), root, tt.blocks(t)), tt.wantErr)
		})
	}
}
