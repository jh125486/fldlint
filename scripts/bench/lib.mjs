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
 * per subtest. Subtests run in order, so their log lines pair with them by index.
 */
export function parseGuards(text) {
  const logs = [...text.matchAll(/bench_test\.go:\d+: (scaling factor=[^\n]*)/g)].map((x) => x[1]);
  const leaves = [...text.matchAll(/^\s*--- (PASS|FAIL): (\S+\/\S+)/gm)];
  return leaves.map((m, i) => ({ name: m[2], ok: m[1] === "PASS", detail: logs[i] ?? "" }));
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
