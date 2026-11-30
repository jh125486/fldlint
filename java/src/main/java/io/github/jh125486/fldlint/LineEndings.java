package io.github.jh125486.fldlint;

import java.util.HashMap;
import java.util.Map;
import java.util.UUID;
import org.openrewrite.ExecutionContext;
import org.openrewrite.java.JavaIsoVisitor;
import org.openrewrite.java.tree.J;
import org.openrewrite.java.tree.Space;

/**
 * Keeps the lines a recipe inserts in the file's own line-ending style. OpenRewrite adds an import
 * with an LF-terminated prefix, which turns a CRLF file into one with mixed endings. Existing lines
 * are never touched: only the prefix of an import that was not in the original file changes.
 */
final class LineEndings {
  private LineEndings() {}

  /** The file's style: CRLF when CRLF line endings are at least as common as bare LF. */
  static String styleOf(String source) {
    int crlf = 0;
    int lf = 0;
    for (int i = source.indexOf('\n'); i >= 0; i = source.indexOf('\n', i + 1)) {
      if (i > 0 && source.charAt(i - 1) == '\r') {
        crlf++;
      } else {
        lf++;
      }
    }
    return crlf > 0 && crlf >= lf ? "\r\n" : "\n";
  }

  /** Each import's prefix whitespace by id, as the file has it. */
  static Map<UUID, String> importPrefixes(J.CompilationUnit cu) {
    Map<UUID, String> prefixes = new HashMap<UUID, String>();
    for (J.Import i : cu.getImports()) {
      prefixes.put(i.getId(), i.getPrefix().getWhitespace());
    }
    return prefixes;
  }

  /**
   * Rewrites the line endings in the prefix of every import that is new or whose prefix the recipe
   * changed. AddImport puts the new import's line break on the prefix of the import after it.
   */
  static JavaIsoVisitor<ExecutionContext> normalizeNewImports(
      final Map<UUID, String> original, final String eol) {
    return new JavaIsoVisitor<ExecutionContext>() {
      @Override
      public J.Import visitImport(J.Import imp, ExecutionContext ctx) {
        J.Import i = super.visitImport(imp, ctx);
        Space prefix = i.getPrefix();
        String ws = prefix.getWhitespace();
        if (ws.equals(original.get(i.getId()))) {
          return i;
        }
        String fixed = ws.replace("\r\n", "\n").replace("\n", eol);
        return fixed.equals(ws) ? i : i.withPrefix(prefix.withWhitespace(fixed));
      }
    };
  }
}
