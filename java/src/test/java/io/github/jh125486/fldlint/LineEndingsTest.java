package io.github.jh125486.fldlint;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.openrewrite.java.Assertions.java;

import java.util.Collections;
import java.util.UUID;
import org.junit.jupiter.api.Test;
import org.openrewrite.marker.Marker;
import org.openrewrite.style.GeneralFormatStyle;
import org.openrewrite.style.NamedStyles;
import org.openrewrite.test.RewriteTest;

/**
 * Inserted import lines take the file's line-ending style; existing lines are left alone. Under
 * rewrite-maven-plugin the detected style comes from the whole project, so the tests pin an LF
 * style on every source, whatever the file itself uses.
 */
class LineEndingsTest implements RewriteTest {
  private static final String CALL =
      "        return ld.boolVariation(\"k\", LDContext.create(u), false);";
  private static final String REWRITTEN =
      "        return client.getBooleanValue(\"k\", false, new ImmutableContext(u)).booleanValue();";
  private static final String CLIENT =
      "    private final Client client = OpenFeatureAPI.getInstance().getClient(\"c\");";

  /** The project-wide style a file is printed with, here always LF. */
  private static Marker projectStyle() {
    return new NamedStyles(
        UUID.randomUUID(),
        "test",
        "test",
        "test",
        Collections.<String>emptySet(),
        Collections.singletonList(new GeneralFormatStyle(false)));
  }

  /** The lines joined and ended by {@code eols}, cycled; the last line ends the file. */
  private static String join(String[] eols, String... lines) {
    StringBuilder sb = new StringBuilder();
    for (int i = 0; i < lines.length; i++) {
      sb.append(lines[i]).append(eols[i % eols.length]);
    }
    return sb.toString();
  }

  private static String[] eols(int crlf, int lf) {
    String[] e = new String[crlf + lf];
    for (int i = 0; i < e.length; i++) {
      e[i] = i < crlf ? "\r\n" : "\n";
    }
    return e;
  }

  private void migrate(String before, String after) {
    rewriteRun(
        spec -> spec.parser(FixtureParsers.forCase("")).recipe(new BoolVariationToOpenFeature()),
        java(before, after, s -> s.markers(projectStyle())));
  }

  private static String[] sample(boolean migrated) {
    if (!migrated) {
      return new String[] {
        "package flags;",
        "",
        "import com.launchdarkly.sdk.LDContext;",
        "import com.launchdarkly.sdk.server.LDClient;",
        "import dev.openfeature.sdk.Client;",
        "import dev.openfeature.sdk.OpenFeatureAPI;",
        "",
        "public class Checkout {",
        CLIENT,
        "",
        "    boolean f(LDClient ld, String u) {",
        CALL,
        "    }",
        "}"
      };
    }
    return new String[] {
      "package flags;",
      "",
      "import com.launchdarkly.sdk.server.LDClient;",
      "import dev.openfeature.sdk.Client;",
      "import dev.openfeature.sdk.ImmutableContext;",
      "import dev.openfeature.sdk.OpenFeatureAPI;",
      "",
      "public class Checkout {",
      CLIENT,
      "",
      "    boolean f(LDClient ld, String u) {",
      REWRITTEN,
      "    }",
      "}"
    };
  }

  private void check(String[] eols) {
    migrate(join(eols, sample(false)), join(eols, sample(true)));
  }

  @Test
  void lfFileStaysAllLf() {
    check(eols(0, 1));
  }

  @Test
  void crlfFileStaysAllCrlf() {
    // ImmutableContext sorts before the existing OpenFeatureAPI import: its line break is that
    // import's prefix, which the recipe rewrites.
    check(eols(1, 0));
  }

  @Test
  void mostlyCrlfFileKeepsItsLfLinesAndGetsCrlfImport() {
    // 11 CRLF lines (through the blank before the method), then LF lines.
    check(eols(11, 3));
  }

  @Test
  void mostlyLfFileKeepsItsCrlfLinesAndGetsLfImport() {
    String[] e = new String[14];
    for (int i = 0; i < e.length; i++) {
      e[i] = i < 11 ? "\n" : "\r\n";
    }
    migrate(join(e, sample(false)), join(e, sample(true)));
  }

  @Test
  void aFileWithOneImportKeepsCrlf() {
    String[] e = eols(1, 0);
    String before =
        join(
            e,
            "package flags;",
            "",
            "import com.launchdarkly.sdk.LDContext;",
            "",
            "public class Checkout {",
            "    private final dev.openfeature.sdk.Client client ="
                + " dev.openfeature.sdk.OpenFeatureAPI.getInstance().getClient(\"c\");",
            "",
            "    boolean f(com.launchdarkly.sdk.server.LDClient ld, String u) {",
            CALL,
            "    }",
            "}");
    String after =
        join(
            e,
            "package flags;",
            "",
            "import dev.openfeature.sdk.ImmutableContext;",
            "",
            "public class Checkout {",
            "    private final dev.openfeature.sdk.Client client ="
                + " dev.openfeature.sdk.OpenFeatureAPI.getInstance().getClient(\"c\");",
            "",
            "    boolean f(com.launchdarkly.sdk.server.LDClient ld, String u) {",
            REWRITTEN,
            "    }",
            "}");
    migrate(before, after);
  }

  @Test
  void separateImportBlocksKeepCrlf() {
    String[] e = eols(1, 0);
    String before =
        join(
            e,
            "package flags;",
            "",
            "import com.launchdarkly.sdk.LDContext;",
            "import com.launchdarkly.sdk.server.LDClient;",
            "",
            "import dev.openfeature.sdk.Client;",
            "import dev.openfeature.sdk.OpenFeatureAPI;",
            "",
            "public class Checkout {",
            CLIENT,
            "",
            "    boolean f(LDClient ld, String u) {",
            CALL,
            "    }",
            "}");
    String after =
        join(
            e,
            "package flags;",
            "",
            "import com.launchdarkly.sdk.server.LDClient;",
            "",
            "import dev.openfeature.sdk.Client;",
            "import dev.openfeature.sdk.ImmutableContext;",
            "import dev.openfeature.sdk.OpenFeatureAPI;",
            "",
            "public class Checkout {",
            CLIENT,
            "",
            "    boolean f(LDClient ld, String u) {",
            REWRITTEN,
            "    }",
            "}");
    migrate(before, after);
  }

  @Test
  void aFileWithNoPackageKeepsCrlf() {
    String[] e = eols(1, 0);
    String before =
        join(
            e,
            "import com.launchdarkly.sdk.LDContext;",
            "import com.launchdarkly.sdk.server.LDClient;",
            "import dev.openfeature.sdk.Client;",
            "import dev.openfeature.sdk.OpenFeatureAPI;",
            "",
            "public class Checkout {",
            CLIENT,
            "",
            "    boolean f(LDClient ld, String u) {",
            CALL,
            "    }",
            "}");
    String after =
        join(
            e,
            "import com.launchdarkly.sdk.server.LDClient;",
            "import dev.openfeature.sdk.Client;",
            "import dev.openfeature.sdk.ImmutableContext;",
            "import dev.openfeature.sdk.OpenFeatureAPI;",
            "",
            "public class Checkout {",
            CLIENT,
            "",
            "    boolean f(LDClient ld, String u) {",
            REWRITTEN,
            "    }",
            "}");
    migrate(before, after);
  }

  @Test
  void aFileWithNoImportsKeepsCrlf() {
    String[] e = eols(1, 0);
    String before =
        join(
            e,
            "package flags;",
            "",
            "public class Checkout {",
            "    private final dev.openfeature.sdk.Client client ="
                + " dev.openfeature.sdk.OpenFeatureAPI.getInstance().getClient(\"c\");",
            "",
            "    boolean f(com.launchdarkly.sdk.server.LDClient ld, String u) {",
            "        return ld.boolVariation(\"k\", com.launchdarkly.sdk.LDContext.create(u), false);",
            "    }",
            "}");
    String after =
        join(
            e,
            "package flags;",
            "",
            "import dev.openfeature.sdk.ImmutableContext;",
            "",
            "public class Checkout {",
            "    private final dev.openfeature.sdk.Client client ="
                + " dev.openfeature.sdk.OpenFeatureAPI.getInstance().getClient(\"c\");",
            "",
            "    boolean f(com.launchdarkly.sdk.server.LDClient ld, String u) {",
            REWRITTEN,
            "    }",
            "}");
    migrate(before, after);
  }

  @Test
  void styleOfCountsCrlfAtLeastAsOftenAsLfAsCrlf() {
    assertEquals("\r\n", LineEndings.styleOf("a\r\nb\n"));
    assertEquals("\n", LineEndings.styleOf("a\r\nb\nc\n"));
    assertEquals("\n", LineEndings.styleOf("a"));
  }
}
