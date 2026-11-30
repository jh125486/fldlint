import assert from "node:assert/strict";
import { test } from "node:test";
import { verifyCommits } from "./verify-pr-commits.mjs";

const good = (sha = "a".repeat(40)) => ({
  sha,
  author: { login: "dependabot[bot]" },
  committer: { login: "web-flow" },
  commit: { verification: { verified: true } },
});
const with_ = (over) => ({ ...good(), ...over });

test("verifyCommits", async (t) => {
  const cases = [
    { name: "single good commit", input: [good()], problems: 0 },
    { name: "paged input (slurp)", input: [[good()], [good("b".repeat(40))]], problems: 0 },
    { name: "dependabot committer", input: [with_({ committer: { login: "dependabot[bot]" } })], problems: 0 },
    { name: "human author on top", input: [good(), with_({ author: { login: "someone" } })], problems: 1 },
    { name: "human committer, spoofed author", input: [with_({ committer: { login: "someone" } })], problems: 1 },
    { name: "unverified signature", input: [with_({ commit: { verification: { verified: false } } })], problems: 1 },
    { name: "missing verification", input: [with_({ commit: {} })], problems: 1 },
    { name: "null author (unlinked email)", input: [with_({ author: null })], problems: 1 },
    { name: "empty list", input: [], problems: 1 },
    { name: "not an array", input: {}, problems: 1 },
  ];
  for (const c of cases) {
    await t.test(c.name, () => {
      assert.equal(verifyCommits(c.input).length, c.problems);
    });
  }
});
