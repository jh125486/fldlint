// Compare two benchmark reports: node scripts/bench/compare.mjs <before.json> <after.json>
// Prints, per result both reports have, the two times and after/before (above 1 is
// slower), then any scaling guard that was red in either report. Go reports the mean of
// testing.B, JS and Java the median, so a cross-language row is not like for like. Informational only: it never fails, because shared runners are noisy and
// the budgets live elsewhere. Compare runs from the same machine. For Go, `benchstat`
// gives significance tests, but it is not an approved dependency; this is the
// dependency-free alternative.
import { readFileSync } from "node:fs";
import { compareReports, failedGuards, fmtNs, loadReport } from "./lib.mjs";

const [pa, pb] = process.argv.slice(2);
if (!pa || !pb) {
  console.error("usage: node scripts/bench/compare.mjs <before.json> <after.json>");
  process.exit(2);
}
let a, b;
try {
  a = loadReport(pa, readFileSync);
  b = loadReport(pb, readFileSync);
} catch (e) {
  console.error(`compare: ${e.message}`);
  process.exit(2);
}
const { rows, onlyA, onlyB } = compareReports(a, b);
const w = Math.max(4, ...rows.map((r) => r.name.length));
console.log(`${"name".padEnd(w)}  ${"before".padStart(10)}  ${"after".padStart(10)}  ${"after/before".padStart(12)}`);
for (const r of rows) {
  console.log(`${r.name.padEnd(w)}  ${fmtNs(r.a).padStart(10)}  ${fmtNs(r.b).padStart(10)}  ${r.ratio.toFixed(2).padStart(12)}`);
}
if (onlyA.length) console.log(`\nonly in before: ${onlyA.join(", ")}`);
if (onlyB.length) console.log(`only in after: ${onlyB.join(", ")}`);
for (const [label, rep] of [["before", a], ["after", b]]) {
  for (const g of failedGuards(rep)) console.log(`\nscaling guard red in ${label}: ${g.name}${g.detail ? ` (${g.detail})` : ""}`);
}
