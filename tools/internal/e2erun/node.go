package e2erun

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// The fingerprint and baseline code is the TypeScript engine in @fldlint/core;
// the scenarios exist to run it, so the runner calls it through one node
// process per use instead of reimplementing it. The program is passed on the
// command line (node --input-type=module -e), the input arrives as JSON on
// standard input and the result is written to standard output.
const nodeBridge = `
import { readFileSync } from "node:fs";
const inp = JSON.parse(readFileSync(0, "utf8"));
const core = await import(inp.core);
let out;
if (inp.mode === "baseline") {
  out = core.formatBaseline(inp.fingerprints);
} else {
  const baseline = inp.baselineFlag ? core.readBaseline(inp.baseline) : null;
  const lines = [];
  for (const { path: file, rel } of inp.files) {
    let findings;
    try {
      findings = core.analyze(readFileSync(file, "utf8"), file, core.nodeModuleHost);
    } catch (e) {
      lines.push("error " + rel + " " + String(e.message).split("\n")[0]);
      continue;
    }
    const positioned = findings.map((f) => ({ ruleId: f.site.ruleId, key: core.staticFingerprintKey(f.site.keyValue ?? null), line: f.site.line, col: f.site.col }));
    for (const f of core.assignOccurrences(positioned)) {
      const fp = core.fingerprint({ ruleId: f.ruleId, path: rel, key: f.key, occ: f.occ });
      const state = baseline ? " " + (baseline.has(fp) ? "unchanged" : "new") : "";
      lines.push(fp + " " + f.ruleId + " " + rel + ":" + f.line + ":" + f.col + " " + (f.key === null ? "-" : JSON.stringify(f.key)) + state);
    }
  }
  out = lines.join("\n") + (lines.length ? "\n" : "");
}
process.stdout.write(out);
`

type bridgeInput struct {
	Mode         string       `json:"mode"`
	Core         string       `json:"core"`
	Fingerprints []string     `json:"fingerprints,omitempty"`
	BaselineFlag bool         `json:"baselineFlag,omitempty"`
	Baseline     *string      `json:"baseline"`
	Files        []bridgeFile `json:"files,omitempty"`
}

type bridgeFile struct {
	Path string `json:"path"`
	Rel  string `json:"rel"`
}

func (r *runner) callNode(ctx context.Context, in bridgeInput) (string, error) {
	in.Core = fileURL(filepath.Join(r.root, "js/packages/core/dist/index.js"))
	payload, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	cctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, r.node, "--input-type=module", "-e", nodeBridge) //nolint:gosec // G204: fixed program and arguments
	cmd.Dir = r.root
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if cctx.Err() != nil && ctx.Err() == nil {
			return "", fmt.Errorf("timed out after %s", r.timeout)
		}
		return "", fmt.Errorf("node: %w\n%s", err, stderr.String())
	}
	return decodeLossy(stdout.Bytes()), nil
}

// formatBaseline is core.formatBaseline.
func (r *runner) formatBaseline(ctx context.Context, fingerprints []string) (string, error) {
	if fingerprints == nil {
		fingerprints = []string{}
	}
	return r.callNode(ctx, bridgeInput{Mode: "baseline", Fingerprints: fingerprints})
}

var fingerprintSource = regexp.MustCompile(`\.(ts|mts|cts|js|mjs|cjs|tsx|jsx)$`)

// fingerprintTool is the `fingerprints` tool: every finding of the project as
// `<fingerprint> <rule> <path>:<line>:<col> <key>`. args are the step's
// arguments after the tool name, with {baseline} already expanded.
func (r *runner) fingerprintTool(ctx context.Context, work string, args []string) (string, error) {
	in := bridgeInput{Mode: "fingerprints"}
	if len(args) > 0 && args[0] == "--baseline" {
		in.BaselineFlag = true
		if len(args) > 1 {
			in.Baseline = &args[1]
		}
	}
	var walk func(d string) error
	walk = func(d string) error {
		des, err := os.ReadDir(d)
		if err != nil {
			return err
		}
		names := make([]string, len(des))
		byName := make(map[string]os.DirEntry, len(des))
		for i, e := range des {
			names[i] = e.Name()
			byName[e.Name()] = e
		}
		sortUTF16(names)
		for _, name := range names {
			if name == "node_modules" || name == ".git" {
				continue
			}
			p := filepath.Join(d, name)
			switch t := byName[name].Type(); {
			case t.IsDir():
				if err := walk(p); err != nil {
					return err
				}
			case t.IsRegular() && fingerprintSource.MatchString(name) && !strings.HasSuffix(name, ".d.ts") && !strings.HasPrefix(name, "eslint.config"):
				rel, err := filepath.Rel(work, p)
				if err != nil {
					return err
				}
				in.Files = append(in.Files, bridgeFile{Path: p, Rel: strings.ReplaceAll(rel, `\`, "/")})
			}
		}
		return nil
	}
	if err := walk(work); err != nil {
		return "", err
	}
	return r.callNode(ctx, in)
}

// fileURL is Node's pathToFileURL(p).href for an absolute path.
func fileURL(p string) string {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(p)}
	return u.String()
}
