### Benchmark budgets (tolerance 2x; informational, never a gate)

Measured on go: Apple M5 Pro; js: Apple M5 Pro; java: Apple M5 Pro.
Budgets were set at about 2x the p50 measured on a different machine, so a shared runner can legitimately read slower.

| Benchmark | Measured | Budget | Limit | Status |
|-----------|---------:|-------:|------:|--------|
| `conformance/DetectSite/static-key` | 25.79 us | 11 us | 22 us | OVER |
| `conformance/Plan/static-key` | 4.88 us | 1.2 us | 2.4 us | OVER |
| `conformance/AnalyzerPackage/calls=1` | 59.67 us | 74 us | 148 us | ok |
| `conformance/AnalyzerPackage/calls=100` | 305.96 us | 690 us | 1.38 ms | ok |
| `conformance/AnalyzerPackage/calls=1000` | 3.18 ms | 11 ms | 22 ms | ok |
| `conformance/AnalyzerPackage/funcs=1000` | 6.38 ms | 28 ms | 56 ms | ok |
| `internal/sarif/Convert/files=1000` | 21.63 ms | 43 ms | 86 ms | ok |
| `internal/sarif/Convert/onefile=10000` | 186.56 ms | 430 ms | 860 ms | ok |
| `core/analyze/calls=100` | 12.5 ms | 29 ms | 58 ms | ok |
| `core/analyze/calls=1000` | 400.25 ms | 350 ms | 700 ms | above budget, within tolerance |
| `core/analyze/large-file` | 900 ms | 380 ms | 760 ms | OVER |
| `core/rewrite/calls=1000` | - | 370 ms | 740 ms | not measured |
| `eslint/no-rules` | 300.13 ms | 510 ms | 1.02 s | ok |
| `eslint/all-rules(12)` | 540 ms | 540 ms | 1.08 s | ok |
| `codemod/tree` | - | 390 ms | 780 ms | not measured |
| `binding-proof/prove/calls=1000` | - | 8 ms | 16 ms | not measured |
| `recipe/migrate/calls=1` | 99 ms | 100 ms | 200 ms | ok |
| `recipe/migrate/calls=100` | - | 200 ms | 400 ms | not measured |
| `recipe/migrate/calls=1000` | - | 2.7 s | 5.4 s | not measured |
| `rewrite-dryrun/smoke` | 9.5 s | 11 s | 22 s | ok |

3 over the limit, 5 not measured, of 20 budgets.
