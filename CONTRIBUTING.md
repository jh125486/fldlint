# Contributing

## Principles

- For each language, use that ecosystem's standard tooling, flags and file
  formats. Do not port another language's conventions
  ([ADR 008](docs/adr/008-idiomatic-per-ecosystem.md)).
- When in doubt, copy what ESLint does (JS/TS), what `go vet` and
  `golang.org/x/tools/go/analysis` do (Go), or what the Maven/Gradle rewrite
  plugin does (Java).
- Only the shared contract (rule ids, messages, positions, fingerprint,
  baseline and SARIF shapes, fixtures) is identical across languages.

## Commits and PRs

- Sign off every commit (Developer Certificate of Origin): `git commit -s`.
- PR titles and commit messages use conventional commits (`feat:`, `fix:`,
  `docs:`, `chore:`, `test:`, ...).
- Do your work on a branch (always a git worktree); open a PR rather than
  pushing to `main`.

## Tasks

Dev tasks run through [go-task](https://taskfile.dev) (`Taskfile.yml`).
Install it once: `brew install go-task`, or `mise use -g go-task`, or
`go install github.com/go-task/task/v3/cmd/task@latest`. CI pins go-task 3.54.0 (bumped deliberately in `.github/workflows/ci.yml`); any recent 3.x works locally. It is a developer
tool, not a project dependency: nothing in `go.mod` or `package.json` uses it.

Locally, `task check` runs `check:shared`, `check:go`, `check:js`, `java:lint` and `java:test` (`java:smoke` is separate). CI does not call `task check` as one job; see "CI" below. The separate non-required `typescript-next` canary runs `task js:ts-next`, which `task check` does not include.

| Task | Does |
|------|------|
| `task` / `task --list` | Lists tasks |
| `task check` | `check:shared`, `check:go`, `check:js`, `java:lint`, `java:test` (the full local gate; CI runs the parts per area, see "CI" below) |
| `task spec:check` | Validates `rules.yaml` and every `case.yaml` (the one YAML loader), runs the codegens including `spec/generated/spec.json`, fails on drift, then runs `spec:tags` |
| `task spec:gen` | Validates the spec and regenerates `spec/generated/spec.json` and the committed JS and Go rule tables |
| `task spec:tags` | Checks mandatory shape-tag coverage (`bool-variation` only) and a rewrite case per rule for each language with a template (`ALLOW_EMPTY=1` tolerates missing fixtures) |
| `task js:test` | Installs and runs JS tests (`npm test` in `js/`) |
| `task js:lint` | Typechecks the JS workspace and runs ESLint (typescript-eslint, type-checked) |
| `task js:test-eslint9` | Runs the eslint-plugin tests against ESLint 9.39.5 (installed with `--no-save`, restored afterwards) |
| `task js:types-floor` | Typechecks against `@types/node` 22.13.0 (installed with `--no-save`, restored afterwards) |
| `task js:ts-next` | Non-required canary: typecheck and build with `typescript@latest` |
| `task go:test` | Go tests with the race detector (`go test -race ./...` in `go/`) |
| `task go:lint` | `golangci-lint` v2.15.0, pinned via `go run` |
| `task tools:test`, `task tools:lint` | Race tests and `golangci-lint` for the repository tooling module `tools/` (standard library only, own `go.mod`, one `tools/cmd/<name>` per program, shared helpers in `tools/internal/`); both run in `task check:go` |
| `task java:test` | `cd java && ./mvnw -B verify`: compiles, runs the unit tests and the conformance harness (every case in `spec/generated/spec.json` is discovered and every case with an `expect.java` runs; the rest are not applicable) |
| `task java:lint` | Checks Java formatting (Spotless, google-java-format) and compiles main and test code with `-Xlint:all -Werror` plus Error Prone (Maven profile `lint`, builds into `java/target-lint`). Fix formatting with `cd java && ./mvnw spotless:apply`; `RulesGen.java` is generated and excluded (ADR 012) |
| `task e2e:go` | Go end-to-end scenarios (`e2e/go`, offline); also run by `task go:test`, so `task check` covers them |
| `task e2e:js`, `task e2e:java`, `task e2e` | JS and Java end-to-end scenarios (network; Java needs JDK 21), run by the `e2e` CI job through the Go runner in `tools/cmd/e2e` (the tasks build it; it needs Go and Node); see [docs/e2e.md](docs/e2e.md) |
| `task e2e:update` | Rewrites the expected files under `e2e/` from the observed tool output; review the diff |
| `task bench` | Benchmarks for all three languages and one JSON report in `tmp/bench/report.json`; also `bench:go`, `bench:js`, `bench:java`, `bench:compare`, `bench:budget` (compare a report with the budgets; needs nothing beyond Go). The orchestration, report merge and comparison are `tools/cmd/bench`; the JS workload is `js/bench/js.mjs`. `task bench:test` runs its unit tests in `task check`; the benchmarks themselves are not part of `task check` and never a PR gate; see [docs/performance.md](docs/performance.md) |
| `task go:fuzz` | Fuzzes every Go `Fuzz` target (discovered from the test files), one `go test -fuzz` run per target per package, `FUZZTIME` each (default 60s). Run on a schedule by `fuzz.yml`, never on a pull request; a failing input lands in `tmp/fuzz/failing` |
| `task corpus`, `task corpus:ci` | Real-repo corpus against `spec/corpus-snapshot.json` (network, JDK 21); `corpus:ci` mirrors the weekly workflow (run, summary, compare); also `corpus:run`, `corpus:summary`, `corpus:compare`, `corpus:test`, `corpus:selftest`. The runner is the Go program `tools/cmd/corpus` (logic and tests in `tools/internal/corpus`), built by the task into `tmp/bin/corpus`. Not part of `task check` except `corpus:test` (in `check:shared`) and the offline `corpus:selftest:go` (in `check:go`); see [scripts/corpus/README.md](scripts/corpus/README.md) |
| `task conformance:matrix` | Runs the JS, Go and Java fixture harnesses in report mode and writes `tmp/conformance/conformance.json` and `summary.md`; `task conformance:gate` (with `FLDLINT_ENGINES=js,go,java`) fails on pending or failing cases. Also `conformance:js`, `:go`, `:java`; expectations come from `spec/generated/spec.json` (needs `jq`); the task fails if a harness exits non-zero or reports nothing. Not part of `task check` |
| `task ci:classify -- origin/main` | Prints the CI scope flags for committed changes between `origin/main` and `HEAD`; substitute the base ref as needed |
| `task ci:classify:test` | Runs the CI change classifier's table tests (also run by `task workflows:test`) |
| `task release:prepare` | Materializes the Release Please candidate locally for a signed commit (needs `FLDLINT_RELEASE_METADATA`); builds `tools/cmd/prepare-release-pr` and runs it under the pinned `release-please`; see [docs/releasing.md](docs/releasing.md). The release-config guard tests (`tools/internal/releasecheck`) run in `task workflows:test` |
| `task workflows:lint` | actionlint v1.7.12 (`go run`) and zizmor 1.33.1 (`uvx`, needs [uv](https://docs.astral.sh/uv/)) on `.github/workflows`; run by the `workflows` CI job, not part of `task check` |
| `task lint` | `js:lint`, `go:lint` and `java:lint` |
| `task test` | `js:test`, `go:test` and `java:test` |

### CI

CI (`.github/workflows/ci.yml`) uses `task ci:classify` to classify the changed paths into go, js, java, shared and workflows flags and runs work per area; a docs-only change skips most of it, and pushes to `main` run everything. The jobs:

- `check` (matrix of Node 22, 24 and 26; which checks are required is set by the repository ruleset, not by this file). The Node 22 leg (the 22.13.0 engines floor) runs `task check:shared` when `shared` is set, `task check:go` when `go` is set and `task check:js` when `js` is set. The Node 24 and 26 legs run `task check:node` when `js` is set. The job sets `FLDLINT_SKIP_JAVA=1` and has no JDK.
- `java` (not required): `task java:lint java:test java:smoke`, gated by the `java` flag.
- `e2e` (not required): `task e2e:js e2e:java`, gated by the `js` or `java` flag.
- `conformance` (not required): `task conformance:matrix conformance:gate`, every language's fixture harness in report mode. The matrix (`pass`, `fail`, `pending`, `n/a` per case and language) goes to the job summary and `tmp/conformance/conformance.json` is uploaded. `n/a` means the case has no `expect.<lang>` in `spec/generated/spec.json`; `pending` means it has one but the harness did not run it. `FLDLINT_ENGINES` lists the languages whose `pending` or `fail` cases fail the job. Gated by the go, js or java flag.
- `golangci-plugin` (not required): `task go:plugin-smoke`, gated by the `go` flag.
- `eslint-9`: `task js:test-eslint9` (ESLint 9 coverage for the plugin's peer range), when `js` is set.
- `workflows`: `task workflows:lint`, when `workflows` is set; whether it is required is an owner decision.
- `typescript-next`: `task js:ts-next`, a non-required canary.
- CodeQL and dependency review are separate workflows (see below), also checked by the ruleset.

### Toolchains

Java needs JDK 21 (`maven.compiler.release=8` targets Java 8 bytecode, ADR 009 D7) and `unzip` on the PATH (the wrapper uses it to unpack the pinned Maven zip; without it `mvnw` falls back to the `.tar.gz` and fails with a `distributionSha256Sum` mismatch error): `java/mvnw` downloads a pinned Maven (script-only wrapper, checksum verified). Run the harness against another spec root with `cd java && ./mvnw verify -Dfldlint.specRoot=<dir>` (the root must contain `generated/spec.json`; an explicit missing root fails). Java never parses YAML; it reads `spec/generated/spec.json` ([ADR 011](docs/adr/011-parse-yaml-once-emit-canonical-json.md)), and `task spec:gen` also regenerates `RulesGen.java`. Requires Node `>=22.13` (CI runs 22, 24 and 26; also typechecks on Node 22.13.0 against `@types/node` 22.13.0) and
the Go version in `go/go.mod`. CodeQL and dependency review run only when the
repository variable `GHAS_ENABLED` is `'true'` (`vars.GHAS_ENABLED == 'true'`);
a maintainer sets it (Settings > Secrets and variables > Actions > Variables).
If you change `spec/rules.yaml`, run
`task spec:gen` and commit the generated files.

### Tasks, not scripts

Scripts are discouraged. Put logic in `Taskfile.yml` tasks; workflows and
contributors call `task ...`, never a script path. A new `.sh`, `.mjs`, `.cjs`
or other loose program needs explicit owner approval, and when one is
unavoidable it must still run only through a task and keep its tests. A program
that is too large for a task is written in Go under `tools/` (standard library
only) and reached through a task.

## Dependabot auto-merge

`.github/workflows/dependabot-auto-merge.yml` runs on Dependabot pull requests
only (author and event actor must both be `dependabot[bot]`) and requests squash
auto-merge when every updated dependency is a patch or minor bump. It does
nothing for major bumps, for updates whose type cannot be determined, or for any
non-Dependabot PR; those go to the owner.

Before requesting auto-merge it checks that every commit on the PR is authored
by Dependabot and has a verified signature (`task -t .github/Taskfile.verify.yml verify-commits`;
`dependabot/fetch-metadata` only looks at the first commit). For GitHub Actions
bumps it also checks (`task -t .github/Taskfile.verify.yml verify-pins`) that each changed
`uses: owner/repo@<sha> # vX.Y.Z` line pins the full commit SHA that the
upstream tag points at. If a later run finds the PR ineligible or a check fails,
the workflow disables auto-merge again. The privileged job runs both checks
with `task -t .github/Taskfile.verify.yml verify-commits` and `... verify-pins`
(inline `-t`, since that Taskfile holds only those two tasks), and checks out
only that file and `.github/scripts` from the PR's base commit, never the PR
head. Task comes from `arduino/setup-task`, pinned as in `ci.yml` and given no
token, and the installed binary is checked against a recorded sha256 before any
step that uses the token. `task workflows:test` runs both tasks against stdin
fixtures and guards that structure. Any event on a Dependabot PR sent by
someone other than Dependabot (a person or agent pushing a commit, or editing
the PR) disarms auto-merge through a second job, so a human edit to a Dependabot
branch needs a normal manual merge.

The workflow only requests the merge; it does not wait for anything itself. The
repository ruleset is the gate: squash only, required checks, resolved review
threads and an up-to-date branch. `gh pr merge --auto` merges immediately when
the PR is already mergeable, so a re-run or a reopened PR can merge right away,
even if checks that are not required are failing. Dependabot PRs get no review
bot pass, so required checks are the only automated gate.

Merges made through this workflow are armed with `GITHUB_TOKEN`, and events
caused by `GITHUB_TOKEN` do not start workflows, so post-merge push workflows
(`ci.yml`, `codeql.yml`) do not run for an auto-merged bump; this was observed
on the first auto-merged bump. That is acceptable for three reasons: the ruleset
requires the branch to be up to date, so the merged tree is the tree the PR
checks tested; CodeQL also runs on a weekly schedule; and the next push to
`main` runs everything.

Accepted risk: `pull_request` runs the workflow from the PR's merge commit, so a
Dependabot PR that bumps a `uses:` line inside `dependabot-auto-merge.yml` runs
the bumped action in the privileged job before `verify-pins` checks it. What
protects against that: the job runs only for Dependabot as event sender
(matched by numeric id), `verify-commits` requires every commit to be a
verified Dependabot commit, and the ruleset gates the merge. `arduino/setup-task`
is now a third action Dependabot can bump inside that job (with
`actions/checkout` and `dependabot/fetch-metadata`).
`verify-pins` also cannot catch a compromised upstream tag: the bumped pin would
match that tag.

Bumping Task in `dependabot-auto-merge.yml`: change `version:` of the setup-task
step and the sha256 in the "Verify the Task binary" step together. Download
`task_linux_amd64.tar.gz` and `task_checksums.txt` from the release, check the
tarball's sha256 against `task_checksums.txt`, extract it, and put the sha256 of
the extracted `task` binary (`sha256sum task`) in the step, with the version in
the comment beside it. The other workflows install Task for jobs without write
permissions and do not need the check.

## Dependencies

Only approved dependencies may be used. `docs/m0-contract.md` (M0.8) carries
the same list.

- JS (shipped): `eslint` 10.x (peer range 9.39.5 or 10), `@typescript-eslint/parser`,
  `@typescript-eslint/utils`, `@typescript-eslint/visitor-keys`, `ajv`
  (+ `ajv-formats`), `yaml`.
- JS (test/build time only): `@types/node` ^26 (latest LTS; CI also typechecks
  against 22.13.0), `typescript` ~6.0 (newest line supported by
  typescript-eslint), `vitest` ^5.1.1,
  `fast-check` and `esbuild` (approved by the owner; `esbuild` only as a
  build-time devDependency of `@fldlint/codemod`). For linting our own JS/TS
  (issue #42): `eslint` 10.x, `@eslint/js` and `typescript-eslint` (pinned to
  the same version as `@typescript-eslint/parser`), devDependencies of `js/`.
- Go (shipped): `golang.org/x/tools`. Go reads the generated `spec.json`, so
  there is no YAML dependency. `testify` is not approved.
- Java (test/build time only; ADR 009): Maven via the script-only Maven Wrapper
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
- Go (build time only): `github.com/golangci/plugin-module-register`, only in
  the golangci-lint module plugin (issue #18).
- Real-SDK compile-check modules for Go, JS and Java (test/build time only;
  never shipped).

Anything else: ask first, in an issue or on the PR, before adding it.

## Go test conventions

- Table-driven tests, with `t.Parallel()` in tests and subtests.
- Blackbox tests in `package foo_test`; use `package foo` in a file named
  `*_internal_test.go` only when internals are needed.
- One test function per exported function.
- Use `t.Context()`, not `context.Background()`.
- Use `testing/synctest` for anything timing-related.
- Stdlib `testing` only.

## Porting from flaglint

Port targeted algorithms only. Keep an SPDX header and a
`Derived from flaglint-<x> <path> @<sha>` comment, and update `NOTICE`
([ADR 005](docs/adr/005-attribution-and-porting-policy.md)).

## Spec changes

Rules, schemas, fixtures and contracts are the source of truth. Change the
spec first, then the engines. ADRs are immutable once accepted; supersede them
with a new one, which also sets the old one's status line (the pre-release
amendments noted in the ADR index are the one exception).

- YAML is parsed and validated in one place, the JS loader; it emits
  `spec/generated/spec.json`, which Go (and later Java) read. Add a negative
  test to the JS suite with any new check; YAML-subset (syntax and scalar)
  probes go in `spec/probes/yaml/` and are asserted by the JS suite. Never edit
  `spec.json` by hand; edit the YAML and run `task spec:gen`
  ([validation-parity.md](spec/contracts/validation-parity.md),
  [ADR 011](docs/adr/011-parse-yaml-once-emit-canonical-json.md)).
- Shape tags are mandatory for `bool-variation` only; every rewriting rule
  needs at least one rewrite case for each language that has a template (js,
  go and java; `task spec:tags` enforces it, the Java lift is #11)
  ([ADR 007](docs/adr/007-shape-tag-coverage-reference-rule-only.md)).
- Positions are 1-based, with `col` in UTF-16 code units
  ([output-format.md](spec/contracts/output-format.md#positions)).
- Rewrites that change the context argument must follow
  [placeholders.md](spec/contracts/placeholders.md).
- JS fixtures import `@launchdarkly/node-server-sdk`, not the legacy
  `launchdarkly-node-server-sdk`.
