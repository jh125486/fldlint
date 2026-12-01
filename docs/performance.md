# Performance

Repeatable benchmarks for the detection, planning and rewrite paths of the three
engines, so a regression is visible. They measure and gate nothing; the budgets below
are compared on a schedule, informationally. They are not part of `task check`
and never run as a pull request check: shared CI runners are too noisy for a
pass/fail on wall time.

## Run them

```sh
task bench          # Go, JS and Java, then tmp/bench/report.json (several minutes)
task bench:go       # tmp/bench/go.json (BENCHTIME=200x shortens it)
task bench:js       # tmp/bench/js.json (builds the JS packages first)
task bench:java     # tmp/bench/java.json (skipped without a JDK, or with FLDLINT_SKIP_JAVA=1)
task bench:report   # merge what is already in tmp/bench
```

The Go and JS parts need only the Go toolchain and Node (after `npm ci`), and
write only under `tmp/bench` (plus the usual build output of `npm run build`).
The Java part has side effects beyond `tmp/`: `task bench:java` runs
`./mvnw install` (a snapshot jar into `~/.m2`, build output in `java/target` and
`java/smoke/target`), and on a cold Maven cache it downloads dependencies and the
rewrite Maven plugin, so it needs the network once; after that it runs offline.
If the `rewrite:dryRun` step cannot run, the report records it as skipped.
Inputs are generated from fixed seeds and are the same on every run.

| Language | What is measured | Where |
|----------|------------------|-------|
| Go | `detect.Env.Site` and `planner.Plan` on one call per rule shape (static key, dynamic key, method expression, `*Ctx`, parenthesized key); the whole analyzer on a generated package of 1, 10, 100 and 1000 calls (two layouts, see below); `sarif.Convert` on 100, 1000 and 10000 diagnostics, in many files and in one file. `-benchmem` gives `B/op` and `allocs/op` | `go/conformance/bench_test.go`, `go/internal/sarif/bench_test.go` |
| JS | `@fldlint/core` `analyze` and `rewrite` on a file with about 1, 10, 100 and 1000 calls and on a 7,645-line file with 5 calls; ESLint with the whole plugin on a 1,000-file tree (no rules, the busiest single rule, all rules) and its `TIMING=all` table; the codemod bundle on the same tree | `scripts/bench/js.mjs` |
| Java | `Planner.plan` per outcome; `ClientBindingProof.prove` and a whole `BoolVariationToOpenFeature` recipe run on a class with 1, 10, 100 and 1000 calls; `rewrite:dryRun` on `java/smoke` | `java/src/test/java/io/github/jh125486/fldlint/FldlintBench.java`, `scripts/bench/run.mjs` |

The Go linear-scaling guards (`TestAnalyzerScaling`, `TestConvertScaling`) run
only when `FLDLINT_BENCH_GUARD=1`, which `task bench:go` sets. They compare the
per-call cost at two sizes and report a factor; `task bench` prints a warning for
a guard over its limit and still writes the report (`BENCH_STRICT=1` turns the
warning into a non-zero exit).

The Java harness is a plain JUnit class with `System.nanoTime()`: JMH would be a
new dependency. Its class name does not match surefire's default includes, so
`./mvnw verify` skips it; `task bench:java` runs it with `-Dtest=FldlintBench`.
The JS inputs come from the seeded grammar of the property tests
(`js/packages/core/test/gen.ts`); the Go inputs from a seeded generator in the
same spirit as the fuzz grammar. Nothing is copied from third-party code.

## The report

`tmp/bench/report.json` (`tmp/` is ignored by git):

```json
{
  "schema": 2,
  "meta": {
    "parts": { "go": "ok", "js": "ok", "java": "skipped (no JDK on PATH)" },
    "environments": {
      "go": { "machine": { "cpu": "...", "logical_cpus": 18 }, "tool": { "go": "go version ..." }, "measured": "2026-11-29T22:00:00.000Z" },
      "js": { "machine": { "cpu": "..." }, "tool": { "node": "v26.13.1" }, "measured": "..." }
    }
  },
  "results": [
    { "lang": "go", "name": "conformance/AnalyzerPackage/calls=100", "ns_per_op": 862772,
      "bytes_per_op": 1178792, "allocs_per_op": 7298, "input": { "unit": "calls", "size": 100 } }
  ],
  "guards": [ { "name": "TestConvertScaling/files", "ok": true, "detail": "factor=0.94 ..." } ]
}
```

Each language's environment (machine, the tool it ran on, and when) is saved
next to its numbers when it is measured, in `tmp/bench/<lang>.json`, and
`bench:report` carries it through unchanged. A report assembled later, for
example after upgrading Go, therefore still names the Go that produced the Go
numbers. A language file from before this was recorded has `null` instead of a
guessed environment, and a language that was not run has no entry.

Every result has `lang`, `name` and `ns_per_op` (a median for JS and Java, the
`testing.B` mean for Go) and, where it applies, `input` (`unit`, `size`, bytes),
`allocs_per_op` and `bytes_per_op` (Go only), and `runs`. JS and Java times are
whole-operation medians converted to nanoseconds, so Go rows (means) and JS or
Java rows (medians) are not like for like, and `bench:compare` does not
distinguish them: compare a language with itself.

## Compare two runs

```sh
cp tmp/bench/report.json /somewhere/before.json   # on the base commit
task bench                                         # on the change
task bench:compare -- /somewhere/before.json tmp/bench/report.json
```

`bench:compare` prints before, after and after/before (above 1 is slower) for
every result both reports have. It is informational and never fails. For Go,
`benchstat` would add significance tests, but it is not an approved tool; the
raw `go test -bench` output (`cd go && go test -run='^$' -bench=. -benchmem -count=10 ./conformance ./internal/sarif`) is
`benchstat`-compatible if you have it installed yourself. Only compare runs from
the same machine, run with nothing else busy: a laptop, or a runner that shares
its CPU, moves results by tens of percent (see the ESLint rows below).

## First baseline

Machine: Apple M5 Pro (18 logical CPUs, 48 GB), Darwin 27.2.0 arm64; Go 1.27.4,
Node v26.13.1, OpenJDK 21.0.13.1 (Temurin), ESLint 10.15.0. Measured on a laptop
that was also running other builds, so read the numbers as an order of magnitude,
and the ratios between sizes as the signal. Taken from one `task bench` run.

### Go

| Benchmark | ns/op | B/op | allocs/op |
|-----------|------:|-----:|----------:|
| `detect.Site` static key | 5,613 | 5,400 | 83 |
| `detect.Site` dynamic key | 5,215 | 5,376 | 81 |
| `detect.Site` method expression | 4,043 | 4,600 | 70 |
| `detect.Site` `*Ctx` method | 4,172 | 3,720 | 37 |
| `detect.Site` parenthesized key | 5,579 | 5,400 | 83 |
| `planner.Plan` static key | 628 | 1,360 | 12 |
| `planner.Plan` dynamic key | 27 | 0 | 0 |
| `planner.Plan` method expression | 28 | 0 | 0 |
| `planner.Plan` `*Ctx` method | 665 | 1,360 | 12 |
| `planner.Plan` parenthesized key | 705 | 1,360 | 12 |

`detect.Site` builds a fresh `Env` per iteration, so the per-file facts it caches
are part of its cost, as for the first call of a file. The package is loaded once,
outside the timed loop: type-checking is not in these numbers (the Go conformance
and fuzz paths type-check each input against a stub universe loaded once per test binary).

Whole analyzer on a generated package (mixed shapes, mean of `testing.B`):

| Calls | One function: ns/call | allocs/op | One function per call: ns/call | allocs/op |
|------:|----------------------:|----------:|-------------------------------:|----------:|
| 1 | 42,758 | 177 | 35,410 | 177 |
| 10 | 10,052 | 788 | 11,455 | 814 |
| 100 | 8,628 | 7,298 | 15,586 | 7,449 |
| 1,000 | 28,224 | 76,809 | 115,457 | 78,058 |

Before the fix, allocations grew linearly (about 77 per call) but time did not:
per-call cost rose about 3.3x from 100 to 1000 calls in one function, and about
7x when each call sat in its own top-level function (guard factors 3.2 to 3.9
and 6.9 to 8.0 across runs, limit 3). Profiling showed two places:
`detect.(*Env).client` scanned and sorted the whole package scope's names for
every call (cost grew with the number of top-level declarations), and
`detect.(*Env).goctx` called `astutil.PathEnclosingInterval` for every call (cost
grew with the size of the enclosing function). Both are now cached per `Env`
(one per package and analysis pass, no shared state): the OpenFeature client
variables of each scope, the resolved `openfeature.IClient`, and one walk per
file that maps every call to its enclosing function.

Before and after, same machine as above, `BENCHTIME=100x task bench:go`, one
noisy run each on a busy laptop (read ratios, not absolute times):

| Calls | One function: ns/call before | after | allocs/op before | after | One function per call: ns/call before | after | allocs/op before | after |
|------:|-----:|-----:|-----:|-----:|-----:|-----:|-----:|-----:|
| 1 | 33,615 | 39,242 | 177 | 145 | 33,782 | 33,996 | 177 | 145 |
| 10 | 9,704 | 6,808 | 788 | 381 | 10,975 | 7,786 | 814 | 426 |
| 100 | 8,654 | 4,030 | 7,298 | 2,355 | 14,249 | 5,477 | 7,449 | 2,692 |
| 1,000 | 25,276 | 5,680 | 76,809 | 23,122 | 100,243 | 13,402 | 78,058 | 26,200 |

Guard factors (per call at 1000 over 100 calls, limit 3), before then after:
one function 3.94 then 1.54, function per call 7.97 then 2.17. Both guards
pass. What remains: with one function per call the factor is still above 2.
The likely cause, not profiled further here, is the `types.Scope.Innermost`
lookup each call still makes, which scans the children of the file scope (one
per function); it is the next thing to look at if that layout matters. Real
code with a few calls per function was never affected much. The guards never
gate a pull request.

`sarif.Convert` (diagnostics read from memory, one source file per 100 diagnostics
or all in one file):

| Diagnostics | many files: ns/diag | one file: ns/diag | allocs/op (many files) |
|------------:|--------------------:|------------------:|-----------------------:|
| 100 | 20,307 | 20,795 | 11,918 |
| 1,000 | 22,288 | 20,768 | 119,788 |
| 10,000 | 21,996 | 21,580 | 1,196,787 |

The per-diagnostic cost is flat (guard factor 0.94 and 0.99, limit 3), so the
converter is linear in both layouts.

### JS

| Benchmark | input | median |
|-----------|-------|-------:|
| `analyze`, 1 call | 2 findings | 0.59 ms |
| `analyze`, 10 | 13 findings | 2.13 ms |
| `analyze`, 100 | 83 findings | 14.0 ms |
| `analyze`, 1000 | 817 findings | 178.6 ms |
| `rewrite`, same four files | | 0.40, 2.44, 14.2, 208.9 ms |
| `analyze`, large file (7,645 lines, 322 KB, 5 calls) | 5 findings | 195.2 ms |
| `rewrite`, large file | 5 findings | 206.4 ms |
| ESLint, no rules, 1,000 files | 1,000 files | 318.2 ms |
| ESLint, one rule (`json-variation`) | 1,000 files | 329.6 ms |
| ESLint, all 12 rules | 1,000 files, 768 reports | 297.5 ms |
| codemod bundle, 1,000 files | 79 files changed | 220.0 ms |

The "calls" file is built from that many generated programs, each wrapped in its
own namespace, so the number of findings is a little lower than the number asked
for (some programs have no recognised call); the table gives the real count.
The large file shows parsing dominating: 5 calls in 322 KB cost about as much as
817 findings in a smaller file, so the time follows file size more than call
count. From 100 to 1000 calls the time grows about 13 times for 10 times the
calls.

The three ESLint rows (the plugin has 12 rules, not the 20 the design notes
guessed) are within the noise of one another on this machine: runs gave 192 to
318 ms with no rules, 235 to 330 ms with one rule and 230 to 297 ms with all.
Dividing all by one is therefore not a reliable pass/fail (it came out between
0.90 and 1.11 in earlier runs); the report records
`(all - none) / (one - none)` as an informational number only, and the evidence
that detection is shared is the `TIMING` table. `TIMING=all` still works on ESLint 10.15.0
(it prints a per-rule table when the process exits): the first rule that runs
pays for detection (`bool-variation`, 88.8% of the rule time, 45 ms) and each of
the other 11 rules costs 0.1 to 1 ms, which is what the shared cache should look
like. The report keeps that table under `eslint/timing`.

### Java

| Benchmark | calls | time |
|-----------|------:|-----:|
| `Planner.plan` (rewrite, dynamic-key, context-unproven, unbound-client) | 1 | 6 ns each |
| visitor over the class, no proof | 1 / 10 / 100 / 1000 | 0.10 / 0.06 / 0.19 / 1.65 ms |
| `ClientBindingProof.prove` for every call | 1 / 10 / 100 / 1000 | 0.16 / 0.61 / 15.1 / 1,490 ms |
| whole `BoolVariationToOpenFeature` run | 1 / 10 / 100 / 1000 | 50 / 88 / 143 / 3,927 ms |
| `rewrite:dryRun` on `java/smoke` (3 runs) | one small project | 5.4 s median (first run 5.5 s) |

The planner is a handful of branches (the JIT may inline most of it; the number
is a floor, not a typical cost). Before the fix below, the binding proof was the
Java hot spot: it grew about 200 times for a 10 times larger class (15 ms at 100
calls, 3 s at 1000), where the plain traversal grew about 10 to 20 times. The
proof rebuilt the declarations of every member of the enclosing class for every
call (members times calls), and walked the whole compilation unit again for
pattern bindings; `importedNameClash` also re-walked the unit for every call.

Fixed (issue 103): those facts are now computed once per compilation unit and
once per class body and kept as messages on the compilation unit's cursor, so
they live for one file visit and are not shared between files or recipe runs.
Only the Client-typed members are kept per call; every member name still
shadows. The recipe output is unchanged (conformance fixtures, `java:smoke`,
and `ClientBindingProofCacheTest`, which also passes on the old code).

Before and after, same machine (Apple M5 Pro, Darwin 27.2.0 arm64, OpenJDK
21.0.13.1), one `task bench:java` run each on a laptop that was lightly loaded
by other work, so one noisy run, not a statistic:

| Benchmark | calls | before | after |
|-----------|------:|-------:|------:|
| visitor over the class, no proof | 1 / 10 / 100 / 1000 | 0.05 / 0.05 / 0.15 / 2.7 ms | 0.08 / 0.08 / 0.19 / 1.6 ms |
| `ClientBindingProof.prove` for every call | 1 / 10 / 100 / 1000 | 0.09 / 0.63 / 15.1 / 3,030 ms | 0.12 / 0.21 / 0.45 / 4.1 ms |
| whole `BoolVariationToOpenFeature` run | 1 / 10 / 100 / 1000 | 46 / 84 / 131 / 4,247 ms | 58 / 89 / 106 / 1,402 ms |

The proof, including the traversal that finds the calls, now grows about 9
times for 10 times the calls from 100 to 1000. The whole run still grows about
13 times from 100 to 1000 calls, so something outside the proof is still
superlinear; it is not investigated here.

The `rewrite:dryRun` figure includes starting Maven, loading the rewrite plugin and
parsing one tiny project, so it measures start-up, not per-file cost. A
corpus-repository `dryRun` is not measured here: it needs a network clone;
`task corpus` already records a per-repository wall time in
`tmp/corpus/result.json` (clone, dependencies and builds included).

## Budgets

Budgets are about 2x the recorded p50 (Go rows are means, JS and Java rows
medians, as noted above), taken as the typical of the first baseline above and a second `task bench` run on the same machine (Apple
M5 Pro, Darwin 27.2.0 arm64, Go 1.27.4, Node v26.13.1, OpenJDK 21). Both were
single noisy runs on a laptop that was doing other work, so a budget is an
order-of-magnitude tripwire, not a measurement. Only benchmarks that are not
sub-microsecond noise are budgeted (the dynamic-key and method-expression
planner paths at about 25 ns, and the Java planner at 5 ns, are not).

The machine-readable copy is `scripts/bench/budgets.json`; this table must match
it (change both together, and re-measure on a quiet machine first). The names are
the `name` values of `tmp/bench/report.json`; every budget is ns per operation of
the whole benchmark, not per call.

| Benchmark | Budget |
|-----------|-------:|
| `conformance/DetectSite/static-key` | 11 us |
| `conformance/Plan/static-key` | 1.2 us |
| `conformance/AnalyzerPackage/calls=1` | 74 us |
| `conformance/AnalyzerPackage/calls=100` | 690 us |
| `conformance/AnalyzerPackage/calls=1000` | 11 ms |
| `conformance/AnalyzerPackage/funcs=1000` | 28 ms |
| `internal/sarif/Convert/files=1000` | 43 ms |
| `internal/sarif/Convert/onefile=10000` | 430 ms |
| `core/analyze/calls=100` | 29 ms |
| `core/analyze/calls=1000` | 350 ms |
| `core/analyze/large-file` | 380 ms |
| `core/rewrite/calls=1000` | 370 ms |
| `eslint/no-rules` | 510 ms |
| `eslint/all-rules(12)` | 540 ms |
| `codemod/tree` | 390 ms |
| `binding-proof/prove/calls=1000` | 8 ms |
| `recipe/migrate/calls=1` | 100 ms |
| `recipe/migrate/calls=100` | 200 ms |
| `recipe/migrate/calls=1000` | 2.7 s |
| `rewrite-dryrun/smoke` | 11 s |

`task bench:budget` compares `tmp/bench/report.json` (or `REPORT=<file>`) with
`scripts/bench/budgets.json` and prints a Markdown table (also appended to
`$GITHUB_STEP_SUMMARY`). A result is `ok` up to its budget, `above budget, within
tolerance` up to budget x tolerance (1.5 in the file, `BENCH_TOLERANCE=<n>`
overrides it) and `OVER` beyond that; a budget with no measurement (for example
Java skipped) is `not measured`. It exits non-zero only when the report is
missing, never for a slow result, and no pull request runs it.

`.github/workflows/bench.yml` runs `task bench` and `task bench:budget` weekly
and on `workflow_dispatch`, and uploads `tmp/bench` as the `bench-report`
artifact. The budgets come from a laptop and a hosted runner has a slower, shared
CPU, so expect `OVER` rows there until the budgets are re-based on a few runner
reports: take the p50 of several `bench-report` artifacts and update the file and
this table. Compare a runner report with an earlier one using `task bench:compare`,
not with the laptop numbers.

## Fuzzing

`task go:fuzz` runs every Go fuzz target for `FUZZTIME` (default 60s), one
`go test -fuzz` invocation per target per package because Go accepts only one
`-fuzz` target at a time. The targets are found by grepping `*_test.go` for
`func Fuzz...(`, so a new target is picked up without editing the task
(`FuzzUTF16Col`, `FuzzNormalizePath` and `FuzzPlanner` today; `FUZZ_ONLY=<Target>`
runs one). The committed corpora stay under each package's `testdata/fuzz`.
`.github/workflows/fuzz.yml` runs it weekly and on `workflow_dispatch`, never on
a pull request. A failing input is minimised by Go into `testdata/fuzz/<Target>/`;
the task copies such new files to `tmp/fuzz/failing`, lists them in the job
summary, and the workflow uploads `tmp/fuzz` as the `fuzz-result` artifact. Add
the file to the repository with the fix. Newly found interesting inputs that do
not fail stay in the Go build cache and are not kept.

## What this does not do

- Budgets are not re-based on CI runner numbers yet, and nothing fails on a
  regression: the scheduled comparison is for a human to read.
- No profile or flame graph output; use `go test -cpuprofile`, `node --cpu-prof`
  or a Java profiler on the same generators when a number moves.
