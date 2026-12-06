import assert from "node:assert/strict";
import { Buffer } from "node:buffer";
import { createHash } from "node:crypto";
import { basename, join } from "node:path";
import { URL } from "node:url";

const components = [
  ["spec", "spec", "@fldlint/spec", []],
  ["core", "core", "@fldlint/core", ["@fldlint/spec"]],
  ["eslint-plugin", "eslint-plugin-fldlint", "eslint-plugin-fldlint", ["@fldlint/core", "@fldlint/spec"]],
];
const packageNames = components.map(([, , name]) => name);

function releaseVersion(env) {
  return env.RELEASE_TAG.slice("eslint-plugin-fldlint-v".length);
}

function artifactDirectory(env) {
  return join(env.RUNNER_TEMP, "fldlint-npm");
}

function readPack(directory, readFileSync) {
  return JSON.parse(readFileSync(join(directory, "pack.json"), "utf8"));
}

function integrity(bytes) {
  return `sha512-${createHash("sha512").update(bytes).digest("base64")}`;
}

export function verifyManifests({ env, execFileSync, filesystem }) {
  const { readFileSync } = filesystem;
  const version = releaseVersion(env);
  const resolve = (ref) => execFileSync("git", ["rev-parse", "--verify", ref], { encoding: "utf8" }).trim();
  const commit = resolve("HEAD");
  // npm uses the caller's GITHUB_SHA in the provenance statement.
  assert.equal(commit, env.GITHUB_SHA, "Release tag must match the provenance commit");

  for (const [workspace, component, name, dependencies] of components) {
    const directory = `js/packages/${workspace}`;
    const tag = `${component}-v${version}`;
    assert.equal(resolve(`refs/tags/${tag}^{commit}`), commit, `${tag} must point to the release commit`);
    const pkg = JSON.parse(readFileSync(`${directory}/package.json`, "utf8"));
    assert.equal(pkg.name, name, directory);
    assert.equal(pkg.version, version, name);
    assert.ok(!pkg.private, `${name} must be publishable`);
    assert.equal(pkg.repository?.url, `git+https://github.com/${env.GITHUB_REPOSITORY}.git`, name);
    assert.equal(pkg.repository?.directory, directory, name);
    assert.equal(pkg.publishConfig?.registry, "https://registry.npmjs.org/", name);
    assert.equal(pkg.publishConfig?.access, "public", name);
    assert.equal(pkg.publishConfig?.provenance, true, name);
    for (const dependency of dependencies) {
      assert.equal(pkg.dependencies?.[dependency], version, `${name} must depend on ${dependency}@${version}`);
    }
  }
}

export function digest({ env, execFileSync, filesystem }) {
  const { appendFileSync, closeSync, mkdirSync, openSync, readFileSync } = filesystem;
  const directory = artifactDirectory(env);
  mkdirSync(directory);
  const stdout = openSync(join(directory, "pack.json"), "w");
  try {
    execFileSync("npm", [
      "pack", "--ignore-scripts", "--json", "--pack-destination", directory,
      ...packageNames.flatMap((name) => ["--workspace", name]),
    ], { cwd: "js", stdio: ["inherit", stdout, "inherit"] });
  } finally {
    closeSync(stdout);
  }

  const digests = {};
  for (const entry of readPack(directory, readFileSync)) {
    if (basename(entry.filename) !== entry.filename) throw new Error(`Unsafe tarball name ${entry.filename}`);
    digests[entry.name] = {
      filename: entry.filename,
      integrity: integrity(readFileSync(join(directory, entry.filename))),
    };
  }
  appendFileSync(env.GITHUB_OUTPUT, `digests=${JSON.stringify(digests)}\n`);
}

export function verifyTarballs({ env, execFileSync, filesystem }) {
  const { readFileSync } = filesystem;
  const directory = artifactDirectory(env);
  const packed = readPack(directory, readFileSync);
  const version = releaseVersion(env);
  const commit = execFileSync("git", ["rev-parse", "HEAD"], { encoding: "utf8" }).trim();
  assert.equal(commit, env.RELEASE_SHA, "Release tag must match the OIDC provenance commit");
  const built = JSON.parse(env.BUILD_DIGESTS);
  assert.equal(packed.length, packageNames.length);
  assert.deepEqual(Object.keys(built).sort(), [...packageNames].sort());
  const filenames = packed.map((candidate) => candidate.filename);
  assert.equal(new Set(filenames).size, filenames.length, "Duplicate tarball filenames in pack.json");
  assert.deepEqual([...filenames].sort(), packageNames.map((name) => built[name].filename).sort(), "pack.json and build job tarballs differ");
  for (let index = 0; index < packageNames.length; index += 1) {
    const name = packageNames[index];
    const entry = packed[index];
    assert.equal(entry.name, name);
    assert.equal(entry.version, version);
    assert.ok(entry.files.some(({ path }) => path === "dist/NOTICE"), `Missing NOTICE for ${name}`);
    assert.match(entry.integrity, /^sha512-[A-Za-z0-9+/]{86}==$/);
    assert.equal(basename(entry.filename), entry.filename, `Unsafe tarball name for ${name}`);
    // The downloaded bytes must match both the build job's output and pack.json.
    const actual = integrity(readFileSync(join(directory, entry.filename)));
    assert.equal(entry.filename, built[name].filename, `Tarball filename differs from the build job for ${name}`);
    assert.equal(actual, built[name].integrity, `Tarball differs from the build job digest for ${name}`);
    assert.equal(actual, entry.integrity, `Tarball differs from pack.json integrity for ${name}`);
  }
}

export async function publish({ env, execFileSync, filesystem, fetch, log, AbortSignal }) {
  const { readFileSync } = filesystem;
  const directory = artifactDirectory(env);
  const packed = readPack(directory, readFileSync);
  // Trusted publishing (OIDC) needs npm 11.5.1 or newer.
  const npmVersion = execFileSync("npm", ["--version"], { encoding: "utf8" }).trim();
  const [major, minor, patch] = npmVersion.split(".").map(Number);
  assert.ok(major > 11 || (major === 11 && (minor > 5 || (minor === 5 && patch >= 1))), `npm ${npmVersion} is older than 11.5.1`);
  const pending = [];
  const registry = "https://registry.npmjs.org";
  const provenanceType = "https://slsa.dev/provenance/v1";
  const repository = `https://github.com/${env.GITHUB_REPOSITORY}`;
  const registryFetch = (url) => fetch(url, {
    headers: { "Cache-Control": "no-cache" },
    redirect: "error",
    signal: AbortSignal.timeout(30_000),
  });

  // npm verifies public provenance at publish time. Trust the registry's
  // attestation response and check that its statement matches this release.
  async function requireProvenance(metadata, entry, version) {
    assert.equal(metadata?.provenance?.predicateType, provenanceType, `Missing SLSA v1 provenance for ${version}`);
    const url = new URL(metadata.url);
    assert.equal(url.origin, registry, `Unexpected attestation origin for ${version}`);
    assert.equal(decodeURIComponent(url.pathname), `/-/npm/v1/attestations/${version}`);
    const response = await registryFetch(`${registry}${url.pathname}`);
    assert.ok(response.ok, `Attestation lookup for ${version} returned HTTP ${response.status}`);
    const { attestations } = await response.json();
    const envelope = attestations.find(({ predicateType }) => predicateType === provenanceType)?.bundle?.dsseEnvelope;
    assert.equal(envelope?.payloadType, "application/vnd.in-toto+json", `Missing in-toto payload for ${version}`);
    const statement = JSON.parse(Buffer.from(envelope.payload, "base64").toString("utf8"));
    assert.equal(statement._type, "https://in-toto.io/Statement/v1", version);
    assert.equal(statement.predicateType, provenanceType, version);
    const [subject] = statement.subject;
    assert.equal(statement.subject.length, 1, version);
    assert.equal(subject.name, `pkg:npm/${version.replace(/^@/, "%40")}`, version);
    const digest = Buffer.from(entry.integrity.slice("sha512-".length), "base64").toString("hex");
    assert.equal(subject.digest?.sha512, digest, `Provenance tarball digest differs for ${version}`);
    const build = statement.predicate?.buildDefinition;
    assert.equal(build?.externalParameters?.workflow?.repository, repository, `Provenance repository differs for ${version}`);
    const [source] = build.resolvedDependencies;
    assert.ok(source?.uri?.startsWith(`git+${repository}@`), `Provenance source differs for ${version}`);
    assert.equal(source.digest?.gitCommit, env.GITHUB_SHA, `Provenance commit differs for ${version}`);
  }

  // Check every version before uploading anything. A mismatch or registry error
  // requires investigation. Only an absent version is eligible to publish.
  for (const name of packageNames) {
    const entry = packed.find((candidate) => candidate.name === name);
    assert.match(entry?.integrity ?? "", /^sha512-[A-Za-z0-9+/]{86}==$/, `Missing SHA-512 integrity for ${name}`);
    assert.ok(entry.files.some(({ path }) => path === "dist/NOTICE"), `Missing packed NOTICE for ${name}`);
    const version = `${name}@${entry.version}`;
    const url = `${registry}/${name.replaceAll("/", "%2f")}/${entry.version}`;
    const response = await registryFetch(url);
    if (response.status === 404) {
      assert.equal(basename(entry.filename), entry.filename, `Unsafe tarball name for ${name}`);
      pending.push(join(directory, entry.filename));
      continue;
    }
    assert.ok(response.ok, `Registry lookup for ${version} returned HTTP ${response.status}`);
    const manifest = await response.json();
    assert.equal(manifest.name, name, version);
    assert.equal(manifest.version, entry.version, version);
    assert.equal(manifest.dist?.integrity, entry.integrity, `Registry tarball differs for ${version}`);
    await requireProvenance(manifest.dist.attestations, entry, version);
    log(`Skipping ${version}: registry tarball and provenance match this release`);
  }

  // Use npm's default latest tag behavior, which rejects an older version
  // when a newer version has already been published.
  for (const tarball of pending) {
    execFileSync("npm", ["publish", tarball, "--ignore-scripts", "--access", "public", "--provenance"], {
      stdio: "inherit",
    });
  }
}
