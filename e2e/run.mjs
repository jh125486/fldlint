#!/usr/bin/env node
// End-to-end runner for the JS and Java scenarios (the Go ones run in
// go/e2e/e2e_test.go). See docs/e2e.md.
//
//   node e2e/run.mjs js   [--update] [--only name,name]
//   node e2e/run.mjs java [--update] [--only name,name]
//
// Each scenario is e2e/<lang>/<name>/{scenario.json,project/,expected/}. The
// runner copies project/ to a temp dir, runs the steps of scenario.json with
// the real tools, and compares the observed output with expected/. --update
// rewrites expected/ from the observed output (review the diff). Exit codes
// are asserted from scenario.json and never rewritten by --update.
import { spawnSync } from "node:child_process";
import {
  cpSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, readlinkSync, realpathSync, rmSync, writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, relative, resolve } from "node:path";
import { pathToFileURL } from "node:url";

const root = resolve(import.meta.dirname, "..");
const args = process.argv.slice(2);
const lang = args[0];
const update = args.includes("--update");
const onlyIdx = args.indexOf("--only");
const only = onlyIdx >= 0 ? (args[onlyIdx + 1] ?? "").split(",").filter(Boolean) : null;
if ((lang !== "js" && lang !== "java") || (only && only.length === 0)) {
  console.error("usage: node e2e/run.mjs js|java [--update] [--only name,name]");
  process.exit(2);
}

const CODEMOD = "codemod@1.18.7";
// Files the runner itself creates in a project copy; never part of a tree comparison.
const IGNORE = { js: new Set([".git", "node_modules", "eslint.config.mjs"]), java: new Set([".git", "target"]) }[lang];

const failures = [];
const fail = (scenario, msg) => failures.push(`${scenario}: ${msg}`);

// ---------------------------------------------------------------- trees

/** Map of relative path to {link, data}: regular files by bytes, symlinks by target. Symlinks are never followed. */
function readTree(dir) {
  const out = new Map();
  if (!existsSync(dir)) return out;
  const walk = (d) => {
    for (const e of readdirSync(d, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
      if (IGNORE.has(e.name)) continue;
      const p = join(d, e.name);
      const rel = relative(dir, p);
      if (e.isSymbolicLink()) out.set(rel, { link: true, data: Buffer.from(readlinkSync(p)) });
      else if (e.isDirectory()) walk(p);
      else if (e.isFile()) out.set(rel, { link: false, data: readFileSync(p) });
    }
  };
  walk(dir);
  return out;
}

const same = (a, b) => a.link === b.link && a.data.equals(b.data);

/** The first tree observed per name in --update mode. */
let seenTrees = new Map();

/** Paths present in the original tree but not in the result (an expected tree cannot represent a deletion). */
export function removedPaths(orig, got) {
  return [...orig.keys()].filter((rel) => !got.has(rel)).sort();
}

/** Two maps of changed files are equal when they hold the same paths with the same content. */
export function sameTrees(a, b) {
  if (a.size !== b.size) return false;
  for (const [rel, e] of a) {
    const o = b.get(rel);
    if (!o || !same(e, o)) return false;
  }
  return true;
}

{
  const f = (s) => new Map([["a", { link: false, data: Buffer.from(s) }]]);
  const o = new Map([["a", 1], ["b", 2]]);
  if (removedPaths(o, new Map([["b", 2]])).join() !== "a" || removedPaths(o, o).length !== 0) throw new Error("removedPaths self-check failed");
  if (!sameTrees(f("x"), f("x")) || sameTrees(f("x"), f("y")) || sameTrees(f("x"), new Map())) throw new Error("sameTrees self-check failed");
}

function checkTree(scn, name, tree, original, work, expectedRoot, ownScenario) {
  const got = readTree(work);
  const orig = readTree(original);
  let treeScenario = ownScenario;
  let treeName = tree;
  if (tree.includes(":")) [treeScenario, treeName] = tree.split(":");
  const foreign = treeScenario !== ownScenario;
  const dir = treeName === "unchanged" && !foreign ? null : join(root, "e2e", lang, treeScenario, "expected", `${treeName}.tree`);
  if (dir && !foreign) used.add(dir);
  if (update && foreign) return;
  if (update && dir) {
    const removed = removedPaths(orig, got);
    if (removed.length) {
      fail(scn, `step ${name}: the step removed ${removed.join(", ")}; expected trees record only added or changed files, so a deletion cannot be recorded`);
      return;
    }
    const changed = new Map();
    for (const [rel, e] of got) {
      const o = orig.get(rel);
      if (o && same(o, e)) continue;
      if (e.link) {
        fail(scn, `step ${name}: symlink ${rel} differs from the original`);
        continue;
      }
      changed.set(rel, e);
    }
    // A tree name used by several steps (after a fixer run and again after running it
    // on its own output) must be the same each time.
    const first = seenTrees.get(dir);
    if (first) {
      if (!sameTrees(first, changed)) fail(scn, `step ${name}: tree ${treeName} differs from the one recorded by an earlier step; use a different tree name`);
      return;
    }
    seenTrees.set(dir, changed);
    rmSync(dir, { recursive: true, force: true });
    for (const [rel, e] of changed) {
      mkdirSync(dirname(join(dir, rel)), { recursive: true });
      writeFileSync(join(dir, rel), e.data);
    }
    return;
  }
  const expected = dir ? readTree(dir) : new Map();
  for (const [rel, e] of got) {
    const want = expected.get(rel) ?? orig.get(rel);
    if (!want) fail(scn, `step ${name}: unexpected new file ${rel}`);
    else if (!same(want, e)) fail(scn, `step ${name}: ${rel} differs from the expected content\n--- got\n${e.data.toString("utf8")}\n--- want\n${want.data.toString("utf8")}`);
  }
  for (const rel of orig.keys()) if (!got.has(rel)) fail(scn, `step ${name}: file ${rel} was removed`);
  for (const rel of expected.keys()) if (!got.has(rel)) fail(scn, `step ${name}: expected file ${rel} is missing`);
}

// ---------------------------------------------------------------- recording

/** Files written or compared in this scenario's expected/ (to find orphans). */
let used = new Set();

/** A rewrite patch with its per-file diffs sorted: the plugin emits them in filesystem order. */
export function sortPatch(text) {
  const chunks = text.split(/^(?=diff --git )/m).map((c) => c.trimEnd() + "\n").filter((c) => c.trim() !== "");
  return chunks.sort().join("\n");
}

/** A datatable CSV with its data rows sorted; comment lines and the column header stay first. */
export function sortCsv(text) {
  const lines = text.split("\n").filter((l) => l !== "");
  let i = 0;
  while (i < lines.length && lines[i].startsWith("#")) i++;
  const head = lines.slice(0, i + 1);
  return [...head, ...lines.slice(i + 1).sort()].join("\n") + "\n";
}

{
  const a = "diff --git a/b b/b\n+x\n\ndiff --git a/a b/a\n+y\n";
  if (sortPatch(a) !== "diff --git a/a b/a\n+y\n\ndiff --git a/b b/b\n+x\n") throw new Error("sortPatch self-check failed");
  if (sortCsv("# n\nh,f\nz,1\na,2\n") !== "# n\nh,f\na,2\nz,1\n") throw new Error("sortCsv self-check failed");
}

function record(scn, expectedDir, file, text) {
  const p = join(expectedDir, file);
  used.add(p);
  if (update) {
    mkdirSync(dirname(p), { recursive: true });
    writeFileSync(p, text);
    return;
  }
  if (!existsSync(p)) return fail(scn, `${file}: missing (run with --update to create it)`);
  const want = readFileSync(p, "utf8");
  if (want !== text) fail(scn, `${file}: differs from the expected file (run with --update and review the diff)\n--- got\n${text}\n--- want\n${want}`);
}

/** Files under dir matching a pattern whose path segments may be `*` (any one directory name). */
function globFiles(dir, pattern) {
  let paths = [dir];
  for (const seg of pattern.split("/")) {
    paths = paths.flatMap((p) => {
      if (!existsSync(p)) return [];
      if (seg !== "*") return [join(p, seg)];
      return readdirSync(p).sort().map((n) => join(p, n));
    });
  }
  return paths.filter((p) => existsSync(p));
}

// ---------------------------------------------------------------- tools

const fingerprintRE = /(?:^|,)([0-9a-f]{32})(?=[ ,\r\n]|$)/gm;
const fingerprints = (text) => [...new Set([...text.matchAll(fingerprintRE)].map((m) => m[1]))].sort();

/** The `fingerprints` tool: every finding of the project as `<fingerprint> <rule> <path>:<line>:<col> <key>`. */
async function fingerprintTool(work, argv) {
  const core = await import(pathToFileURL(join(root, "js/packages/core/dist/index.js")).href);
  let baseline = null;
  if (argv[0] === "--baseline") baseline = core.readBaseline(argv[1]);
  const files = [];
  const walk = (d) => {
    for (const e of readdirSync(d, { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
      if (e.name === "node_modules" || e.name === ".git") continue;
      const p = join(d, e.name);
      if (e.isDirectory()) walk(p);
      else if (e.isFile() && /\.(ts|mts|cts|js|mjs|cjs|tsx|jsx)$/.test(e.name) && !e.name.endsWith(".d.ts") && !e.name.startsWith("eslint.config")) files.push(p);
    }
  };
  walk(work);
  const lines = [];
  for (const file of files) {
    const rel = relative(work, file).split("\\").join("/");
    let findings;
    try {
      findings = core.analyze(readFileSync(file, "utf8"), file, core.nodeModuleHost);
    } catch (e) {
      lines.push(`error ${rel} ${String(e.message).split("\n")[0]}`);
      continue;
    }
    const positioned = findings.map((f) => ({ ruleId: f.site.ruleId, key: core.staticFingerprintKey(f.site.keyValue ?? null), line: f.site.line, col: f.site.col }));
    for (const f of core.assignOccurrences(positioned)) {
      const fp = core.fingerprint({ ruleId: f.ruleId, path: rel, key: f.key, occ: f.occ });
      const state = baseline ? ` ${baseline.has(fp) ? "unchanged" : "new"}` : "";
      lines.push(`${fp} ${f.ruleId} ${rel}:${f.line}:${f.col} ${f.key === null ? "-" : JSON.stringify(f.key)}${state}`);
    }
  }
  return lines.join("\n") + (lines.length ? "\n" : "");
}

function commandFor(argv, work, ctx) {
  const [tool, ...rest] = argv.map((a) => a.replaceAll("{baseline}", ctx.baseline ?? "").replaceAll("{project}", work));
  switch (tool) {
    case "eslint":
      return [process.execPath, [join(root, "js/node_modules/eslint/bin/eslint.js"), ...rest]];
    case "codemod":
      return ["npx", ["--yes", CODEMOD, "workflow", "run", "-w", join(root, "js/packages/codemod"), "-t", work, "--no-interactive", ...rest]];
    case "mvn":
      return [join(root, "java/mvnw"), ["-B", `-Dfldlint.version=${ctx.fldlintVersion}`, ...rest]];
    case "git":
      return ["git", ["-c", "user.name=e2e", "-c", "user.email=e2e@example.invalid", "-c", "commit.gpgsign=false", ...rest]];
    default:
      return [tool, rest];
  }
}

// ---------------------------------------------------------------- scenarios

function normalize(text, tmp, step) {
  // The real path first: on macOS the temp dir is a symlink (/var to /private/var).
  const real = realpathSync(tmp);
  let t = text.split(real).join("<tmp>").split(tmp).join("<tmp>");
  for (const [re, to] of step.scrub ?? []) t = t.replace(new RegExp(re, "g"), to);
  if (step.sortLines) t = [...t.replace(/\n$/, "").split("\n")].sort().join("\n") + "\n";
  return t;
}

async function runScenario(name, ctx) {
  const dir = join(root, "e2e", lang, name);
  const sc = JSON.parse(readFileSync(join(dir, "scenario.json"), "utf8"));
  const projectName = sc.projectFrom ?? name;
  const original = join(root, "e2e", lang, projectName, "project");
  const expectedDir = join(dir, "expected");
  used = new Set();
  seenTrees = new Map();
  const tmp = mkdtempSync(join(tmpdir(), `fldlint-e2e-${lang}-`));
  const work = join(tmp, "project");
  try {
    cpSync(original, work, { recursive: true, verbatimSymlinks: true });
    if (lang === "js") {
      const t = join(work, "eslint.config.template.mjs");
      if (existsSync(t)) {
        const text = readFileSync(t, "utf8")
          .replaceAll("__PLUGIN_URL__", pathToFileURL(join(root, "js/packages/eslint-plugin/dist/index.js")).href)
          .replaceAll("__PARSER_URL__", pathToFileURL(join(root, "js/node_modules/@typescript-eslint/parser/dist/index.js")).href);
        writeFileSync(join(work, "eslint.config.mjs"), text);
      }
    }
    const env = { ...process.env, GIT_CONFIG_GLOBAL: "/dev/null", GIT_CONFIG_SYSTEM: "/dev/null", FORCE_COLOR: "0", NO_COLOR: "1" };
    const run = (step, argv, input) => {
      const [cmd, a] = commandFor(argv, work, ctx);
      const r = spawnSync(cmd, a, { cwd: work, env, input, maxBuffer: 256 * 1024 * 1024, timeout: 600_000 });
      if (r.error) throw new Error(`step ${step.name}: ${r.error.message}`);
      return { stdout: r.stdout.toString("utf8"), stderr: r.stderr.toString("utf8"), exit: r.status ?? -1 };
    };
    if (sc.git) {
      for (const g of [["init", "-q", "."], ["add", "-A"], ["commit", "-q", "-m", "baseline"]]) {
        const r = run({ name: "git" }, ["git", ...g]);
        if (r.exit !== 0) throw new Error(`git ${g[0]}: ${r.stderr}`);
      }
    }
    const results = {};
    for (const step of sc.steps) {
      for (const e of step.edit ?? []) {
        const p = join(work, e.file);
        writeFileSync(p, Buffer.concat([Buffer.from(e.prepend), readFileSync(p)]));
      }
      let baselineOut = null;
      if (step.writeBaseline) {
        const core = await import(pathToFileURL(join(root, "js/packages/core/dist/index.js")).href);
        baselineOut = core.formatBaseline(fingerprints(results[step.writeBaseline].stdout));
        ctx.baseline = join(tmp, "fldlint-baseline.json");
        writeFileSync(ctx.baseline, baselineOut);
        record(name, expectedDir, `${step.name}.txt`, baselineOut);
      }
      if (step.run) {
        let input;
        if (step.stdinFrom) input = results[step.stdinFrom].stdout;
        let res;
        if (step.run[0] === "fingerprints") res = { stdout: await fingerprintTool(work, step.run.slice(1).map((a) => a.replaceAll("{baseline}", ctx.baseline ?? ""))), stderr: "", exit: 0 };
        else {
          if (lang === "java") rmSync(join(work, "target/rewrite"), { recursive: true, force: true });
          res = run(step, step.run, input);
        }
        results[step.name] = res;
        const okExit = step.anyExit ? step.anyExit.includes(res.exit) : res.exit === (step.exit ?? 0);
        const combined = res.stdout + res.stderr;
        if (!okExit) fail(name, `step ${step.name}: exit ${res.exit}, want ${step.anyExit ? JSON.stringify(step.anyExit) : (step.exit ?? 0)}\n${combined}`);
        for (const c of step.contains ?? []) if (!combined.includes(c)) fail(name, `step ${step.name}: output does not contain ${JSON.stringify(c)}\n${combined}`);
        if (!step.noRecord) {
          let text = `$ ${step.run.join(" ")}\nexit: ${res.exit}\n`;
          if (res.stdout) text += `--- stdout\n${normalize(res.stdout, tmp, step).replace(/\n?$/, "\n")}`;
          if (res.stderr) text += `--- stderr\n${normalize(res.stderr, tmp, step).replace(/\n?$/, "\n")}`;
          record(name, expectedDir, `${step.name}.txt`, text);
          if (step.sameOutputAs) {
            const o = results[step.sameOutputAs];
            const strip = (r) => normalize(r.stdout + "\0" + r.stderr, tmp, step);
            if (strip(o) !== strip(res)) fail(name, `step ${step.name}: output differs from step ${step.sameOutputAs}`);
          }
        }
        if (step.patch) {
          const p = join(work, step.patch);
          const text = existsSync(p)
            ? sortPatch(readFileSync(p, "utf8").split("\n").filter((l) => !l.startsWith("index ")).join("\n"))
            : "(no patch)\n";
          record(name, expectedDir, `${step.name}.patch`, text);
        }
        if (step.capture) {
          const found = globFiles(work, step.capture);
          res.captured = found.length ? found.map((f) => sortCsv(readFileSync(f, "utf8"))).join("") : "(none)\n";
          record(name, expectedDir, `${step.name}.csv`, res.captured);
        }
        if (step.sameFingerprintsAs) {
          const a = fingerprints(res.captured ?? res.stdout).join();
          const o = results[step.sameFingerprintsAs];
          const b = fingerprints(o.captured ?? o.stdout).join();
          if (a !== b) fail(name, `step ${step.name}: fingerprints differ from step ${step.sameFingerprintsAs}`);
        }
      }
      if (step.tree) checkTree(name, step.name, step.tree, original, work, expectedDir, name);
    }
    if (existsSync(expectedDir)) {
      for (const e of readdirSync(expectedDir)) {
        const p = join(expectedDir, e);
        if (used.has(p)) continue;
        if (update) rmSync(p, { recursive: true, force: true });
        else fail(name, `expected/${e} belongs to no step (run with --update to delete it)`);
      }
    }
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
}

const ctx = { baseline: null, fldlintVersion: "" };
if (lang === "java") {
  const m = /<artifactId>fldlint-rewrite<\/artifactId>\s*<version>([^<]+)<\/version>/.exec(readFileSync(join(root, "java/pom.xml"), "utf8"));
  ctx.fldlintVersion = m?.[1] ?? "";
}
const names = readdirSync(join(root, "e2e", lang), { withFileTypes: true })
  .filter((e) => e.isDirectory() && existsSync(join(root, "e2e", lang, e.name, "scenario.json")))
  .map((e) => e.name)
  .filter((n) => !only || only.includes(n));
if (names.length === 0) {
  console.error(`no ${lang} scenarios`);
  process.exit(2);
}
for (const name of names) {
  const before = failures.length;
  const t0 = Date.now();
  try {
    await runScenario(name, { ...ctx });
  } catch (e) {
    fail(name, String(e.stack ?? e));
  }
  console.log(`e2e ${lang} ${name}: ${failures.length === before ? "ok" : "FAIL"} (${((Date.now() - t0) / 1000).toFixed(1)}s)`);
}
if (failures.length) {
  console.error(`\n${failures.length} problem(s):\n${failures.join("\n")}`);
  process.exit(1);
}
