package io.github.jh125486.fldlint;

import io.github.jh125486.fldlint.planner.CallSite;
import io.github.jh125486.fldlint.planner.PlanResult;
import io.github.jh125486.fldlint.planner.Planner;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Random;
import java.util.stream.Collectors;
import org.junit.jupiter.api.Test;
import org.openrewrite.Cursor;
import org.openrewrite.InMemoryExecutionContext;
import org.openrewrite.Recipe;
import org.openrewrite.RecipeRun;
import org.openrewrite.SourceFile;
import org.openrewrite.internal.InMemoryLargeSourceSet;
import org.openrewrite.java.JavaIsoVisitor;
import org.openrewrite.java.tree.J;

/**
 * Timed harness for the Java engine: the planner, the client-binding proof and a whole recipe run
 * over generated sources. A plain JUnit harness with {@link System#nanoTime()} (no JMH, so no new
 * dependency). Not part of {@code task check}: the class name does not match surefire's default
 * includes, so {@code mvn verify} skips it. Run it with {@code task bench:java}, or by hand:
 *
 * <pre>./mvnw -B test -Dtest=FldlintBench -Dfldlint.bench.out=/path/java.json</pre>
 *
 * It prints one line per result and writes a JSON array to {@code fldlint.bench.out} (default:
 * {@code target/bench/java.json}). Inputs are generated from a fixed seed, so every run measures
 * the same text.
 */
class FldlintBench {
  private static final long SEED = 87L;
  private static final int[] SIZES = {1, 10, 100, 1000};

  /** Keeps the JIT from discarding the measured work. */
  private static volatile Object sink;

  private final List<String> results = new ArrayList<String>();

  /** Median of the per-run nanoseconds, after the warm-up runs. */
  private static long median(Runnable run, int warmup, int runs) {
    for (int i = 0; i < warmup; i++) {
      run.run();
    }
    long[] t = new long[runs];
    for (int i = 0; i < runs; i++) {
      long start = System.nanoTime();
      run.run();
      t[i] = System.nanoTime() - start;
    }
    Arrays.sort(t);
    return t[runs / 2];
  }

  private void record(String name, long nsPerOp, String unit, long size, long bytes, int runs) {
    System.out.printf("bench:java: %s: %d ns/op (%d %s)%n", name, nsPerOp, size, unit);
    results.add(
        String.format(
            "  {\"lang\": \"java\", \"name\": \"%s\", \"ns_per_op\": %d, \"runs\": %d,"
                + " \"input\": {\"unit\": \"%s\", \"size\": %d, \"bytes\": %d}}",
            name, nsPerOp, runs, unit, size, bytes));
  }

  /** The planner on one call site per outcome (one rewrite and each call-site skip). */
  private static CallSite[] plannerSites() {
    CallSite.Builder proven =
        CallSite.builder("bool-variation")
            .keyStatic(true)
            .contextShape(CallSite.ContextShape.SIMPLE)
            .defaultProven(true)
            .clientBound(true)
            .receiverPure(true);
    return new CallSite[] {
      proven.build(),
      CallSite.builder("bool-variation").keyStatic(false).build(),
      CallSite.builder("bool-variation")
          .keyStatic(true)
          .contextShape(CallSite.ContextShape.OTHER)
          .build(),
      CallSite.builder("bool-variation")
          .keyStatic(true)
          .contextShape(CallSite.ContextShape.SIMPLE)
          .defaultProven(true)
          .clientBound(false)
          .build(),
    };
  }

  private static final String[] SITE_NAMES = {
    "rewrite", "dynamic-key", "context-unproven", "unbound-client"
  };

  /**
   * One class with {@code calls} methods. Shapes cycle through a seeded draw: a static key, a
   * dynamic key, a call inside a lambda and one inside an anonymous class (those make the binding
   * proof walk more scopes), and a call whose client is shadowed.
   */
  static String source(int calls) {
    Random r = new Random(SEED);
    StringBuilder b = new StringBuilder();
    b.append("package flags;\n\n")
        .append("import com.launchdarkly.sdk.LDContext;\n")
        .append("import com.launchdarkly.sdk.server.LDClient;\n")
        .append("import dev.openfeature.sdk.Client;\n")
        .append("import dev.openfeature.sdk.OpenFeatureAPI;\n")
        .append("import java.util.function.Supplier;\n\n")
        .append("public class Checkout {\n")
        .append("  private final Client client = OpenFeatureAPI.getInstance().getClient(\"c\");\n");
    for (int i = 0; i < calls; i++) {
      b.append("\n  boolean f").append(i).append("(LDClient ld, String u, String k) {\n");
      // Method 0 is always a plain static-key call, so every size has a call the recipe rewrites.
      int shape = r.nextInt(5);
      switch (i == 0 ? 0 : shape) {
        case 0:
          b.append("    return ld.boolVariation(\"flag-").append(i);
          b.append("\", LDContext.create(u), false);\n");
          break;
        case 1:
          b.append("    return ld.boolVariation(k, LDContext.create(u), false);\n");
          break;
        case 2:
          b.append("    Supplier<Boolean> s = () -> ld.boolVariation(\"flag-").append(i);
          b.append("\", LDContext.create(u), false);\n    return s.get();\n");
          break;
        case 3:
          b.append("    Supplier<Boolean> s = new Supplier<Boolean>() {\n");
          b.append("      public Boolean get() {\n");
          b.append("        return ld.boolVariation(\"flag-").append(i);
          b.append("\", LDContext.create(u), false);\n      }\n    };\n    return s.get();\n");
          break;
        default:
          b.append("    Client client = OpenFeatureAPI.getInstance().getClient(\"x\");\n");
          b.append("    return ld.boolVariation(\"flag-").append(i);
          b.append("\", LDContext.create(u), false) && client != null;\n");
          break;
      }
      b.append("  }\n");
    }
    b.append("}\n");
    return b.toString();
  }

  private static List<SourceFile> parse(String source) {
    return FixtureParsers.forCase("").build().parse(source).collect(Collectors.toList());
  }

  /** Runs the call detector and the proof over every boolVariation call; returns how many. */
  private static int proveAll(SourceFile cu, boolean prove) {
    final int[] n = new int[1];
    new JavaIsoVisitor<Integer>() {
      @Override
      public J.MethodInvocation visitMethodInvocation(J.MethodInvocation m, Integer p) {
        if ("boolVariation".equals(m.getSimpleName()) && m.getMethodType() != null) {
          n[0]++;
          if (prove) {
            Cursor c = getCursor();
            sink = ClientBindingProof.prove(c);
          }
        }
        return super.visitMethodInvocation(m, p);
      }
    }.visit(cu, 0);
    return n[0];
  }

  @Test
  void bench() throws IOException {
    // Planner.plan: one call, per outcome.
    CallSite[] sites = plannerSites();
    for (int s = 0; s < sites.length; s++) {
      final CallSite site = sites[s];
      final int batch = 100_000;
      long ns =
          median(
                  new Runnable() {
                    @Override
                    public void run() {
                      for (int i = 0; i < batch; i++) {
                        PlanResult res = Planner.plan(site);
                        sink = res;
                      }
                    }
                  },
                  20,
                  15)
              / batch;
      record("planner/plan/" + SITE_NAMES[s], ns, "calls", 1, 0, 15);
    }

    // The binding proof and a whole recipe run, on N calls in one class.
    for (int n : SIZES) {
      String src = source(n);
      final List<SourceFile> cus = parse(src);
      final int calls = proveAll(cus.get(0), false);
      // Fail clearly when the work would be skipped (missing SDK types, a broken detector).
      if (calls != n) {
        throw new IllegalStateException(
            "bench input: expected " + n + " type-attributed boolVariation calls, found " + calls);
      }
      if (runRecipe(new BoolVariationToOpenFeature(), cus)
          .getChangeset()
          .getAllResults()
          .isEmpty()) {
        throw new IllegalStateException(
            "bench input: the recipe changed nothing, although the first method is rewritable");
      }
      int warm = n >= 1000 ? 3 : 8;
      int runs = n >= 1000 ? 7 : 15;
      final SourceFile cu = cus.get(0);
      record(
          "binding-proof/visit-only/calls=" + n,
          median(
              new Runnable() {
                @Override
                public void run() {
                  sink = proveAll(cu, false);
                }
              },
              warm,
              runs),
          "calls",
          calls,
          src.length(),
          runs);
      record(
          "binding-proof/prove/calls=" + n,
          median(
              new Runnable() {
                @Override
                public void run() {
                  sink = proveAll(cu, true);
                }
              },
              warm,
              runs),
          "calls",
          calls,
          src.length(),
          runs);
      final Recipe recipe = new BoolVariationToOpenFeature();
      record(
          "recipe/migrate/calls=" + n,
          median(
              new Runnable() {
                @Override
                public void run() {
                  sink = runRecipe(recipe, cus);
                }
              },
              warm,
              runs),
          "calls",
          calls,
          src.length(),
          runs);
    }

    write();
  }

  private static RecipeRun runRecipe(Recipe recipe, List<SourceFile> cus) {
    return recipe.run(
        new InMemoryLargeSourceSet(cus),
        new InMemoryExecutionContext(
            new java.util.function.Consumer<Throwable>() {
              @Override
              public void accept(Throwable t) {
                throw new IllegalStateException(t);
              }
            }));
  }

  private void write() throws IOException {
    String out = System.getProperty("fldlint.bench.out", "target/bench/java.json");
    Path path = Paths.get(out);
    Path dir = path.toAbsolutePath().getParent();
    if (dir != null) {
      Files.createDirectories(dir);
    }
    String json = "[\n" + String.join(",\n", results) + "\n]\n";
    Files.write(path, json.getBytes(StandardCharsets.UTF_8));
  }
}
