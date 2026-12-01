# ADR 013: JS follows relative imports to prove a client

Date: 2026-12
Status: Accepted

## Context

The JS engine proved a LaunchDarkly client only from declarations in the file being
analyzed. A client created in one file and used in another (`import { ldClient } from
"./clients"`) produced no finding at all, while Go and Java rewrite the equivalent
because they have type information. ADR 008 allows outcomes to differ per ecosystem; ADR
010 fixes the step order, which a skipped call must still follow.

## Decision

1. **Follow relative imports only.** When the receiver of an LD call is an identifier
   imported through a relative specifier (`./`, `../`, `.`, `..`), core resolves that
   module, proves the exported binding is a client with the same proof as an in-file
   client (a never-reassigned `const`/`let` initialized by the SDK's `init`), and then
   treats the call exactly like an in-file client: the ADR 010 step order applies
   unchanged, with no new skip category. Anything else about the call (OpenFeature
   binding, key, default, context) is still proven in the importing file.
2. **Export forms:** `export const x = ...`, `export { x }`, `export { x as y }`,
   `export default x` (and `export { x as default }`), `export { x } from "./m"`,
   `export { default as y } from "./m"`, `import { x } from "./m"; export { x }`, and
   `export * from "./m"` when it is the module's only `export *` and no local export
   shadows the name. Not followed: `export * as ns`, several `export *` in one module
   (ambiguity is not tracked), CommonJS `module.exports`, destructured or `var`
   exports, type-only imports and exports.
3. **Resolution is explicit and small:** the exact file, a TypeScript-style `./x.js`
   mapped to `./x.ts`/`.tsx` (only when the importing file is itself TypeScript; a JavaScript importer gets `./x.js` as Node loads it) (`.jsx` to `.tsx`, `.mjs` to `.mts`, `.cjs` to `.cts`), the
   specifier plus `.ts .tsx .mts .cts .js .jsx .mjs .cjs`, or a directory's `index.*`.
   No `tsconfig` paths, no package names (`@scope/pkg` imports stay unproven, which is
   the previous behaviour), no `node_modules` lookup.
4. **Failure is safe.** A module that cannot be read, resolved or parsed, is not valid
   UTF-8 ([invalid-utf8](../../spec/contracts/invalid-utf8.md)), is part of a re-export
   cycle, or is more than 8 re-exports deep proves nothing, so the call is not
   detected (no rewrite, no report), as before.
5. **Core stays pure.** Core exposes `exportedClients(path, host, cache)` and
   `clientImportsFor`, taking a `ModuleHost` (`resolve`, `read`); `detect` and
   `analyze` take an optional import resolver or host. Without one nothing imported is
   proven. A Node host (`nodeModuleHost`) is the only code that touches the file
   system. Results are cached per absolute path and revalidated against the bytes and
   resolutions they were computed from on every use, so a long-lived host (an editor)
   never sees a stale proof.
6. **ESLint and `--cache`.** ESLint keys a cached result on the linted file's content
   only, so a change to an imported module does not invalidate the importer's cached
   result. This cannot produce a stale fix: ESLint re-lints a cached file that had
   messages whenever `--fix` is on, so every fix is computed from the module as it is
   now. What can be stale is a report (a cached warning that would no longer be
   reported, or a finding not yet reported because the importer was cached clean) until
   the importer changes. That is accepted and documented; run without `--cache` (or
   clear it) after changing an imported module when exact reports matter. A pinned test
   covers the fix path. The rule reads imported modules from disk, so an unsaved editor
   buffer of an imported module is not seen.
7. **Codemod follows too.** The Codemod JSSG runtime allows a transform to read other
   files (verified with `codemod@1.18.7`, under `jssg run` and `workflow run`, without
   `--allow-fs`), so the codemod passes the file's absolute path and the same host to
   core and rewrites the same calls as the ESLint fixer. It has no cache problem: it
   is a one-shot run that reads current files.

## Consequences

- The `mixed` end-to-end scenario now rewrites `local.ts` (relative import) like Go and
  Java do. `beta.ts` (package import) is still not reported; JS reports no skip for it,
  which stays a documented ecosystem difference (ADR 008).
- Three rules of the importer's proof are unchanged on purpose: a conflicting local
  binding, a shadowing parameter or a type-only import never proves a client.
- Answers are memoized per analysis of a file, so each imported module is resolved and
  read once per file lint (a read and byte comparison to revalidate the cache), not once
  per call site, and not reparsed while unchanged.
- Code blocks extracted by a processor (such as Markdown) follow no imports: they have
  no file of their own to resolve from.
