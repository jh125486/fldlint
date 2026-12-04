import { posix } from "node:path";
import { describe, expect, it } from "vitest";
import { analyze, exportedClients, MAX_REEXPORT_DEPTH, rewrite, type ModuleCache, type ModuleHost } from "../src/index.js";

const LD = `import { init } from "@launchdarkly/node-server-sdk";\n`;
const OF = `import { OpenFeature } from "@openfeature/server-sdk";\n`;
const enc = (s: string): Uint8Array => new TextEncoder().encode(s);

/** An in-memory host: `files` maps absolute paths to bytes; `./x` resolves to `x`, `x.ts` or `x/index.ts`. */
function host(files: Record<string, string | Uint8Array>): ModuleHost & { reads: string[] } {
  const reads: string[] = [];
  const bytes = (p: string): Uint8Array | undefined => {
    const f = files[p];
    return f === undefined ? undefined : typeof f === "string" ? enc(f) : f;
  };
  return {
    reads,
    resolve: (specifier, from) =>
      [posix.join(posix.dirname(from), specifier), ...["", ".ts", "/index.ts"].map((e) => posix.join(posix.dirname(from), specifier) + e)].find((p) => p in files),
    read: (p) => {
      reads.push(p);
      return bytes(p);
    },
  };
}

const CALL = (name: string): string => `${name}.boolVariation("k", { key: u }, false);`;
const APP = "/p/app.ts";

/** Outcomes of the importer `src` (at /p/app.ts) against the module files. */
function outcomes(src: string, files: Record<string, string | Uint8Array>): string[] {
  return analyze(src, APP, host(files)).map((f) => (f.result.kind === "skip" ? f.result.category : f.result.kind));
}

const importer = (clause: string, call = "c"): string => `${clause}\n${OF}const of = OpenFeature.getClient();\n${CALL(call)}`;
const CLIENT = `${LD}const c = init("sdk");`;

describe("a client imported through a relative specifier", () => {
  const cases: { name: string; importer: string; files: Record<string, string>; want: string[] }[] = [
    { name: "export const", importer: importer(`import { c } from "./m";`), files: { "/p/m.ts": `${LD}export const c = init("k");` }, want: ["rewrite"] },
    { name: "export { x }", importer: importer(`import { c } from "./m";`), files: { "/p/m.ts": `${CLIENT}\nexport { c };` }, want: ["rewrite"] },
    {
      name: "export { x as y } imported under another local name",
      importer: importer(`import { y as z } from "./m";`, "z"),
      files: { "/p/m.ts": `${CLIENT}\nexport { c as y };` },
      want: ["rewrite"],
    },
    { name: "default export of a binding", importer: importer(`import c from "./m";`), files: { "/p/m.ts": `${CLIENT}\nexport default c;` }, want: ["rewrite"] },
    {
      name: "export { x as default } imported by default",
      importer: importer(`import c from "./m";`),
      files: { "/p/m.ts": `${CLIENT}\nexport { c as default };` },
      want: ["rewrite"],
    },
    {
      name: "import { default as x }",
      importer: importer(`import { default as c } from "./m";`),
      files: { "/p/m.ts": `${CLIENT}\nexport default c;` },
      want: ["rewrite"],
    },
    {
      name: "export { x } from",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": `export { c } from "./n";`, "/p/n.ts": `${LD}export const c = init("k");` },
      want: ["rewrite"],
    },
    {
      name: "export { x as y } from, and { default as y } from",
      importer: importer(`import { y } from "./m";`, "y"),
      files: { "/p/m.ts": `export { default as y } from "./n";`, "/p/n.ts": `${CLIENT}\nexport default c;` },
      want: ["rewrite"],
    },
    {
      name: "import then export { x }",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": `import { c } from "./n";\nexport { c };`, "/p/n.ts": `${LD}export const c = init("k");` },
      want: ["rewrite"],
    },
    {
      name: "a single export *",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": `export * from "./n";`, "/p/n.ts": `${LD}export const c = init("k");` },
      want: ["rewrite"],
    },
    {
      name: "a directory index",
      importer: importer(`import { c } from "./dir";`),
      files: { "/p/dir/index.ts": `${LD}export const c = init("k");` },
      want: ["rewrite"],
    },
    {
      name: "the planner order still applies (dynamic key before the client)",
      importer: `import { c } from "./m";\n${OF}const of = OpenFeature.getClient();\nc.boolVariation(k, { key: u }, false);`,
      files: { "/p/m.ts": `${LD}export const c = init("k");` },
      want: ["dynamic-key"],
    },
    {
      name: "no OpenFeature client in the importer: unbound-client",
      importer: `import { c } from "./m";\n${CALL("c")}`,
      files: { "/p/m.ts": `${LD}export const c = init("k");` },
      want: ["unbound-client"],
    },
  ];
  for (const tc of cases) {
    it(tc.name, () => {
      expect(outcomes(tc.importer, tc.files)).toEqual(tc.want);
    });
  }

  it("rewrites the call like an in-file client", () => {
    const files = { "/p/m.ts": `${LD}export const c = init("k");` };
    const src = importer(`import { c } from "./m";`);
    expect(rewrite(src, APP, host(files))).toBe(`import { c } from "./m";\n${OF}const of = OpenFeature.getClient();\nof.getBooleanValue("k", false, { targetingKey: u });`);
  });
});

describe("a legacy-SDK client export", () => {
  const files = { "/p/m.ts": `import { init } from "launchdarkly-node-server-sdk";\nexport const c = init("k");` };
  it("keeps its rule-level skip", () => {
    expect(outcomes(`import { c } from "./m";\n${OF}const of = OpenFeature.getClient();\nc.variation("k", { key: u }, false);`, files)).toEqual(["type-mismatch"]);
  });
  it("makes a typed call no finding", () => {
    expect(outcomes(importer(`import { c } from "./m";`), files)).toEqual([]);
  });
});

describe("not proven (no finding)", () => {
  const cases: { name: string; importer: string; files: Record<string, string | Uint8Array> }[] = [
    { name: "the export is not an LD client", importer: importer(`import { c } from "./m";`), files: { "/p/m.ts": `export const c = makeClient();` } },
    { name: "the export is an OpenFeature client", importer: importer(`import { c } from "./m";`), files: { "/p/m.ts": `${OF}export const c = OpenFeature.getClient();` } },
    { name: "a reassigned export", importer: importer(`import { c } from "./m";`), files: { "/p/m.ts": `${LD}export let c = init("k");\nc = other();` } },
    {
      name: "a reassigned export through export { x }",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": `${LD}let c = init("k");\nexport { c };\nfunction swap() { c = other(); }` },
    },
    { name: "a var export", importer: importer(`import { c } from "./m";`), files: { "/p/m.ts": `${LD}export var c = init("k");` } },
    { name: "a destructured export", importer: importer(`import { c } from "./m";`), files: { "/p/m.ts": `${LD}export const { c } = { c: init("k") };` } },
    { name: "an export of a different name", importer: importer(`import { d } from "./m";`, "d"), files: { "/p/m.ts": `${LD}export const c = init("k");` } },
    { name: "the importer imports the default but only a named export exists", importer: importer(`import c from "./m";`), files: { "/p/m.ts": `${LD}export const c = init("k");` } },
    { name: "a type-only import", importer: importer(`import type { c } from "./m";`), files: { "/p/m.ts": `${LD}export const c = init("k");` } },
    { name: "a type-only specifier", importer: importer(`import { type c } from "./m";`), files: { "/p/m.ts": `${LD}export const c = init("k");` } },
    { name: "a type-only export", importer: importer(`import { c } from "./m";`), files: { "/p/m.ts": `${CLIENT}\nexport type { c };` } },
    { name: "a namespace import (receiver is not an identifier)", importer: importer(`import * as m from "./m";`, "m.c"), files: { "/p/m.ts": `${LD}export const c = init("k");` } },
    { name: "a package specifier", importer: importer(`import { c } from "@e2e/lib";`), files: { "/p/m.ts": `${LD}export const c = init("k");` } },
    { name: "an absolute specifier", importer: importer(`import { c } from "/p/m";`), files: { "/p/m.ts": `${LD}export const c = init("k");` } },
    {
      name: "a re-export from a package name that matches an adjacent file",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": `export { c } from "foo";`, "/p/foo.ts": `${LD}export const c = init("k");` },
    },
    {
      name: "a re-export from an absolute specifier",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": `export { c } from "/p/n";`, "/p/n.ts": `${LD}export const c = init("k");` },
    },
    {
      name: "an export * from a package name that matches an adjacent file",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": `export * from "foo";`, "/p/foo.ts": `${LD}export const c = init("k");` },
    },
    {
      name: "a relative export * next to a package-name export * (ambiguity is not tracked)",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": `export * from "./n";\nexport * from "foo";`, "/p/n.ts": `${LD}export const c = init("k");`, "/p/foo.ts": `${LD}export const c = init("k");` },
    },
    { name: "a module that does not resolve", importer: importer(`import { c } from "./missing";`), files: {} },
    { name: "a conflicting local binding", importer: importer(`import { c } from "./m";\nvar c;`), files: { "/p/m.ts": `${LD}export const c = init("k");` } },
    { name: "a local binding shadowing the import", importer: `import { c } from "./m";\n${OF}const of = OpenFeature.getClient();\nfunction f(c) { ${CALL("c")} }`, files: { "/p/m.ts": `${LD}export const c = init("k");` } },
    {
      name: "a second export * (ambiguity is not tracked)",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": `export * from "./n";\nexport * from "./o";`, "/p/n.ts": `${LD}export const c = init("k");`, "/p/o.ts": `export const d = 1;` },
    },
    {
      name: "an export * shadowed by a local export of the same name",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": `export * from "./n";\nexport const c = makeClient();`, "/p/n.ts": `${LD}export const c = init("k");` },
    },
    {
      name: "export * does not re-export default",
      importer: importer(`import c from "./m";`),
      files: { "/p/m.ts": `export * from "./n";`, "/p/n.ts": `${CLIENT}\nexport default c;` },
    },
    {
      name: "export * as ns",
      importer: importer(`import { ns } from "./m";`, "ns"),
      files: { "/p/m.ts": `export * as ns from "./n";`, "/p/n.ts": `${LD}export const c = init("k");` },
    },
    { name: "a module with a syntax error", importer: importer(`import { c } from "./m";`), files: { "/p/m.ts": `export const c = init("k"` } },
    {
      name: "a module that is not valid UTF-8",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": Uint8Array.from([...enc(`${LD}export const c = init("k"); // `), 0xff, 0x0a]) },
    },
    {
      name: "a module whose UTF-16 is not UTF-8",
      importer: importer(`import { c } from "./m";`),
      files: { "/p/m.ts": Uint8Array.from([0xff, 0xfe, 0x65, 0x00]) },
    },
  ];
  for (const tc of cases) {
    it(tc.name, () => {
      expect(outcomes(tc.importer, tc.files)).toEqual([]);
    });
  }

  it("without a host an imported receiver is never proven", () => {
    const src = importer(`import { c } from "./m";`);
    expect(analyze(src, APP)).toEqual([]);
    expect(analyze(src)).toEqual([]);
  });

  it("a module that is valid UTF-8 with a BOM is analyzed", () => {
    const files = { "/p/m.ts": Uint8Array.from([0xef, 0xbb, 0xbf, ...enc(`${LD}export const c = init("k");`)]) };
    expect(outcomes(importer(`import { c } from "./m";`), files)).toEqual(["rewrite"]);
  });
});

describe("cost", () => {
  it("reads an imported module once per analysis, however many calls use it", () => {
    const h = host({ "/p/m.ts": `${LD}export const c = init("k");` });
    const calls = Array.from({ length: 50 }, () => CALL("c")).join("\n");
    const src = `import { c } from "./m";\n${OF}const of = OpenFeature.getClient();\n${calls}`;
    const found = analyze(src, APP, h, new Map());
    expect(found).toHaveLength(50);
    expect(h.reads.filter((p) => p === "/p/m.ts")).toHaveLength(1);
  });
});

describe("exportedClients", () => {
  it("lists the proven exports with their SDK kind", () => {
    const h = host({
      "/p/m.ts": `${LD}import { init as legacy } from "launchdarkly-node-server-sdk";\nexport const a = init("k");\nexport const b = legacy("k");\nexport const n = 1;`,
    });
    expect([...exportedClients("/p/m.ts", h)]).toEqual([
      ["a", "current"],
      ["b", "legacy"],
    ]);
  });

  it("proves the legacy package's init as legacy", () => {
    const h = host({ "/p/m.ts": `import { init } from "launchdarkly-node-server-sdk";\nexport const b = init("k");` });
    expect([...exportedClients("/p/m.ts", h)]).toEqual([["b", "legacy"]]);
  });

  it("treats a re-export cycle as not provable, but keeps the module's own proven exports", () => {
    const h = host({
      "/p/a.ts": `${LD}export const own = init("k");\nexport { c } from "./b";`,
      "/p/b.ts": `export { c } from "./a";`,
    });
    expect([...exportedClients("/p/a.ts", h)].map(([n]) => n)).toEqual(["own"]);
    expect([...exportedClients("/p/b.ts", h)]).toEqual([]);
  });

  it("does not resolve a name that is only reachable by going around a cycle", () => {
    // x is c again, by way of b; a cycle makes that not provable rather than followed once around.
    const h = host({
      "/p/a.ts": `${LD}export const c = init("k");\nexport { c as x } from "./b";`,
      "/p/b.ts": `export { c } from "./a";`,
    });
    expect([...exportedClients("/p/a.ts", h)].map(([n]) => n)).toEqual(["c"]);
  });

  it("follows a chain of re-exports up to the depth limit and no further", () => {
    const chain = (links: number): Record<string, string> => {
      const files: Record<string, string> = { [`/p/m${links}.ts`]: `${LD}export const c = init("k");` };
      for (let i = links - 1; i >= 0; i--) files[`/p/m${i}.ts`] = `export { c } from "./m${i + 1}";`;
      return files;
    };
    expect(exportedClients("/p/m0.ts", host(chain(MAX_REEXPORT_DEPTH - 1))).has("c")).toBe(true);
    expect(exportedClients("/p/m0.ts", host(chain(MAX_REEXPORT_DEPTH))).has("c")).toBe(false);
  });

  it("caches per path and recomputes when the module, a dependency or a resolution changes", () => {
    const files: Record<string, string> = { "/p/m.ts": `export { c } from "./n";`, "/p/n.ts": `${LD}export const c = init("k");` };
    const h = host(files);
    const cache: ModuleCache = new Map();
    expect(exportedClients("/p/m.ts", h, cache).has("c")).toBe(true);
    h.reads.length = 0;
    expect(exportedClients("/p/m.ts", h, cache).has("c")).toBe(true);
    // Revalidation re-reads the files (cheap) but does not reparse: same result object.
    expect(exportedClients("/p/m.ts", h, cache)).toBe(cache.get("/p/m.ts")!.clients);

    files["/p/n.ts"] = `export const c = makeClient();`;
    expect(exportedClients("/p/m.ts", h, cache).has("c")).toBe(false);

    files["/p/n.ts"] = `${LD}export const c = init("k");`;
    expect(exportedClients("/p/m.ts", h, cache).has("c")).toBe(true);
    // A new file changes what the specifier resolves to.
    files["/p/n"] = `export const c = makeClient();`;
    expect(exportedClients("/p/m.ts", h, cache).has("c")).toBe(false);
    delete files["/p/n"];
    expect(exportedClients("/p/m.ts", h, cache).has("c")).toBe(true);
  });

  it("is safe when the host throws nothing and reads nothing", () => {
    expect(exportedClients("/p/none.ts", host({}))).toEqual(new Map());
  });
});
