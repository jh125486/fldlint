// SPDX-License-Identifier: MIT
import { readFileSync } from "node:fs";
import type { Rule, SourceCode } from "eslint";
import { detect, INVALID_UTF8_MESSAGE, isValidUtf8, mayBeInvalidUtf8, plan, type CallSite, type ScopeManager } from "@fldlint/core";
import { rules as specRules, skipCategories, type PlanResult, type Rule as SpecRule } from "@fldlint/spec";

interface Finding {
  site: CallSite;
  result: PlanResult;
}

const DOCS_URL = "https://github.com/jh125486/fldlint/tree/main/js/packages/eslint-plugin";

// One detect() per file, shared by every fldlint rule (about 15 of them).
const cache = new WeakMap<object, Finding[]>();

function findings(sourceCode: SourceCode): Finding[] {
  let found = cache.get(sourceCode);
  if (!found) {
    // ESLint strips a leading BOM from sourceCode.text, as core does; ranges agree.
    // The ESTree/scope types differ nominally from typescript-eslint's; the shapes are the same.
    found = detect(
      sourceCode.ast as never,
      sourceCode.scopeManager as unknown as ScopeManager,
      sourceCode.text,
      sourceCode.visitorKeys as never,
    ).map((site) => ({ site, result: plan(site) }));
    cache.set(sourceCode, found);
  }
  return found;
}

// Per file: the invalid-UTF-8 verdict, shared by every fldlint rule.
const invalidUtf8 = new WeakMap<object, boolean>();

/**
 * ESLint hands rules text it has already decoded, with invalid bytes as U+FFFD, so a
 * fix would write U+FFFD back (spec/contracts/invalid-utf8.md). Text without U+FFFD was
 * valid; otherwise the bytes at the file's name decide (also for --stdin with
 * --stdin-filename when that path exists), and a file that cannot be read counts as invalid.
 */
function isInvalidUtf8(sourceCode: SourceCode, filename: string): boolean {
  let invalid = invalidUtf8.get(sourceCode);
  if (invalid === undefined) {
    invalid = mayBeInvalidUtf8(sourceCode.text);
    if (invalid) {
      try {
        invalid = !isValidUtf8(readFileSync(filename));
      } catch {
        // No file at that name (virtual or stdin without a real path): not verifiable, so never modify it.
      }
    }
    invalidUtf8.set(sourceCode, invalid);
  }
  return invalid;
}

const skipMessageId = (category: string): string => `skip-${category}`;

function makeRule(spec: SpecRule): Rule.RuleModule {
  const messages: Record<string, string> = {};
  if (spec.message !== undefined) messages.migrate = spec.message;
  if (spec.message !== undefined) messages["migrate-nofix"] = `${spec.message} [no-fix: comment]`;
  messages["invalid-utf8"] = INVALID_UTF8_MESSAGE;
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
          if (isInvalidUtf8(sourceCode, context.physicalFilename)) {
            // Every enabled fldlint rule reports it once, with no fix, so turning one rule
            // off or down cannot hide the file; the severity is each rule's own.
            context.report({ loc: { line: 1, column: 0 }, messageId: "invalid-utf8" });
            return;
          }
          for (const { site, result } of findings(sourceCode)) {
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
