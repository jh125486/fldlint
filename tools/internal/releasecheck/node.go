package releasecheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrNoESLint means the js workspace has no installed ESLint (`npm ci` has not
// run there); callers skip the lint check with a clear message.
var ErrNoESLint = errors.New("js dependencies are not installed")

// CheckSyntax runs `node --check` over each heredoc body, saved as an ES module.
func CheckSyntax(ctx context.Context, blocks []string) error {
	node, err := exec.LookPath("node")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "heredoc-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for i, source := range blocks {
		file := filepath.Join(dir, fmt.Sprintf("block-%d.mjs", i))
		if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
			return err
		}
		var stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, node, "--check", file) //nolint:gosec // G204: node from PATH, file written above
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("heredoc %d failed node --check:\n%s", i, stderr.String())
		}
	}
	return nil
}

// eslintScript lints each block with the js workspace's ESLint: no-undef and
// no-unused-vars as errors over ES modules with the Node globals the heredocs
// use. Input is {"root", "blocks"} on stdin; output is one message list per block.
const eslintScript = `
const { createRequire } = require('node:module');
const { join } = require('node:path');
let input = '';
process.stdin.setEncoding('utf8');
process.stdin.on('data', chunk => { input += chunk; });
process.stdin.on('end', async () => {
  const { root, blocks } = JSON.parse(input);
  const { ESLint } = createRequire(join(root, 'js/node_modules/eslint/package.json'))('eslint');
  const nodeGlobals = Object.fromEntries(
    ['process', 'Buffer', 'console', 'fetch', 'AbortSignal', 'URL', 'setTimeout'].map(name => [name, 'readonly']));
  const eslint = new ESLint({
    cwd: root,
    overrideConfigFile: true,
    overrideConfig: {
      languageOptions: { ecmaVersion: 'latest', sourceType: 'module', globals: nodeGlobals },
      rules: { 'no-undef': 'error', 'no-unused-vars': 'error' },
    },
  });
  const out = [];
  for (const [index, source] of blocks.entries()) {
    const [result] = await eslint.lintText(source, { filePath: join(root, 'release-npm-heredoc-' + index + '.mjs') });
    out.push(result.messages.map(m => m.line + ':' + m.column + ' ' + m.message));
  }
  process.stdout.write(JSON.stringify(out));
});
`

// LintUndefined lints each heredoc body with the js workspace's ESLint under
// root (no-undef and no-unused-vars). It returns ErrNoESLint when ESLint is
// not installed there.
func LintUndefined(ctx context.Context, root string, blocks []string) error {
	if _, err := os.Stat(filepath.Join(root, "js/node_modules/eslint/package.json")); err != nil {
		return ErrNoESLint
	}
	input, err := json.Marshal(map[string]any{"root": root, "blocks": blocks})
	if err != nil {
		return err
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "node", "-e", eslintScript)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("eslint failed to run: %w\n%s", err, stderr.String())
	}
	var results [][]string
	if err := json.Unmarshal(stdout.Bytes(), &results); err != nil {
		return err
	}
	for i, messages := range results {
		if len(messages) > 0 {
			return fmt.Errorf("heredoc %d has lint errors: %s", i, strings.Join(messages, "; "))
		}
	}
	return nil
}
