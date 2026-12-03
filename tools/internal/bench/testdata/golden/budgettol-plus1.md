### Benchmark budgets (tolerance 1x; informational, never a gate)

Measured on go: Apple M5 Pro; js: Apple M5 Pro; java: Apple M5 Pro.
Budgets were set at about 2x the p50 measured on a different machine, so a shared runner can legitimately read slower.

| Benchmark | Measured | Budget | Limit | Status |
|-----------|---------:|-------:|------:|--------|
| `conformance/DetectSite/static-key` | 25.79 us | 11 us | 11 us | OVER |
| `conformance/Plan/static-key` | 4.88 us | 1.2 us | 1.2 us | OVER |
| `conformance/AnalyzerPackage/calls=1` | 59.67 us | 74 us | 74 us | ok |
| `conformance/AnalyzerPackage/calls=100` | 305.96 us | 690 us | 690 us | ok |
| `conformance/AnalyzerPackage/calls=1000` | 3.18 ms | 11 ms | 11 ms | ok |
| `conformance/AnalyzerPackage/funcs=1000` | 6.38 ms | 28 ms | 28 ms | ok |
| `internal/sarif/Convert/files=1000` | 21.63 ms | 43 ms | 43 ms | ok |
| `internal/sarif/Convert/onefile=10000` | 186.56 ms | 430 ms | 430 ms | ok |
| `core/analyze/calls=100` | 12.5 ms | 29 ms | 29 ms | ok |
| `core/analyze/calls=1000` | 400.25 ms | 350 ms | 350 ms | OVER |
| `core/analyze/large-file` | 900 ms | 380 ms | 380 ms | OVER |
| `core/rewrite/calls=1000` | - | 370 ms | 370 ms | not measured |
| `eslint/no-rules` | 300.13 ms | 510 ms | 510 ms | ok |
| `eslint/all-rules(12)` | 540 ms | 540 ms | 540 ms | ok |
| `codemod/tree` | - | 390 ms | 390 ms | not measured |
| `binding-proof/prove/calls=1000` | - | 8 ms | 8 ms | not measured |
| `recipe/migrate/calls=1` | 99 ms | 100 ms | 100 ms | ok |
| `recipe/migrate/calls=100` | - | 200 ms | 200 ms | not measured |
| `recipe/migrate/calls=1000` | - | 2.7 s | 2.7 s | not measured |
| `rewrite-dryrun/smoke` | 9.5 s | 11 s | 11 s | ok |

4 over the limit, 5 not measured, of 20 budgets.
