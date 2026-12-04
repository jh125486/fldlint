// SPDX-License-Identifier: MIT
// The Node file system host of the cross-file client proof (ADR 013), used by the
// ESLint plugin and the codemod. Only relative specifiers reach it: no tsconfig
// paths, no package names. Everything here fails closed (undefined).
import { readFileSync, statSync } from "node:fs";
import { dirname, resolve } from "node:path";
import type { ModuleHost } from "./modules.js";

const EXTENSIONS = [".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"];

/** TypeScript writes the emitted name in imports: `./x.js` is the module `./x.ts`. */
const SOURCE_OF_EMITTED: Record<string, readonly string[]> = {
  ".js": [".ts", ".tsx"],
  ".jsx": [".tsx"],
  ".mjs": [".mts"],
  ".cjs": [".cts"],
};

const TS_IMPORTER = /\.[mc]?tsx?$/;

function isFile(path: string): boolean {
  try {
    return statSync(path).isFile();
  } catch {
    return false;
  }
}

/**
 * The file a relative specifier names, from the importing file: the exact file,
 * the TypeScript source of an emitted `.js`-style name, the specifier plus an
 * extension, or a directory's `index.*`. Undefined when none exists.
 */
export function resolveRelative(specifier: string, fromFile: string): string | undefined {
  const base = resolve(dirname(fromFile), specifier);
  const candidates: string[] = [];
  const ext = EXTENSIONS.find((e) => base.endsWith(e));
  if (ext) {
    // `./x.js` names `./x.ts` only for a TypeScript importer; a JavaScript importer gets Node's `./x.js`.
    if (TS_IMPORTER.test(fromFile)) {
      const stem = base.slice(0, -ext.length);
      for (const source of SOURCE_OF_EMITTED[ext] ?? []) candidates.push(stem + source);
    }
    candidates.push(base);
  }
  // `.` and `..` (and a trailing slash) name a directory, never `<dir>.ts`.
  const directoryOnly = specifier === "." || specifier === ".." || specifier.endsWith("/");
  if (!directoryOnly) for (const e of EXTENSIONS) candidates.push(base + e);
  for (const e of EXTENSIONS) candidates.push(resolve(base, `index${e}`));
  return candidates.find(isFile);
}

/** Reads from disk, so an unsaved editor buffer of an imported module is not seen. Paths are absolute. */
export const nodeModuleHost: ModuleHost = {
  resolve: resolveRelative,
  read(path) {
    try {
      return readFileSync(path);
    } catch {
      return undefined;
    }
  },
};
