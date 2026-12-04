package io.github.jh125486.fldlint;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.openrewrite.java.Assertions.java;

import java.io.IOException;
import java.nio.charset.Charset;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.List;
import java.util.logging.Handler;
import java.util.logging.LogRecord;
import java.util.logging.Logger;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.openrewrite.ExecutionContext;
import org.openrewrite.InMemoryExecutionContext;
import org.openrewrite.SourceFile;
import org.openrewrite.internal.StringUtils;
import org.openrewrite.java.tree.J;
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
    // An in-memory source has no bytes to check.
    assertEquals(InvalidUtf8.UNVERIFIED, diagnostics.get(0).message);
  }

  private static final ExecutionContext CTX = new InMemoryExecutionContext();
  private static final Charset CP1252 = Charset.forName("windows-1252");

  private static byte[] latin1Source() {
    return String.format(CALL, "café").getBytes(StandardCharsets.ISO_8859_1);
  }

  private static SourceFile parse(String text, Path path, Charset charset) {
    SourceFile cu = FixtureParsers.forCase("").build().parse(text).findFirst().get();
    return cu.withSourcePath(path).withCharset(charset);
  }

  @Test
  void aGuessedNonUtf8CharsetIsCheckedAgainstTheBytesOnDisk(@TempDir Path dir) throws IOException {
    Path invalid = dir.resolve("Invalid.java");
    Files.write(invalid, latin1Source());
    Path valid = dir.resolve("Valid.java");
    Files.write(valid, String.format(CALL, "café").getBytes(StandardCharsets.UTF_8));
    Path other = dir.resolve("Other.java");
    Files.write(other, "class Other {}\n".getBytes(StandardCharsets.UTF_8));
    String text = new String(latin1Source(), CP1252);
    String validText = new String(Files.readAllBytes(valid), CP1252);

    assertEquals(InvalidUtf8.MESSAGE, InvalidUtf8.skipReason(parse(text, invalid, CP1252), CTX));
    assertNull(InvalidUtf8.skipReason(parse(validText, valid, CP1252), CTX));
    // A file that does not hold the text the recipe sees is never trusted.
    assertEquals(InvalidUtf8.UNVERIFIED, InvalidUtf8.skipReason(parse(text, other, CP1252), CTX));
    assertEquals(
        InvalidUtf8.UNVERIFIED,
        InvalidUtf8.skipReason(parse(text, dir.resolve("Missing.java"), CP1252), CTX));
  }

  @Test
  void aReplacementCharacterIsCheckedAgainstTheBytesOnDisk(@TempDir Path dir) throws IOException {
    String text = String.format(CALL, "caf" + InvalidUtf8.REPLACEMENT);
    Path valid = dir.resolve("Valid.java");
    Files.write(valid, text.getBytes(StandardCharsets.UTF_8));
    Path invalid = dir.resolve("Invalid.java");
    Files.write(invalid, String.format(CALL, "café").getBytes(StandardCharsets.ISO_8859_1));

    assertNull(InvalidUtf8.skipReason(parse(text, valid, StandardCharsets.UTF_8), CTX));
    assertEquals(
        InvalidUtf8.MESSAGE,
        InvalidUtf8.skipReason(parse(text, invalid, StandardCharsets.UTF_8), CTX));
  }

  /** Runs {@code body} with the multi-module root set to {@code dir}, where the source is found. */
  private static void withRoot(Path dir, byte[] onDisk, Runnable body) throws IOException {
    Path file = dir.resolve("flags").resolve("Checkout.java");
    Files.createDirectories(file.getParent());
    Files.write(file, onDisk);
    String old = System.getProperty("maven.multiModuleProjectDirectory");
    System.setProperty("maven.multiModuleProjectDirectory", dir.toString());
    try {
      body.run();
    } finally {
      if (old == null) {
        System.clearProperty("maven.multiModuleProjectDirectory");
      } else {
        System.setProperty("maven.multiModuleProjectDirectory", old);
      }
    }
  }

  @Test
  void aValidReplacementCharacterOnDiskIsRewritten(@TempDir Path dir) throws IOException {
    String source = String.format(CALL, "caf" + InvalidUtf8.REPLACEMENT);
    withRoot(
        dir,
        StringUtils.trimIndentPreserveCRLF(source).getBytes(StandardCharsets.UTF_8),
        () ->
            rewriteRun(
                spec ->
                    spec.parser(FixtureParsers.forCase(""))
                        .recipe(new BoolVariationToOpenFeature()),
                java(
                    source,
                    src ->
                        src.after(actual -> {
                          assertTrue(actual.contains("client.getBooleanValue"), actual);
                          return actual;
                        }))));
  }

  @Test
  void anInvalidFileOnDiskIsSkipped(@TempDir Path dir) throws IOException {
    String source = String.format(CALL, "caf" + InvalidUtf8.REPLACEMENT);
    withRoot(
        dir,
        String.format(CALL, "caf\u00e9").getBytes(StandardCharsets.ISO_8859_1),
        () ->
            rewriteRun(
                spec ->
                    spec.parser(FixtureParsers.forCase(""))
                        .recipe(new BoolVariationToOpenFeature()),
                java(source)));
  }

  private static final String TWO_CALLS =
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
          + "\n"
          + "    String g(LDClient ld, String u) {\n"
          + "        return ld.stringVariation(\"s\", LDContext.create(u), \"d\");\n"
          + "    }\n"
          + "    // %s\n"
          + "}\n";

  /** Runs the bool and string recipes in one run and expects both calls migrated, no warning. */
  private void migratesBothCallsWithoutWarning(
      String source, Charset charset, Path dir, byte[] onDisk) throws IOException {
    final List<String> logged = new ArrayList<String>();
    Handler handler =
        new Handler() {
          @Override
          public void publish(LogRecord record) {
            logged.add(record.getMessage());
          }

          @Override
          public void flush() {}

          @Override
          public void close() {}
        };
    Logger log = Logger.getLogger(InvalidUtf8.class.getName());
    log.addHandler(handler);
    try {
      withRoot(
          dir,
          onDisk,
          () ->
              rewriteRun(
                  spec ->
                      spec.parser(FixtureParsers.forCase(""))
                          .recipes(
                              new BoolVariationToOpenFeature(), new StringVariationToOpenFeature()),
                  java(
                      source,
                      src ->
                          src.mapBeforeRecipe(cu -> (J.CompilationUnit) cu.withCharset(charset))
                              .after(actual -> {
                                assertTrue(actual.contains("getBooleanValue"), actual);
                                assertTrue(actual.contains("getStringValue"), actual);
                                return actual;
                              }))));
    } finally {
      log.removeHandler(handler);
    }
    assertTrue(logged.isEmpty(), logged.toString());
  }

  @Test
  void aValidReplacementCharacterFileIsFullyMigratedByLaterRecipes(@TempDir Path dir)
      throws IOException {
    // The second recipe sees a tree the first already edited; it must reuse the first verdict.
    String source = String.format(TWO_CALLS, "caf" + InvalidUtf8.REPLACEMENT);
    migratesBothCallsWithoutWarning(
        source,
        StandardCharsets.UTF_8,
        dir,
        StringUtils.trimIndentPreserveCRLF(source).getBytes(StandardCharsets.UTF_8));
  }

  @Test
  void anAsciiFileWithAnIso88591CharsetIsFullyMigratedByLaterRecipes(@TempDir Path dir)
      throws IOException {
    String source = String.format(TWO_CALLS, "plain");
    migratesBothCallsWithoutWarning(
        source,
        StandardCharsets.ISO_8859_1,
        dir,
        StringUtils.trimIndentPreserveCRLF(source).getBytes(StandardCharsets.UTF_8));
  }

  @Test
  void aSourcePathIsAlsoResolvedAgainstAnAncestorOfTheWorkingDirectory() throws IOException {
    // Tests run in java/, so java/pom.xml is "java/pom.xml" from the repository root above it.
    Path pom = Paths.get("pom.xml");
    String text = new String(Files.readAllBytes(pom), CP1252);
    assertNull(
        InvalidUtf8.skipReason(parse(text, Paths.get("java").resolve("pom.xml"), CP1252), CTX));
  }

  @Test
  void theDiagnosticIsNotACallSiteSkipCategory() {
    assertFalse(
        io.github.jh125486.fldlint.spec.RulesGen.SKIP_CATEGORIES.containsKey("invalid-utf8"));
  }
}
