### Benchmark budgets (tolerance 1.5x; informational, never a gate)

Measured on js: Apple M5 Pro.
Budgets were set at about 2x the p50 measured on a different machine, so a shared runner can legitimately read slower.

| Benchmark | Measured | Budget | Limit | Status |
|-----------|---------:|-------:|------:|--------|
| `conformance/DetectSite/static-key` | - | 11 us | 16.5 us | not measured |
| `conformance/Plan/static-key` | - | 1.2 us | 1.8 us | not measured |
| `conformance/AnalyzerPackage/calls=1` | - | 74 us | 111 us | not measured |
| `conformance/AnalyzerPackage/calls=100` | - | 690 us | 1.03 ms | not measured |
| `conformance/AnalyzerPackage/calls=1000` | - | 11 ms | 16.5 ms | not measured |
| `conformance/AnalyzerPackage/funcs=1000` | - | 28 ms | 42 ms | not measured |
| `internal/sarif/Convert/files=1000` | - | 43 ms | 64.5 ms | not measured |
| `internal/sarif/Convert/onefile=10000` | - | 430 ms | 645 ms | not measured |
| `core/analyze/calls=100` | 12.5 ms | 29 ms | 43.5 ms | ok |
| `core/analyze/calls=1000` | 400.25 ms | 350 ms | 525 ms | above budget, within tolerance |
| `core/analyze/large-file` | 900 ms | 380 ms | 570 ms | OVER |
| `core/rewrite/calls=1000` | - | 370 ms | 555 ms | not measured |
| `eslint/no-rules` | 300.13 ms | 510 ms | 765 ms | ok |
| `eslint/all-rules(12)` | 540 ms | 540 ms | 810 ms | ok |
| `codemod/tree` | - | 390 ms | 585 ms | not measured |
| `binding-proof/prove/calls=1000` | - | 8 ms | 12 ms | not measured |
| `recipe/migrate/calls=1` | - | 100 ms | 150 ms | not measured |
| `recipe/migrate/calls=100` | - | 200 ms | 300 ms | not measured |
| `recipe/migrate/calls=1000` | - | 2.7 s | 4.05 s | not measured |
| `rewrite-dryrun/smoke` | - | 11 s | 16.5 s | not measured |

1 over the limit, 15 not measured, of 20 budgets.
