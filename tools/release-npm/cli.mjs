import { execFileSync } from "node:child_process";
import console from "node:console";
import * as filesystem from "node:fs";
import process from "node:process";

import { digest, publish, verifyManifests, verifyTarballs } from "./release.mjs";

const commands = new Map([
  ["verify-manifests", verifyManifests],
  ["digest", digest],
  ["verify-tarballs", verifyTarballs],
  ["publish", publish],
]);

const command = commands.get(process.argv[2]);
if (!command || process.argv.length !== 3) {
  throw new Error("Expected one command: verify-manifests, digest, verify-tarballs, or publish");
}
await command({
  env: process.env,
  execFileSync,
  filesystem,
  fetch: globalThis.fetch,
  log: console.log,
  AbortSignal: globalThis.AbortSignal,
});
