// Release-pipeline guards, run by `task workflows:test` (node --test).
// Catches release errors before a release: heredoc syntax, config shape,
// the prepare script, and Release Please version drift.
import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../../", import.meta.url));
const read = (path) => readFileSync(join(root, path), "utf8");

// The Release Please CLI version bundled in the pinned action (see the
// release-please.yml action SHA). Bump all of these together.
const ACTION_VERSION = "v5.0.0";
const RELEASE_PLEASE_VERSION = "17.6.0";

test("inline node heredocs in release-npm.yml parse", () => {
  const workflow = read(".github/workflows/release-npm.yml");
  const blocks = [...workflow.matchAll(/^( *)node --input-type=module <<'NODE'\n([\s\S]*?)\n\1NODE$/gm)];
  assert.ok(blocks.length >= 3, `expected at least 3 heredocs, found ${blocks.length}`);
  const dir = mkdtempSync(join(tmpdir(), "heredoc-"));
  try {
    blocks.forEach(([, indent, body], index) => {
      const source = body.split("\n").map((line) => (line.startsWith(indent) ? line.slice(indent.length) : line)).join("\n");
      const file = join(dir, `block-${index}.mjs`);
      writeFileSync(file, source);
      const result = spawnSync(process.execPath, ["--check", file], { encoding: "utf8" });
      assert.equal(result.status, 0, `heredoc ${index} failed node --check:\n${result.stderr}`);
    });
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("release-npm.yml does not reference npm token secrets", () => {
  assert.doesNotMatch(read(".github/workflows/release-npm.yml"), /NODE_AUTH_TOKEN|NPM_TOKEN/);
});

test("release-please-config.json has the expected structure", () => {
  const config = JSON.parse(read("release-please-config.json"));
  assert.match(config.$schema, /^https:\/\/raw\.githubusercontent\.com\/googleapis\/release-please\/v\d+\.\d+\.\d+\/schemas\/config\.json$/);
  assert.equal(typeof config.packages, "object");
  const manifest = JSON.parse(read(".release-please-manifest.json"));
  const components = [];
  for (const [path, pkg] of Object.entries(config.packages)) {
    assert.ok(pkg["release-type"], `${path} needs a release-type`);
    assert.ok(pkg.component, `${path} needs a component`);
    components.push(pkg.component);
    for (const extra of pkg["extra-files"] ?? []) {
      assert.ok(extra.type && extra.path, `${path} extra-file needs type and path`);
      if (["json", "yaml", "toml"].includes(extra.type)) assert.match(extra.jsonpath ?? "", /^\$\./, `${path} ${extra.path}`);
    }
  }
  assert.equal(new Set(components).size, components.length, "components must be unique");
  for (const plugin of config.plugins ?? []) {
    if (plugin.type !== "linked-versions") continue;
    for (const component of plugin.components) assert.ok(components.includes(component), `linked component ${component} is not configured`);
  }
  for (const path of Object.keys(manifest)) assert.ok(path in config.packages, `${path} in manifest but not in config`);
});

test("prepare-release-pr.cjs parses and rejects missing arguments", () => {
  const script = join(root, ".github/scripts/prepare-release-pr.cjs");
  execFileSync(process.execPath, ["--check", script]);
  const result = spawnSync(process.execPath, [script], { encoding: "utf8" });
  assert.equal(result.status, 1);
  assert.match(result.stderr, /Expected the release-please executable and a metadata directory/);
});

test("Release Please versions agree across the action, config and docs", () => {
  const workflow = read(".github/workflows/release-please.yml");
  assert.match(workflow, new RegExp(`googleapis/release-please-action@[0-9a-f]{40} # ${ACTION_VERSION.replaceAll(".", "\\.")}\\b`));
  assert.ok(read("release-please-config.json").includes(`/release-please/v${RELEASE_PLEASE_VERSION}/schemas/config.json`));
  const pins = [...read("docs/releasing.md").matchAll(/release-please@([0-9.]+)/g)].map((match) => match[1]);
  assert.ok(pins.length >= 2, "docs/releasing.md should pin release-please");
  for (const pin of pins) assert.equal(pin, RELEASE_PLEASE_VERSION);
});
