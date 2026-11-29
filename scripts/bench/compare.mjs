// Compare two benchmark reports: node scripts/bench/compare.mjs <before.json> <after.json>
// Prints, per result both reports have, the two times and after/before (above 1 is
// slower). Informational only: it never fails, because shared runners are noisy and
// the budgets live elsewhere. Compare runs from the same machine. For Go, `benchstat`
// gives significance tests, but it is not an approved dependency; this is the
// dependency-free alternative.
import { readFileSync } from "node:fs";
import { compareReports, fmtNs } from "./lib.mjs";

const [pa, pb] = process.argv.slice(2);
if (!pa || !pb) {
  console.error("usage: node scripts/bench/compare.mjs <before.json> <after.json>");
  process.exit(2);
}
const { rows, onlyA, onlyB } = compareReports(JSON.parse(readFileSync(pa, "utf8")), JSON.parse(readFileSync(pb, "utf8")));
const w = Math.max(4, ...rows.map((r) => r.name.length));
console.log(`${"name".padEnd(w)}  ${"before".padStart(10)}  ${"after".padStart(10)}  ${"after/before".padStart(12)}`);
for (const r of rows) {
  console.log(`${r.name.padEnd(w)}  ${fmtNs(r.a).padStart(10)}  ${fmtNs(r.b).padStart(10)}  ${r.ratio.toFixed(2).padStart(12)}`);
}
if (onlyA.length) console.log(`\nonly in before: ${onlyA.join(", ")}`);
if (onlyB.length) console.log(`only in after: ${onlyB.join(", ")}`);
