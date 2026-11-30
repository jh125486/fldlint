import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { ESLint } from "eslint";
import { lint, require } from "./helpers.js";

// Real ESLint CLI and Node API against the built plugin (pretest builds dist).
const eslintBin = join(require.resolve("eslint/package.json"), "..", "bin", "eslint.js");
const pluginUrl = pathToFileURL(join(import.meta.dirname, "..", "dist", "index.js")).href;
const parserUrl = pathToFileURL(require.resolve("@typescript-eslint/parser")).href;

const SOURCE = `import { init } from "@launchdarkly/node-server-sdk";
import { OpenFeature } from "@openfeature/server-sdk";
const ld = init("k");
const client = OpenFeature.getClient();
export const a = ld.boolVariation("a", { key: "u" }, false);
export const b = ld.allFlagsState({ key: "u" });
`;

// Each test spawns real ESLint processes, which can pass 5s on a loaded CI runner.
const CLI_TIMEOUT_MS = 30_000;

let dir: string;
const configText = (rules: string) => `import fldlint from ${JSON.stringify(pluginUrl)};
import * as parser from ${JSON.stringify(parserUrl)};
export default [
  fldlint.configs.recommended,
  { files: ["**/*.ts"], languageOptions: { parser } },
  { rules: ${rules} },
];
`;

function writeConfig(rules = "{}") {
  writeFileSync(join(dir, "eslint.config.mjs"), configText(rules));
}
function cli(...args: string[]) {
  return spawnSync(process.execPath, [eslintBin, ...args, "input.ts"], { cwd: dir, encoding: "utf8" });
}

beforeAll(() => {
  dir = mkdtempSync(join(tmpdir(), "fldlint-eslint-"));
  writeFileSync(join(dir, "input.ts"), SOURCE);
});
afterAll(() => rmSync(dir, { recursive: true, force: true }));

describe("ESLint CLI exit codes", { timeout: CLI_TIMEOUT_MS }, () => {
  it("recommended warns and exits 0 by default (max-warnings -1)", () => {
    writeConfig();
    const r = cli();
    expect(r.status).toBe(0);
    expect(r.stdout).toContain("fldlint/bool-variation");
    expect(r.stdout).toContain("[skip: bulk]");
    expect(r.stdout).toContain("2 warnings");
  });

  it("--max-warnings 0 fails with 2 warnings; --max-warnings 2 passes; 1 fails", () => {
    writeConfig();
    expect(cli("--max-warnings", "0").status).toBe(1);
    expect(cli("--max-warnings", "1").status).toBe(1);
    expect(cli("--max-warnings", "2").status).toBe(0);
  });

  it("an error-level rule exits 1; off removes it", () => {
    writeConfig(`{ "fldlint/bool-variation": "error" }`);
    expect(cli().status).toBe(1);
    writeConfig(`{ "fldlint/bool-variation": "off", "fldlint/all-flags-state": "off" }`);
    const r = cli("--max-warnings", "0");
    expect(r.status).toBe(0);
    expect(r.stdout).toBe("");
  });

  it("--quiet hides warnings and never changes the exit code", () => {
    writeConfig();
    const quiet = cli("--quiet", "--max-warnings", "0");
    expect(quiet.stdout).toBe("");
    expect(quiet.status).toBe(1);
    expect(cli("--quiet").status).toBe(0);
  });

  it("a configuration error exits 2", () => {
    writeConfig(`{ "fldlint/no-such-rule": "warn" }`);
    expect(cli().status).toBe(2);
  });

  it("--format json reports positions and severity", () => {
    writeConfig();
    const [out] = JSON.parse(cli("-f", "json").stdout) as [{ warningCount: number; messages: unknown[] }];
    expect(out.warningCount).toBe(2);
    expect(out.messages[0]).toMatchObject({ ruleId: "fldlint/bool-variation", severity: 1, line: 5, column: 18 });
  });
});

describe("ESLint CLI --fix", { timeout: CLI_TIMEOUT_MS }, () => {
  it("--fix-dry-run does not write; --fix writes and exits on what remains", () => {
    writeConfig();
    const dry = cli("--fix-dry-run", "-f", "json");
    const [result] = JSON.parse(dry.stdout) as [{ output: string }];
    expect(result.output).toContain("client.getBooleanValue");
    expect(readFileSync(join(dir, "input.ts"), "utf8")).toBe(SOURCE);

    const fixed = cli("--fix", "--max-warnings", "0");
    expect(readFileSync(join(dir, "input.ts"), "utf8")).toContain(
      `client.getBooleanValue("a", false, { targetingKey: "u" })`,
    );
    // The bulk call remains (1 warning), so max-warnings 0 still fails.
    expect(fixed.status).toBe(1);
    expect(fixed.stdout).toContain("1 warning");
  });
});

describe("ESLint Node API", { timeout: CLI_TIMEOUT_MS }, () => {
  it("applies per-rule severity from flat config", async () => {
    writeFileSync(join(dir, "input.ts"), SOURCE);
    writeConfig(`{ "fldlint/all-flags-state": "error" }`);
    const eslint = new ESLint({ cwd: dir, overrideConfigFile: join(dir, "eslint.config.mjs") });
    const [res] = await eslint.lintFiles(["input.ts"]);
    expect(res).toMatchObject({ errorCount: 1, warningCount: 1, fixableWarningCount: 1, fixableErrorCount: 0 });
  });
});

describe("files that are not valid UTF-8 (spec/contracts/invalid-utf8.md)", { timeout: CLI_TIMEOUT_MS }, () => {
  const latin1 = Buffer.concat([Buffer.from(SOURCE + "// caf"), Buffer.from([0xe9]), Buffer.from("\n")]);
  const cases = [
    { name: "a Latin-1 byte", bytes: latin1, skipped: true },
    { name: "a truncated sequence", bytes: Buffer.concat([Buffer.from(SOURCE + "// "), Buffer.from([0xe2, 0x82]), Buffer.from("\n")]), skipped: true },
    { name: "a UTF-8 BOM and valid text", bytes: Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), Buffer.from(SOURCE)]), skipped: false },
    { name: "a valid U+FFFD", bytes: Buffer.from(SOURCE + "// �\n"), skipped: false },
  ];
  for (const { name, bytes, skipped } of cases) {
    it(`${skipped ? "skips and reports" : "fixes"} a file with ${name}`, async () => {
      writeFileSync(join(dir, "input.ts"), bytes);
      writeConfig();
      const eslint = new ESLint({ cwd: dir, fix: true, overrideConfigFile: join(dir, "eslint.config.mjs") });
      const results = await eslint.lintFiles(["input.ts"]);
      const res = results[0]!;
      await ESLint.outputFixes(results);
      if (skipped) {
        // One message per enabled fldlint rule, none from a call site.
        expect(res.messages.length).toBeGreaterThan(1);
        expect(new Set(res.messages.map((m) => m.ruleId)).size).toBe(res.messages.length);
        expect(res.messages.every((m) => m.ruleId?.startsWith("fldlint/") && m.messageId === "invalid-utf8" && m.line === 1 && m.column === 1)).toBe(true);
        expect(res.messages[0]?.message).toContain("[file: invalid-utf8]");
        expect(res.output).toBeUndefined();
        expect(readFileSync(join(dir, "input.ts")).equals(bytes)).toBe(true);
      } else {
        expect(res.messages.every((m) => m.messageId !== "invalid-utf8" && m.messageId !== "unverified-utf8")).toBe(true);
        expect(readFileSync(join(dir, "input.ts"), "utf8")).toContain("client.getBooleanValue");
      }
    });
  }

  it("reports once per rule at each rule's severity, so one rule off or inline-disabled cannot hide it", async () => {
    writeFileSync(join(dir, "input.ts"), latin1);
    writeConfig(`{ "fldlint/bool-variation": "error", "fldlint/all-flags-state": "error" }`);
    const eslint = new ESLint({ cwd: dir, overrideConfigFile: join(dir, "eslint.config.mjs") });
    const [res] = await eslint.lintFiles(["input.ts"]);
    expect(res!.errorCount).toBe(2);
    expect(res!.warningCount).toBeGreaterThan(0);

    writeFileSync(join(dir, "input.ts"), Buffer.concat([Buffer.from("/* eslint-disable fldlint/bool-variation */\n"), latin1]));
    writeConfig(`{ "fldlint/bool-variation": "error" }`);
    const [off] = await new ESLint({ cwd: dir, overrideConfigFile: join(dir, "eslint.config.mjs") }).lintFiles(["input.ts"]);
    expect(off?.messages.some((m) => m.messageId === "invalid-utf8" && m.ruleId !== "fldlint/bool-variation")).toBe(true);
  });

  it("treats text that cannot be checked against a file as unverified", () => {
    const messages = lint(SOURCE + "// �\n", "typescript-eslint");
    expect(messages.length).toBeGreaterThan(0);
    expect(messages.every((m) => m.messageId === "unverified-utf8")).toBe(true);
    expect(messages[0]?.message).toContain("could not be verified");
  });

  describe("stdin with --stdin-filename naming an existing file", () => {
    const stdinText = SOURCE + "// caf�\n";
    const lintStdin = async (onDisk: Buffer) => {
      writeFileSync(join(dir, "named.ts"), onDisk);
      writeConfig();
      const eslint = new ESLint({ cwd: dir, fix: true, overrideConfigFile: join(dir, "eslint.config.mjs") });
      const [res] = await eslint.lintText(stdinText, { filePath: join(dir, "named.ts") });
      return res!;
    };
    it("does not trust a valid file with other content", async () => {
      const res = await lintStdin(Buffer.from("export const other = 1;\n"));
      expect(res.output).toBeUndefined();
      expect(res.messages.length).toBeGreaterThan(0);
      expect(res.messages.every((m) => m.messageId === "unverified-utf8")).toBe(true);
    });
    it("allows fixes when the file decodes to the same text", async () => {
      const res = await lintStdin(Buffer.from(stdinText));
      expect(res.messages.some((m) => m.messageId === "unverified-utf8" || m.messageId === "invalid-utf8")).toBe(false);
      expect(res.output).toContain("client.getBooleanValue");
    });
    it("allows fixes when the file has a BOM that ESLint removes", async () => {
      const res = await lintStdin(Buffer.concat([Buffer.from([0xef, 0xbb, 0xbf]), Buffer.from(stdinText)]));
      expect(res.messages.some((m) => m.messageId === "unverified-utf8" || m.messageId === "invalid-utf8")).toBe(false);
      expect(res.output).toContain("client.getBooleanValue");
    });
    it("does not carry a verified file over to a later lint call in the same process", async () => {
      const valid = SOURCE + "// caf\uFFFD\n";
      writeFileSync(join(dir, "named.ts"), valid);
      writeConfig();
      const eslint = new ESLint({ cwd: dir, fix: true, overrideConfigFile: join(dir, "eslint.config.mjs") });
      const filePath = join(dir, "named.ts");
      const [first] = await eslint.lintText(valid, { filePath });
      expect(first!.output).toContain("client.getBooleanValue");
      // Text decoded from a Latin-1 byte: one U+FFFD like the file, but not the file's text.
      const other = valid.replace("export const b", "export const c") + "// x\n";
      const [second] = await eslint.lintText(other, { filePath });
      expect(second!.output).toBeUndefined();
      expect(second!.messages.every((m) => m.messageId === "unverified-utf8")).toBe(true);
    });
    it("reports the file as invalid when its bytes are invalid and match the text", async () => {
      const res = await lintStdin(Buffer.concat([Buffer.from(SOURCE + "// caf"), Buffer.from([0xe9]), Buffer.from("\n")]));
      expect(res.output).toBeUndefined();
      expect(res.messages.every((m) => m.messageId === "invalid-utf8")).toBe(true);
    });
  });
});
