### Benchmark budgets (tolerance 0x; informational, never a gate)

Measured on go: Apple M5 Pro; js: Apple M5 Pro; java: Apple M5 Pro.
Budgets were set at about 2x the p50 measured on a different machine, so a shared runner can legitimately read slower.

| Benchmark | Measured | Budget | Limit | Status |
|-----------|---------:|-------:|------:|--------|
| `conformance/DetectSite/static-key` | 25.79 us | 11 us | 0 ns | OVER |
| `conformance/Plan/static-key` | 4.88 us | 1.2 us | 0 ns | OVER |
| `conformance/AnalyzerPackage/calls=1` | 59.67 us | 74 us | 0 ns | OVER |
| `conformance/AnalyzerPackage/calls=100` | 305.96 us | 690 us | 0 ns | OVER |
| `conformance/AnalyzerPackage/calls=1000` | 3.18 ms | 11 ms | 0 ns | OVER |
| `conformance/AnalyzerPackage/funcs=1000` | 6.38 ms | 28 ms | 0 ns | OVER |
| `internal/sarif/Convert/files=1000` | 21.63 ms | 43 ms | 0 ns | OVER |
| `internal/sarif/Convert/onefile=10000` | 186.56 ms | 430 ms | 0 ns | OVER |
| `core/analyze/calls=100` | 12.5 ms | 29 ms | 0 ns | OVER |
| `core/analyze/calls=1000` | 400.25 ms | 350 ms | 0 ns | OVER |
| `core/analyze/large-file` | 900 ms | 380 ms | 0 ns | OVER |
| `core/rewrite/calls=1000` | - | 370 ms | 0 ns | not measured |
| `eslint/no-rules` | 300.13 ms | 510 ms | 0 ns | OVER |
| `eslint/all-rules(12)` | 540 ms | 540 ms | 0 ns | OVER |
| `codemod/tree` | - | 390 ms | 0 ns | not measured |
| `binding-proof/prove/calls=1000` | - | 8 ms | 0 ns | not measured |
| `recipe/migrate/calls=1` | 99 ms | 100 ms | 0 ns | OVER |
| `recipe/migrate/calls=100` | - | 200 ms | 0 ns | not measured |
| `recipe/migrate/calls=1000` | - | 2.7 s | 0 ns | not measured |
| `rewrite-dryrun/smoke` | 9.5 s | 11 s | 0 ns | OVER |

15 over the limit, 5 not measured, of 20 budgets.
