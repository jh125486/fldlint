// Verify that every `uses: owner/repo@<sha> # vX.Y.Z` line ADDED by a pull
// request diff pins the full commit SHA that the upstream tag really points at.
// Used by dependabot-auto-merge.yml before auto-merge is enabled for GitHub
// Actions bumps; tested by verify-action-pins.test.mjs (task workflows:test).
//
// CLI: `gh pr diff <pr> | node verify-action-pins.mjs` (diff on stdin). Exit 0
// when every changed pin matches, 1 otherwise (including: no changed pins).
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const SHA = /^[0-9a-f]{40}$/;
const USES = /^\+\s*(?:-\s+)?uses:\s*(\S+?)\s*(?:#\s*(\S+))?\s*$/;
// Anything that looks like a `uses` key (flow style, quoted key, trailing text)
// but does not parse strictly is an error: fail closed.
const LOOSE_USES = /\buses\s*["']?\s*:/;
const OWNER = /^[A-Za-z0-9-]+$/;
const REPO = /^[A-Za-z0-9._-]+$/;

// Returns {entries, errors} for the added `uses:` lines of a unified diff.
export function parseChangedUses(diff) {
  const entries = [];
  const errors = [];
  for (const line of diff.split("\n")) {
    if (!line.startsWith("+")) continue;
    const m = USES.exec(line);
    if (!m) {
      if (LOOSE_USES.test(line)) errors.push(`unparsable uses line: ${line.slice(1).trim()}`);
      continue;
    }
    const [, ref, comment] = m;
    if (ref.startsWith("./")) continue;
    if (ref.startsWith("docker://")) {
      errors.push(`unsupported docker reference: ${ref}`);
      continue;
    }
    const at = ref.lastIndexOf("@");
    if (at < 0) {
      errors.push(`no @ref in: ${ref}`);
      continue;
    }
    const [owner, repo] = ref.slice(0, at).split("/");
    const sha = ref.slice(at + 1);
    if (!OWNER.test(owner ?? "") || !REPO.test(repo ?? "") || repo === "." || repo === "..") {
      errors.push(`invalid owner/repo in: ${ref}`);
      continue;
    }
    if (!SHA.test(sha)) {
      errors.push(`not pinned to a full 40-char lowercase SHA: ${ref}`);
      continue;
    }
    if (!comment || !/^v?\d+(\.\d+)*[-+.\w]*$/.test(comment)) {
      errors.push(`missing or unparsable version comment for ${ref}`);
      continue;
    }
    entries.push({ owner, repo, sha, tag: comment });
  }
  return { entries, errors };
}

// getRef(owner, repo, tag) resolves to {type, sha} (git/ref/tags/<tag> object);
// getTag(owner, repo, sha) resolves to {type, sha} (git/tags/<sha> object).
export async function resolveTagCommit({ owner, repo, tag }, { getRef, getTag }) {
  let obj = await getRef(owner, repo, tag);
  for (let i = 0; i < 5 && obj.type === "tag"; i++) obj = await getTag(owner, repo, obj.sha);
  if (obj.type !== "commit") throw new Error(`tag ${tag} of ${owner}/${repo} resolves to ${obj.type}`);
  return obj.sha.toLowerCase();
}

// Returns the list of problems; empty means every changed pin verified.
export async function verifyDiff(diff, api) {
  const { entries, errors } = parseChangedUses(diff);
  const problems = [...errors];
  if (entries.length === 0 && errors.length === 0) problems.push("no changed `uses:` pins found in the diff");
  for (const e of entries) {
    try {
      const want = await resolveTagCommit(e, api);
      if (want !== e.sha) {
        problems.push(`${e.owner}/${e.repo}@${e.sha} # ${e.tag}: tag ${e.tag} is commit ${want}`);
      }
    } catch (err) {
      problems.push(`${e.owner}/${e.repo} # ${e.tag}: ${err.message}`);
    }
  }
  return problems;
}

const gh = (path) => JSON.parse(execFileSync("gh", ["api", path], { encoding: "utf8" }));
const ghApi = {
  getRef: async (o, r, tag) => gh(`repos/${o}/${r}/git/ref/tags/${encodeURIComponent(tag)}`).object,
  getTag: async (o, r, sha) => gh(`repos/${o}/${r}/git/tags/${sha}`).object,
};

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const problems = await verifyDiff(readFileSync(0, "utf8"), ghApi);
  if (problems.length > 0) {
    for (const p of problems) console.error(`::error::${p}`);
    process.exit(1);
  }
  console.log("all changed action pins match their upstream tags");
}
