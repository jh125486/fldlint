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

// Strict whitelist reader for the privileged job. No YAML parser is available
// to the workflows:test node tests without installing JS dependencies, so this
// reads only the shapes the job uses (`- key:` step starts, scalar keys, one
// level of `with:`/`env:` maps, `|` blocks) and THROWS on any other non-blank,
// non-comment line (flow style, merge keys, anchors, ...). Trailing ` # ...`
// comments are split into `comments`, so a comment never satisfies an assertion.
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
    if (block && (raw.trim() === "" || raw.search(/\S/) > block.indent)) {
      if (raw.trim() !== "") block.target[block.key] += `${raw.trim()}\n`;
      continue;
    }
    block = null;
    if (/^\s*#/.test(raw) || raw.trim() === "") continue;
    const key = cur && /^ {8}(\w[\w-]*):(?: (.*))?$/.exec(raw);
    if (key) {
      map = null;
      if ((key[1] === "with" || key[1] === "env") && !key[2]) { map = key[1]; cur[map] = {}; }
      else entry(8, key[1], key[2] ?? "", cur.keys);
      continue;
    }
    const nested = cur && map && /^ {10}([\w-]+):(?: (.*))?$/.exec(raw);
    if (nested) {
      entry(10, nested[1], nested[2] ?? "", cur[map]);
      continue;
    }
    throw new Error(`unrecognised workflow line (not in the reader's whitelist): ${raw}`);
  }
  return steps;
}

// The auto-merge job: header keys (indent 4) and its steps.
function readJob(text) {
  const job = text.slice(text.indexOf("  auto-merge:\n"), text.indexOf("\n  disarm:"));
  const at = job.indexOf("\n    steps:\n");
  const header = [...job.slice(0, at).matchAll(/^ {4}([^\s#][^:\n]*):/gm)].map((m) => m[1]);
  return { header, steps: readSteps(job.slice(at + "\n    steps:\n".length)) };
}

test("readSteps reads the supported shapes and rejects everything else", () => {
  const ok = readSteps(
    ["      - name: a", "        if: x # note", "        with:", "          ref: r", "        run: |", "          echo hi", "          echo there", "      # comment", "      - name: b", "        uses: o/r@" + A + " # v1.2.3"].join("\n"),
  );
  assert.equal(ok.length, 2);
  assert.equal(ok[0].keys.if, "x");
  assert.equal(ok[0].comments.if, "note");
  assert.deepEqual(ok[0].with, { ref: "r" });
  assert.equal(ok[0].keys.run, "echo hi\necho there\n");
  assert.equal(ok[1].keys.uses, "o/r@" + A);
  assert.equal(ok[1].comments.uses, "v1.2.3");
  for (const bad of [
    "      - {name: x, run: gh pr merge}",
    "      - name: x\n        <<: {continue-on-error: true}",
    "      - name: x\n        env: {GH_TOKEN: t}\n        shell: bash\n        - extra",
    "      - name: x\n        with:\n          <<: *a",
    "      - name: x\n        &anchor: y",
  ]) {
    assert.throws(() => readSteps(bad), /unrecognised workflow line/, bad);
  }
});

const ELIGIBLE = "steps.gate.outputs.eligible == 'true'";
const GH_TOKEN = "${{ secrets.GITHUB_TOKEN }}";
// The complete, ordered step list of the privileged job. Any added, removed,
// reordered or re-keyed step fails here. `uses` steps are compared by action
// name only (a Dependabot SHA bump needs no test edit; the pin tests below
// cover the SHAs). `run` and `if` strings are exact.
const EXPECTED_STEPS = [
  { name: "Fetch Dependabot metadata", id: "metadata", uses: "dependabot/fetch-metadata", with: { "github-token": GH_TOKEN } },
  {
    name: "Decide eligibility",
    id: "gate",
    env: {
      UPDATE_TYPE: "${{ steps.metadata.outputs.update-type }}",
      ECOSYSTEM: "${{ steps.metadata.outputs.package-ecosystem }}",
      DEPS_JSON: "${{ steps.metadata.outputs.updated-dependencies-json }}",
    },
    run: "set -euo pipefail\neligible=false\nif [ \"$UPDATE_TYPE\" != \"version-update:semver-major\" ] \\\n&& [ -n \"$DEPS_JSON\" ] \\\n&& [ \"$(jq 'length' <<<\"$DEPS_JSON\")\" -gt 0 ] \\\n&& jq -e 'all(.[]; .updateType == \"version-update:semver-patch\" or .updateType == \"version-update:semver-minor\")' <<<\"$DEPS_JSON\" >/dev/null; then\neligible=true\nfi\necho \"eligible=$eligible\" >> \"$GITHUB_OUTPUT\"\necho \"pins=$([ \"$ECOSYSTEM\" = github_actions ] && echo true || echo false)\" >> \"$GITHUB_OUTPUT\"\n",
  },
  {
    name: "Check out verification scripts",
    if: ELIGIBLE,
    uses: "actions/checkout",
    with: {
      ref: "${{ github.event.pull_request.base.sha }}",
      "sparse-checkout": "/.github/Taskfile.verify.yml\n/.github/scripts/\n",
      "sparse-checkout-cone-mode": "false",
      "persist-credentials": "false",
    },
  },
  { name: "Install Task", if: ELIGIBLE, uses: "arduino/setup-task", with: { version: "<version>" } },
  {
    name: "Verify the Task binary",
    if: ELIGIBLE,
    run: "set -euo pipefail\n# Task <version> linux_amd64 binary (task_linux_amd64.tar.gz)\necho \"<sha256>  $(command -v task)\" | sha256sum -c -\n",
  },
  {
    name: "Verify every commit is a verified Dependabot commit",
    if: ELIGIBLE,
    env: { REPO: "${{ github.repository }}", PR_NUMBER: "${{ github.event.pull_request.number }}", GH_TOKEN },
    run: 'set -euo pipefail\ngh api "repos/${REPO}/pulls/${PR_NUMBER}/commits" --paginate --slurp \\\n| task -t .github/Taskfile.verify.yml verify-commits\n',
  },
  {
    name: "Verify action pins match upstream tags",
    if: `${ELIGIBLE} && steps.gate.outputs.pins == 'true'`,
    env: { PR_URL: "${{ github.event.pull_request.html_url }}", GH_TOKEN },
    run: 'set -euo pipefail\ngh pr diff "$PR_URL" | task -t .github/Taskfile.verify.yml verify-pins\n',
  },
  {
    name: "Enable squash auto-merge",
    if: ELIGIBLE,
    env: { PR_URL: "${{ github.event.pull_request.html_url }}", HEAD_SHA: "${{ github.event.pull_request.head.sha }}", GH_TOKEN },
    run: 'gh pr merge --auto --squash --match-head-commit "$HEAD_SHA" "$PR_URL"',
  },
  {
    name: "Disable auto-merge when ineligible or failed",
    if: `failure() || steps.gate.outputs.eligible != 'true'`,
    env: { PR_URL: "${{ github.event.pull_request.html_url }}", GH_TOKEN },
    run: "gh pr merge --disable-auto \"$PR_URL\" || echo \"disable-auto returned an error; checking state\"\n# gh prints an empty line (not \"null\") for a JSON null, so test the\n# boolean and fail closed on anything but exactly \"true\".\noff=$(gh pr view \"$PR_URL\" --json autoMergeRequest --jq '.autoMergeRequest == null')\nif [ \"$off\" != \"true\" ]; then\necho \"::error::auto-merge is not confirmed off (got: '$off')\"\nexit 1\nfi\n",
  },
];

test("dependabot-auto-merge.yml's privileged job is exactly the whitelisted steps", () => {
  const workflow = read(WORKFLOW);
  assert.doesNotMatch(workflow, /node \.github\//);
  assert.doesNotMatch(workflow, /\.github\/scripts\/verify-/);
  const { header, steps } = readJob(workflow);
  // No `defaults` (a default shell would reach every step) or anything else.
  assert.deepEqual(header, ["if", "runs-on", "timeout-minutes", "permissions"]);

  const actual = steps.map((s) => {
    const { name, id, if: cond, uses, run, ...rest } = s.keys;
    assert.deepEqual(Object.keys(rest), [], `unexpected keys on step ${name}`);
    return {
      name,
      ...(id !== undefined && { id }),
      ...(cond !== undefined && { if: cond }),
      ...(uses !== undefined && { uses: uses.replace(/@[0-9a-f]{40}$/, "") }),
      ...(s.with && { with: name === "Install Task" ? { version: s.with.version.replace(/^\d+\.\d+\.\d+$/, "<version>") } : s.with }),
      ...(s.env && { env: s.env }),
      ...(run !== undefined && {
        run: name === "Verify the Task binary" ? run.replace(/Task \d+\.\d+\.\d+/, "Task <version>").replace(/"[0-9a-f]{64} /, '"<sha256> ') : run,
      }),
    };
  });
  assert.deepEqual(actual, EXPECTED_STEPS);
  for (const s of steps.filter((x) => x.keys.uses)) assert.match(s.keys.uses, /@[0-9a-f]{40}$/);
});

test("setup-task is pinned like ci.yml and its binary hash matches the installed version", () => {
  const pin = /uses: (arduino\/setup-task@[0-9a-f]{40} # v[\d.]+)/;
  const ci = read(".github/workflows/ci.yml").match(pin)?.[1];
  const { steps } = readJob(read(WORKFLOW));
  const install = steps.find((s) => s.keys.name === "Install Task");
  assert.equal(`${install.keys.uses} # ${install.comments.uses}`, ci);
  assert.match(install.with.version, /^\d+\.\d+\.\d+$/);
  const check = steps.find((s) => s.keys.name === "Verify the Task binary");
  const m = /^set -euo pipefail\n# Task (\d+\.\d+\.\d+) linux_amd64 binary \(task_linux_amd64\.tar\.gz\)\necho "[0-9a-f]{64}  \$\(command -v task\)" \| sha256sum -c -\n$/.exec(check.keys.run);
  assert.ok(m, `hash step shape: ${check.keys.run}`);
  assert.equal(m[1], install.with.version, "the hash comment names the installed Task version");
});
