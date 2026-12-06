import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { copyFileSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import process from "node:process";
import { test } from "node:test";
import { URL } from "node:url";

test("CLI routes each release command to the corresponding tool function", (context) => {
  const directory = mkdtempSync(join(tmpdir(), "fldlint-release-cli-"));
  context.after(() => rmSync(directory, { recursive: true, force: true }));
  const cli = join(directory, "cli.mjs");
  copyFileSync(new URL("./cli.mjs", import.meta.url), cli);

  // Replace the release module so exercising the CLI cannot execute npm or
  // contact the registry.
  writeFileSync(join(directory, "release.mjs"), `
    import assert from "node:assert/strict";
    import { execFileSync } from "node:child_process";
    import console from "node:console";
    import * as filesystem from "node:fs";
    import process from "node:process";

    function report(command, dependencies) {
      assert.equal(dependencies.env, process.env);
      assert.equal(dependencies.execFileSync, execFileSync);
      assert.equal(dependencies.filesystem, filesystem);
      assert.equal(dependencies.fetch, globalThis.fetch);
      assert.equal(dependencies.log, console.log);
      assert.equal(dependencies.AbortSignal, globalThis.AbortSignal);
      dependencies.log(command);
    }

    export const verifyManifests = (dependencies) => report("verifyManifests", dependencies);
    export const digest = (dependencies) => report("digest", dependencies);
    export const verifyTarballs = (dependencies) => report("verifyTarballs", dependencies);
    export const publish = (dependencies) => report("publish", dependencies);
  `);

  for (const [command, expected] of [
    ["verify-manifests", "verifyManifests"],
    ["digest", "digest"],
    ["verify-tarballs", "verifyTarballs"],
    ["publish", "publish"],
  ]) {
    const output = execFileSync(process.execPath, [cli, command], { encoding: "utf8" });
    assert.equal(output.trim(), expected, command);
  }
});
