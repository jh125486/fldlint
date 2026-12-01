# Files that are not valid UTF-8

Status: JS/TS and Java implemented; Go is the reference behaviour.

A source file that is not valid UTF-8 is never modified by fldlint. Every
fldlint tool skips it, leaves it byte for byte unchanged and reports it. (Other
tools are out of scope: another ESLint rule's `--fix`, such as `no-extra-semi`,
can still write U+FFFD over the bad byte when it fixes the same file.) This is a **file-level**
diagnostic. It is not a call-site skip category (`skipCategories` in
`spec/rules.yaml`) and not a step of the planner order
([ADR 010](../../docs/adr/010-planner-step-order-and-receiver-removal.md)):
no call in the file is planned, fixed or reported, because the text the tool
would plan on is not the text on disk.

## What counts as invalid

- Judged on the file's **bytes**, with the standard UTF-8 definition
  (RFC 3629): no overlong forms, no surrogate code points (U+D800 to U+DFFF),
  nothing above U+10FFFF, no truncated or stray continuation bytes.
- A leading UTF-8 BOM (`EF BB BF`) is **valid**. A BOM-prefixed valid file is
  analyzed and fixed as before; the check does not strip or reject the BOM.
- U+FFFD written as its own valid bytes (`EF BF BD`) is valid, and where the
  tool can read the file's bytes (Go; ESLint; Java when the path resolves) it
  is analyzed and fixed. A tool that cannot check the bytes (the JS codemod,
  which only receives text; Java when the path does not resolve) skips such a
  file, see below.
- Other encodings (UTF-16, Latin-1, ...) are invalid by this rule; there is no
  charset detection or fallback.

## Why decoders hide it

ESLint and OpenRewrite decode the file before a rule or recipe sees it, and
decode invalid bytes to U+FFFD. Writing that text back is the lossy rewrite
this contract forbids. A tool that only sees decoded text therefore uses this
procedure:

1. If the decoded text contains no U+FFFD, the bytes were valid.
2. Otherwise read the file's bytes and validate them as above. Valid: carry on
   as normal. Invalid: report and skip.
3. If the bytes cannot be read (no file at that name, an in-memory source, an
   unresolvable path, or a file whose bytes do not decode to the text the tool
   was given), the text cannot be verified: skip the file and report that it
   could not be verified. This errs on the side of never modifying a file.
   A mismatch is always skipped, with one exception: ESLint's own later fix
   passes of the same file within one run, whose text is derived from text that
   did match. Text that a processor extracts from a file (code blocks in
   `.md`, `.vue`) never equals the physical file, so a block containing a
   literal U+FFFD is reported as unverified and not fixed.

OpenRewrite adds a second case: when no charset is configured (no
`project.build.sourceEncoding`) it decodes a file that is not valid UTF-8 as
Windows-1252, so the text has no U+FFFD at all. A Java recipe therefore also
checks the bytes whenever the file's charset is not UTF-8.

## The diagnostic

Text: `File is not valid UTF-8; not analyzed, left unchanged [file: invalid-utf8]`.
Where a tool could not read the bytes (step 3) it says `File could not be
verified as valid UTF-8; ...` instead, with the same `[file: invalid-utf8]` suffix.
It names the file and has no call position (ESLint needs one, so the plugin
reports line 1, column 1). It is not part of the `json` finding list, has no
fingerprint and is not baselined. No other fldlint message is reported for the
file.

## Per ecosystem (ADR 008)

| Ecosystem | How it is reported | Severity and exit code |
|-----------|--------------------|------------------------|
| Go (`go/analysis`; reference) | The Go toolchain refuses the file: a package load error on stderr (`bad.go:19:23: invalid UTF-8 encoding`), and the whole package containing it is not analyzed (`analysis skipped due to errors in package`; with `-json` an `error` entry for the package). Other packages are analyzed and fixed. The file is never rewritten. The toolchain's text is used, not the text above. | A load error: exit `1`, also under `-fix`, as for any package that does not load ([exit-codes.md](exit-codes.md)). |
| JS/TS ESLint plugin | One ESLint message from **each** enabled fldlint rule for the file (about a dozen with `recommended`), `messageId` `invalid-utf8`, no fix. Reporting from every rule means turning one rule off, or an inline `eslint-disable` of one rule, cannot hide the file. | Each message has its own rule's configured severity, like any other message: `warn` in `recommended` (exit `0` unless `--max-warnings` is exceeded; `--max-warnings 0` therefore fails on any such file), `error` fails the run. See [exit-codes.md](exit-codes.md). |
| JS/TS codemod | Through the real host (`npx codemod`) the transform never sees the file: the host fails to read it (`Failed to read file: stream did not contain valid UTF-8`), prints that error, leaves the file untouched and still processes the other files; the run still exits `0` (recorded by the `edge-codemod` end-to-end scenario). The transform keeps a backstop for hosts that hand it decoded text: text containing U+FFFD is returned unchanged with one stdout line `file  invalid-utf8  <text>`, in the shape of its `parse-error` line. | The host's read error is not a fldlint diagnostic and does not change the run status. |
| Java (OpenRewrite) | Every recipe skips the file and logs a warning naming it, once per file per run (the verdict is decided on the first sight of the file, before any recipe edits it, and reused by later recipes and cycles); `FindLaunchDarklyUsage` also adds a row to the `File diagnostics` data table. The warning goes through `java.util.logging`, not Maven's logger, so `-q` does not hide it. | Rewrite plugin conventions: a warning; the goal still succeeds and the file is absent from the patch. |

## A module that is only read (JS/TS)

The JS/TS ESLint plugin and codemod read other files to prove a client imported through
a relative specifier ([ADR 013](../../docs/adr/013-js-relative-import-client-proof.md)).
Such a module is only read, never analyzed for findings or modified, so it gets no
diagnostic from the file that imports it. If its bytes are not valid UTF-8 (judged as
above, a BOM is valid) it proves nothing: the importer's call is not detected, exactly
as for a client the tool could not prove. The module gets its own `invalid-utf8`
diagnostic when it is linted or processed itself.
