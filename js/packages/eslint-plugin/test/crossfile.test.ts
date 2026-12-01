import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { afterAll, describe, expect, it } from "vitest";
import { ESLint, RuleTester } from "eslint";
import * as tsParser from "@typescript-eslint/parser";
import plugin, { rules } from "../src/index.js";

// Clients imported through relative specifiers (ADR 013), with real files:
// the plugin reads the imported modules from disk.
const root = mkdtempSync(join(tmpdir(), "fldlint-crossfile-"));
afterAll(() => rmSync(root, { recursive: true, force: true }));

const LD = `import { init } from "@launchdarkly/node-server-sdk";\n`;
const OF = `import { OpenFeature } from "@openfeature/server-sdk";\nconst of = OpenFeature.getClient();\n`;
const CALL = `c.boolVariation("k", { key: u }, false);`;

function write(rel: string, text: string | Uint8Array): string {
  const path = join(root, rel);
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, text);
  return path;
}

write("lib/clients.ts", `${LD}export const c = init("k");\nexport const other = makeClient();\n`);
write("lib/default.ts", `${LD}const c = init("k");\nexport default c;\n`);
write("lib/barrel/index.ts", `export * from "../clients.js";\n`);
write("lib/broken.ts", `export const c = init("k"`);
write("lib/bad-utf8.ts", Uint8Array.from([...new TextEncoder().encode(`${LD}export const c = init("k"); // `), 0xff, 0x0a]));
write("lib/reassigned.ts", `${LD}export let c = init("k");\nc = other();\n`);

const base = join(root, "app");
const file = (name: string): string => join(base, name);
const migrate = { messageId: "migrate" as const, data: { key: '"k"' } };
const importer = (clause: string): string => `${clause}\n${OF}${CALL}`;
const rewritten = (clause: string): string => `${clause}\n${OF}of.getBooleanValue("k", false, { targetingKey: u });`;

const tester = new RuleTester({ languageOptions: { parser: tsParser, sourceType: "module" } });
RuleTester.describe = describe as never;
RuleTester.it = it as never;

tester.run("bool-variation with a client imported from a relative module", rules["bool-variation"]!, {
  valid: [
    { name: "export that is not a client", filename: file("a.ts"), code: importer(`import { other as c } from "../lib/clients.js";`) },
    { name: "package specifier is not followed", filename: file("b.ts"), code: importer(`import { c } from "lib";`) },
    { name: "module with a syntax error", filename: file("c.ts"), code: importer(`import { c } from "../lib/broken.js";`) },
    { name: "module that is not valid UTF-8", filename: file("d.ts"), code: importer(`import { c } from "../lib/bad-utf8.js";`) },
    { name: "reassigned export", filename: file("e.ts"), code: importer(`import { c } from "../lib/reassigned.js";`) },
    { name: "module that does not exist", filename: file("f.ts"), code: importer(`import { c } from "../lib/nope.js";`) },
    { name: "a relative filename has nowhere to resolve from", filename: "g.ts", code: importer(`import { c } from "../lib/clients.js";`) },
  ],
  invalid: [
    {
      name: "named export, TypeScript-style .js specifier",
      filename: file("h.ts"),
      code: importer(`import { c } from "../lib/clients.js";`),
      output: rewritten(`import { c } from "../lib/clients.js";`),
      errors: [migrate],
    },
    {
      name: "extensionless specifier",
      filename: file("i.ts"),
      code: importer(`import { c } from "../lib/clients";`),
      output: rewritten(`import { c } from "../lib/clients";`),
      errors: [migrate],
    },
    {
      name: "default export",
      filename: file("j.ts"),
      code: importer(`import c from "../lib/default.js";`),
      output: rewritten(`import c from "../lib/default.js";`),
      errors: [migrate],
    },
    {
      name: "directory index re-exporting with export *",
      filename: file("k.ts"),
      code: importer(`import { c } from "../lib/barrel";`),
      output: rewritten(`import { c } from "../lib/barrel";`),
      errors: [migrate],
    },
  ],
});

describe("a code block extracted by a processor", () => {
  it("follows no imports: it has no file of its own to resolve from", async () => {
    write("proc/clients.ts", `${LD}export const c = init("k");\n`);
    const doc = write("proc/doc.md", importer(`import { c } from "./clients";`));
    const processor = {
      preprocess: (text: string) => [{ text, filename: "0.ts" }],
      postprocess: (messages: unknown[][]) => messages.flat(),
    };
    const eslint = new ESLint({
      cwd: join(root, "proc"),
      overrideConfigFile: true,
      overrideConfig: [
        { files: ["**/*.md"], plugins: { fldlint: plugin }, processor: processor as never },
        { files: ["**/*.md/*.ts"], plugins: { fldlint: plugin }, languageOptions: { parser: tsParser }, rules: { "fldlint/bool-variation": "warn" } },
      ],
    });
    const [result] = await eslint.lintFiles([doc]);
    expect(result!.messages).toEqual([]);
  });
});

describe("ESLint --cache with a changed imported module", () => {
  // eslint --cache keys a file's cached result on that file's content only. A
  // fix is never taken from the cache: ESLint re-lints a cached file that had
  // messages whenever fixing is on, so the fix is computed from the module as
  // it is now. Pinned here, documented in the plugin README.
  const dir = join(root, "cache");
  write("cache/clients.ts", `${LD}export const c = init("k");\n`);
  const app = write("cache/app.ts", `import { c } from "./clients.js";\n${OF}${CALL}`);
  const eslint = (fix: boolean, cache = true) =>
    new ESLint({
      cwd: dir,
      overrideConfigFile: true,
      overrideConfig: [{ files: ["**/*.ts"], plugins: { fldlint: plugin }, languageOptions: { parser: tsParser }, rules: { "fldlint/bool-variation": "warn" } }],
      cache,
      cacheLocation: join(dir, ".cache"),
      cacheStrategy: "content",
      fix,
    });

  it("never applies a stale fix after the module stops being a client", async () => {
    const first = await eslint(false).lintFiles([app]);
    expect(first[0]!.messages.map((m) => m.ruleId)).toEqual(["fldlint/bool-variation"]);
    expect(first[0]!.messages[0]!.fix).toBeDefined();

    write("cache/clients.ts", `export const c = makeClient();\n`);
    const [second] = await eslint(true).lintFiles([app]);
    expect(second!.output).toBeUndefined();
    expect(second!.messages).toEqual([]);
  });

  it("without --cache the fix follows the module as it is now", async () => {
    write("cache/clients.ts", `${LD}export const c = init("k");\n`);
    const [result] = await eslint(true, false).lintFiles([app]);
    expect(result!.output).toContain("of.getBooleanValue");
  });
});
