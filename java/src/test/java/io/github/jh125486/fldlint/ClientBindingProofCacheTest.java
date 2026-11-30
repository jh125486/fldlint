package io.github.jh125486.fldlint;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.openrewrite.java.Assertions.java;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import org.junit.jupiter.api.Test;

/**
 * The binding proof keeps per-file and per-class-body facts between the calls of one file. These
 * tests put many calls with different answers in one file, so a fact computed for one call that
 * leaked into another would change a result. The expected values are what the proof answered before
 * any caching: the cache must not change them.
 */
class ClientBindingProofCacheTest {
  private static final String IMPORTS =
      "package flags;\n"
          + "\n"
          + "import com.launchdarkly.sdk.LDContext;\n"
          + "import com.launchdarkly.sdk.server.LDClient;\n"
          + "import dev.openfeature.sdk.Client;\n"
          + "import dev.openfeature.sdk.OpenFeatureAPI;\n"
          + "import java.util.function.Supplier;\n"
          + "\n";

  private static final String MAKE = "OpenFeatureAPI.getInstance().getClient(\"c\")";
  private static final String CALL = "ld.boolVariation(\"k\", LDContext.create(u), false)";

  private static String source(String... lines) {
    StringBuilder sb = new StringBuilder(IMPORTS);
    for (String line : lines) {
      sb.append(line).append('\n');
    }
    return sb.toString();
  }

  /** The skip category of every call, in source order, over all sources of one recipe run. */
  private static List<String> skips(String... sources) {
    final List<LaunchDarklyUsage.Row> rows = new ArrayList<LaunchDarklyUsage.Row>();
    List<org.openrewrite.test.SourceSpecs> specs =
        new ArrayList<org.openrewrite.test.SourceSpecs>();
    for (String s : sources) {
      specs.add(java(s, spec -> spec.after(actual -> actual)));
    }
    new Runner(rows).run(specs);
    List<String> skips = new ArrayList<String>();
    for (LaunchDarklyUsage.Row r : rows) {
      skips.add(r.skip);
    }
    return skips;
  }

  /** The receiver of every rewritten call, in source order: which client each call was bound to. */
  private static List<String> chosen(String source) {
    final String[] after = {null};
    new Runner(new ArrayList<LaunchDarklyUsage.Row>())
        .migrate(
            java(
                source,
                spec ->
                    spec.after(actual -> {
                      after[0] = actual;
                      return actual;
                    })));
    List<String> names = new ArrayList<String>();
    java.util.regex.Matcher m =
        java.util.regex.Pattern.compile("(\\w+)\\.getBooleanValue\\(").matcher(after[0]);
    while (m.find()) {
      names.add(m.group(1));
    }
    return names;
  }

  /** The recipe test harness, with the data table captured. */
  private static final class Runner implements org.openrewrite.test.RewriteTest {
    private final List<LaunchDarklyUsage.Row> rows;

    Runner(List<LaunchDarklyUsage.Row> rows) {
      this.rows = rows;
    }

    void migrate(org.openrewrite.test.SourceSpecs spec) {
      rewriteRun(
          s -> s.parser(FixtureParsers.forCase("")).recipe(new BoolVariationToOpenFeature()), spec);
    }

    void run(List<org.openrewrite.test.SourceSpecs> specs) {
      rewriteRun(
          s ->
              s.parser(FixtureParsers.forCase(""))
                  .recipe(new FindLaunchDarklyUsage())
                  .dataTable(LaunchDarklyUsage.Row.class, rows::addAll),
          specs.toArray(new org.openrewrite.test.SourceSpecs[0]));
    }
  }

  private static List<String> list(String... skips) {
    return Arrays.asList(skips);
  }

  @Test
  void callsOfOneClassAreEachProvenAgainstTheirOwnScope() {
    // field only; a local declared before; a local declared after the call; a shadowing
    // parameter of a non-Client type; then the field again.
    String src =
        source(
            "public class Checkout {",
            "    private final Client client = " + MAKE + ";",
            "    boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "    boolean b(LDClient ld, String u) {",
            "        Client mine = " + MAKE + ";",
            "        return " + CALL + ";",
            "    }",
            "    boolean c(LDClient ld, String u) {",
            "        boolean on = " + CALL + ";",
            "        Client late = " + MAKE + ";",
            "        return on;",
            "    }",
            "    boolean d(LDClient ld, String u, String client) { return " + CALL + "; }",
            "    boolean e(LDClient ld, String u) { return " + CALL + "; }",
            "}");
    assertEquals(list("", "", "", "unbound-client", ""), skips(src));
    assertEquals(list("client", "mine", "client", "client"), chosen(src));
  }

  @Test
  void twoClientFieldsGiveUpEveryCallOfTheClassButNotOfTheNext() {
    String src =
        source(
            "public class Two {",
            "    private final Client one = " + MAKE + ";",
            "    private final Client two = " + MAKE + ";",
            "    boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "    boolean b(LDClient ld, String u) { return " + CALL + "; }",
            "}",
            "class One {",
            "    private final Client only = " + MAKE + ";",
            "    boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "}",
            "class None {",
            "    boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "}");
    assertEquals(list("unbound-client", "unbound-client", "", "unbound-client"), skips(src));
  }

  @Test
  void nestedClassFieldBeatsTheOuterOneAndASiblingSeesTheOuter() {
    String src =
        source(
            "public class Outer {",
            "    private final Client outer = " + MAKE + ";",
            "    class Inner {",
            "        private final Client inner = " + MAKE + ";",
            "        boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "        boolean b(LDClient ld, String u) { return " + CALL + "; }",
            "    }",
            "    class Sibling {",
            "        boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "    }",
            "    boolean top(LDClient ld, String u) { return " + CALL + "; }",
            "}");
    assertEquals(list("", "", "", ""), skips(src));
    assertEquals(list("inner", "inner", "outer", "outer"), chosen(src));
  }

  @Test
  void staticNestedClassCannotReachTheOuterInstanceFieldButTheOuterMethodCan() {
    String src =
        source(
            "public class Outer {",
            "    private final Client outer = " + MAKE + ";",
            "    static class Nested {",
            "        boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "        boolean b(LDClient ld, String u) { return " + CALL + "; }",
            "    }",
            "    boolean top(LDClient ld, String u) { return " + CALL + "; }",
            "}");
    assertEquals(list("unbound-client", "unbound-client", ""), skips(src));
  }

  @Test
  void anonymousClassFieldThatIsNotAClientShadowsTheOuterClientForEveryCallInIt() {
    String src =
        source(
            "public class Outer {",
            "    private final Client client = " + MAKE + ";",
            "    Object f(LDClient ld, String u) {",
            "        return new Object() {",
            "            String client = \"x\";",
            "            boolean a() { return " + CALL + "; }",
            "            boolean b() { return " + CALL + "; }",
            "        };",
            "    }",
            "    Object g(LDClient ld, String u) {",
            "        return new Object() {",
            "            boolean a() { return " + CALL + "; }",
            "        };",
            "    }",
            "}");
    assertEquals(list("unbound-client", "unbound-client", ""), skips(src));
    assertEquals(list("client"), chosen(src));
  }

  @Test
  void anonymousClassWithItsOwnClientFieldBeatsTheOuterField() {
    String src =
        source(
            "public class Outer {",
            "    private final Client outer = " + MAKE + ";",
            "    Object f(LDClient ld, String u) {",
            "        return new Object() {",
            "            private final Client mine = " + MAKE + ";",
            "            boolean a() { return " + CALL + "; }",
            "            boolean b() { return " + CALL + "; }",
            "        };",
            "    }",
            "}");
    assertEquals(list("", ""), skips(src));
    assertEquals(list("mine", "mine"), chosen(src));
  }

  @Test
  void instanceAndStaticMembersDecideEachCallOfTheSameFieldSeparately() {
    String src =
        source(
            "public class Mixed {",
            "    private final Client client = " + MAKE + ";",
            "    static boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "    boolean b(LDClient ld, String u) { return " + CALL + "; }",
            "    static boolean c(LDClient ld, String u) { return " + CALL + "; }",
            "    boolean d(LDClient ld, String u) { return " + CALL + "; }",
            "}");
    assertEquals(list("unbound-client", "", "unbound-client", ""), skips(src));
  }

  @Test
  void fieldInitializersSeeOnlyEarlierClientFieldsWhateverTheCallOrder() {
    String src =
        source(
            "public class Order {",
            "    static LDClient ld;",
            "    private final boolean before = ld.boolVariation(\"k\", LDContext.create(\"u\"), false);",
            "    private final Client first = " + MAKE + ";",
            "    private final boolean after = ld.boolVariation(\"k\", LDContext.create(\"u\"), false);",
            "    boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "}",
            "class At {",
            "    static LDClient ld;",
            "    static Client wrap(boolean b) { return null; }",
            "    private final Client client = wrap(ld.boolVariation(\"k\", LDContext.create(\"u\"), false));",
            "}");
    // An initializer may not read a field declared at or after it, itself included; a method
    // may read it.
    assertEquals(list("unbound-client", "", "", "unbound-client"), skips(src));
  }

  @Test
  void aReassignmentOfOneNameDoesNotMakeAnotherCapturedLocalUnbound() {
    String src =
        source(
            "public class Captured {",
            "    Supplier<Boolean> a(LDClient ld, String u) {",
            "        Client moved = " + MAKE + ";",
            "        moved = " + MAKE + ";",
            "        return () -> " + CALL + ";",
            "    }",
            "    Supplier<Boolean> b(LDClient ld, String u) {",
            "        Client steady = " + MAKE + ";",
            "        return () -> " + CALL + ";",
            "    }",
            "    Supplier<Boolean> c(LDClient ld, String u) {",
            "        Client steady = " + MAKE + ";",
            "        return () -> " + CALL + ";",
            "    }",
            "}");
    assertEquals(list("unbound-client", "", ""), skips(src));
  }

  @Test
  void aPatternBindingNamedLikeTheClientBlocksCallsBeforeAndAfterIt() {
    String src =
        source(
            "public class Pattern {",
            "    private final Client client = " + MAKE + ";",
            "    boolean before(LDClient ld, String u) { return " + CALL + "; }",
            "    boolean p(Object o) { return o instanceof String client; }",
            "    boolean after(LDClient ld, String u) { return " + CALL + "; }",
            "}",
            "class Other {",
            "    private final Client other = " + MAKE + ";",
            "    boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "}");
    assertEquals(list("unbound-client", "unbound-client", ""), skips(src));
  }

  @Test
  void nothingIsRememberedFromOneFileToTheNext() {
    String blocked =
        source(
            "public class A {",
            "    private final Client client = " + MAKE + ";",
            "    boolean p(Object o) { return o instanceof String client; }",
            "    boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "}");
    String clean =
        source(
            "public class B {",
            "    private final Client client = " + MAKE + ";",
            "    boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "}");
    assertEquals(list("unbound-client", ""), skips(blocked, clean));
    assertEquals(list("", "unbound-client"), skips(clean, blocked));
    // A type named ImmutableContext in one file must not block the rewrite in another.
    String clash =
        source(
            "public class C {",
            "    private final Client client = " + MAKE + ";",
            "    boolean a(LDClient ld, String u) { return " + CALL + "; }",
            "}",
            "class ImmutableContext {}");
    assertEquals(list("unbound-client", ""), skips(clash, clean));
    assertEquals(list("", "unbound-client"), skips(clean, clash));
    // The same input in a second run gives the same answers.
    assertEquals(skips(blocked, clean), skips(blocked, clean));
  }
}
