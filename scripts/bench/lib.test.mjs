import test from "node:test";
import assert from "node:assert/strict";
import { compareReports, failedGuards, fmtNs, guardRunProblems, loadReport, mergeReports, parseGoBench, parseGuards } from "./lib.mjs";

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

test("parseGuards pairs log lines and results by subtest name", () => {
  // The shape `go test -v` prints: log lines first, results after, in another order.
  const text = [
    "=== RUN   TestConvertScaling",
    "    bench_test.go:127: invalid input: boom",
    "    bench_test.go:128: scaling TestConvertScaling/onefile: factor=0.97 limit=3 per-diag-1000=21us per-diag-10000=20us",
    "--- FAIL: TestConvertScaling (2.76s)",
    "    --- FAIL: TestConvertScaling/files (1.39s)",
    "    --- PASS: TestConvertScaling/onefile (1.36s)",
  ].join("\n");
  const g = parseGuards(text);
  assert.deepEqual(
    g.map((x) => [x.name, x.ok]),
    [["TestConvertScaling/files", false], ["TestConvertScaling/onefile", true]],
  );
  assert.equal(g[0].detail, "", "a subtest that failed before its scaling line has no factor");
  assert.match(g[1].detail, /factor=0\.97/);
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

test("loadReport gives a clear error for a missing file, bad JSON and a non-report", () => {
  const enoent = () => {
    throw Object.assign(new Error("x"), { code: "ENOENT" });
  };
  assert.throws(() => loadReport("a.json", enoent), /cannot read a\.json: ENOENT/);
  assert.throws(() => loadReport("a.json", () => "{nope"), /a\.json is not valid JSON/);
  assert.throws(() => loadReport("a.json", () => "{}"), /not a benchmark report/);
  assert.deepEqual(loadReport("a.json", () => '{"results": []}'), { results: [] });
});

test("failedGuards lists only guards that are not ok", () => {
  const rep = { results: [], guards: [{ name: "a", ok: true }, { name: "b", ok: false, detail: "factor=7" }] };
  assert.deepEqual(failedGuards(rep).map((g) => g.name), ["b"]);
  assert.deepEqual(failedGuards({ results: [] }), []);
});

test("guardRunProblems: red guards are fine, missing or crashed ones are not", () => {
  const ok = (name) => ({ name, ok: true, detail: "" });
  const all = ["a/x", "a/y", "b/x"];
  assert.deepEqual(guardRunProblems([ok("a/x"), { name: "a/y", ok: false, detail: "" }, ok("b/x")], "", all), []);
  assert.deepEqual(guardRunProblems([ok("a/x"), ok("a/y")], "", all), ["guard did not finish: b/x"]);
  assert.equal(guardRunProblems([ok("a/x"), ok("a/y"), ok("b/x")], "panic: boom\ngoroutine 1", all).length, 1);
  assert.equal(guardRunProblems([ok("a/x"), ok("a/y"), ok("b/x")], "FAIL\tpkg [build failed]", all).length, 1);
});

test("mergeReports keeps each language's own environment and never invents one", () => {
  const goEnv = { machine: { cpu: "m1" }, tool: { go: "go1.26" }, measured: "2026-01-01T00:00:00.000Z" };
  const jsEnv = { machine: { cpu: "m2" }, tool: { node: "v26" }, measured: "2026-02-02T00:00:00.000Z" };
  const rep = mergeReports({
    go: { env: goEnv, results: [{ name: "g", ns_per_op: 1 }], guards: [{ name: "x", ok: false }] },
    js: { env: jsEnv, results: [{ name: "j", ns_per_op: 2 }] },
    java: { skipped: "no JDK on PATH", results: [] }, // a file from before environments were recorded
  });
  assert.equal(rep.schema, 2);
  assert.deepEqual(rep.meta.environments, { go: goEnv, js: jsEnv, java: null });
  assert.deepEqual(rep.meta.parts, { go: "ok", js: "ok", java: "skipped (no JDK on PATH)" });
  assert.deepEqual(rep.results.map((r) => r.name), ["g", "j"]);
  assert.equal(rep.guards.length, 1);
  const partial = mergeReports({ js: { env: jsEnv, results: [] } });
  assert.deepEqual(partial.meta.parts, { go: "not run", js: "ok", java: "not run" });
  assert.deepEqual(Object.keys(partial.meta.environments), ["js"]);
});
