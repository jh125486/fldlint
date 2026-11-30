import assert from "node:assert/strict";
import { test } from "node:test";
import { parseChangedUses, resolveTagCommit, verifyDiff } from "./verify-action-pins.mjs";

const A = "a".repeat(40);
const B = "b".repeat(40);
const C = "c".repeat(40);
const diffOf = (...lines) => ["--- a/x.yml", "+++ b/x.yml", "@@ -1 +1 @@", ...lines].join("\n");

// refs: "owner/repo@tag" -> {type, sha}; tags: sha -> {type, sha}
const mockApi = (refs, tags = {}) => ({
  getRef: async (o, r, tag) => {
    const v = refs[`${o}/${r}@${tag}`];
    if (!v) throw new Error("404");
    return v;
  },
  getTag: async (_o, _r, sha) => tags[sha],
});

test("parseChangedUses", async (t) => {
  const co = { owner: "actions", repo: "checkout", sha: A, tag: "v7.0.1" };
  const cases = [
    { name: "added pin with comment", diff: diffOf(`+      - uses: actions/checkout@${A} # v7.0.1`), entries: [co], errors: 0 },
    { name: "subpath action", diff: diffOf(`+        uses: github/codeql-action/init@${A} # v4.1.0`), entries: [{ owner: "github", repo: "codeql-action", sha: A, tag: "v4.1.0" }], errors: 0 },
    { name: "removed and context lines ignored", diff: diffOf(`-      - uses: actions/checkout@${B} # v7.0.0`, `       - uses: actions/checkout@${B} # v7.0.0`), entries: [], errors: 0 },
    { name: "local action skipped", diff: diffOf("+      - uses: ./.github/actions/x"), entries: [], errors: 0 },
    { name: "tag pin rejected", diff: diffOf("+      - uses: actions/checkout@v7"), entries: [], errors: 1 },
    { name: "short sha rejected", diff: diffOf("+      - uses: actions/checkout@abc123 # v7.0.1"), entries: [], errors: 1 },
    { name: "uppercase sha rejected", diff: diffOf(`+      - uses: actions/checkout@${"A".repeat(40)} # v7.0.1`), entries: [], errors: 1 },
    { name: "missing comment rejected", diff: diffOf(`+      - uses: actions/checkout@${A}`), entries: [], errors: 1 },
    { name: "docker rejected", diff: diffOf("+      - uses: docker://alpine:3"), entries: [], errors: 1 },
    { name: "text after version comment", diff: diffOf(`+      - uses: actions/checkout@${A} # v7.0.1 extra`), entries: [], errors: 1 },
    { name: "flow style mapping", diff: diffOf(`+      - {uses: actions/checkout@${A}, name: x}`), entries: [], errors: 1 },
    { name: "quoted key", diff: diffOf(`+      - "uses": actions/checkout@${A} # v7.0.1`), entries: [], errors: 1 },
    { name: "single-quoted key", diff: diffOf(`+      - 'uses' : actions/checkout@${A} # v7.0.1`), entries: [], errors: 1 },
    { name: "owner missing", diff: diffOf(`+      - uses: o@${A} # v1.0.0`), entries: [], errors: 1 },
    { name: "path traversal repo", diff: diffOf(`+      - uses: o/..@${A} # v1.0.0`), entries: [], errors: 1 },
    { name: "query in repo", diff: diffOf(`+      - uses: o/r?x=1@${A} # v1.0.0`), entries: [], errors: 1 },
    { name: "fragment in repo", diff: diffOf(`+      - uses: o/r#x@${A} # v1.0.0`), entries: [], errors: 1 },
    { name: "bad owner chars", diff: diffOf(`+      - uses: o.x/r@${A} # v1.0.0`), entries: [], errors: 1 },
    { name: "CRLF tolerated", diff: diffOf(`+      - uses: actions/checkout@${A} # v7.0.1\r`), entries: [co], errors: 0 },
  ];
  for (const c of cases) {
    await t.test(c.name, () => {
      const got = parseChangedUses(c.diff);
      assert.deepEqual(got.entries, c.entries);
      assert.equal(got.errors.length, c.errors);
    });
  }
});

test("resolveTagCommit", async (t) => {
  const e = { owner: "o", repo: "r", tag: "v1" };
  await t.test("lightweight tag", async () => {
    assert.equal(await resolveTagCommit(e, mockApi({ "o/r@v1": { type: "commit", sha: A } })), A);
  });
  await t.test("API sha is lowercased", async () => {
    assert.equal(await resolveTagCommit(e, mockApi({ "o/r@v1": { type: "commit", sha: "A".repeat(40) } })), A);
  });
  await t.test("annotated tag is dereferenced", async () => {
    const api = mockApi({ "o/r@v1": { type: "tag", sha: B } }, { [B]: { type: "commit", sha: A } });
    assert.equal(await resolveTagCommit(e, api), A);
  });
  await t.test("non-commit target rejected", async () => {
    await assert.rejects(resolveTagCommit(e, mockApi({ "o/r@v1": { type: "tree", sha: A } })));
  });
});

test("verifyDiff", async (t) => {
  const refs = { "o/r@v1.0.0": { type: "commit", sha: A } };
  const cases = [
    { name: "match", diff: diffOf(`+      - uses: o/r@${A} # v1.0.0`), problems: 0 },
    { name: "mismatch", diff: diffOf(`+      - uses: o/r@${C} # v1.0.0`), problems: 1 },
    { name: "unknown tag", diff: diffOf(`+      - uses: o/r@${A} # v9.9.9`), problems: 1 },
    { name: "uppercase API sha still matches", diff: diffOf(`+      - uses: o/r@${B} # v2.0.0`), problems: 0, refs: { "o/r@v2.0.0": { type: "commit", sha: "B".repeat(40) } } },
    { name: "no pins in diff", diff: diffOf("+name: x"), problems: 1 },
    { name: "one bad of two", diff: diffOf(`+      - uses: o/r@${A} # v1.0.0`, `+      - uses: o/r@${C} # v1.0.0`), problems: 1 },
  ];
  for (const c of cases) {
    await t.test(c.name, async () => {
      assert.equal((await verifyDiff(c.diff, mockApi(c.refs ?? refs))).length, c.problems);
    });
  }
});
