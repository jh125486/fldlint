// Release-pipeline guards, run by `task workflows:test` (node --test).
// Catches release errors before a release: heredoc syntax and undefined names,
// publish-job invariants, config shape,
// the prepare script, and Release Please version drift.
import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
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

const workflowText = () => read(".github/workflows/release-npm.yml");

function heredocBlocks() {
  const blocks = [...workflowText().matchAll(/^( *)node --input-type=module <<'NODE'\n([\s\S]*?)\n\1NODE$/gm)];
  return blocks.map(([, indent, body]) =>
    body.split("\n").map((line) => (line.startsWith(indent) ? line.slice(indent.length) : line)).join("\n"));
}

test("every heredoc opener in release-npm.yml is one of the checked blocks", () => {
  const workflow = workflowText();
  const openers = [...workflow.matchAll(/<<-?\s*["'\\]?\w+/g)].length;
  const inline = [...workflow.matchAll(/--input-type/g)].length;
  const blocks = heredocBlocks().length;
  assert.ok(blocks >= 4, `expected at least 4 heredocs, found ${blocks}`);
  assert.equal(openers, blocks, "a heredoc opener variant is not matched by the extractor");
  assert.equal(inline, blocks, "an --input-type invocation is not matched by the extractor");
});

// Syntax checks cannot see missing imports or typos. Lint with no-undef using
// the ESLint from the js workspace; skipped when `npm ci` has not run there
// (check:shared installs it first).
const eslintPath = join(root, "js/node_modules/eslint/package.json");
test("inline node heredocs have no undefined identifiers", { skip: !existsSync(eslintPath) && "js dependencies are not installed" }, async () => {
  const { ESLint } = createRequire(eslintPath)("eslint");
  const nodeGlobals = Object.fromEntries(
    ["process", "Buffer", "console", "fetch", "AbortSignal", "URL", "setTimeout"].map((name) => [name, "readonly"]));
  const eslint = new ESLint({
    cwd: root,
    overrideConfigFile: true,
    overrideConfig: {
      languageOptions: { ecmaVersion: "latest", sourceType: "module", globals: nodeGlobals },
      rules: { "no-undef": "error", "no-unused-vars": "error" },
    },
  });
  for (const [index, source] of heredocBlocks().entries()) {
    const [result] = await eslint.lintText(source, { filePath: join(root, `release-npm-heredoc-${index}.mjs`) });
    const messages = result.messages.map((m) => `${m.line}:${m.column} ${m.message}`);
    assert.deepEqual(messages, [], `heredoc ${index} has lint errors`);
  }
});

test("release-npm.yml trusted-publishing invariants", () => {
  const workflow = workflowText();
  const jobsAt = workflow.indexOf("\njobs:\n");
  const parts = workflow.slice(jobsAt + 7).split(/^  (?=[a-z][\w-]*:\n)/m).filter(Boolean);
  const jobs = Object.fromEntries(parts.map((part) => [part.slice(0, part.indexOf(":")), part]));
  assert.deepEqual(Object.keys(jobs).sort(), ["build", "publish"]);
  assert.match(jobs.publish, /^    environment: release$/m);
  assert.match(jobs.publish, /^      id-token: write$/m);
  assert.doesNotMatch(jobs.build, /id-token:\s*write/);
  assert.doesNotMatch(workflow.slice(0, jobsAt), /id-token:\s*write/);
  assert.doesNotMatch(workflow, /registry-url/);
  assert.doesNotMatch(jobs.publish, /secrets\./);
  const publishes = [...workflow.matchAll(/execFileSync\("npm", \[[^\]]*\]/g)].map(([text]) => text).filter((text) => text.includes('"publish"'));
  assert.ok(publishes.length >= 1, "expected at least one npm publish invocation");
  assert.equal([...workflow.matchAll(/\bnpm publish\b|"publish"/g)].length, publishes.length, "an npm publish invocation is not recognised");
  for (const text of publishes) assert.ok(text.includes('"--provenance"'), `npm publish without --provenance: ${text}`);
});

test("inline node heredocs in release-npm.yml parse", () => {
  const dir = mkdtempSync(join(tmpdir(), "heredoc-"));
  try {
    heredocBlocks().forEach((source, index) => {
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
  assert.ok(pins.length >= 1, "docs/releasing.md should pin release-please");
  for (const pin of pins) assert.equal(pin, RELEASE_PLEASE_VERSION);
  assert.match(read("Taskfile.yml"), new RegExp(`RELEASE_PLEASE: release-please@${RELEASE_PLEASE_VERSION.replaceAll(".", "\\.")}\\s`));
});
