package io.github.jh125486.fldlint;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.openrewrite.java.Assertions.java;

import org.junit.jupiter.api.Test;
import org.openrewrite.test.RewriteTest;

/** Inserted import lines take the file's line-ending style; existing lines are left alone. */
class LineEndingsTest implements RewriteTest {
  private static final String BEFORE =
      String.join(
          "\n",
          "package flags;",
          "",
          "import com.launchdarkly.sdk.LDContext;",
          "import com.launchdarkly.sdk.server.LDClient;",
          "import dev.openfeature.sdk.Client;",
          "import dev.openfeature.sdk.OpenFeatureAPI;",
          "",
          "public class Checkout {",
          "    private final Client client = OpenFeatureAPI.getInstance().getClient(\"c\");",
          "",
          "    boolean f(LDClient ld, String u) {",
          "        return ld.boolVariation(\"k\", LDContext.create(u), false);",
          "    }",
          "}",
          "");

  private static final String AFTER =
      BEFORE
          .replace("import com.launchdarkly.sdk.LDContext;\n", "")
          .replace(
              "import dev.openfeature.sdk.Client;\n",
              "import dev.openfeature.sdk.Client;\nimport dev.openfeature.sdk.ImmutableContext;\n")
          .replace(
              "return ld.boolVariation(\"k\", LDContext.create(u), false);",
              "return client.getBooleanValue(\"k\", false, new ImmutableContext(u)).booleanValue();");

  private static final String BODY_START = "    boolean f(";

  private void migrate(String before, String after) {
    rewriteRun(
        spec -> spec.parser(FixtureParsers.forCase("")).recipe(new BoolVariationToOpenFeature()),
        java(before, after));
  }

  /** The text with CRLF line endings throughout. */
  private static String crlf(String lf) {
    return lf.replace("\n", "\r\n");
  }

  /** The text with CRLF endings above the method and LF endings from it on. */
  private static String mostlyCrlf(String lf) {
    int cut = lf.indexOf(BODY_START);
    return crlf(lf.substring(0, cut)) + lf.substring(cut);
  }

  /** The text with LF endings above the method and CRLF endings from it on. */
  private static String mostlyLf(String lf) {
    int cut = lf.indexOf(BODY_START);
    return lf.substring(0, cut) + crlf(lf.substring(cut));
  }

  @Test
  void lfFileStaysAllLf() {
    migrate(BEFORE, AFTER);
    assertEquals(-1, AFTER.indexOf('\r'));
  }

  @Test
  void crlfFileStaysAllCrlf() {
    migrate(crlf(BEFORE), crlf(AFTER));
  }

  @Test
  void mixedFileWithMostlyCrlfGetsCrlfAndKeepsItsOtherLinesAsTheyAre() {
    migrate(mostlyCrlf(BEFORE), mostlyCrlf(AFTER));
  }

  @Test
  void mixedFileWithMostlyLfGetsLfAndKeepsItsOtherLinesAsTheyAre() {
    migrate(mostlyLf(BEFORE), mostlyLf(AFTER));
  }
}
