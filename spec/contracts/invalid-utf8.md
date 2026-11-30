# Files that are not valid UTF-8

Status: JS/TS and Java implemented; Go is the reference behaviour.

A source file that is not valid UTF-8 is never modified. Every tool skips it,
leaves it byte for byte unchanged and reports it. This is a **file-level**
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
- U+FFFD written as its own valid bytes (`EF BF BD`) is valid. A file that
  contains it is analyzed and fixed.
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
3. If the bytes cannot be read (stdin, an in-memory source, an unlocatable
   path), the text cannot be verified: treat the file as invalid. This only
   affects a text that contains U+FFFD, so it errs on the side of never
   modifying a file.

## The diagnostic

Text: `File is not valid UTF-8; not analyzed, left unchanged [file: invalid-utf8]`.
It names the file and has no call position (ESLint needs one, so the plugin
reports line 1, column 1). It is not part of the `json` finding list, has no
fingerprint and is not baselined. No other fldlint message is reported for the
file.

## Per ecosystem (ADR 008)

| Ecosystem | How it is reported | Severity and exit code |
|-----------|--------------------|------------------------|
| Go (`go/analysis`; reference) | The Go toolchain refuses the file: a package load error on stderr (`bad.go:19:23: invalid UTF-8 encoding`), and the whole package containing it is not analyzed (`analysis skipped due to errors in package`; with `-json` an `error` entry for the package). Other packages are analyzed and fixed. The file is never rewritten. The toolchain's text is used, not the text above. | A load error: exit `1`, also under `-fix`, as for any package that does not load ([exit-codes.md](exit-codes.md)). |
| JS/TS ESLint plugin | One ESLint message per file, from the first enabled fldlint rule that runs for the file (ESLint attributes it to that rule id), `messageId` `invalid-utf8`, no fix. | The configured severity of that rule, like any other message: `warn` in `recommended` (exit `0` unless `--max-warnings` is exceeded), `error` fails the run. |
| JS/TS codemod | One line on stdout, `file  invalid-utf8  <text>`, in the shape of its `parse-error` line. The file is left untouched. The codemod receives decoded text, so it applies step 3 whenever the text contains U+FFFD. | The codemod's run status is not changed by it. |
| Java (OpenRewrite) | Every recipe skips the file and logs a warning naming it (once per run); `FindLaunchDarklyUsage` also adds a row to the `File diagnostics` data table. | Rewrite plugin conventions: a warning; the goal still succeeds and the file is absent from the patch. |
