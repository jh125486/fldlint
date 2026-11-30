// Pure helpers for the benchmark runner: parsing Go output and comparing two reports.
// No I/O here, so `lib.test.mjs` can test them offline.

const GO_UNITS = { "ns/op": "ns_per_op", "B/op": "bytes_per_op", "allocs/op": "allocs_per_op" };
// Custom metrics the Go benchmarks report; the value is the size of the input.
const GO_SIZE_UNITS = ["calls", "diags"];

/**
 * Parse `go test -bench -benchmem` text into result objects. `pkg` lines set the
 * package of the benchmarks that follow. Non-benchmark lines are ignored.
 */
export function parseGoBench(text) {
  const out = [];
  let pkg = "";
  for (const line of text.split("\n")) {
    const p = /^pkg:\s+(\S+)/.exec(line);
    if (p) {
      pkg = p[1].replace(/^.*\/go\//, "");
      continue;
    }
    const m = /^Benchmark(\S+?)(?:-\d+)?\s+(\d+)\s+(.*)$/.exec(line);
    if (!m) continue;
    const fields = m[3].trim().split(/\s+/);
    const r = { lang: "go", name: `${pkg}/${m[1]}`, iterations: Number(m[2]), metrics: {} };
    for (let i = 0; i + 1 < fields.length; i += 2) {
      const v = Number(fields[i]);
      const unit = fields[i + 1];
      if (Number.isNaN(v)) continue;
      if (GO_UNITS[unit]) r[GO_UNITS[unit]] = v;
      else if (GO_SIZE_UNITS.includes(unit)) r.input = { unit, size: v };
      else r.metrics[unit] = v;
    }
    if (r.ns_per_op === undefined) continue;
    out.push(r);
  }
  return out;
}

/**
 * Parse `go test -v` output of the scaling guards into {name, ok, detail}, one
 * per subtest. Each guard logs `scaling <subtest name>: factor=...`, and the
 * result line names the same subtest, so the two are paired by name, never by
 * position: a subtest that fails before logging has an empty detail and cannot
 * shift the others (`go test -v` does not print a log line next to its result).
 */
export function parseGuards(text) {
  const details = new Map();
  for (const m of text.matchAll(/bench_test\.go:\d+: scaling (\S+): (factor=[^\n]*)/g)) details.set(m[1], m[2]);
  return [...text.matchAll(/^\s*--- (PASS|FAIL): (\S+\/\S+)/gm)].map((m) => ({ name: m[2], ok: m[1] === "PASS", detail: details.get(m[2]) ?? "" }));
}

/**
 * Compare two reports. Returns rows {name, a, b, ratio} for every result both
 * reports have, with ratio = b / a (above 1 is slower), sorted by name.
 */
export function compareReports(a, b) {
  const index = (rep) => new Map(rep.results.filter((r) => r.ns_per_op !== undefined).map((r) => [r.name, r]));
  const ia = index(a);
  const ib = index(b);
  const rows = [];
  for (const [name, ra] of ia) {
    const rb = ib.get(name);
    if (!rb) continue;
    rows.push({ name, a: ra.ns_per_op, b: rb.ns_per_op, ratio: rb.ns_per_op / ra.ns_per_op });
  }
  rows.sort((x, y) => x.name.localeCompare(y.name));
  return { rows, onlyA: [...ia.keys()].filter((k) => !ib.has(k)), onlyB: [...ib.keys()].filter((k) => !ia.has(k)) };
}

/** Human-readable duration from nanoseconds. */
export function fmtNs(ns) {
  if (ns >= 1e9) return `${(ns / 1e9).toFixed(2)} s`;
  if (ns >= 1e6) return `${(ns / 1e6).toFixed(2)} ms`;
  if (ns >= 1e3) return `${(ns / 1e3).toFixed(2)} us`;
  return `${ns} ns`;
}

/**
 * Read and parse a report. Throws an Error with a plain message for a missing
 * or unreadable file, invalid JSON, or JSON that is not a report.
 */
export function loadReport(path, read) {
  let text;
  try {
    text = read(path, "utf8");
  } catch (e) {
    throw new Error(`cannot read ${path}: ${e.code ?? e.message}`);
  }
  let doc;
  try {
    doc = JSON.parse(text);
  } catch (e) {
    throw new Error(`${path} is not valid JSON: ${e.message}`);
  }
  if (!doc || !Array.isArray(doc.results)) throw new Error(`${path} is not a benchmark report (no "results" array)`);
  return doc;
}

/** The guards of a report that did not pass. */
export function failedGuards(rep) {
  return (rep.guards ?? []).filter((g) => !g.ok);
}

/** The scaling guards `task bench:go` must see finish, by subtest name. */
export const EXPECTED_GUARDS = [
  "TestAnalyzerScaling/one_function",
  "TestAnalyzerScaling/function_per_call",
  "TestConvertScaling/files",
  "TestConvertScaling/onefile",
];

/**
 * Problems that make a guard run unusable: an expected guard that never
 * reported (a panic, a timeout, a build failure, a package that did not run) or
 * crash output in the text. A guard that ran and found super-linear cost is not
 * a problem here: that stays informational.
 */
export function guardRunProblems(guards, text, expected = EXPECTED_GUARDS) {
  const problems = [];
  const seen = new Set(guards.map((g) => g.name));
  for (const name of expected) if (!seen.has(name)) problems.push(`guard did not finish: ${name}`);
  if (/^panic:|^fatal error:|\[build failed\]|test timed out/m.test(text)) problems.push("go test reported a panic, timeout or build failure");
  return problems;
}

/**
 * Merge the per-language files into one report. `parts` maps a language to its
 * parsed file, or undefined when it was not run. Each language keeps the
 * environment (machine, tool versions, time) recorded when it was measured, so
 * a report assembled later never labels old numbers with newer tools; a file
 * without one (an older run) gets `null` rather than a guess.
 */
export function mergeReports(parts, langs = ["go", "js", "java"]) {
  const status = {};
  const environments = {};
  const results = [];
  const guards = [];
  for (const lang of langs) {
    const d = parts[lang];
    if (!d) {
      status[lang] = "not run";
      continue;
    }
    status[lang] = d.skipped ? `skipped (${d.skipped})` : "ok";
    environments[lang] = d.env ?? null;
    results.push(...d.results);
    guards.push(...(d.guards ?? []));
  }
  return { schema: 2, meta: { parts: status, environments }, results, guards };
}
