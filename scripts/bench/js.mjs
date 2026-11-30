// JS benchmarks: @fldlint/core analyze/rewrite, ESLint with the whole plugin on a
// generated tree, and the codemod bundle on the same tree. Writes a JSON array
// of results to the file named by the first argument (progress goes to stderr). Not part of `task check`.
//
// Run through `task bench:js`, which builds the packages first.
//
// Inputs come from the seeded grammar of the property tests
// (js/packages/core/test/gen.ts). The file is transpiled in memory with the
// workspace's own `typescript`, so no dependency is added and it works on every
// supported Node. Nothing is copied from third-party code.
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const repo = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
const js = join(repo, "js");
const log = (m) => console.error(`bench:js: ${m}`);

const core = await import(pathToFileURL(join(js, "packages/core/dist/index.js")).href);
const pluginMod = await import(pathToFileURL(join(js, "packages/eslint-plugin/dist/index.js")).href);
const plugin = pluginMod.default;
const requireFromPlugin = createRequire(join(js, "packages/eslint-plugin/package.json"));
const ts = requireFromPlugin("typescript");
const genJs = ts.transpileModule(readFileSync(join(js, "packages/core/test/gen.ts"), "utf8"), {
  compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 },
}).outputText;
const { generate, Rng } = await import(`data:text/javascript;base64,${Buffer.from(genJs).toString("base64")}`);
const { ESLint } = requireFromPlugin("eslint");
const tsParser = requireFromPlugin("@typescript-eslint/parser");
const eslintVersion = requireFromPlugin("eslint/package.json").version;
// The codemod bundle is what `npx codemod` runs. It is ESM but still reads the CommonJS
// globals while the bundled TypeScript loads, so provide them (vitest does the same).
const bundle = join(js, "packages/codemod/dist/transform.js");
globalThis.__filename = bundle;
globalThis.__dirname = dirname(bundle);
const codemod = (await import(pathToFileURL(bundle).href)).default;

const results = [];
const SEED = 87;

/** Median and min of `runs` timed calls after `warmup` untimed ones (milliseconds). */
async function measure(fn, { warmup = 2, runs = 7 } = {}) {
  for (let i = 0; i < warmup; i++) await fn();
  const t = [];
  for (let i = 0; i < runs; i++) {
    const s = performance.now();
    await fn();
    t.push(performance.now() - s);
  }
  t.sort((a, b) => a - b);
  return { median: t[Math.floor(t.length / 2)], min: t[0], runs };
}

function record(name, m, input, extra = {}) {
  results.push({
    lang: "js",
    name,
    ns_per_op: Math.round(m.median * 1e6),
    min_ns_per_op: Math.round(m.min * 1e6),
    runs: m.runs,
    input,
    ...extra,
  });
  log(`${name}: ${m.median.toFixed(2)} ms (min ${m.min.toFixed(2)}, n=${m.runs})`);
}

/**
 * One file of `programs` generated programs. Each program keeps its own scope in
 * a namespace (they reuse names such as `ld` and `client`); the imports move to
 * the top, with one quote style so a binding is imported once.
 */
function fileOf(firstSeed, programs) {
  const imports = new Set();
  const bodies = [];
  for (let i = 0; i < programs; i++) {
    const body = [];
    for (const line of generate(firstSeed + i).source.split("\n")) {
      if (line.startsWith("import ")) imports.add(line.replaceAll("'", '"'));
      else body.push(line);
    }
    bodies.push(`namespace p${i} {\n${body.join("\n")}\n}`);
  }
  return [...imports].join("\n") + "\n\n" + bodies.join("\n\n") + "\n";
}

// --- @fldlint/core on a file with N calls -----------------------------------
for (const n of [1, 10, 100, 1000]) {
  const source = fileOf(SEED * 100000, n);
  const calls = core.analyze(source, "bench.ts").length;
  const input = { unit: "calls", size: calls, bytes: Buffer.byteLength(source) };
  record(`core/analyze/calls=${n}`, await measure(() => core.analyze(source, "bench.ts"), { runs: n >= 1000 ? 5 : 9 }), input);
  record(`core/rewrite/calls=${n}`, await measure(() => core.rewrite(source, "bench.ts"), { runs: n >= 1000 ? 5 : 9 }), input);
}

// --- a large file with few calls: parsing dominates ----------------------------
function filler(rng, blocks) {
  const out = [];
  for (let i = 0; i < blocks; i++) {
    const t = rng.pick(["string", "number", "boolean"]);
    out.push(
      `export interface Rec${i} { id: ${t}; tags: string[]; meta?: Record<string, unknown>; }`,
      `export class Svc${i} {`,
      `  private readonly cache = new Map<string, Rec${i}>();`,
      `  constructor(private readonly base: string, private readonly limit = ${rng.int(100)}) {}`,
      `  async get(id: ${t}): Promise<Rec${i} | undefined> {`,
      `    const key = \`\${this.base}/\${String(id)}\`;`,
      `    if (this.cache.has(key)) return this.cache.get(key);`,
      `    for (let n = 0; n < this.limit; n++) {`,
      `      if (n % ${rng.int(7) + 2} === 0) continue;`,
      `      this.cache.set(\`\${key}#\${n}\`, { id, tags: [key, String(n)] });`,
      `    }`,
      `    return undefined;`,
      `  }`,
      `  total(items: readonly Rec${i}[]): number {`,
      `    return items.reduce((sum, r) => sum + r.tags.length * ${rng.int(9) + 1}, 0);`,
      `  }`,
      `}`,
      `export function helper${i}(x: unknown): string { return typeof x === "string" ? x : JSON.stringify(x ?? null); }`,
      "",
    );
  }
  return out.join("\n");
}
{
  const rng = new Rng(SEED);
  const source = `${fileOf(SEED * 100000, 3)}\n${filler(rng, 400)}`;
  const calls = core.analyze(source, "big.ts").length;
  const input = { unit: "calls", size: calls, bytes: Buffer.byteLength(source), lines: source.split("\n").length };
  record("core/analyze/large-file", await measure(() => core.analyze(source, "big.ts"), { runs: 5 }), input);
  record("core/rewrite/large-file", await measure(() => core.rewrite(source, "big.ts"), { runs: 5 }), input);
}

// --- ESLint on a generated tree of ~1000 files ---------------------------------
const FILES = 1000;
const tree = mkdtempSync(join(tmpdir(), "fldlint-bench-"));
try {
  mkdirSync(join(tree, "src"));
  const sources = [];
  for (let i = 0; i < FILES; i++) {
    const src = generate(SEED * 1000 + i).source;
    sources.push([`f${i}.ts`, src]);
    writeFileSync(join(tree, "src", `f${i}.ts`), src);
  }
  const treeBytes = sources.reduce((s, [, t]) => s + Buffer.byteLength(t), 0);
  const input = { unit: "files", size: FILES, bytes: treeBytes };
  const ruleIds = Object.keys(plugin.rules);

  const lint = async (rules) => {
    const eslint = new ESLint({
      cwd: tree,
      overrideConfigFile: true,
      overrideConfig: [{ files: ["**/*.ts"], languageOptions: { parser: tsParser }, plugins: { fldlint: plugin }, rules }],
    });
    const res = await eslint.lintFiles(["src"]);
    if (res.some((r) => r.fatalErrorCount > 0)) throw new Error("a generated file failed to parse");
    return res;
  };
  const on = (ids) => Object.fromEntries(ids.map((id) => [`fldlint/${id}`, "warn"]));

  // The rule that reports the most, so its single run carries real work.
  const counts = new Map();
  for (const r of await lint(on(ruleIds))) for (const m of r.messages) counts.set(m.ruleId, (counts.get(m.ruleId) ?? 0) + 1);
  const busiest = [...counts.entries()].sort((a, b) => b[1] - a[1])[0][0].replace("fldlint/", "");
  const reports = [...counts.values()].reduce((a, b) => a + b, 0);

  const none = await measure(() => lint({}), { warmup: 2, runs: 5 });
  const one = await measure(() => lint(on([busiest])), { warmup: 2, runs: 5 });
  const all = await measure(() => lint(on(ruleIds)), { warmup: 2, runs: 5 });
  record("eslint/no-rules", none, input);
  record(`eslint/single-rule(${busiest})`, one, input);
  record(`eslint/all-rules(${ruleIds.length})`, all, input, { reports });
  // Informational, not a pass/fail: the three medians differ by little next to the run-to-run
  // noise of one machine. The cost the plugin adds over parsing alone, all rules against one
  // rule, is (all - none) / (one - none); the TIMING table below is the better evidence that
  // detection is shared (the first rule pays for it, the others cost almost nothing).
  const added = one.median - none.median;
  const ratio = added > 0 ? (all.median - none.median) / added : null;
  results.push({ lang: "js", name: "eslint/plugin-cost-all-vs-single", ratio: ratio === null ? null : Number(ratio.toFixed(3)), informational: true, input });
  log(`(all - none) / (one - none) = ${ratio === null ? "n/a (one rule not slower than no rules)" : ratio.toFixed(2)} (informational)`);

  // Per-rule time with TIMING (ESLint prints the table at process exit).
  const cfg = join(tree, "eslint.config.mjs");
  writeFileSync(
    cfg,
    `import plugin from ${JSON.stringify(pathToFileURL(join(js, "packages/eslint-plugin/dist/index.js")).href)};\n` +
      `import parser from ${JSON.stringify(pathToFileURL(requireFromPlugin.resolve("@typescript-eslint/parser")).href)};\n` +
      `export default [{ files: ["**/*.ts"], languageOptions: { parser }, plugins: { fldlint: plugin }, rules: ${JSON.stringify(on(ruleIds))} }];\n`,
  );
  const bin = join(dirname(requireFromPlugin.resolve("eslint/package.json")), "bin", "eslint.js");
  const t = spawnSync(process.execPath, [bin, "-c", cfg, "src"], { cwd: tree, env: { ...process.env, TIMING: "all" }, encoding: "utf8", maxBuffer: 1 << 28 });
  const timing = [];
  for (const line of t.stdout.split("\n")) {
    const m = /^\s*(\S+)\s*\|\s*([\d.]+)\s*\|\s*([\d.]+)%/.exec(line);
    if (m) timing.push({ rule: m[1], ms: Number(m[2]), percent: Number(m[3]) });
  }
  results.push({ lang: "js", name: "eslint/timing", supported: timing.length > 0, eslint: eslintVersion, rules: timing.slice(0, 40), input });
  log(timing.length ? `TIMING=all works on ESLint ${eslintVersion}: ${timing.length} rows` : `TIMING=all printed no per-rule table on ESLint ${eslintVersion}`);

  // --- codemod bundle on the same tree -----------------------------------------
  const runCodemod = () => {
    let changed = 0;
    for (const [name, src] of sources) {
      const out = codemod({ filename: () => name, root: () => ({ text: () => src }) });
      if (out !== null) changed++;
    }
    return changed;
  };
  const changed = runCodemod();
  record("codemod/tree", await measure(runCodemod, { warmup: 2, runs: 5 }), input, { files_changed: changed });
} finally {
  rmSync(tree, { recursive: true, force: true });
}

// The codemod prints its skip reports to stdout, so the results go to a file.
const out = process.argv[2];
if (!out) throw new Error("usage: node scripts/bench/js.mjs <out.json>");
mkdirSync(dirname(out), { recursive: true });
writeFileSync(out, JSON.stringify(results, null, 2) + "\n");
