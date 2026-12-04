import { rules, skipCategories } from "@fldlint/spec";
import { analyze, applyEdits, INVALID_UTF8_MESSAGE, mayBeInvalidUtf8, nodeModuleHost, nonOverlapping, type ModuleCache } from "@fldlint/core";
import type { Edit } from "@fldlint/spec";

/** Safety cap on passes; nesting depth N needs N passes, so this is far beyond real code. */
const MAX_PASSES = 100;

export interface RunResult {
  /** New source, or `null` when nothing was rewritten (file stays untouched). */
  output: string | null;
  /** Skip and parse-failure lines, in the shared text shape, in source order. */
  reports: string[];
}

// Cross-file client proofs (ADR 013); entries revalidate against the files on every use.
const moduleCache: ModuleCache = new Map();

function rewritePass(source: string, filePath: string, modulePath: string | undefined) {
  // With the file's absolute path, a client imported through a relative specifier is proven
  // from the module it names, read from disk. Without it, imported receivers are never proven.
  const findings = modulePath === undefined ? analyze(source, filePath) : analyze(source, modulePath, nodeModuleHost, moduleCache);
  const edits: Edit[] = [];
  for (const f of findings) if (f.result.kind === "rewrite") edits.push(f.result.edit);
  if (edits.length === 0) return { findings, next: source };
  // analyze() reports ranges in the coordinates of `source` as given (BOM
  // included), so edits apply to it directly and the BOM stays in place.
  return { findings, next: applyEdits(source, nonOverlapping(edits)) };
}

/**
 * The whole codemod, as a pure function: every rewrite and every skip decision
 * comes from `@fldlint/core`; nothing is re-implemented here. Nested rewrites
 * need more than one pass, so it runs to a fixed point (like `eslint --fix`).
 * A file that does not parse, or that has not settled after the pass cap, is
 * left untouched and reported.
 */
export function runCodemod(source: string, filePath: string, maxPasses = MAX_PASSES, modulePath?: string): RunResult {
  // The host hands over decoded text; an invalid byte arrives as U+FFFD and cannot be
  // checked against the file's bytes here, so such text is never rewritten
  // (spec/contracts/invalid-utf8.md, step 3).
  if (mayBeInvalidUtf8(source)) return { output: null, reports: [`${filePath}  invalid-utf8  ${INVALID_UTF8_MESSAGE}`] };
  let current = source;
  const reports: string[] = [];
  try {
    let settled = false;
    for (let pass = 0; pass < maxPasses; pass++) {
      const { findings, next } = rewritePass(current, filePath, modulePath);
      if (pass === 0) {
        // Positions refer to the original file, so only the first pass reports.
        for (const { site, result } of findings) {
          if (result.kind === "unfixable") {
            const message = (rules.find((r) => r.id === result.ruleId)?.message ?? result.ruleId).replace("{{key}}", () => site.keyText ?? "");
            reports.push(`${filePath}:${site.line}:${site.col}  ${result.ruleId}  ${message} [no-fix: comment]`);
            continue;
          }
          if (result.kind !== "skip") continue;
          const message = skipCategories[result.category]?.message ?? result.category;
          reports.push(`${filePath}:${site.line}:${site.col}  ${result.ruleId}  ${message} [skip: ${result.category}]`);
        }
      }
      if (next === current) {
        settled = true;
        break;
      }
      current = next;
    }
    if (!settled) {
      // Never hand back a partial rewrite: keep the original text.
      return {
        output: null,
        reports: [`${filePath}  max-passes  rewrites still pending after ${maxPasses} passes, left unchanged`],
      };
    }
  } catch (err) {
    const msg = err instanceof Error ? err.message.split("\n")[0] : String(err);
    return { output: null, reports: [`${filePath}  parse-error  could not analyze file, left unchanged: ${msg}`] };
  }
  return { output: current === source ? null : current, reports };
}
