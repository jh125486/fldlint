// Runs the privileged Dependabot job's verify tasks (.github/Taskfile.verify.yml)
// end to end against stdin fixtures, offline (a fake `gh` stands in for the API),
// and guards the structure that keeps the PR head out of that job. Run by
// `task workflows:test`; needs `task` on the PATH.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { chmodSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";
import { after, test } from "node:test";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../../", import.meta.url));
const read = (path) => readFileSync(join(root, path), "utf8");
const VERIFY_TASKFILE = ".github/Taskfile.verify.yml";
const WORKFLOW = ".github/workflows/dependabot-auto-merge.yml";

const A = "a".repeat(40);
const B = "b".repeat(40);

const tmp = mkdtempSync(join(tmpdir(), "verify-tasks-"));
after(() => rmSync(tmp, { recursive: true, force: true }));
// Fake gh: only `gh api repos/actions/checkout/git/ref/tags/v7.0.1` resolves, to a commit A.
writeFileSync(
  join(tmp, "gh"),
  `#!/bin/sh\nif [ "$1 $2" = "api repos/actions/checkout/git/ref/tags/v7.0.1" ]; then\n  echo '{"object":{"type":"commit","sha":"${A}"}}'\n  exit 0\nfi\necho "404" >&2\nexit 1\n`,
);
chmodSync(join(tmp, "gh"), 0o755);

function runTask(name, stdin) {
  return spawnSync("task", ["-t", VERIFY_TASKFILE, name], {
    cwd: root,
    input: stdin,
    encoding: "utf8",
    env: { ...process.env, PATH: `${tmp}${delimiter}${process.env.PATH}` },
  });
}

const commit = (over = {}) => ({
  sha: A,
  author: { login: "dependabot[bot]" },
  committer: { login: "web-flow" },
  commit: { verification: { verified: true } },
  ...over,
});
const diffOf = (sha) => `--- a/x.yml\n+++ b/x.yml\n@@ -1 +1 @@\n+      - uses: actions/checkout@${sha} # v7.0.1\n`;

test("verify tasks read stdin and fail closed", async (t) => {
  const cases = [
    { name: "verify-commits passes a verified Dependabot commit", task: "verify-commits", stdin: JSON.stringify([[commit()]]), ok: true },
    { name: "verify-commits rejects a human commit", task: "verify-commits", stdin: JSON.stringify([[commit({ author: { login: "someone" } })]]), ok: false },
    { name: "verify-commits rejects an unverified signature", task: "verify-commits", stdin: JSON.stringify([[commit({ commit: { verification: { verified: false } } })]]), ok: false },
    { name: "verify-commits rejects empty stdin", task: "verify-commits", stdin: "", ok: false },
    { name: "verify-pins passes a pin that matches the tag", task: "verify-pins", stdin: diffOf(A), ok: true },
    { name: "verify-pins rejects a pin that does not match", task: "verify-pins", stdin: diffOf(B), ok: false },
    { name: "verify-pins rejects an empty diff", task: "verify-pins", stdin: "", ok: false },
  ];
  for (const c of cases) {
    await t.test(c.name, () => {
      const r = runTask(c.task, c.stdin);
      if (c.ok) {
        assert.equal(r.status, 0, r.stderr);
      } else {
        assert.notEqual(r.status, 0, "must fail closed");
        assert.match(r.stderr, /::error::/);
      }
    });
  }
});

test("verify Taskfile defines exactly the two tasks and reads nothing else", () => {
  const text = read(VERIFY_TASKFILE);
  assert.doesNotMatch(text, /^\s*(includes|dotenv|env):/m);
  const names = [...text.matchAll(/^ {2}([\w:-]+):\s*$/gm)].map((m) => m[1]).sort();
  assert.deepEqual(names, ["verify-commits", "verify-pins"]);
});

// Minimal reader for the job's steps: no YAML parser is available to the
// workflows:test node tests without installing JS dependencies, and the
// workflow only uses scalar keys, one level of `with:`/`env:` maps and `|`
// blocks. Whole-line comments are skipped and trailing ` # ...` comments are
// split off into `comments[key]`, so a comment can never satisfy an assertion.
// Each step is {keys, with, env, comments}; `with` and `env` are null when absent.
function readSteps(text) {
  const steps = [];
  let cur = null;
  let block = null; // {target, key, indent}
  let map = null; // "with" or "env"
  const setScalar = (target, key, value) => {
    const m = /^(.*?)(?:\s+#\s*(.*))?$/.exec(value);
    target[key] = m[1];
    if (m[2] !== undefined) cur.comments[key] = m[2];
  };
  const entry = (indent, key, value, target) => {
    if (value === "|") {
      target[key] = "";
      block = { target, key, indent };
    } else setScalar(target, key, value);
  };
  for (const raw of text.split("\n")) {
    const dash = /^ {6}- (\w[\w-]*):(?: (.*))?$/.exec(raw);
    if (dash) {
      cur = { keys: {}, with: null, env: null, comments: {} };
      steps.push(cur);
      block = map = null;
      entry(8, dash[1], dash[2] ?? "", cur.keys);
      continue;
    }
    if (!cur) continue;
    if (block && (raw.trim() === "" || raw.search(/\S/) > block.indent)) {
      if (raw.trim() !== "") block.target[block.key] += `${raw.trim()}\n`;
      continue;
    }
    block = null;
    if (/^\s*#/.test(raw) || raw.trim() === "") continue;
    if (/^ {0,5}\S/.test(raw)) { cur = null; continue; } // next job or top-level key
    const key = /^ {8}(\w[\w-]*):(?: (.*))?$/.exec(raw);
    if (key) {
      map = null;
      if ((key[1] === "with" || key[1] === "env") && !key[2]) { map = key[1]; cur[map] = {}; }
      else entry(8, key[1], key[2] ?? "", cur.keys);
      continue;
    }
    const nested = /^ {10}([\w-]+):(?: (.*))?$/.exec(raw);
    if (nested && map) entry(10, nested[1], nested[2] ?? "", cur[map]);
  }
  return steps;
}

const stepNamed = (steps, name) => {
  const found = steps.filter((s) => s.keys.name === name);
  assert.equal(found.length, 1, `exactly one step named ${name}`);
  return found[0];
};
const nameIndex = (steps, name) => steps.findIndex((s) => s.keys.name === name);

const ELIGIBLE = "steps.gate.outputs.eligible == 'true'";
const BASE_REF = "${{ github.event.pull_request.base.sha }}";

test("readSteps sees a block scalar, nested maps and trailing comments", () => {
  const steps = readSteps(
    ["jobs:", "  j:", "    steps:", "      - name: a", "        if: x # note", "        with:", "          ref: r", "        run: |", "          echo hi", "          echo there", "      # comment", "      - name: b", "        uses: o/r@" + A + " # v1.2.3"].join("\n"),
  );
  assert.equal(steps.length, 2);
  assert.equal(steps[0].keys.if, "x");
  assert.deepEqual(steps[0].with, { ref: "r" });
  assert.equal(steps[0].keys.run, "echo hi\necho there\n");
  assert.equal(steps[1].keys.uses, "o/r@" + A);
  assert.equal(steps[1].comments.uses, "v1.2.3");
  assert.equal(steps[0].comments.if, "note");
});

test("dependabot-auto-merge.yml runs only the base-commit verify tasks", () => {
  const workflow = read(WORKFLOW);
  assert.doesNotMatch(workflow, /node \.github\//);
  assert.doesNotMatch(workflow, /\.github\/scripts\/verify-/);
  const job = workflow.slice(workflow.indexOf("  auto-merge:"), workflow.indexOf("\n  disarm:"));
  const steps = readSteps(job);

  const checkout = stepNamed(steps, "Check out verification scripts");
  assert.equal(checkout.keys.if, ELIGIBLE);
  assert.match(checkout.keys.uses, /^actions\/checkout@[0-9a-f]{40}$/);
  assert.deepEqual(checkout.with, {
    ref: BASE_REF,
    "sparse-checkout": "/.github/Taskfile.verify.yml\n/.github/scripts/\n",
    "sparse-checkout-cone-mode": "false",
    "persist-credentials": "false",
  });

  const verify = [
    ["Verify every commit is a verified Dependabot commit", ELIGIBLE, "verify-commits", "gh api \"repos/${REPO}/pulls/${PR_NUMBER}/commits\" --paginate --slurp \\\n| task -t .github/Taskfile.verify.yml verify-commits\n"],
    ["Verify action pins match upstream tags", `${ELIGIBLE} && steps.gate.outputs.pins == 'true'`, "verify-pins", "gh pr diff \"$PR_URL\" | task -t .github/Taskfile.verify.yml verify-pins\n"],
  ];
  for (const [name, cond, , tail] of verify) {
    const s = stepNamed(steps, name);
    assert.equal(s.keys.if, cond);
    assert.equal(s.keys["continue-on-error"], undefined);
    assert.equal(s.keys.shell, undefined);
    assert.equal(s.keys.run, `set -euo pipefail\n${tail}`);
    assert.doesNotMatch(s.keys.run, /\|\||;|&&/);
  }

  const order = [
    "Check out verification scripts",
    "Install Task",
    "Verify the Task binary",
    "Verify every commit is a verified Dependabot commit",
    "Verify action pins match upstream tags",
    "Enable squash auto-merge",
  ].map((n) => nameIndex(steps, n));
  assert.ok(order.every((i, k) => i >= 0 && (k === 0 || i > order[k - 1])), `step order ${order}`);
  assert.equal(stepNamed(steps, "Enable squash auto-merge").keys["continue-on-error"], undefined);
});

test("setup-task is pinned like ci.yml, has no env or token, and its binary hash is checked", () => {
  const pin = /uses: (arduino\/setup-task@[0-9a-f]{40} # v[\d.]+)/;
  const ci = read(".github/workflows/ci.yml").match(pin)?.[1];
  const workflow = read(WORKFLOW);
  const steps = readSteps(workflow.slice(workflow.indexOf("  auto-merge:"), workflow.indexOf("\n  disarm:")));
  const install = stepNamed(steps, "Install Task");
  assert.equal(`${install.keys.uses} # ${install.comments.uses}`, ci);
  assert.equal(install.keys.if, ELIGIBLE);
  assert.equal(install.env, null);
  assert.equal(install.keys["continue-on-error"], undefined);
  assert.deepEqual(Object.keys(install.with), ["version"]);
  assert.match(install.with.version, /^\d+\.\d+\.\d+$/);

  const check = stepNamed(steps, "Verify the Task binary");
  assert.equal(check.keys.if, ELIGIBLE);
  assert.equal(check.keys["continue-on-error"], undefined);
  assert.equal(check.env, null);
  const m = /^set -euo pipefail\n# Task (\d+\.\d+\.\d+) linux_amd64 binary \(task_linux_amd64\.tar\.gz\)\necho "([0-9a-f]{64})  \$\(command -v task\)" \| sha256sum -c -\n$/.exec(check.keys.run);
  assert.ok(m, `hash step shape: ${check.keys.run}`);
  assert.equal(m[1], install.with.version, "the hash comment names the installed Task version");
});
