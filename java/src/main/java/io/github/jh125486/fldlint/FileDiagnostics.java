package io.github.jh125486.fldlint;

import org.openrewrite.Column;
import org.openrewrite.DataTable;
import org.openrewrite.Recipe;

/**
 * One row per file the recipe did not analyze, such as a file that is not valid UTF-8
 * (spec/contracts/invalid-utf8.md). These are file-level diagnostics, not call-site skip
 * categories.
 */
public class FileDiagnostics extends DataTable<FileDiagnostics.Row> {

  public FileDiagnostics(Recipe recipe) {
    super(
        recipe,
        "File diagnostics",
        "Files that were not analyzed and are left unchanged, with the reason.");
  }

  /** A file-level diagnostic. */
  public static class Row {
    @Column(displayName = "Source path", description = "The file that was not analyzed.")
    public final String sourcePath;

    @Column(displayName = "Kind", description = "The diagnostic kind, such as invalid-utf8.")
    public final String kind;

    @Column(displayName = "Message", description = "The diagnostic text.")
    public final String message;

    public Row(String sourcePath, String kind, String message) {
      this.sourcePath = sourcePath;
      this.kind = kind;
      this.message = message;
    }
  }
}
