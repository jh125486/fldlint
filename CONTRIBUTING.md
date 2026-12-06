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

Locally, `task check` runs `check:shared`, `check:go`, `js:lint`, `js:test`, `check:js` and `check:java` (`java:lint`, `java:test`; `java:smoke` is separate). CI does not call `task check` as one job; see "CI" below. The separate non-required `typescript-next` canary runs `task js:ts-next`, which `task check` does not include.

| Task | Does |
|------|------|
| `task` / `task --list` | Lists tasks |
| `task check` | `check:shared`, `check:go`, `js:lint`, `js:test`, `check:js`, `check:java` (`java:lint`, `java:test`) (the full local gate; CI runs the parts per area, see "CI" below) |
| `task check:shared`, `task check:go`, `task check:js`, `task check:node`, `task check:java` | The parts CI runs as separate jobs: language-independent checks; Go lint and tests; the JS checks that do not depend on the Node version (`js:types-floor`); JS lint, tests and parity (run on every Node version); Java lint and tests |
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
| `task go:compilecheck` | Lints, vets and tests the separate module `go/compilecheck`, which builds every Go fixture input and golden against the real LaunchDarkly and OpenFeature SDKs (needs network; not part of `task check`; CI runs it in the `go-compilecheck` job) |
| `task pgo:update`, `task pgo:check`, `task pgo:verify`, `task pgo:bench` (optional) | Regenerate Go command profiles from offline end-to-end workloads, verify they are used in builds, run e2e and conformance with them, and optionally benchmark without and with them (`pgo:bench`, not part of releases); see [docs/releasing.md](docs/releasing.md#go-profile-guided-optimization) |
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
| `task release:prepare`, `task release:pgo` | Materialize the Release Please candidate locally for a signed commit (needs `FLDLINT_RELEASE_METADATA`) and refresh profiles for a Go release. Retry the profile step for an already materialized candidate with `task release:pgo`; see [docs/releasing.md](docs/releasing.md) |
| `task verifiers:build` | Builds the Dependabot auto-merge verifiers (`tools/cmd/verify-pr-commits`, `tools/cmd/verify-action-pins`) into `tmp/bin`, reproducibly and offline; the `build-verifier` job runs it from the PR's base commit (see "Dependabot auto-merge") |
| `task dependabot:rebase-next` | Comments `@dependabot rebase` on the oldest open Dependabot PR that has auto-merge armed and is BEHIND `main` (needs `gh` and `GH_TOKEN`; `DRY_RUN=1` only prints which PR it would comment on); run by `dependabot-rebase.yml` |
| `task workflows:test` | The change classifier tests, the npm release tool tests and lint, the release-config guards and the Dependabot auto-merge guards (the verifiers' tests and the strict structure test of `dependabot-auto-merge.yml`); also run by `task check:shared` |
| `task workflows:lint` | actionlint v1.7.12 (`go run`) and zizmor 1.33.1 (`uvx`, needs [uv](https://docs.astral.sh/uv/)) on `.github/workflows`; run by the `workflows` CI job, not part of `task check` |
| `task lint` | `js:lint`, `go:lint` and `java:lint` |
| `task test` | `js:test`, `go:test` and `java:test` |

### CI

CI (`.github/workflows/ci.yml`) uses `task ci:classify` to classify the changed paths into go, js, java, shared and workflows flags and runs work per area; a docs-only change skips most of it, and pushes to `main` run everything. The jobs:

- `shared`: `task check:shared` (spec:check, workflows:test, corpus and bench tool tests, parity) when `shared` is set (any non-docs change), on Node 22.13.0 with Go.
- `go`: `task check:go` (Go lint and race tests, the golangci plugin and tools modules, the Go corpus self-test) when `go` is set. Go only, no Node setup.
- `js`: `task check:js`, the JS checks that do not depend on the Node runtime version (today `js:types-floor`), once on Node 22.13.0, when `js` is set.
- `check` (matrix of Node 22, 24 and 26; 22 is the 22.13.0 engines floor). Every leg runs `task check:node` (JS typecheck and ESLint, JS tests, parity) when `js` is set.
- `shared`, `go`, `js` and `check` run as parallel jobs, set `FLDLINT_SKIP_JAVA=1` and have no JDK. Each always reports under its own name: a step that does not apply is skipped and the job succeeds, and if the classifier (`changes`) fails they fail instead of skipping. Which of them are required checks is set by the repository ruleset, not by this file. `shared` and `go` each use a setup-go cache key of their own, so the `go` job keeps its golangci-lint and race build cache.
- `java` (not required): `task check:java java:smoke` (`check:java` is `java:lint` then `java:test`), gated by the `java` flag.
- `java-jdk` (not required): a matrix over JDK 8, 11, 17, 25 and 26 (JDK 21 is the `java` job's smoke run). Each leg builds the recipes on JDK 21 and runs `task java:smoke` with `FLDLINT_SMOKE_JAVA_HOME` set to the leg's JDK, gated by the `java` flag.
- `e2e` (not required): `task e2e:js e2e:java`, gated by the `js` or `java` flag.
- `conformance` (not required): `task conformance:matrix conformance:gate`, every language's fixture harness in report mode. The matrix (`pass`, `fail`, `pending`, `n/a` per case and language) goes to the job summary and `tmp/conformance/conformance.json` is uploaded. `n/a` means the case has no `expect.<lang>` in `spec/generated/spec.json`; `pending` means it has one but the harness did not run it. `FLDLINT_ENGINES` lists the languages whose `pending` or `fail` cases fail the job. Gated by the go, js or java flag.
- `golangci-plugin` (not required): `task go:plugin-smoke`, gated by the `go` flag.
- `go-compilecheck` (not required): `task go:compilecheck`, gated by the `go` flag.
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
only) and reached through a task. The one exception is the privileged job of
`dependabot-auto-merge.yml`, which runs the verifier binaries it downloaded by
path (below), so that it needs neither Task nor Go.

## Dependabot auto-merge

`.github/workflows/dependabot-auto-merge.yml` runs on Dependabot pull requests
only (author and event actor must both be `dependabot[bot]`) and requests squash
auto-merge when every updated dependency is a patch or minor bump. It does
nothing for major bumps, for updates whose type cannot be determined, or for any
non-Dependabot PR; those go to the owner.

Before requesting auto-merge it checks that every commit on the PR is authored
by Dependabot and has a verified signature (`verify-pr-commits`;
`dependabot/fetch-metadata` only looks at the first commit). For GitHub Actions
bumps it also checks (`verify-action-pins`) that each changed
`uses: owner/repo@<sha> # vX.Y.Z` line pins the full commit SHA that the
upstream tag points at. If a later run finds the PR ineligible or a check fails,
the workflow disables auto-merge again. Any event on a Dependabot PR sent by
someone other than Dependabot (a person or agent pushing a commit, or editing
the PR) disarms auto-merge through a third job, so a human edit to a Dependabot
branch needs a normal manual merge.

Both verifiers are Go programs in the `tools/` module (`tools/cmd/verify-pr-commits`
and `tools/cmd/verify-action-pins`, logic and tests in `tools/internal/dependabot`;
standard library only). They are built and run by two jobs, so the job that holds
the write token never builds or installs anything:

- `build-verifier` has `permissions: contents: read`, no secret and no write-scoped
  token. The read-only job token reaches only `actions/checkout`, implicitly
  (`setup-task`, `upload-artifact` and `download-artifact` get no token at the
  pinned versions, and `setup-go` is not used). It checks out only `tools/` and
  the root `Taskfile.yml` from the pull request's base commit (never the PR head,
  sparse checkout, `persist-credentials: false`), installs Task
  (`arduino/setup-task`, pinned as in `ci.yml`) and checks the binary against a
  recorded sha256, installs Go from go.dev (the archive is checked against the
  sha256 go.dev publishes, then extracted and put first on the PATH), runs
  `task verifiers:build`, and publishes the sha256 of each binary as a job output
  (`commits-sha256`, `pins-sha256`), a channel apart from the artifact that
  carries the binaries (`actions/upload-artifact`, pinned as in `release-npm.yml`).
  Both checks sit right before the build, after every third-party step.
- `auto-merge` (`needs: build-verifier`, `contents: write` and
  `pull-requests: write`) first lists the PR's changed files and marks the run
  ineligible when `.github/workflows/dependabot-auto-merge.yml` is among them or
  the listing fails (see the accepted risk below); only an untouched workflow gets
  `dependabot/fetch-metadata`, the artifact download and the verifiers. It
  downloads the artifact (`actions/download-artifact`, same pin), recomputes the
  sha256 of each binary and compares it with the job outputs before anything
  runs; a mismatch, a missing or malformed hash or a build job that did not
  succeed fails the job closed (the `failure()` step then disarms any earlier
  auto-merge). Only then does it run the binaries, by path, from the stdin
  pipelines `gh api .../pulls/<n>/commits --paginate --slurp | verify-pr-commits`
  and `gh pr diff <url> | verify-action-pins`, and finally
  `gh pr merge --auto --squash --match-head-commit`. It installs neither Task nor
  Go and checks nothing out. Running a downloaded binary by path is the single
  owner-accepted exception to "workflows call `task` only".

The verifiers print one `::error::` annotation per problem and exit 1; text from
the PR or the API reaches those messages, so it is encoded as GitHub requires for
workflow command data (`%` as `%25`, CR as `%0D`, LF as `%0A`) and cannot start a
second workflow command. Their error wording is their own; what they accept and
reject, and their exit codes, are those of the Node programs they replaced, or stricter
(a line with a no-break space or other non-ASCII space around `uses:` does not
parse and fails closed).

`task workflows:test` runs the verifiers' tests and `tools/internal/automerge`,
a strict whitelist guard for the workflow: a small reader accepts only the YAML
shapes the file uses (no flow style, anchors, merge keys, tags, tabs), and the
file, once comments are removed and the action SHAs, Task and Go versions and
their recorded hashes are replaced by placeholders, must equal the expected text
line for line. That pins the trigger, `permissions: {}`, `concurrency`, both
jobs' headers, permissions and conditions, every step's name, keys, `if` and
`run`, and the `disarm` job. It also checks that the hash comparison comes before
the verifier steps and the merge step, that the file-list step comes first, that both toolchain checks come right before the build, that the build job mentions no token, that
its permissions are exactly `contents: read`, and that the pins of `checkout`,
`setup-task`, `upload-artifact` and `download-artifact` equal the ones
in `ci.yml` and `release-npm.yml` (Dependabot bumps them together), with the Task
and Go versions tied to each other and to `tools/go.mod` (not to the hash values). Edit the
expected text (`tools/internal/automerge/expected.go`) together with any
deliberate change to the workflow.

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

Accepted risks:

- Toolchain integrity. The build job's output is trusted by the privileged job,
  so a compromised toolchain would yield a malicious verifier. `arduino/setup-task`
  downloads the Task binary at run time from a mutable release, so the job checks
  the installed binary against a recorded sha256. Go is not installed with
  `actions/setup-go` (it checks no hash of the toolchain it downloads and reads a
  version manifest from a mutable branch of `actions/go-versions`); the job
  downloads the official archive from go.dev and checks it against the sha256
  that go.dev publishes. What stays trusted: go.dev and its TLS, the runner
  image's `curl`, `tar`, `sha256sum` and shell, the pinned actions, and the
  recorded hashes in the workflow. The build uses `GOTOOLCHAIN=local`,
  `GOWORK=off`, `GOENV=off`, `GOFLAGS=-mod=readonly`, no module downloads (the
  module has no dependencies) and `-trimpath -buildvcs=false`.
- Merge-ref workflow. `pull_request` runs the workflow file from the PR's merge
  commit, and the whitelist test runs in CI beside it, so it does not protect that
  run. A Dependabot PR that bumps an action used in
  `dependabot-auto-merge.yml` would run the NEW action code (in the build job with
  the read token, in the privileged job with the write token) before
  `verify-action-pins` checks it. The first step of the `auto-merge` job therefore
  lists the PR's files (`gh api repos/<repo>/pulls/<n>/files --paginate`, token
  through `env`) and, when that list names `.github/workflows/dependabot-auto-merge.yml`
  (as a path or a rename source) or cannot be read, marks the run ineligible: the
  metadata action, the download and the verifiers are skipped and the existing
  disarm step runs. Dependabot only edits `uses:` lines, so such a PR cannot
  change this step. A bump of `actions/checkout`, `arduino/setup-task`,
  `actions/upload-artifact`, `actions/download-artifact` or
  `dependabot/fetch-metadata` therefore needs a manual merge. The build job still
  runs on such a PR, with `contents: read` only, and nothing it produces is
  trusted. Other protections: the jobs run only for Dependabot as event sender
  (matched by numeric id), `verify-pr-commits` requires every commit to be a
  verified Dependabot commit, the whitelist test fails the PR's CI when the
  workflow deviates from the expected text, and the ruleset gates the merge.
- Compromised upstream tag. `verify-action-pins` cannot catch a compromised
  upstream tag: the bumped pin would match that tag.

When bumping Task, update `version:` on the setup-task steps in `ci.yml`,
`dependabot-auto-merge.yml`, and `release-npm.yml`. Update the version comment
and binary hash in the Dependabot "Verify the Task binary" step and
`.github/actions/verify-task/action.yml` together. The workflow tests compare
the hashes and versions.
Download `task_linux_amd64.tar.gz` and `task_checksums.txt` from the release,
check the tarball's sha256 against `task_checksums.txt`, extract it, and put the
sha256 of the extracted `task` binary (`sha256sum task`) in both checks. They
verify the binary before it runs any task.

Bumping Go (the `go` directive of `tools/go.mod`, which has no Dependabot entry,
so it changes only by hand): change the version in `tools/go.mod` and, in the
"Install Go from go.dev" step, the version in the comment, the version in the URL
and the sha256 together. Take the sha256 from go.dev's published list
(`https://go.dev/dl/?mode=json&include=all`, the entry for
`go<version>.linux-amd64.tar.gz`), and check it by downloading the archive and
running `sha256sum` on it. The structure test ties the three versions to each
other and to `tools/go.mod` but cannot know the hash: a wrong hash only shows up
as a red `build-verifier` job on the next Dependabot PR, after which auto-merge
silently stops arming, so run the step's commands once (or compare the hash by
hand) before merging a Go bump.

## Dependabot rebase

The ruleset requires branches to be up to date and there is no merge queue, so
when one Dependabot PR merges, the other Dependabot PRs with auto-merge armed go
BEHIND and wait, because Dependabot only rebases on conflicts.
`.github/workflows/dependabot-rebase.yml` calls `task dependabot:rebase-next`,
which posts one `@dependabot rebase` comment on the oldest open PR that is
authored by Dependabot, has auto-merge armed, has merge state `BEHIND` and has
no pending request. One PR per run, so the PRs are rebased and merged one after
another. If none qualifies it exits quietly. Right after a push the merge state
can still be `UNKNOWN`, so the task retries for about a minute before deciding.

A request is pending when an `@dependabot rebase` comment is newer than the PR's
last commit. Such a PR is skipped with a `::warning::` line in the run log and
the next BEHIND PR gets the comment instead, so one ignored request does not
block the others. An ignored request is not retried until a new commit lands on
that PR. If the warning keeps appearing for a PR, Dependabot is not acting on the
comment: rebase that PR by hand (comment `@dependabot rebase` as a maintainer) or
close and let Dependabot recreate it. If a `gh` call fails, the task fails
instead of commenting.

The job runs only on `main` (`github.ref == 'refs/heads/main'`), so a
`workflow_dispatch` aimed at another branch cannot run that branch's Taskfile
with the write token.

The task never touches non-Dependabot PRs, checks out no PR code, and its token
has `contents: read` and `pull-requests: write` only. Test the selection locally
with `DRY_RUN=1 task dependabot:rebase-next` (needs `gh` auth).

The workflow runs on a 15 minute schedule, on pushes to `main` and on
`workflow_dispatch`. The schedule exists because merges made by the Dependabot
auto-merge workflow are armed with `GITHUB_TOKEN`, and events caused by
`GITHUB_TOKEN` do not start workflows, so such a merge produces no push run (seen
on auto-merged bumps); only human merges do. Without the schedule the chain would
stall after an auto-merge.

Open uncertainty: it is not yet known whether Dependabot honors the command when
it is posted by `github-actions[bot]` with `GITHUB_TOKEN` (Dependabot may ignore
bot comments). After merging this workflow, run it once with `workflow_dispatch`
while a Dependabot PR is BEHIND and check that Dependabot rebases it. If it
ignores the comment, the fallback is a personal access token or GitHub App token
for the comment (an owner decision), or commenting `@dependabot rebase` by hand
as a maintainer.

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
- Go real-SDK compile check (test time only; never shipped), only in the separate
  module `go/compilecheck`: `github.com/launchdarkly/go-server-sdk/v7` v7.23.0 and
  `github.com/open-feature/go-sdk` v1.20.0 with their transitive requirements, and
  `github.com/launchdarkly/go-sdk-common/v3` (a requirement of the first, imported
  for `ldcontext`); `go/go.mod` stays free of them.
- Real-SDK compile-check modules for JS and Java (test/build time only; never
  shipped).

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
