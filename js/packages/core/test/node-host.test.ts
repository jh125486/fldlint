import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { afterAll, describe, expect, it } from "vitest";
import { nodeModuleHost, resolveRelative } from "../src/index.js";

const root = mkdtempSync(join(tmpdir(), "fldlint-resolve-"));
afterAll(() => rmSync(root, { recursive: true, force: true }));

function write(rel: string, text: string | Uint8Array): string {
  const path = join(root, rel);
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, text);
  return path;
}

describe("resolveRelative", () => {
  write("res/x.ts", "");
  write("res/y.js", "");
  write("res/z.ts", "");
  write("res/z.js", "");
  write("res/w.tsx", "");
  write("res/m.mts", "");
  write("res/c.cts", "");
  write("res/dir/index.js", "");
  write("res.ts", "");
  const from = join(root, "res", "importer.ts");
  const at = (...p: string[]): string => join(root, "res", ...p);
  const cases: { name: string; specifier: string; want: string | undefined }[] = [
    { name: "extensionless", specifier: "./x", want: at("x.ts") },
    { name: "TypeScript-style .js maps to .ts", specifier: "./x.js", want: at("x.ts") },
    { name: ".js with only a .js file", specifier: "./y.js", want: at("y.js") },
    { name: ".ts before .js", specifier: "./z", want: at("z.ts") },
    { name: ".js maps to .ts before the emitted .js", specifier: "./z.js", want: at("z.ts") },
    { name: ".jsx maps to .tsx", specifier: "./w.jsx", want: at("w.tsx") },
    { name: ".mjs maps to .mts", specifier: "./m.mjs", want: at("m.mts") },
    { name: ".cjs maps to .cts", specifier: "./c.cjs", want: at("c.cts") },
    { name: "directory index", specifier: "./dir", want: at("dir", "index.js") },
    { name: "directory index with a trailing slash", specifier: "./dir/", want: at("dir", "index.js") },
    { name: "parent directory", specifier: "../res/x", want: at("x.ts") },
    { name: "a directory name is not <dir>.ts", specifier: ".", want: undefined },
    { name: "missing", specifier: "./nope", want: undefined },
    { name: "a directory with no index", specifier: "../", want: undefined },
    { name: "json is not a module", specifier: "./x.json", want: undefined },
  ];
  for (const tc of cases) {
    it(tc.name, () => {
      expect(resolveRelative(tc.specifier, from)).toBe(tc.want);
    });
  }
});

describe("resolveRelative from a JavaScript importer", () => {
  write("js/c.ts", "");
  write("js/c.js", "");
  write("js/only.ts", "");
  const from = join(root, "js", "app.js");
  it("takes the .js file, not its TypeScript source", () => {
    expect(resolveRelative("./c.js", from)).toBe(join(root, "js", "c.js"));
  });
  it("does not map .js to .ts", () => {
    expect(resolveRelative("./only.js", from)).toBeUndefined();
  });
});

describe("nodeModuleHost", () => {
  it("reads bytes, and returns undefined for a missing file or a directory", () => {
    const file = write("host/a.ts", "export {};");
    expect(new TextDecoder().decode(nodeModuleHost.read(file))).toBe("export {};");
    expect(nodeModuleHost.read(join(root, "host", "missing.ts"))).toBeUndefined();
    expect(nodeModuleHost.read(join(root, "host"))).toBeUndefined();
  });
});
