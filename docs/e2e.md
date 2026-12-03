# End-to-end scenarios

`spec/fixtures` holds small single-file cases that every engine runs through its
own harness ([ADR 007](adr/007-shape-tag-coverage-reference-rule-only.md)). That
proves the rules, not the tools. `e2e/` holds small multi-file projects that are
run through the real tools, with the diagnostics, exit codes and rewritten files
compared exactly.

## Layout

```
e2e/
  go/<scenario>/          Go scenarios, run by go/e2e/e2e_test.go
  js/<scenario>/          JS scenarios, run by tools/cmd/e2e (e2e js)
  java/<scenario>/        Java scenarios, run by tools/cmd/e2e (e2e java)
    scenario.json         the steps (commands, required exit codes, checks)
    project/              the project the tools run on (a scenario may reuse another's with "projectFrom")
    expected/             observed output: <step>.txt, <step>.patch, <step>.csv, <name>.tree/
```

Projects reuse files from `spec/fixtures` where they can (the `Before.java`,
`input.go` and `input.ts` of `aliased-import`, `dynamic-key` and
`non-ascii-prefix`), so an expectation stays traceable to a shared case.

The runners are `go/e2e/e2e_test.go` (Go scenarios) and `tools/cmd/e2e`, a standard-library Go program in the `tools/` module (`tools/internal/e2erun`; JS and Java scenarios, reached through the `e2e:js`, `e2e:java` and `e2e:update` tasks, which build it). A runner copies `project/` to a temp directory, runs the steps in order with the
real tools, and compares. Nothing is written back to `project/`.

## Running

| Task | Does |
|------|------|
| `task e2e:go` | Go scenarios, offline: builds `fldlint`, `fldlint-fix` and `fldlint-sarif`, then runs them, `go vet -vettool`, `go fix -fixtool` and `go build` against the SDK stubs of `go/golangci/testdata/stubs`. Also run by `task go:test`, so `task check` covers it |
| `task e2e:js` | Builds `js/` and runs the ESLint plugin (recommended preset) and the codemod through `npx codemod`. Needs `npm ci` (done by the task) and network for `npx codemod` |
| `task e2e:java` | Installs a local snapshot of the recipes, then runs `rewrite-maven-plugin` on the Java projects. Needs JDK 21 and network or a warm Maven repository. `FLDLINT_SKIP_JAVA=1` skips it |
| `task e2e` | All three |
| `task e2e:update` | Rewrites the expected files from the observed output; review the diff |

`task e2e:js -- --only mixed` and `task e2e:java -- --only edge` run one
scenario. The JS and Java scenarios run in the `e2e` CI job, which is gated by
the changed-paths classifier (`task ci:classify`): a change
under `e2e/js` or `e2e/java` turns on the `js` or `java` flag, one under `e2e/go`
turns on `go`, and any other file under `e2e/`, or a change to the runner itself (`tools/cmd/e2e`, `tools/internal/e2erun`), turns on both `js` and `java`. The `fingerprints` tool and the baseline file are produced by `@fldlint/core` through `node`, so the JS build (`js/packages/core/dist`) must exist, which `task e2e:js` ensures.

## Runners and shared code

The Go scenarios (`go/e2e/e2e_test.go`, in the `go/` module) and the JS and
Java scenarios (`tools/internal/e2erun`, in the `tools/` module) use separate
runners, because the `go/` module cannot import `tools/` without a cross-module
dependency. They duplicate the tree comparison and recording, the
`scenario.json` parsing and step fields, the orphan sweep, and the
`$ cmd / exit / --- stdout / --- stderr` recording with `<tmp>` normalisation.
Two ways to share them later: move the language-independent core into a package
or module both import, or move the Go scenario driver into `tools/` as another
language of the same command (which changes how `task go:test` covers the Go
scenarios, so it is a separate change).

## Scenarios

| Ecosystem | Scenario | Covers |
|-----------|----------|--------|
| Go | `mixed` | Several packages and files; rewrites, skips, a package with no LaunchDarkly usage that stays byte-identical, a client created in one file and used in another, a client from another package; `fldlint` (exit 3), `-json`, `fldlint-sarif` on the real `-json` output (UTF-16 columns, fingerprints), `go vet -vettool`, `go vet -json` into `fldlint-sarif`, `go fix -diff`, `-fix -diff`, `-fix`, `go build` and `go vet` after the fix, the fixer on its own output |
| Go | `mixed-vet-fix`, `mixed-go-fix` | The same rewrite through `go vet -fix` and `go fix`, compiling, idempotent |
| Go | `mixed-fingerprints` | Two runs give identical SARIF; an edit to unrelated lines moves positions but not fingerprints; the shared baseline marks every result `unchanged` |
| Go | `broken-build`, `syntax-error`, `invalid-utf8` | A package that does not compile or parse before the run: the error is reported, the other package is still fixed, the broken file is untouched and the build is no worse |
| Go | `encoding` | BOM, CRLF, a very long line with non-ASCII text before the call. The BOM and CRLF files are reported `[no-fix: encoding]` and left byte-identical (a documented limitation, see below); the long-line file is fixed |
| Go | `symlinks` | A symlinked file in a package and a symlinked directory |
| JS | `mixed` | An npm workspace with TypeScript project references; `eslint` (exit 0), `--max-warnings 0` (exit 1), `--fix-dry-run`, `--fix`, `--fix` again; clients created in another file or package |
| JS | `mixed-codemod` | The same rewrite through `npx codemod`, then again with nothing to change |
| JS | `edge-codemod` | The codemod through `npx codemod` on the `edge` project: the host itself rejects the invalid-UTF-8 file (its read error is recorded) and leaves it untouched, the other files are processed |
| JS | `mixed-fingerprints` | Fingerprints computed with `@fldlint/core` are stable across runs and unrelated edits; the shared baseline |
| JS | `edge` | BOM, CRLF, long line, a syntax error, invalid UTF-8 (skipped, reported, left unchanged; see `spec/contracts/invalid-utf8.md`), a symlinked file and directory |
| Java | `multi-module` | A three-module Maven build; `rewrite:dryRun` (patch and `LaunchDarklyUsage` datatable), `-DfailOnDryRunResults=true` (exit 1), `rewrite:run`, `mvn compile` after the run, the run again, a clean dry run |
| Java | `multi-module-fingerprints` | Datatable fingerprints are stable across runs and unrelated edits |
| Java | `edge` | CRLF and a very long line with non-ASCII text, with a compile after the run |
| Java | `unbuildable` | BOM, invalid UTF-8 and a syntax error in a project that does not compile; the no-fork goals process the parseable files, skip the invalid-UTF-8 file untouched and report the syntax error |

Not covered, with the reason:

- **A TypeScript build of the JS projects** (`tsc -b` over the project
  references): the sources import `@launchdarkly/node-server-sdk` and
  `@openfeature/server-sdk`, which would need a registry install per run. The
  corpus self-test (`task corpus:selftest`) covers fix-then-typecheck with the
  real packages. ESLint and the codemod do not type check, so a type error does
  not change what they do (the syntax-error file covers the parse-failure path).
- **The golangci-lint plugin**: `task go:plugin-smoke` builds a custom
  golangci-lint (network) and checks the plugin end to end; it is not repeated here.
- **Symlinks in the Java projects**: rewrite-maven-plugin (OpenRewrite) finds
  and reads the source files; the fldlint recipes only see the parsed
  sources and never touch paths. A symlink scenario would pin the plugin's file
  discovery, not fldlint's behaviour. The Go and JS tools read paths
  themselves, so their symlink scenarios do test fldlint.

## Known current behaviour (not desired)

Some expected files record what the tools do today even though it is wrong.
Each is tracked in an issue; when one is fixed, run `task e2e:update` and
review the diff.

None at the moment.

### Documented limitation: clients imported by package name (JS)

JS follows only relative imports to prove a client defined in another file
([ADR 013](adr/013-js-relative-import-client-proof.md)). A client imported by
package name (the `@e2e/lib` import in `e2e/js/mixed`'s `beta.ts`) is not
proven, so that call gets no finding; Go and Java resolve it with type
information. Recorded in `e2e/js/mixed/expected/eslint.txt`.

### Documented limitation: files with a BOM or CR get no fix (Go)

The x/tools fix driver behind `fldlint -fix`, `go vet -fix` and `go fix`
gofmts the whole file after applying the edits
([`driverutil.ApplyFixes`](https://github.com/golang/tools/blob/v0.53.0/internal/analysis/driverutil/fix.go)),
which drops a UTF-8 BOM and rewrites every line ending as LF. A fix would then
change lines it did not rewrite, so the Go analyzer reports a finding in such a
file with `[no-fix: encoding]` and offers no fix. JS and Java have no such
step. Recorded in `e2e/go/encoding/expected/`.

## Scenario format

`scenario.json`:

```json
{
  "description": "what the scenario shows",
  "projectFrom": "other-scenario",
  "git": true,
  "steps": [ ... ]
}
```

`projectFrom` reuses another scenario's `project/`. `git` (JS and Java runner)
makes the copy a Git repository with one commit, which `npx codemod` needs.

A step runs a command (`run`), or only edits files, or only writes a baseline.
The fields of a step:

| Field | Meaning |
|-------|---------|
| `name` | Names the expected files (`expected/<name>.txt`) and is what other steps refer to |
| `run` | The command. The first element is a tool: Go runner `fldlint`, `fldlint-fix`, `fldlint-sarif` or `go` (`{fldlint-fix}` expands to the binary path); JS runner `eslint`, `codemod` (extra elements are appended to the workflow command) or `fingerprints` (every finding with its fingerprint; `--baseline {baseline}` adds `new` or `unchanged`); Java runner `mvn` (the Maven wrapper with `-B` and `-Dfldlint.version`) |
| `exit` | The required exit code (default 0). `anyExit` lists several accepted codes. Never rewritten by the update task |
| `edit` | `[{file, prepend}]`, applied to the project before `run` |
| `stdinFrom`, `stdinStream` | Feed an earlier step's stdout (or `stderr`, or `both`) to the command |
| `tree` | Compare the whole project afterwards. `unchanged` means equal to `project/`; a name means `project/` plus the files in `expected/<name>.tree/`; `scenario:name` uses another scenario's tree. Every file not listed must equal the original, so files with no LaunchDarkly usage are checked byte for byte. Symlinks are compared by target and never followed |
| `contains` | Substrings the output must contain |
| `noRecord` | Do not record the output (Maven console output, `go fix` output that varies by Go version) |
| `sortLines` | Sort output lines before recording (parallel tools) |
| `scrub` | JS and Java runner: `[[regex, replacement]]` applied to the output (ids, durations); the regexp follows Go (RE2) semantics, not JavaScript's: no lookaround or backreferences, `.` matches `\r` and is rune-based, `\s` and `\w` are ASCII-only, `(?m)` is accepted, and an empty match right after a match is skipped; the replacement understands `$1`, `$&` and `$$` |
| `sameOutputAs`, `sameFingerprintsAs` | Require the output, or the set of fingerprints, to equal an earlier step's |
| `writeBaseline` | Build the shared baseline file from an earlier step's fingerprints, record it, and make it available as `{baseline}` |
| `patch` (Java) | Record this file (`target/rewrite/rewrite.patch`) as `expected/<name>.patch`, minus its `index` lines |
| `capture` (Java) | Record the file matching this path (one `*` segment allowed) as `expected/<name>.csv` |

Recorded output is the command line, the exit code and the streams, with the temp
directory replaced by `<tmp>`. Recorded Java patches have their per-file diffs
sorted and recorded datatables their rows sorted, because the plugin emits them
in filesystem order, which differs between macOS and Linux. `expected/` holds
only files that belong to a step; a stale file fails the run, and the update
task deletes it.

## Adding a scenario

1. Create `e2e/<lang>/<name>/project/`. Start from files in `spec/fixtures`. Make
   it compile (Go: a `go.mod` whose `replace` lines point at `../stubs/...`, as in
   `e2e/go/mixed/project/go.mod`; Java: a POM that configures the rewrite plugin
   like `e2e/java/edge/project/pom.xml`) unless the point is that it does not.
   The `.gitattributes` rule `e2e/** -text` keeps BOM, CRLF and invalid UTF-8
   bytes exact.
2. Write `scenario.json` with the steps and the exit codes you expect.
3. Run `task e2e:update` and read every new file under `expected/`. Expected
   output is whatever the tools did, so check that it is what they should do
   before committing it.
4. Run the scenario without `--update` (`task e2e:go`, `task e2e:js -- --only <name>`)
   to see it pass, and run it again to catch output that varies between runs
   (add `sortLines`, `scrub` or `noRecord`).

When a tool's behaviour changes on purpose, run `task e2e:update` and review the
diff of `e2e/`: it is the record of what changed.
