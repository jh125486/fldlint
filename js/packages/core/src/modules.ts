// SPDX-License-Identifier: MIT
// Cross-file client proof (ADR 013): which exports of a module are LaunchDarkly
// clients, proven with the same in-file proof the detector uses. Pure: all file
// system access goes through a ModuleHost, and every failure means "not proven".
import { type ClientImports, type ClientKind, isRelativeSpecifier, type ModuleExports, moduleExports } from "./detect.js";
import { parseSource } from "./parse.js";
import { isValidUtf8 } from "./utf8.js";

/** File access for the proof. Paths are whatever `resolve` returns (absolute paths for a real host). */
export interface ModuleHost {
  /** The module a relative specifier names, from the importing file, or undefined when it does not resolve. */
  resolve(specifier: string, fromFile: string): string | undefined;
  /** The module's bytes, or undefined when it cannot be read. */
  read(path: string): Uint8Array | undefined;
}

interface Entry {
  clients: Map<string, ClientKind>;
  /** Every file read and every specifier resolved to compute `clients`, to detect that it went stale. */
  reads: Map<string, Uint8Array | undefined>;
  resolved: { specifier: string; from: string; to: string | undefined }[];
}

/** Results per module path. Entries revalidate themselves against the host on every use. */
export type ModuleCache = Map<string, Entry>;

/** Longest chain of modules followed through re-exports; a longer chain is not provable. */
export const MAX_REEXPORT_DEPTH = 8;

function same(a: Uint8Array | undefined, b: Uint8Array | undefined): boolean {
  if (a === b) return true;
  if (a === undefined || b === undefined || a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

const isFresh = (e: Entry, host: ModuleHost): boolean =>
  [...e.reads].every(([path, bytes]) => same(host.read(path), bytes)) &&
  e.resolved.every((r) => host.resolve(r.specifier, r.from) === r.to);

/**
 * The exported names of the module at `path` that are provably SDK clients: a
 * never-reassigned `const`/`let` initialized by the SDK's `init` and exported
 * (`export const`, `export { x }`, `export { x as y }`, `export default x`),
 * directly or through relative re-exports (`export { x } from`, `export { x }`
 * of an import, and one `export * from`). A module that is unreadable, not valid
 * UTF-8 (spec/contracts/invalid-utf8.md), unparseable, part of a re-export
 * cycle or deeper than {@link MAX_REEXPORT_DEPTH} contributes nothing.
 */
export function exportedClients(path: string, host: ModuleHost, cache: ModuleCache = new Map()): ReadonlyMap<string, ClientKind> {
  const hit = cache.get(path);
  if (hit && isFresh(hit, host)) return hit.clients;
  const entry: Entry = { clients: new Map(), reads: new Map(), resolved: [] };
  const read = (p: string): Uint8Array | undefined => {
    if (!entry.reads.has(p)) entry.reads.set(p, host.read(p));
    return entry.reads.get(p);
  };
  const resolve = (specifier: string, from: string): string | undefined => {
    const to = host.resolve(specifier, from);
    entry.resolved.push({ specifier, from, to });
    return to;
  };
  const visit = (file: string, stack: readonly string[]): Map<string, ClientKind> => {
    const out = new Map<string, ClientKind>();
    if (stack.includes(file) || stack.length >= MAX_REEXPORT_DEPTH) return out;
    const bytes = read(file);
    if (bytes === undefined || !isValidUtf8(bytes)) return out;
    let ex: ModuleExports;
    try {
      const { ast, scopeManager, visitorKeys, source } = parseSource(new TextDecoder("utf-8").decode(bytes), file);
      ex = moduleExports(ast, scopeManager, source, visitorKeys);
    } catch {
      return out;
    }
    const next = [...stack, file];
    const through = (specifier: string): Map<string, ClientKind> => {
      // Only relative specifiers are followed (ADR 013); the host would read a package name as a path.
      const to = isRelativeSpecifier(specifier) ? resolve(specifier, file) : undefined;
      return to === undefined ? new Map<string, ClientKind>() : visit(to, next);
    };
    for (const [name, kind] of ex.clients) out.set(name, kind);
    for (const r of ex.reExports) {
      const kind = through(r.specifier).get(r.imported);
      if (kind) out.set(r.exported, kind);
    }
    // Two `export *` could both provide a name (which makes it ambiguous, not exported):
    // that is not tracked, so only a single `export *` is followed.
    const [star, ...more] = ex.stars;
    if (star !== undefined && more.length === 0) {
      for (const [name, kind] of through(star)) if (name !== "default" && !ex.names.has(name)) out.set(name, kind);
    }
    return out;
  };
  entry.clients = visit(path, []);
  cache.set(path, entry);
  return entry.clients;
}

/**
 * The detector's view of imports for the file `fromFile`, backed by {@link exportedClients}.
 * Make one per analysis of a file: answers are memoized for its lifetime, so a module is
 * resolved and read once per file, not once per call site.
 */
export function clientImportsFor(fromFile: string, host: ModuleHost, cache?: ModuleCache): ClientImports {
  const answers = new Map<string, ClientKind | undefined>();
  return (specifier, importedName) => {
    const key = `${specifier}\0${importedName}`;
    if (!answers.has(key)) {
      const to = host.resolve(specifier, fromFile);
      answers.set(key, to === undefined ? undefined : exportedClients(to, host, cache).get(importedName));
    }
    return answers.get(key);
  };
}
