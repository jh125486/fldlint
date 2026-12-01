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

test("dependabot-auto-merge.yml runs only the base-commit verify tasks", () => {
  const workflow = read(WORKFLOW);
  assert.doesNotMatch(workflow, /node \.github\//);
  assert.doesNotMatch(workflow, /\.github\/scripts\/verify-/);
  assert.match(workflow, /task -t \.github\/Taskfile\.verify\.yml verify-commits/);
  assert.match(workflow, /task -t \.github\/Taskfile\.verify\.yml verify-pins/);
  assert.match(workflow, /ref: \$\{\{ github\.event\.pull_request\.base\.sha \}\}/);
  assert.match(workflow, /sparse-checkout: \|\n\s+\/\.github\/Taskfile\.verify\.yml\n\s+\/\.github\/scripts\/\n\s+sparse-checkout-cone-mode: false\n\s+persist-credentials: false/);
  // The verifications must run before auto-merge is requested.
  const at = (s) => workflow.indexOf(s);
  assert.ok(at("yml verify-commits") < at("yml verify-pins") && at("yml verify-pins") < at("run: gh pr merge --auto"));
  assert.ok(at("name: Install Task") > at("Check out verification scripts") && at("name: Install Task") < at("yml verify-commits"));
});

test("setup-task is pinned by the same SHA and version as ci.yml, without a token", () => {
  const pin = /uses: (arduino\/setup-task@[0-9a-f]{40} # v[\d.]+)/;
  const ci = read(".github/workflows/ci.yml").match(pin)?.[1];
  const dependabot = read(WORKFLOW).match(pin)?.[1];
  assert.ok(ci && dependabot);
  assert.equal(dependabot, ci);
  const step = read(WORKFLOW).match(/name: Install Task[\s\S]*?(?=\n\n|\n      - name:)/)?.[0] ?? "";
  assert.match(step, /version: \d+\.\d+\.\d+/);
  assert.doesNotMatch(step, /repo-token|secrets\./);
});
