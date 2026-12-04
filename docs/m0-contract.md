# M0 contract (frozen)

This file is the shared contract for the M0 scaffold work packages (WP1-WP6).
Names and paths here are fixed. If something is missing or wrong, do not
invent a different convention: stop and report it back to the orchestrator.

## Project

`fldlint` lints and migrates LaunchDarkly SDK usage to OpenFeature in JS/TS,
Go and (later) Java. One monorepo, one language-neutral spec as the source of
truth. Each language has its own detection engine; they share DATA (rules,
fixtures, contracts), never an engine.

## Layout and ownership

```
spec/            rules.yaml, schema/, fixtures/, contracts/        (WP1, WP2, WP3)
js/              npm workspaces: packages/{spec,eslint-plugin,codemod,cli}  (WP4)
go/              go.mod, internal/spec, conformance, analyzer stub (WP5)
java/            README.md only in M0                              (WP6)
docs/adr/        ADRs                                              (WP3)
.github/ Makefile .gitignore .editorconfig CODEOWNERS dependabot  (WP6)
LICENSE NOTICE README.md CONTRIBUTING.md                           (WP3)
docs/m0-contract.md                                                (orchestrator; read-only for everyone else)
```

A work package may only create or modify files it owns. Do not touch files
owned by another package, even to fix a typo; report it instead.

## Rules file: `spec/rules.yaml`

```yaml
version: 1
skipCategories:
  detail:           {severity: warning, message: "Detail call; reason/variation metadata has no 1:1 rewrite"}
  bulk:             {severity: warning, message: "Bulk evaluation; migrate manually"}
  dynamic-key:      {severity: warning, message: "Flag key is not a static string"}
  unbound-client:   {severity: warning, message: "OpenFeature client binding not proven in scope"}
  type-mismatch:    {severity: warning, message: "Return/default type differs between SDKs"}
  context-unproven: {severity: warning, message: "Cannot prove LD context -> EvaluationContext conversion"}
  default-type-unproven: {severity: warning, message: "Default value type not proven"}
  receiver-unproven: {severity: warning, message: "LaunchDarkly client expression cannot be removed safely"}
rules:
  - id: bool-variation
    valueType: boolean          # boolean | string | number | integer | object
    risk: low                   # low | medium | high
    keyArg: 0
    defaultArg: 2
    contextArg: 1
    languages:
      js:   {methods: [boolVariation], async: true,
             template: "{{client}}.getBooleanValue({{key}}, {{default}}, {{context}})"}
      go:   {methods: [BoolVariation, BoolVariationCtx], ctxArg: {BoolVariationCtx: 0},
             template: "{{client}}.BooleanValue({{goctx}}, {{key}}, {{default}}, {{evalctx}})",
             requires: [context-unproven]}
      java: {methods: [boolVariation],
             template: "#{any(dev.openfeature.sdk.Client)}.getBooleanValue(#{key}, #{default}, #{context})"}
  - id: bool-variation-detail
    risk: high
    languages:
      js: {methods: [boolVariationDetail], argCount: {min: 3, max: 3}}
      go: {methods: [BoolVariationDetail, BoolVariationDetailCtx], ctxArg: {BoolVariationDetailCtx: 0},
           argCount: {min: 3, max: 3}}
    skip: detail                # report-only; a rule has `skip` XOR per-language `template`
```

- Placeholders are an enum: `client key default context goctx evalctx`.
- `argCount: {min, max}` (inclusive; `max` omitted only for a variadic method) is
  required on every language binding of a report-only (`skip`) rule and forbidden
  on rewriting rules, whose arity comes from `keyArg`/`defaultArg`/`contextArg`.
  It is the number of call arguments the SDK method accepts in its non-Ctx form
  (a JS method with an optional trailing callback has `max` one higher); a Go
  method listed in the binding's `ctxArg` takes one more, the leading
  `context.Context`. A call whose argument count is outside the range (shifted
  for `ctxArg` methods), or that has a spread argument, is not a recognized SDK
  call: no diagnostic, exactly like a rewriting rule with the wrong arity. See
  the M0.10 amendment at the end of this file.
- Schemas: `spec/schema/rules.schema.json` and `spec/schema/fixture.schema.json`
  (JSON Schema draft 2020-12).
- `rules.yaml` must cover every method of the LaunchDarkly Node server SDK and
  go-server-sdk v7 listed by flaglint (Variation/Detail/Ctx/bulk). Value-type
  mismatches (Go `IntVariation` -> int64, `JSONVariation` -> any) use
  `skip: type-mismatch`.

## Fixtures: `spec/fixtures/<rule-id>/<case-id>/`

```
case.yaml
js/input.ts        js/output.ts           (output omitted when nothing is rewritten)
go/input.go        go/output.go.golden
java/Before.java   java/After.java        (M3; absent means not applicable)
```

`case.yaml`:

```yaml
id: static-key-double-quote
rule: bool-variation
tags: [quote-double]            # see mandatory tags below
description: one sentence
expect:
  js: {diagnostics: [{line: 3, col: 18, ruleId: bool-variation}], output: true}
  go: {diagnostics: [{line: 9, col: 12, ruleId: bool-variation, skip: context-unproven}], output: false}
```

- `diagnostics[].line/col` are 1-based. `skip` is a key of `skipCategories`
  and means "reported, not rewritten". `output: true` means the language
  directory contains the expected rewritten file.
- A missing language directory/`expect` entry means "not applicable".
- Mandatory shape tags every rewriting rule must cover at least once:
  `quote-single`, `quote-double`, `typed-decl`, `multi-declarator`,
  `shadowed-client`, `dynamic-key`, `aliased-import`.

## Planner contract (all languages)

One function per language takes a detected call site and returns a result:
`{kind: "rewrite", edit}` or `{kind: "skip", category, ruleId}`. The scanner,
ESLint rule, codemod and analyzer all call it; none re-implement detection.
In M0 only the types and a stub implementation exist.

## Codegen

Each language generates a typed table from `spec/rules.yaml`. Generated files
are committed and CI fails on any `git diff` after regenerating.

YAML is parsed in one place only (the JS loader, ADR 011). It validates the
spec and emits `spec/generated/spec.json` (rules plus every case as JSON);
Go and Java read that file and contain no YAML code.

- `spec/generated/spec.json` via `npm run gen -w @fldlint/spec` (run from `js/`).

- Go: `go/internal/spec/rules_gen.go` via `go run ./internal/spec/gen` (run from `go/`), reading `spec.json`.
- JS: `js/packages/spec/src/rules.gen.ts` via `npm run gen -w @fldlint/spec` (run from `js/`).

## Make targets (the ONLY entry points CI calls; owned by WP6)

Exception: CI runs `golangci-lint` through `golangci/golangci-lint-action` pinned to
the same version as local `make lint`; every other CI step calls a Make target.

`make spec-check` (schema-validate rules.yaml + every case.yaml, run both
codegens, fail on drift, fixture tag-coverage check), `make spec-gen`,
`make js-test`, `make go-test`, `make lint`, `make test` (all).
WP4 and WP5 must make `npm test` (in `js/`) and `go test ./...` (in `go/`) work
standalone; WP6's targets wrap them. WP4 exposes `npm run spec:validate` (ajv
over rules.yaml and all case.yaml); `make spec-check` calls it.

## Conformance harness behavior in M0

No real detection exists yet. Every fixture case is discovered and counted, and
must be reported as pending (skipped, not failed) per language until that
language's engine lands. The harness must be real: it must load cases,
validate them against the schema, and fail on a malformed case.

## Exit codes (output of the CLIs, documented by WP3)

SUPERSEDED by M0.3 (idiomatic per ecosystem): exit codes, flags and severity
behaviour are per ecosystem, not shared. See spec/contracts/exit-codes.md. Still
true everywhere: results to stdout, diagnostics to stderr, line format
`file:line:col  rule-id  message`, JSON and SARIF formatters, and no `v2`
labelling anywhere.

## Fingerprint

A clean new format (not flaglint's), designed and documented by WP3 in
`spec/contracts/fingerprint.md`. Must be deterministic, path-normalized
(`/`, no leading `./`), independent of language, and stable under unrelated
edits to the file.

## Approved dependencies

- JS: `eslint` (9.x), `@typescript-eslint/parser`, `@typescript-eslint/utils`,
  `ajv` (+`ajv-formats` if needed), `yaml`, `vitest`, `typescript`.
- Go: `golang.org/x/tools` (no YAML library: Go reads `spec/generated/spec.json`, ADR 011). Go tests use stdlib `testing`
  plus `testing/synctest` where timing matters; `testify` is NOT approved.
- Anything else: stop and ask.

## Go test conventions (mandatory for all Go tests)

Table-driven tests; `t.Parallel()` in tests and subtests; blackbox tests in
`package foo_test` unless internals are needed (then `package foo`, file named
`*_internal_test.go`); one test function per exported function; use
`t.Context()` not `context.Background()`; use `testing/synctest` for timing.
Go version: use the toolchain installed locally; set `go.mod` to the lowest
version that works.

## Attribution

fldlint may port targeted algorithms from MIT-licensed flaglint/flaglint-js and
flaglint/flaglint-go. Every ported file keeps an SPDX header and a
`Derived from flaglint-<x> <path> @<sha>` comment. `NOTICE` (WP3) lists the
upstream repos and SHAs. Do not copy whole modules.

## Working rules for every work package

- Work only in your assigned git worktree on your assigned branch.
- Commit with `git commit -s` using conventional-commit messages and end the
  message with the line: `Co-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>`
- Do not push, open PRs, or touch other branches. The orchestrator merges.
- Never commit secrets. Do not edit `vendor/`. Do not add unapproved deps.
- Run your own verification (tests/lint) before finishing and report the
  commands and results honestly, including failures and anything skipped.

## M0.1 amendments (post-review; these override anything above that conflicts)

Decided after the first integration review. Authors working on the fix round
must follow these.

### Toolchain
- SUPERSEDED by M0.6 (Node/TypeScript/@types/node lines): Node `>=22.12`; CI matrix `[22, 24]`; `@types/node ^22`.
- `vitest ^5.1.1` (approved) still stands.
- Node 20 is dropped (end of life).

### Context policy (both languages)
A rewrite that changes the evaluation-context argument is only allowed when
the LaunchDarkly context is a simple single-kind literal. Otherwise the call is
reported as `skip: context-unproven`. So JS rules also carry
`requires: [context-unproven]`, same as Go.
- JS: rewrite only when the context argument is an object literal whose only
  properties are `key` (any expression) and optionally `kind: "user"`; emit
  `{ targetingKey: <key expr> }`. Any other context expression (identifier,
  spread, extra attributes, other kinds, multi-kind) is skipped.
- Go: rewrite only for `ldcontext.New(<expr>)`; emit
  `openfeature.NewEvaluationContext(<expr>, nil)`. Anything else is skipped.
- The JS `complex-context` fixture therefore becomes a skip, like Go's.

### Placeholder semantics (document in spec/contracts/placeholders.md)
- `{{client}}`: identifier of the proven OpenFeature client binding in scope.
- `{{key}}`, `{{default}}`: source text of those arguments.
- `{{context}}` (JS) / `{{evalctx}}` (Go): the converted context per the policy above.
- `{{goctx}}`: for `*Ctx` variants, the source text of argument 0. For plain
  variants, the enclosing function's `context.Context` parameter name if there
  is exactly one, else `context.TODO()` (add `"context"` to imports if absent).
  If inserting `context.TODO()` and the identifier `context` is shadowed in
  scope at the call, skip with `context-unproven`.

### Compilable output
Rewrites must leave code that compiles. Go: remove an import only if the file
no longer references it (e.g. `ldcontext` after its only use is rewritten); a
rewrite must not leave an unused local variable, so Go fixtures keep the LD
client referenced elsewhere (e.g. `defer ldClient.Close()`). TypeScript
tolerates unused locals only by default (it is an error under
`--noUnusedLocals`, TS6133; see the M0.5 amendment), so JS outputs may keep the
now-unused client; state this difference in the contracts.

### Fixture coverage
- The seven mandatory shape tags apply to the reference rule `bool-variation`
  only (detection shapes are shared engine behaviour, not per-method).
- Every other rewriting rule needs at least one rewrite case per language that
  has a template, in a directory named for the rule. (M0.1 originally also
  required a skip case; M0.2 dropped that, and M0.2b limits M0 coverage to js
  and go.)
- Add `*Ctx` Go cases, including a `context`-named-parameter case, and a
  `migrationVariation` skip case.
- JS fixtures import `@launchdarkly/node-server-sdk` (not the legacy
  `launchdarkly-node-server-sdk`, whose typings lack `boolVariation`).
- `spec/rules.yaml`: add a `migration-variation` rule (`skip: type-mismatch`)
  for JS `migrationVariation` and Go `MigrationVariation`/`MigrationVariationCtx`.
  Drop JS `allFlags` and `isFeatureEnabled` only if verified absent from the
  current LD Node SDK typings; otherwise keep them and say where they exist.

### Validation (superseded by ADR 011: the JS loader is the only validator)
The JS loader must: reject unknown keys, enforce enums/patterns/required fields,
integer `line`/`col`, `output` boolean, non-null language entries; reject a
case whose `rule` or any `diagnostics[].ruleId` is not in `rules.yaml`; reject
`ctxArg` for a method not in `methods`; reject the same method appearing in two
rules for one language; reject a case that promises `expect.<lang>` without the
language input file, or `output: true` without the output file (and vice versa).
JS exposes `npm run spec:tags` (fails, naming rule and missing tag, when the
coverage rules above are not met); the Makefile `fixture-tags` target calls it.

### Output contract
Reconcile `--quiet` with severities: `--quiet` suppresses findings below the
configured failing threshold only in output and never changes the exit code;
define a message for rewritable findings (add a `message` field to rewriting
rules in rules.yaml, with placeholders limited to `{{key}}`).

### CI
CodeQL and dependency-review run only when the repo is public
(`github.event.repository.private == false`). Pin the latest golangci-lint v2.x
(same `gh api repos/golangci/golangci-lint/releases/latest` lookup for everyone)
and give `go/` a `.golangci.yml`. Use `BASE...HEAD` for path filters and
`git status --porcelain` for drift checks.

## M0.2 amendments (second review round; override anything above that conflicts)

### Fixture discovery and semantics (enforced by the JS loader)
- Every directory under `spec/fixtures/<rule>/<case>/` must contain `case.yaml`
  (not `case.yml`); any other directory depth, or a directory without
  `case.yaml`, is an error. Case ids are unique across the whole spec.
- A case's `rule` must exist; every `diagnostics[].ruleId` must equal the case's
  `rule`; `diagnostics[].skip`, when present, must equal that rule's own `skip`,
  and a rule with `skip` requires every diagnostic to carry it; a rewriting rule's
  diagnostics carry no `skip` unless the language has no template for it (then the
  language must not appear in `expect` at all).
- `skip` on a diagnostic implies `output: false`; `output: true` requires at
  least one diagnostic, and the output file must differ from the input file.
- `expect.<lang>` is only allowed when the rule binds that language
  (`languages.<lang>` exists).

### Coverage (`spec:tags`)
- `bool-variation` covers the seven shape tags (unchanged).
- Every rewriting rule (no `skip`) needs at least one rewrite case (`output: true`,
  >=1 diagnostic) for EACH language that has a template. The earlier claim of
  "and one skip case" is dropped everywhere.

### Positions
`line`/`col` are 1-based; `col` counts UTF-16 code units from the start of the
line, a tab counts as one column (SARIF's default `columnKind`). Go
implementations must convert from byte offsets. Add a non-ASCII fixture where a
multi-byte character precedes the call on the same line.

### Fix-mode exit code
A run that applies fixes uses the same exit-code rules as a check run, evaluated
on what REMAINS after fixing (like ESLint `--fix`): any remaining non-baselined
finding exits per the ecosystem rules (JS: errors, or warnings over
`--max-warnings`, which defaults to unlimited, exit 1); everything fixed exits 0.
Baselined findings are excluded from `summary.warnings`/`errors` counts and
reported in `summary.baselined`; add an `info` counter.

### Rule messages
Messages are shared across languages, so they must not name a language API
(no `getBooleanValue`/`BooleanValue`); use neutral wording such as
"Migrate boolean flag {{key}} to OpenFeature".

### CI gating
CodeQL and dependency-review are gated by the repository variable
`vars.GHAS_ENABLED == 'true'` (not by repository privacy, which is absent from
`schedule` events). Document setting it when the repo goes public. In the CodeQL
job, `actions/setup-go` runs BEFORE `github/codeql-action/init`.

### Loaders
- An explicit `-spec` (Go) / `--spec-root` (JS) that is missing or invalid is a
  hard error, never a silent fallback to the stub. A root that cannot be
  resolved (missing, or lacking the files the tool needs: `rules.yaml` and the
  schemas in JS, `generated/spec.json` in Go) is a usage error and exits 2 in
  both languages. A root that resolves but holds an invalid spec is a
  validation or load failure and exits 1. The stub fallback only applies when
  no spec root is given at all.
- YAML scalar typing is pinned by the "fldlint YAML subset" in
  [validation-parity.md](../spec/contracts/validation-parity.md#fldlint-yaml-subset).

### M0.2a correction (supersedes the M0.2 diagnostic/skip bullets above)

There are two kinds of skip. Do not conflate them:
- **Rule-level skip** (`skip:` on the rule in rules.yaml: `detail`, `bulk`,
  `type-mismatch`): the call shape is never rewritten. Every diagnostic for that
  rule MUST carry `skip` equal to the rule's `skip`; `output` is false.
- **Call-site skip** (only on rewriting rules, i.e. rules WITHOUT `skip`): a call
  that the rule would normally rewrite but that is left alone because of how it
  is written or where it sits. Allowed categories: `dynamic-key`,
  `unbound-client`, `context-unproven`, `default-type-unproven` (amendment
  M0.4), `receiver-unproven` (amendment M0.5). A diagnostic on a rewriting rule either
  carries no `skip` (it is rewritten; `output: true` for that language) or
  carries one of those five call-site categories (`output: false` for that
  language), or carries `noFix: comment` with no `skip` (`output: false`): the
  call is rewritable but a comment inside it has no home, so it is reported
  with no fix (placeholders.md, issue #31). `noFix` is rejected with
  `output: true`, together with `skip`, and on a report-only rule.

Consequences: a rewriting rule's skip fixtures (`complex-context`, `dynamic-key`,
`shadowed-client`, `goctx-shadowed-context`) assert their `skip` category again
with `output: false`; any other `skip` value on a rewriting rule is an error;
`ruleId` still equals the case's `rule`. A case may mix languages (e.g. one
rewrites, the other skips) only if each language's `expect` is internally
consistent. Coverage for a rewriting rule counts only cases with `output: true`
and no `skip`.

### M0.2b correction (coverage languages)
Update (#11): `java` is now in the coverage languages (`COVERAGE_LANGUAGES` in
`js/packages/spec/src/tags.ts`), so a rewriting rule with a `java` template needs
a Java rewrite case like any other language. The paragraph below is the M0
history and no longer holds for `java`. Only the JS `spec:tags` check enforces
coverage (the JS loader is the only validator, ADR 011), so there is no Go list
to change.

In M0 the fixture languages were `js` and `go` only. `java` templates in
rules.yaml were unverified and Java fixtures were due in M3, so rewrite-coverage
(`spec:tags`) required a rewrite case only for `js` and `go`, never `java`. A `java` entry in `expect` is still
allowed by the schema but is not required or checked beyond file presence.

## M0.3 amendments (idiomatic per ecosystem; override anything above that conflicts)

Decided by the maintainer: each language's tool must be as idiomatic as possible
for its own ecosystem, and nothing should catch a developer off guard. Process
behaviour follows the ecosystem, not a cross-language contract.

### What is shared across languages (the contract)
Rule ids and `rules.yaml`, message text, positions (1-based line, UTF-16 column,
tab = 1), the fingerprint, the baseline and SARIF shapes, and the fixtures.
Anything a CI system aggregates across languages stays shared.

### What is per ecosystem (NOT shared)
Exit codes, flags, severity configuration, config file format, fix workflow and
help text. Do not copy one ecosystem's conventions into another.

- **JS/TS (ESLint plugin and CLI):** follow ESLint exactly.
  - Exit `0` when there are no errors and warnings do not exceed `--max-warnings`;
    `1` when there are errors or warnings exceed `--max-warnings`; `2` for
    config, usage or internal errors. `130` is not specified by ESLint: do not
    document it as part of the contract.
  - `--max-warnings` defaults to `-1` (unlimited), exactly like ESLint. The
    prior default of 0 is withdrawn.
  - Severity is per rule via ESLint configuration (`off`/`warn`/`error`,
    flat config, ESLint 9 or 10). The preset `recommended` sets every fldlint rule to
    `warn`; a team gates CI with `error` severity or `--max-warnings 0`.
  - `--quiet` is ESLint's: report errors only; it does not change the exit code.
  - `--fix`, `--fix-dry-run`, `-f/--format` (including json and sarif),
    `--no-inline-config`, and inline `// eslint-disable-next-line fldlint/<rule>`
    suppression work as in ESLint. Prefer ESLint's own suppression mechanisms
    over inventing new ones. fldlint's own baseline file is only for the
    standalone CLI; record in a follow-up issue whether ESLint's bulk
    suppressions should replace it for the plugin.
  - The codemod follows `npx codemod` conventions (verify at M1).
- **Go (go/analysis analyzer, `fldlint`, `fldlint-fix`):** follow the Go
  analyzer ecosystem. Verify the real behaviour of `singlechecker` and
  `unitchecker` binaries empirically (exit code when diagnostics are reported,
  `-fix`, `-json`, `-c`, `-flags`, vet-tool use via `go vet -vettool`) and
  document what you observe. No `--max-warnings` or severity in the Go tools:
  analyzer diagnostics are all equal, and golangci-lint or the user decides
  what fails. SARIF/baseline are optional extras, not default behaviour.
- **Java (OpenRewrite, M3):** follow the Maven/Gradle rewrite plugin
  conventions; unverified, do not specify details now.

### Consequences for existing docs
- ADR 004 ("exit codes follow ESLint") is narrowed to the JS tools; add ADR 008
  "Idiomatic per ecosystem" recording this decision. Pre-release in-place
  amendment is allowed (note "Amended 2026-11").
- exit-codes.md, output-format.md, sarif.md, baseline.md, README.md,
  CONTRIBUTING.md and validation-parity.md must say which parts are shared and
  which are per ecosystem, and must drop any claim that all tools share exit
  codes, flags or `--max-warnings 0`.

## M0.4 amendment: `default-type-unproven` call-site skip

Owner decision. A new call-site skip category, `default-type-unproven`
(severity warning, message "Default value type not proven"), sits alongside
`dynamic-key`, `unbound-client` and `context-unproven`. It means the rule
matched, but the default-value argument is an expression whose type cannot be
proven to match the rule's `valueType` (for example a variable of unknown type),
so no rewrite is made. It is distinct from the rule-level `type-mismatch`, which
is used when the default is provably the wrong type or the rule itself has a
type mismatch between SDKs. Like the other call-site skips it is allowed only
on rewriting rules, requires `output: false`, and is enumerated in
`spec/rules.yaml`, both schemas, and the JS and Go validators. Fixture:
`spec/fixtures/bool-variation/default-type-unproven`.

## M0.5 amendment: `receiver-unproven` call-site skip and planner step order

Owner decision. A new call-site skip category, `receiver-unproven` (severity
warning, message "LaunchDarkly client expression cannot be removed safely"),
becomes the fifth call-site category (M0.2a: `dynamic-key`, `context-unproven`,
`default-type-unproven`, `unbound-client`, `receiver-unproven`). It is allowed
only on rewriting rules, requires `output: false`, and is enumerated in
`spec/rules.yaml`, both schemas, and the JS and Go validators.

The planner step order is shared by every language and first match wins:
rule-level skip, `dynamic-key`, `context-unproven`, `default-type-unproven`,
`unbound-client`, `receiver-unproven`, else rewrite. A call is
`receiver-unproven` when its receiver is not pure, or when rewriting it would
strand a local variable (every rewritable call on that local is then skipped,
never a subset). A default is proven by its static type (Go) or its literal kind (JS/TS);
a default that is not proven, including a literal of the wrong kind, is
`default-type-unproven`; rule-level `type-mismatch` stays only for
rule-level mismatches. Rationale and details: ADR 010. The static-key and step
order definitions are in `spec/contracts/placeholders.md`.

Other points settled here:
- The M0.1 claim that TypeScript tolerates unused locals is true only by
  default. Under `--noUnusedLocals` (TS6133) an unused client local is a compile
  error. JS emits `receiver-unproven` only for impure receivers (it detects only
  identifier receivers today) and keeps the now-unused local.
- The legacy `launchdarkly-node-server-sdk` package is report-only in JS: it is
  detected but never rewritten.

Fixtures: `stranded-local-client`, `stranded-two-calls`, `impure-receiver`,
`field-receiver`, `skip-order-default-before-unbound`, `ldcontext-shared-import`
under `spec/fixtures/bool-variation`.

## M0.6 amendment: toolchain policy (supersedes the M0.1 Toolchain lines for Node, TypeScript and `@types/node`)

Owner decisions, 2026-11-22.

- Node: support the latest Node LTS, always. As of 2026-11-22 Node 26
  "Lithium" is LTS (since 2026-10-28); 24 "Krypton" and 22 "Jod" are in
  maintenance (22 ends 2027-04-30). CI runs the JS test matrix on every
  supported LTS line: `[22, 24, 26]` (`js-test`). `lint` and `spec-check` run
  on a single Node, the latest LTS (26). `engines.node` stays `>=22.13` until
  Node 22 reaches end of life.
- `@types/node` tracks the latest LTS (`^26`). To guard the only real risk
  (code using APIs newer than the floor), CI job `js-types-floor` runs on Node
  22.13.0 itself, installs `@types/node@22.13.0` (the only 22.13-era typings
  release; `^22` would resolve to 22.20.x and accept later APIs such as
  `zstdCompressSync`, @since 22.15) with `npm install --no-save` over the
  locked tree, and runs `npm run typecheck`.
- TypeScript: track the newest TypeScript that typescript-eslint supports.
  `@typescript-eslint/parser@8.73.0` (typescript-eslint latest) peers
  `typescript >=4.8.4 <6.1.0`, so we pin `typescript ~6.0.3` (latest 6.0.x).
  TS 7.x is the native Go port: `require('typescript')` exposes no
  programmatic compiler API, so typescript-eslint cannot support it yet (tsc
  7.0.2 does build and test this repo cleanly). The non-required CI canary
  `typescript-next` installs `typescript@latest` (7.x) and runs typecheck and
  build only. When typescript-eslint supports TS 7, adopt it, drop the
  Dependabot ignore, and retire the canary.
- Dependabot: npm ignores `typescript` major updates (pending the above) and
  `@types/node` non-LTS (odd) majors; dev-dependency minor/patch updates are
  grouped.
- Required checks: `js-test (26)` is to be added to the repo ruleset;
  `js-types-floor` may be added; `typescript-next` must never be required.

## M0.7 amendment: `task` (go-task) replaces `make`

Owner decision, 2026-11-22. The Makefile is deleted; `Taskfile.yml`
(https://taskfile.dev) is the only entry point. Locally `task check` runs all
linting, tests and static analysis, and CI runs the same `task check`, so local
and CI are identical. The "Make targets" section above and ADR text are frozen
history; read every `make X` there as the `task Y` below. go-task is a
developer tool, not a project dependency. CI installs it with
`arduino/setup-task` (go-task pinned to 3.54.0); golangci-lint v2.15.0 runs via `go run` in both places
(the `golangci-lint-action` exception no longer applies).

| Was | Now |
|-----|-----|
| `make help` | `task --list` (also the default task) |
| `make spec-check` | `task spec:check` |
| `make spec-gen` | `task spec:gen` |
| `make fixture-tags` | `task spec:tags` (`ALLOW_EMPTY=1`) |
| `make js-test` | `task js:test` |
| `make go-test` | `task go:test` |
| `make lint` | `task lint` (`js:lint`, `go:lint`) |
| `make lint-js` / `make lint-go` | `task js:lint` / `task go:lint` |
| `make test` | `task test` |
| (new) | `task check` (everything), `task js:types-floor`, `task js:ts-next` |

CI: the path-filter job is removed so required checks always report. One job
`check` runs `task check` on the Node matrix `[22, 24, 26]`; required checks
are `check (22)`, `check (24)`, `check (26)` (and `dco`). `typescript-next`
runs `task js:ts-next` and is never required. This supersedes the job names
(`js-test`, `lint`, `spec-check`, `go-test`, `js-types-floor`) in M0.6.

## M0.8 amendment: approved dependencies list

Owner decisions (dependencies approved during M0 to M3 planning; this keeps the
contract and `CONTRIBUTING.md` consistent, and `CONTRIBUTING.md` carries the
same list). It replaces the "Approved dependencies" section above, which stays
as frozen history. Anything not listed: stop and ask.

- JS (shipped): `eslint` 10.x (peer range 9.39.5 or 10), `@typescript-eslint/parser`,
  `@typescript-eslint/utils`, `@typescript-eslint/visitor-keys`, `ajv`
  (+ `ajv-formats`), `yaml`.
- JS (test/build time only): `@types/node` (latest LTS, `^26`; CI also
  typechecks against 22.13.0, M0.6), `typescript` ~6.0, `vitest`,
  `fast-check`, and `esbuild` (only as a build-time devDependency of
  `@fldlint/codemod`). Linting our own JS/TS (issue #42): `eslint` 10.x,
  `@eslint/js` and `typescript-eslint` (same version as
  `@typescript-eslint/parser`), devDependencies of `js/` only.
- Go (shipped): `golang.org/x/tools` (`gopkg.in/yaml.v3` removed by ADR 011). `testify` stays not
  approved.
- Go (build time only): `github.com/golangci/plugin-module-register`, only in
  the golangci-lint module plugin (issue #18); never imported by the analyzer.
- Go real-SDK compile check (test time only): `launchdarkly/go-server-sdk/v7`
  v7.23.0 and `open-feature/go-sdk` v1.20.0, only in the separate module
  `go/compilecheck`.
- Java (test/build time only; ADR 009, issue #9): Maven via the script-only Maven Wrapper
  (3.9.16, pinned `distributionSha256Sum`), JDK 21 to build, `maven.compiler.release=8`.
  OpenRewrite 8.90.4: `rewrite-java` (provided), `rewrite-test` and `rewrite-java-21`
  (test), `rewrite-templating`; `rewrite-maven-plugin` 6.46.1 (consumer side, not in
  the scaffold); JUnit Jupiter 5.14.4, `slf4j-simple` 1.7.36;
  `com.launchdarkly:launchdarkly-java-server-sdk` 7.18.1 and `dev.openfeature:sdk`
  1.23.0 (test, real SDK jars for fixture type attribution); `jackson-databind`
  2.21.6 (provided scope, so recipes can compile against it; tests use it to read `spec/generated/spec.json`; the version `rewrite-java` 8.90.4
  already resolves; no Gson, no YAML library). Maven plugins: `maven-compiler-plugin`
  3.16.0, `maven-surefire-plugin` 3.6.1, `maven-jar-plugin` 3.5.1 (plus Maven's
  default lifecycle plugins). Formatter and analyzer (ADR 012, issue #44):
  `spotless-maven-plugin` 3.12.0 with google-java-format 2.0.0, and Error Prone
  `error_prone_core` 2.53.0 (annotation processor path of the `lint` profile only).
- Real-SDK compile-check modules for Go, JS and Java: test time only, kept in
  their own modules, never shipped.

## M0.9 amendment: fingerprint keys for report-only rules; ill-formed keys

Owner decisions (issue #40), from review of #27. They amend the fingerprint
contract (`spec/contracts/fingerprint.md`), which carries the normative text.

1. **Report-only rules have a key.** Every per-flag rule in `spec/rules.yaml`
   (every rule except the bulk `all-flags-state`) now has `keyArg: 0`, including the report-only ones (`variation`, the
   `*-variation-detail` rules, `migration-variation`, `int-variation`,
   `go-json-variation`). Both engines extract argument 0 as the static key
   exactly as for rewriting rules (a string literal, or in JS an
   expression-free template literal, is static; anything else is dynamic).
   `all-flags-state` stays keyless. Before this, a report-only finding had no
   key, so its identity was its position in the file: deleting one call gave its
   fingerprint to the next, and a baseline entry could suppress a different
   flag. Only `keyArg` is added; `defaultArg` and `contextArg` for report-only
   rules remain out of scope (arity is covered by `argCount`, M0.10 below).
   The rules schema already allowed `keyArg` on skip rules;
   the Go loader still requires all three positions only for rewriting rules.
2. **A key that is not well formed is not static.** A key with an unpaired
   surrogate (JS `!key.isWellFormed()`) or invalid UTF-8 (Go `!utf8.ValidString`)
   is treated like a dynamic key: `kind` `-`, no key. Before, `'a\uD800'` and
   `'a\uD801'` both hashed via U+FFFD and collided. Engines never throw on it.
   Only the fingerprint input changes; the rewrite planner is unaffected.
   `path` is not subject to this rule.

New vectors: report-only rows in `fingerprint-vectors.json`, and
`fingerprint-illformed-vectors.json` (keys given as UTF-16 code units and as
UTF-8 hex). The Go engine gains `go/internal/fingerprint`, which passes the
same vectors as the JS `fingerprint()`.

## M0.10 amendment: argument count (`argCount`) for report-only rules

Issue #37. Report-only rules had only `keyArg`, so a call such as
`ld.variation("k")` or a forked `IntVariationDetail("k", ctx)` was reported
although it is not the SDK method. Each language binding of a report-only rule
now carries `argCount: {min, max}`.

- Schema (`spec/schema/rules.schema.json`): required on every binding of a rule
  with `skip`, forbidden on rewriting rules; `min` and `max` are integers >= 1;
  `max` is omitted only for a variadic method (Go `AllFlagsState`).
- Semantic checks (JS loader): `min <= max`, `min > keyArg` when the rule has a
  `keyArg` (the key must be present), `min >= 1`.
- Meaning: the accepted number of call arguments for the non-Ctx form. A Go
  method named in that binding's `ctxArg` accepts `min + 1` to `max + 1`.
- Enforcement (JS and Go engines, identical): a call outside the range is an
  unrecognized call, with no diagnostic. A spread argument (`...xs` in JS,
  `xs...` in Go) is unrecognized for every rule, except that Go accepts a spread
  into a variadic report-only method (no `max`) when the arguments before it
  reach `min` (the spread may be empty). In Go the check reads the call
  site (`len(call.Args)`, a single multi-value argument counts as its values), so a
  forked signature is not a finding; a wrong count in the user's own Go code
  does not type-check, so shared Go fixtures can only pin correct counts and
  the wrong-count behaviour is covered by the analyzer's `fork` tests.
  Go `AllFlagsState(ctx, opts...)` is still reported as `bulk`; JS
  `allFlagsState(ctx, ...opts)` stays unrecognized because the count may exceed `max`.
- Java: the generated table carries it (`Binding.getArgCountMin/Max`) and the
  detector enforces it through `Planner.recognizesArgCount` (a count outside the
  range is an unrecognized call, no finding); a rewriting binding must carry
  every positional argument its template reads. No report-only rule has a Java
  binding yet (#11), so the report-only range is covered by unit tests only.
- Values (verified): JS `@launchdarkly/js-server-sdk-common` 2.26.8
  `LDClient.d.ts`: typed variation and detail methods and `migrationVariation`
  3..3; `variation` and `variationDetail` 3..4 (optional callback);
  `allFlagsState` 1..3 (context, options?, callback?). Go go-server-sdk v7.23.0
  `ldclient.go`: every variation/detail/migration method 3, its `*Ctx` form 4;
  `AllFlagsState(context, options ...flagstate.Option)` 1 or more.
