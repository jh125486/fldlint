# Architecture decision records

ADRs record decisions and why they were made. They are immutable once
accepted: do not edit one to change the decision. (Exception: ADRs 001-008
were never released; ADRs 001, 003 and 004 were corrected in place, marked
"Amended 2026-11".) To change course, add a new
ADR that supersedes it and set the old one's status to
`Superseded by NNN` or `superseded in part by NNN` (that status line, plus a one-line note
beside it saying what no longer applies, is the only permitted edit).

Format: title, `Date`, `Status`, then Context, Decision, Consequences. Keep
them short. Number sequentially.

| ADR | Title |
|-----|-------|
| [001](001-monorepo-with-shared-spec.md) | Monorepo with a shared spec |
| [002](002-spec-as-data-not-shared-engine.md) | Share the spec as data, not an engine |
| [003](003-rules-in-yaml-with-json-schema-not-proto.md) | Rules in YAML with JSON Schema, not proto |
| [004](004-exit-codes-follow-eslint.md) | Exit codes follow ESLint (JS/TS tools only) |
| [005](005-attribution-and-porting-policy.md) | Attribution and porting policy |
| [006](006-context-conversion-skipped-unless-provable.md) | Context conversion is skipped unless provable |
| [007](007-shape-tag-coverage-reference-rule-only.md) | Mandatory shape-tag coverage applies to the reference rule only |
| [008](008-idiomatic-per-ecosystem.md) | Idiomatic per ecosystem |
| [009](009-java-openrewrite-recipes.md) | Java recipes are imperative OpenRewrite recipes built on frozen Maven Central versions |
| [010](010-planner-step-order-and-receiver-removal.md) | Planner step order and receiver removal |
| [011](011-parse-yaml-once-emit-canonical-json.md) | Parse YAML in exactly one place and emit canonical JSON |
| [012](012-java-formatter-and-static-analysis.md) | Java formatting with Spotless and static analysis with Error Prone |
| [013](013-js-relative-import-client-proof.md) | JS follows relative imports to prove a client |
