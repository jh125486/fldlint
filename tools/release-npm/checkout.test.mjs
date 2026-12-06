import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { copyFileSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import process from "node:process";
import { test } from "node:test";
import { URL } from "node:url";

test("verify-checkout enforces the release tag, commit, and public repository", (t) => {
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

  const checkout = (version, overrides = {}) => {
    const result = spawnSync("task", ["release:npm:verify-checkout"], {
      cwd,
      encoding: "utf8",
      env: {
        ...process.env,
        GITHUB_REPOSITORY: "jh125486/fldlint",
        GITHUB_SHA: commit,
        RELEASE_TAG: `eslint-plugin-fldlint-v${version}`,
        REPOSITORY_IS_PRIVATE: "false",
        ...overrides,
      },
    });
    assert.ifError(result.error);
    return result;
  };

  git(["tag", "eslint-plugin-fldlint-v1.2.3", commit]);
  git(["tag", "-a", "eslint-plugin-fldlint-v1.2.4", "-m", "release", commit]);
  git(["tag", "-a", "eslint-plugin-fldlint-v1.2.5", "-m", "wrong commit", previous]);
  git(["tag", "eslint-plugin-fldlint-v0.0.0", commit]);
  git(["tag", "eslint-plugin-fldlint-v01.2.3", commit]);
  for (const version of ["1.2.3", "1.2.4"]) {
    const result = checkout(version);
    assert.equal(result.status, 0, result.stderr);
  }
  const badTag = /Expected an eslint-plugin-fldlint tag with a stable release version/;
  const badCommit = /Release tag and checkout must match the workflow and provenance commit/;
  for (const [version, overrides, error] of [
    ["1.2.5", {}, badCommit],
    ["0.0.0", {}, badTag],
    ["01.2.3", {}, badTag],
    ["1.2.3^", {}, badTag],
    ["1.2.3", { GITHUB_SHA: previous }, badCommit],
    ["1.2.3", { REPOSITORY_IS_PRIVATE: "true" }, /npm provenance requires the public jh125486\/fldlint repository/],
  ]) {
    const result = checkout(version, overrides);
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, error);
  }
});
