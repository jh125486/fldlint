// SPDX-License-Identifier: MIT
import { readFileSync } from "node:fs";
import { isAbsolute } from "node:path";
import type { Rule, SourceCode } from "eslint";
import { clientImportsFor, detect, INVALID_UTF8_MESSAGE, isValidUtf8, UNVERIFIED_UTF8_MESSAGE, mayBeInvalidUtf8, nodeModuleHost, plan, type CallSite, type ModuleCache, type ScopeManager } from "@fldlint/core";
import { rules as specRules, skipCategories, type PlanResult, type Rule as SpecRule } from "@fldlint/spec";

interface Finding {
  site: CallSite;
  result: PlanResult;
}

const DOCS_URL = "https://github.com/jh125486/fldlint/tree/main/js/packages/eslint-plugin";

// One detect() per file, shared by every fldlint rule (about 15 of them).
const cache = new WeakMap<object, Finding[]>();

// Cross-file client proofs (ADR 013), shared by every rule and every file of the process.
// Entries revalidate against the files on disk each time they are used, so a long-lived
// host (an editor) never sees a stale proof.
const moduleCache: ModuleCache = new Map();

function findings(sourceCode: SourceCode, filename: string): Finding[] {
  let found = cache.get(sourceCode);
  if (!found) {
    // ESLint strips a leading BOM from sourceCode.text, as core does; ranges agree.
    // The ESTree/scope types differ nominally from typescript-eslint's; the shapes are the same.
    found = detect(
      sourceCode.ast as never,
      sourceCode.scopeManager as unknown as ScopeManager,
      sourceCode.text,
      sourceCode.visitorKeys as never,
      // Only a real file has a place to resolve relative imports from (not a processor's code block).
      isAbsolute(filename) ? clientImportsFor(filename, nodeModuleHost, moduleCache) : undefined,
    ).map((site) => ({ site, result: plan(site) }));
    cache.set(sourceCode, found);
  }
  return found;
}

// Per file: the invalid-UTF-8 verdict (a message id, or null), shared by every fldlint rule.
const utf8Verdicts = new WeakMap<object, "invalid-utf8" | "unverified-utf8" | null>();

// Files whose text matched their valid bytes exactly, for the rest of the current tick only:
// ESLint re-lints the text its own fixes produced (a later fix pass of the same file, run
// synchronously), which no longer equals the file. Any later lint call finds no entry.
const verified = new Map<string, string>();

/**
 * ESLint hands rules text it has already decoded, with invalid bytes as U+FFFD, so a
 * fix would write U+FFFD back (spec/contracts/invalid-utf8.md). Text without U+FFFD was
 * valid. Otherwise the bytes at the file's name decide, but only if they decode to the very
 * text the rules were given (--stdin with --stdin-filename may name a different file); a file
 * that cannot be read or does not match cannot be verified, which also skips it.
 */
function utf8Verdict(sourceCode: SourceCode, filename: string): "invalid-utf8" | "unverified-utf8" | null {
  let verdict = utf8Verdicts.get(sourceCode);
  if (verdict === undefined) {
    verdict = null;
    const { text } = sourceCode;
    if (mayBeInvalidUtf8(text)) {
      try {
        const bytes = readFileSync(filename);
        // A lenient decode, like ESLint's, which also drops a leading BOM from the text.
        const disk = new TextDecoder("utf-8").decode(bytes);
        if (disk === text) {
          if (!isValidUtf8(bytes)) verdict = "invalid-utf8";
          else {
            verified.set(filename, disk);
            queueMicrotask(() => verified.delete(filename));
          }
        } else if (verified.get(filename) !== disk) {
          verdict = "unverified-utf8";
        }
      } catch {
        // No file at that name (virtual or stdin without a real path): not verifiable.
        verdict = "unverified-utf8";
      }
    }
    utf8Verdicts.set(sourceCode, verdict);
  }
  return verdict;
}

const skipMessageId = (category: string): string => `skip-${category}`;

function makeRule(spec: SpecRule): Rule.RuleModule {
  const messages: Record<string, string> = {};
  if (spec.message !== undefined) messages.migrate = spec.message;
  if (spec.message !== undefined) messages["migrate-nofix"] = `${spec.message} [no-fix: comment]`;
  messages["invalid-utf8"] = INVALID_UTF8_MESSAGE;
  messages["unverified-utf8"] = UNVERIFIED_UTF8_MESSAGE;
  for (const [category, { message }] of Object.entries(skipCategories)) {
    messages[skipMessageId(category)] = `${message} [skip: ${category}]`;
  }
  return {
    meta: {
      type: "problem",
      docs: {
        description: spec.message
          ? `Report LaunchDarkly ${spec.id} calls that can migrate to OpenFeature`
          : `Report LaunchDarkly calls of rule ${spec.id} that need manual migration`,
        url: `${DOCS_URL}#${spec.id}`,
      },
      fixable: "code",
      schema: [],
      messages,
    },
    create(context) {
      return {
        "Program:exit"() {
          const { sourceCode } = context;
          const utf8 = utf8Verdict(sourceCode, context.physicalFilename);
          if (utf8) {
            // Every enabled fldlint rule reports it once, with no fix, so turning one rule
            // off or down cannot hide the file; the severity is each rule's own.
            context.report({ loc: { line: 1, column: 0 }, messageId: utf8 });
            return;
          }
          for (const { site, result } of findings(sourceCode, context.filename === context.physicalFilename ? context.physicalFilename : "")) {
            if (site.ruleId !== spec.id) continue;
            // getLocFromIndex yields 1-based line and 0-based UTF-16 column, which
            // ESLint prints 1-based: the spec's column.
            const loc = {
              start: sourceCode.getLocFromIndex(site.range[0]),
              end: sourceCode.getLocFromIndex(site.range[1]),
            };
            if (result.kind === "rewrite") {
              const { edit } = result;
              context.report({
                loc,
                messageId: "migrate",
                data: { key: site.keyText ?? "" },
                fix: (fixer) => fixer.replaceTextRange(edit.range, edit.text),
              });
            } else if (result.kind === "unfixable") {
              // A comment inside the call has no home in the rewrite: report, no fix.
              context.report({ loc, messageId: "migrate-nofix", data: { key: site.keyText ?? "" } });
            } else {
              context.report({ loc, messageId: skipMessageId(result.category) });
            }
          }
        },
      };
    },
  };
}

/** One ESLint rule per spec rule id that has JS methods; Go-only ids (int-variation, ...) are omitted. */
export function makeRules(): Record<string, Rule.RuleModule> {
  return Object.fromEntries(specRules.filter((r) => r.languages.js).map((r) => [r.id, makeRule(r)]));
}
