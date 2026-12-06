import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { copyFileSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import process from "node:process";
import { test } from "node:test";
import { URL } from "node:url";

test("verify-checkout peels release tags and requires the workflow commit", (t) => {
  const cwd = mkdtempSync(join(tmpdir(), "fldlint-release-checkout-"));
  t.after(() => rmSync(cwd, { recursive: true, force: true }));
  copyFileSync(new URL("../../Taskfile.yml", import.meta.url), join(cwd, "Taskfile.yml"));

  const git = (args, input) => execFileSync("git", [
    "-c", "user.name=Release fixture", "-c", "user.email=fixture@example.invalid",
    "-c", "commit.gpgSign=false", "-c", "tag.gpgSign=false", ...args,
  ], { cwd, encoding: "utf8", input }).trim();
  git(["init", "--quiet"]);
  const tree = git(["mktree"], "");
  const previous = git(["commit-tree", tree, "-m", "parent"]);
  const commit = git(["commit-tree", tree, "-p", previous, "-m", "release"]);
  git(["update-ref", "HEAD", commit]);

  const checkout = (version) => {
    const result = spawnSync("task", ["release:npm:verify-checkout"], {
      cwd,
      encoding: "utf8",
      env: {
        ...process.env,
        GITHUB_REPOSITORY: "jh125486/fldlint",
        GITHUB_SHA: commit,
        RELEASE_TAG: `eslint-plugin-fldlint-v${version}`,
        REPOSITORY_IS_PRIVATE: "false",
      },
    });
    assert.ifError(result.error);
    return result;
  };

  git(["tag", "eslint-plugin-fldlint-v1.2.3", commit]);
  git(["tag", "-a", "eslint-plugin-fldlint-v1.2.4", "-m", "release", commit]);
  git(["tag", "-a", "eslint-plugin-fldlint-v1.2.5", "-m", "wrong commit", previous]);
  for (const version of ["1.2.3", "1.2.4"]) {
    const result = checkout(version);
    assert.equal(result.status, 0, result.stderr);
  }
  const mismatch = checkout("1.2.5");
  assert.notEqual(mismatch.status, 0);
  assert.match(mismatch.stderr, /Release tag and checkout must match the workflow and provenance commit/);
});
