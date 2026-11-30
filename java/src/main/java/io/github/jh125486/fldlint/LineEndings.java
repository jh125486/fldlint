package io.github.jh125486.fldlint;

import java.util.HashSet;
import java.util.Set;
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

  /** The ids of the imports the file starts with. */
  static Set<UUID> importIds(J.CompilationUnit cu) {
    Set<UUID> ids = new HashSet<UUID>();
    for (J.Import i : cu.getImports()) {
      ids.add(i.getId());
    }
    return ids;
  }

  /** Rewrites the line endings in the prefix of every import not among {@code existing}. */
  static JavaIsoVisitor<ExecutionContext> normalizeNewImports(
      final Set<UUID> existing, final String eol) {
    return new JavaIsoVisitor<ExecutionContext>() {
      @Override
      public J.Import visitImport(J.Import imp, ExecutionContext ctx) {
        J.Import i = super.visitImport(imp, ctx);
        if (existing.contains(i.getId())) {
          return i;
        }
        Space prefix = i.getPrefix();
        String ws = prefix.getWhitespace();
        String fixed = ws.replace("\r\n", "\n").replace("\n", eol);
        return fixed.equals(ws) ? i : i.withPrefix(prefix.withWhitespace(fixed));
      }
    };
  }
}
