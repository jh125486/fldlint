import test from "node:test";
import assert from "node:assert/strict";
import { compareReports, fmtNs, parseGoBench, parseGuards } from "./lib.mjs";

test("parseGoBench", () => {
  const text = [
    "goos: darwin",
    "pkg: github.com/jh125486/fldlint/go/conformance",
    "BenchmarkDetectSite/static-key-18   \t  200\t      7277 ns/op\t    5866 B/op\t      88 allocs/op",
    "BenchmarkAnalyzerPackage/calls=10-18  100  267557 ns/op  10.00 calls  26756 ns/call  106579 B/op  788 allocs/op",
    "pkg: github.com/jh125486/fldlint/go/internal/sarif",
    "BenchmarkConvert/files=100-18  5  2087042 ns/op  8.49 MB/s  100.0 diags  20870 ns/diag  1470076 B/op  11931 allocs/op",
    "PASS",
  ].join("\n");
  const got = parseGoBench(text);
  assert.deepEqual(
    got.map((r) => r.name),
    ["conformance/DetectSite/static-key", "conformance/AnalyzerPackage/calls=10", "internal/sarif/Convert/files=100"],
  );
  assert.equal(got[0].ns_per_op, 7277);
  assert.equal(got[0].allocs_per_op, 88);
  assert.deepEqual(got[1].input, { unit: "calls", size: 10 });
  assert.equal(got[1].metrics["ns/call"], 26756);
  assert.deepEqual(got[2].input, { unit: "diags", size: 100 });
});

test("parseGuards pairs subtests with their log line", () => {
  const text = [
    "=== RUN   TestConvertScaling",
    "    bench_test.go:128: scaling factor=0.97 limit=3 per-diag-1000=21µs per-diag-10000=20µs",
    "    bench_test.go:128: scaling factor=5.00 limit=3 per-diag-1000=1µs per-diag-10000=5µs",
    "--- FAIL: TestConvertScaling (2.76s)",
    "    --- PASS: TestConvertScaling/files (1.39s)",
    "    --- FAIL: TestConvertScaling/onefile (1.36s)",
  ].join("\n");
  const g = parseGuards(text);
  assert.equal(g.length, 2);
  assert.equal(g[0].ok, true);
  assert.match(g[0].detail, /factor=0\.97/);
  assert.equal(g[1].ok, false);
  assert.match(g[1].detail, /factor=5\.00/);
});

test("compareReports", () => {
  const a = { results: [{ name: "x", ns_per_op: 100 }, { name: "only-a", ns_per_op: 1 }, { name: "skipped" }] };
  const b = { results: [{ name: "x", ns_per_op: 150 }, { name: "only-b", ns_per_op: 1 }] };
  const c = compareReports(a, b);
  assert.deepEqual(c.rows, [{ name: "x", a: 100, b: 150, ratio: 1.5 }]);
  assert.deepEqual(c.onlyA, ["only-a"]);
  assert.deepEqual(c.onlyB, ["only-b"]);
});

test("fmtNs", () => {
  assert.equal(fmtNs(12), "12 ns");
  assert.equal(fmtNs(1500), "1.50 us");
  assert.equal(fmtNs(2_500_000), "2.50 ms");
  assert.equal(fmtNs(3_000_000_000), "3.00 s");
});
