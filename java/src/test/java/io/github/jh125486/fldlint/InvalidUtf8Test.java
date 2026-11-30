package io.github.jh125486.fldlint;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.openrewrite.java.Assertions.java;

import java.util.ArrayList;
import java.util.List;
import org.junit.jupiter.api.Test;
import org.openrewrite.test.RecipeSpec;
import org.openrewrite.test.RewriteTest;

/** Files that are not valid UTF-8 are skipped untouched (spec/contracts/invalid-utf8.md). */
class InvalidUtf8Test implements RewriteTest {
  private static final String CALL =
      "package flags;\n"
          + "\n"
          + "import com.launchdarkly.sdk.LDContext;\n"
          + "import com.launchdarkly.sdk.server.LDClient;\n"
          + "import dev.openfeature.sdk.Client;\n"
          + "import dev.openfeature.sdk.OpenFeatureAPI;\n"
          + "\n"
          + "public class Checkout {\n"
          + "    private final Client client = OpenFeatureAPI.getInstance().getClient(\"c\");\n"
          + "\n"
          + "    boolean f(LDClient ld, String u) {\n"
          + "        return ld.boolVariation(\"k\", LDContext.create(u), false);\n"
          + "    }\n"
          + "    // %s\n"
          + "}\n";

  private static byte[] bytes(int... values) {
    byte[] out = new byte[values.length];
    for (int i = 0; i < values.length; i++) {
      out[i] = (byte) values[i];
    }
    return out;
  }

  @Test
  void isValidFollowsRfc3629() {
    Object[][] cases = {
      {"empty", bytes(), true},
      {"ascii", bytes(0x61), true},
      {"four-byte sequence", bytes(0xf0, 0x9f, 0x98, 0x80), true},
      {"bom then text", bytes(0xef, 0xbb, 0xbf, 0x61), true},
      {"U+FFFD as its own bytes", bytes(0xef, 0xbf, 0xbd), true},
      {"latin-1 byte", bytes(0x63, 0x61, 0x66, 0xe9), false},
      {"lone continuation byte", bytes(0x80), false},
      {"truncated sequence", bytes(0xe2, 0x82), false},
      {"overlong NUL", bytes(0xc0, 0x80), false},
      {"encoded surrogate", bytes(0xed, 0xa0, 0x80), false},
      {"above U+10FFFF", bytes(0xf4, 0x90, 0x80, 0x80), false},
      {"utf-16 text", bytes(0xff, 0xfe, 0x61, 0x00), false},
    };
    for (Object[] c : cases) {
      assertEquals(c[2], InvalidUtf8.isValid((byte[]) c[1]), (String) c[0]);
    }
  }

  @Test
  void textWithoutTheReplacementCharacterIsRewritten() {
    String before = String.format(CALL, "café");
    rewriteRun(
        spec -> spec.parser(FixtureParsers.forCase("")).recipe(new BoolVariationToOpenFeature()),
        java(
            before,
            src ->
                src.after(actual -> {
                  assertTrue(actual.contains("client.getBooleanValue"), actual);
                  return actual;
                })));
  }

  @Test
  void textThatMayBeFromInvalidBytesIsLeftUnchanged() {
    // An in-memory source has no bytes to verify, so it counts as invalid and is never rewritten.
    String source = String.format(CALL, "caf" + InvalidUtf8.REPLACEMENT);
    rewriteRun(
        spec -> spec.parser(FixtureParsers.forCase("")).recipe(new BoolVariationToOpenFeature()),
        java(source));
  }

  @Test
  void theUsageRecipeReportsAFileDiagnosticAndNoCallFindings() {
    final List<FileDiagnostics.Row> diagnostics = new ArrayList<FileDiagnostics.Row>();
    rewriteRun(
        (RecipeSpec spec) ->
            spec.parser(FixtureParsers.forCase(""))
                .recipe(new FindLaunchDarklyUsage())
                .dataTable(FileDiagnostics.Row.class, diagnostics::addAll),
        java(String.format(CALL, "caf" + InvalidUtf8.REPLACEMENT)));
    assertEquals(1, diagnostics.size());
    assertEquals("invalid-utf8", diagnostics.get(0).kind);
    assertEquals(InvalidUtf8.MESSAGE, diagnostics.get(0).message);
  }

  @Test
  void theDiagnosticIsNotACallSiteSkipCategory() {
    assertFalse(
        io.github.jh125486.fldlint.spec.RulesGen.SKIP_CATEGORIES.containsKey("invalid-utf8"));
  }
}
