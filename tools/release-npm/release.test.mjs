import assert from "node:assert/strict";
import { Buffer } from "node:buffer";
import { createHash } from "node:crypto";
import { join } from "node:path";
import { test } from "node:test";

import { digest, publish, verifyManifests, verifyTarballs } from "./release.mjs";

const version = "1.2.3";
const commit = "a".repeat(40);
const registry = "https://registry.npmjs.org";
const provenanceType = "https://slsa.dev/provenance/v1";
const repository = "https://github.com/jh125486/fldlint";
const directory = "runner/fldlint-npm";
const packPath = join(directory, "pack.json");
const names = ["@fldlint/spec", "@fldlint/core", "eslint-plugin-fldlint"];
const alternateDigest = `sha512-${Buffer.alloc(64).toString("base64")}`;

function packageURL(name) {
  return `${registry}/${name.replaceAll("/", "%2f")}/${version}`;
}

function addPublishedVersion(responses, entry, { registryIntegrity = entry.integrity, gitCommit = commit } = {}) {
  const identifier = `${entry.name}@${entry.version}`;
  const url = `${registry}/-/npm/v1/attestations/${encodeURIComponent(identifier)}`;
  const statement = {
    _type: "https://in-toto.io/Statement/v1",
    predicateType: provenanceType,
    subject: [{
      name: `pkg:npm/${identifier.replace(/^@/, "%40")}`,
      digest: { sha512: Buffer.from(entry.integrity.slice("sha512-".length), "base64").toString("hex") },
    }],
    predicate: {
      buildDefinition: {
        externalParameters: { workflow: { repository } },
        resolvedDependencies: [{ uri: `git+${repository}@refs/tags/example`, digest: { gitCommit } }],
      },
    },
  };
  responses.set(packageURL(entry.name), {
    status: 200,
    body: {
      name: entry.name,
      version,
      dist: { integrity: registryIntegrity, attestations: { url, provenance: { predicateType: provenanceType } } },
    },
  });
  responses.set(url, {
    status: 200,
    body: { attestations: [{
      predicateType: provenanceType,
      bundle: {
        dsseEnvelope: {
          payloadType: "application/vnd.in-toto+json",
          payload: Buffer.from(JSON.stringify(statement)).toString("base64"),
        },
      },
    }] },
  });
}

function fixture() {
  const files = new Map();
  const packed = names.map((name) => {
    const filename = `${name.replace(/^@/, "").replace("/", "-")}-${version}.tgz`;
    const bytes = Buffer.from(`Offline tarball fixture for ${name}`);
    files.set(join(directory, filename), bytes);
    return {
      name,
      version,
      filename,
      integrity: `sha512-${createHash("sha512").update(bytes).digest("base64")}`,
      files: [{ path: "dist/NOTICE" }],
    };
  });
  const built = Object.fromEntries(packed.map(({ name, filename, integrity }) => [name, { filename, integrity }]));
  const env = {
    GITHUB_REPOSITORY: "jh125486/fldlint",
    GITHUB_SHA: commit,
    GITHUB_OUTPUT: "github-output",
    RUNNER_TEMP: "runner",
    RELEASE_SHA: commit,
    RELEASE_TAG: `eslint-plugin-fldlint-v${version}`,
    BUILD_DIGESTS: JSON.stringify(built),
  };
  const tags = new Map([
    [`refs/tags/spec-v${version}^{commit}`, commit],
    [`refs/tags/core-v${version}^{commit}`, commit],
    [`refs/tags/eslint-plugin-fldlint-v${version}^{commit}`, commit],
  ]);
  for (const [index, workspace] of ["spec", "core", "eslint-plugin"].entries()) {
    const path = `js/packages/${workspace}`;
    files.set(`${path}/package.json`, JSON.stringify({
      name: names[index],
      version,
      repository: { url: `git+${repository}.git`, directory: path },
      publishConfig: { registry: `${registry}/`, access: "public", provenance: true },
      dependencies: Object.fromEntries(names.slice(0, index).map((name) => [name, version])),
    }));
  }

  const packDescriptor = 8;
  const openFiles = new Map();
  const filesystem = {
    appendFileSync(path, value) {
      assert.equal(path, env.GITHUB_OUTPUT);
      files.set(path, (files.get(path) ?? "") + value);
    },
    closeSync(descriptor) {
      assert.equal(openFiles.delete(descriptor), true);
    },
    mkdirSync(path) {
      assert.equal(path, directory);
    },
    openSync(path, flags) {
      assert.equal(path, packPath);
      assert.equal(flags, "w");
      openFiles.set(packDescriptor, path);
      files.set(path, Buffer.alloc(0));
      return packDescriptor;
    },
    readFileSync(path, encoding) {
      const value = path === packPath && !files.has(path) ? JSON.stringify(packed) : files.get(path);
      assert.notEqual(value, undefined, `Unexpected file read: ${path}`);
      return encoding ? value.toString(encoding) : value;
    },
  };
  const responses = new Map(names.map((name) => [packageURL(name), { status: 404 }]));
  const published = [];
  const lookups = [];
  const logs = [];
  const state = { npmVersion: "11.5.1", packError: undefined };
  const dependencies = {
    env,
    filesystem,
    AbortSignal: globalThis.AbortSignal,
    fetch(url, options) {
      assert.deepEqual(options.headers, { "Cache-Control": "no-cache" });
      assert.equal(options.redirect, "error");
      assert.equal(options.signal.aborted, false);
      lookups.push(url);
      const result = responses.get(url);
      assert.ok(result, `Unexpected network lookup: ${url}`);
      return { status: result.status, ok: result.status === 200, json: async () => result.body };
    },
    execFileSync(bin, args, options) {
      if (bin === "git") {
        const ref = args.at(-1);
        const resolved = ref === "HEAD" ? commit : tags.get(ref);
        assert.ok(resolved, `Unexpected git ref: ${ref}`);
        return `${resolved}\n`;
      }
      assert.equal(bin, "npm");
      switch (args[0]) {
        case "--version":
          return `${state.npmVersion}\n`;
        case "pack":
          assert.deepEqual(args, [
            "pack", "--ignore-scripts", "--json", "--pack-destination", directory,
            "--workspace", names[0], "--workspace", names[1], "--workspace", names[2],
          ]);
          assert.deepEqual(options, { cwd: "js", stdio: ["inherit", packDescriptor, "inherit"] });
          assert.equal(openFiles.get(packDescriptor), packPath);
          if (state.packError) throw state.packError;
          files.set(openFiles.get(packDescriptor), Buffer.from(JSON.stringify(packed)));
          return undefined;
        case "publish":
          assert.deepEqual(options, { stdio: "inherit" });
          assert.deepEqual(args.slice(2), ["--ignore-scripts", "--access", "public", "--provenance"]);
          assert.ok(names.every((name) => lookups.includes(packageURL(name))), "All versions must be checked before publishing");
          published.push(args[1]);
          return undefined;
        default:
          throw new Error(`Unexpected npm command: ${args[0]}`);
      }
    },
    log: (message) => logs.push(message),
  };
  return { built, dependencies, files, logs, lookups, openFiles, packed, published, responses, state, tags };
}

test("verify-manifests accepts linked release tags and package manifests", () => {
  verifyManifests(fixture().dependencies);
});

test("verify-manifests rejects a linked tag on a different commit", () => {
  const { dependencies, tags } = fixture();
  tags.set(`refs/tags/core-v${version}^{commit}`, "b".repeat(40));
  assert.throws(() => verifyManifests(dependencies), /core-v1\.2\.3 must point to the release commit/);
});

test("digest persists npm pack metadata and writes digests of the packed bytes", () => {
  const { built, dependencies, files, packed } = fixture();
  packed[0].integrity = alternateDigest;
  digest(dependencies);
  assert.deepEqual(files.get(packPath), Buffer.from(JSON.stringify(packed)));
  assert.equal(files.get(dependencies.env.GITHUB_OUTPUT), `digests=${JSON.stringify(built)}\n`);
});

test("digest stores metadata larger than the child process pipe buffer", () => {
  const { dependencies, files, openFiles, packed } = fixture();
  packed[0].files.push({ path: "a".repeat(1024 * 1024) });
  digest(dependencies);
  assert.deepEqual(files.get(packPath), Buffer.from(JSON.stringify(packed)));
  assert.equal(openFiles.size, 0);
});

test("digest closes pack.json and does not emit digests if npm pack fails", () => {
  const { dependencies, files, openFiles, state } = fixture();
  state.packError = new Error("npm pack failed");
  assert.throws(() => digest(dependencies), /npm pack failed/);
  assert.equal(openFiles.size, 0);
  assert.deepEqual(files.get(packPath), Buffer.alloc(0));
  assert.equal(files.has(dependencies.env.GITHUB_OUTPUT), false);
});

test("digest rejects an unsafe tarball filename", () => {
  const { dependencies, files, packed } = fixture();
  packed[0].filename = "../unsafe.tgz";
  assert.throws(() => digest(dependencies), /Unsafe tarball name/);
  assert.equal(files.has(dependencies.env.GITHUB_OUTPUT), false);
});

test("verify-tarballs accepts matching downloaded bytes and metadata", () => {
  verifyTarballs(fixture().dependencies);
});

test("verify-tarballs rejects tarball bytes that disagree with the build output", () => {
  const { dependencies, files, packed } = fixture();
  files.set(join(directory, packed[0].filename), Buffer.from("changed tarball"));
  assert.throws(() => verifyTarballs(dependencies), /Tarball differs from the build job digest/);
});

test("verify-tarballs rejects tampered pack.json integrity", () => {
  const { dependencies, packed } = fixture();
  packed[0].integrity = alternateDigest;
  assert.throws(() => verifyTarballs(dependencies), /Tarball differs from pack.json integrity/);
});

test("verify-tarballs rejects duplicate tarball filenames", () => {
  const { dependencies, packed } = fixture();
  packed[1].filename = packed[0].filename;
  assert.throws(() => verifyTarballs(dependencies), /Duplicate tarball filenames/);
});

test("verify-tarballs rejects unsafe filenames even if build metadata agrees", () => {
  const { built, dependencies, packed } = fixture();
  packed[0].filename = "../unsafe.tgz";
  built[names[0]].filename = packed[0].filename;
  dependencies.env.BUILD_DIGESTS = JSON.stringify(built);
  assert.throws(() => verifyTarballs(dependencies), /Unsafe tarball name/);
});

test("verify-tarballs rejects a checkout at a different provenance commit", () => {
  const { dependencies } = fixture();
  dependencies.env.RELEASE_SHA = "b".repeat(40);
  assert.throws(() => verifyTarballs(dependencies), /Release tag must match the OIDC provenance commit/);
});

test("publish handles pending packages in dependency order", async () => {
  const { dependencies, lookups, packed, published } = fixture();
  await publish(dependencies);
  assert.deepEqual(lookups, names.map(packageURL));
  assert.deepEqual(published, packed.map(({ filename }) => join(directory, filename)));
});

test("publish skips an existing version with matching bytes and provenance", async () => {
  const { dependencies, logs, packed, published, responses } = fixture();
  addPublishedVersion(responses, packed[0]);
  await publish(dependencies);
  assert.deepEqual(logs, ["Skipping @fldlint/spec@1.2.3: registry tarball and provenance match this release"]);
  assert.deepEqual(published, packed.slice(1).map(({ filename }) => join(directory, filename)));
});

test("publish rejects an existing version with different integrity before publishing", async () => {
  const { dependencies, packed, published, responses } = fixture();
  addPublishedVersion(responses, packed[1], { registryIntegrity: alternateDigest });
  await assert.rejects(publish(dependencies), /Registry tarball differs/);
  assert.deepEqual(published, []);
});

test("publish rejects provenance for another commit before publishing", async () => {
  const { dependencies, packed, published, responses } = fixture();
  addPublishedVersion(responses, packed[1], { gitCommit: "b".repeat(40) });
  await assert.rejects(publish(dependencies), /Provenance commit differs/);
  assert.deepEqual(published, []);
});

test("publish rejects missing attestation metadata before publishing", async () => {
  const { dependencies, packed, published, responses } = fixture();
  addPublishedVersion(responses, packed[1]);
  delete responses.get(packageURL(names[1])).body.dist.attestations;
  await assert.rejects(publish(dependencies), /Missing SLSA v1 provenance/);
  assert.deepEqual(published, []);
});

test("publish rejects npm older than 11.5.1 without a registry lookup", async () => {
  const { dependencies, lookups, published, state } = fixture();
  state.npmVersion = "11.5.0";
  await assert.rejects(publish(dependencies), /npm 11\.5\.0 is older than 11\.5\.1/);
  assert.deepEqual(lookups, []);
  assert.deepEqual(published, []);
});
