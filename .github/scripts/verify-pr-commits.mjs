// Fail unless EVERY commit of a pull request is authored by dependabot[bot],
// committed by dependabot[bot] or GitHub's web-flow, and has a verified
// signature. dependabot/fetch-metadata only inspects the first commit, so a
// later human or agent push must not ride on a Dependabot PR's auto-merge.
// Used by dependabot-auto-merge.yml; tested by verify-pr-commits.test.mjs.
//
// CLI: `gh api repos/<repo>/pulls/<n>/commits --paginate --slurp | node verify-pr-commits.mjs`
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const AUTHOR = "dependabot[bot]";
const COMMITTERS = new Set([AUTHOR, "web-flow"]);

// commits: array of GitHub "list pull request commits" objects, or an array of
// such pages (what `--paginate --slurp` prints). Returns the list of problems.
export function verifyCommits(commits) {
  const flat = Array.isArray(commits) ? commits.flat() : [];
  if (flat.length === 0) return ["no commits found on the pull request"];
  const problems = [];
  for (const c of flat) {
    const id = String(c?.sha ?? "?").slice(0, 12);
    if (c?.author?.login !== AUTHOR) problems.push(`${id}: author is ${c?.author?.login ?? "unknown"}, not ${AUTHOR}`);
    if (!COMMITTERS.has(c?.committer?.login)) problems.push(`${id}: committer is ${c?.committer?.login ?? "unknown"}`);
    if (c?.commit?.verification?.verified !== true) problems.push(`${id}: signature is not verified`);
  }
  return problems;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  let problems;
  try {
    problems = verifyCommits(JSON.parse(readFileSync(0, "utf8")));
  } catch (err) {
    problems = [`cannot parse commit list: ${err.message}`];
  }
  if (problems.length > 0) {
    for (const p of problems) console.error(`::error::${p}`);
    process.exit(1);
  }
  console.log("every commit is a verified Dependabot commit");
}
