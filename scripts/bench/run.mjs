// Benchmark runner. Usage: node scripts/bench/run.mjs <go|js|java|report>
//
//   go      Go benchmarks and the scaling guards -> tmp/bench/go.json
//   js      JS benchmarks (build the JS packages first)  -> tmp/bench/js.json
//   java    Java harness and the rewrite dryRun timing   -> tmp/bench/java.json
//   report  merge the three into tmp/bench/report.json (a missing part is
//           recorded as skipped)
//
// Never a PR gate and not part of `task check`. Needs only what the repo already
// uses: the Go toolchain, Node and, for Java, a JDK 21 (skipped when there is
// none or FLDLINT_SKIP_JAVA=1). Side effects beyond tmp/bench: `java` runs
// `./mvnw install` (a snapshot into ~/.m2, build output in java/target and
// java/smoke/target) and may download Maven artifacts on a cold cache. Shared CI runners are noisy: compare runs from
// the same machine (docs/performance.md).
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import os from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { guardRunProblems, mergeReports, parseGoBench, parseGuards } from "./lib.mjs";

const repo = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
const outDir = join(repo, "tmp", "bench");
const log = (m) => console.error(`bench: ${m}`);

function sh(cmd, args, opts = {}) {
  return spawnSync(cmd, args, { encoding: "utf8", maxBuffer: 1 << 28, ...opts });
}

function versionLine(cmd, args, pick = "stdout") {
  const r = sh(cmd, args);
  if (r.error || r.status !== 0) return null;
  return ((r[pick] || r.stdout || r.stderr).split("\n")[0] ?? "").trim() || null;
}

function machine() {
  const cpus = os.cpus();
  return {
    os: `${os.type()} ${os.release()}`,
    arch: os.arch(),
    cpu: cpus[0]?.model ?? "unknown",
    logical_cpus: cpus.length,
    memory_gb: Math.round(os.totalmem() / 2 ** 30),
  };
}

/**
 * The environment a language's numbers were measured in, saved next to them:
 * the machine, the tool that language ran on, and when. `report` carries it
 * through unchanged, so numbers measured under an older Go are still labelled
 * with that Go after an upgrade.
 */
function env(tool) {
  return { machine: machine(), tool, measured: new Date().toISOString() };
}

const goEnv = () => env({ go: versionLine("go", ["version"]) });
const jsEnv = () => env({ node: process.version });
const javaEnv = () => env({ jdk: versionLine("java", ["-version"], "stderr") });

function write(name, data) {
  mkdirSync(outDir, { recursive: true });
  const p = join(outDir, name);
  writeFileSync(p, JSON.stringify(data, null, 2) + "\n");
  log(`wrote ${p}`);
}

function runGo() {
  const goDir = join(repo, "go");
  // -p=1: one package at a time, so two timing runs never share the CPUs.
  const pkgs = ["./conformance", "./internal/sarif"];
  const benchtime = process.env.BENCHTIME ? [`-benchtime=${process.env.BENCHTIME}`] : [];
  log("go: benchmarks (this takes a few minutes)");
  const b = sh("go", ["test", "-p=1", "-run=^$", "-bench=.", "-benchmem", ...benchtime, ...pkgs], { cwd: goDir });
  process.stderr.write(b.stdout);
  if (b.status !== 0) {
    process.stderr.write(b.stderr);
    throw new Error("go benchmarks failed");
  }
  const results = parseGoBench(b.stdout);
  if (results.length === 0) throw new Error("no Go benchmark results parsed");

  log("go: scaling guards");
  const g = sh("go", ["test", "-p=1", "-count=1", "-run=Scaling", "-v", ...pkgs], { cwd: goDir, env: { ...process.env, FLDLINT_BENCH_GUARD: "1" } });
  const text = g.stdout + g.stderr;
  const guards = parseGuards(text);
  // A guard over its limit is informational; a guard that never finished (panic, timeout, build
  // failure, a package that did not run) is a real error, and go test's output is shown.
  const problems = guardRunProblems(guards, text);
  if (problems.length) throw new Error(`${problems.join("; ")}\n${text}`);
  for (const x of guards) log(`guard ${x.ok ? "ok  " : "FAIL"} ${x.name}: ${x.detail}`);
  write("go.json", { env: goEnv(), results, guards });
}

function runJs() {
  const out = join(outDir, "js.json");
  const r = sh(process.execPath, [join(repo, "scripts/bench/js.mjs"), out], { stdio: ["ignore", "ignore", "inherit"] });
  if (r.status !== 0) throw new Error("js benchmarks failed");
  write("js.json", { env: jsEnv(), results: JSON.parse(readFileSync(out, "utf8")) });
}

function javaSkipReason() {
  if (process.env.FLDLINT_SKIP_JAVA === "1") return "FLDLINT_SKIP_JAVA=1";
  if (!versionLine("java", ["-version"], "stderr")) return "no JDK on PATH";
  return null;
}

function runJava() {
  const skip = javaSkipReason();
  if (skip) {
    log(`java: skipped (${skip})`);
    write("java.json", { env: javaEnv(), skipped: skip, results: [] });
    return;
  }
  const javaDir = join(repo, "java");
  const harness = join(outDir, "java-harness.json");
  mkdirSync(outDir, { recursive: true });
  log("java: harness (FldlintBench)");
  const t = sh("./mvnw", ["-B", "-q", "test", "-Dtest=FldlintBench", `-Dfldlint.bench.out=${harness}`], { cwd: javaDir });
  process.stderr.write(t.stdout);
  if (t.status !== 0) {
    process.stderr.write(t.stderr);
    throw new Error("java harness failed");
  }
  const results = JSON.parse(readFileSync(harness, "utf8"));

  // rewrite:dryRun wall time on java/smoke, the way `task java:smoke` runs it.
  log("java: rewrite:dryRun on java/smoke (needs the Maven plugin in the local repository)");
  const inst = sh("./mvnw", ["-B", "-q", "-DskipTests", "install"], { cwd: javaDir });
  let note = null;
  if (inst.status !== 0) note = "install failed";
  else {
    const ver = sh("./mvnw", ["-q", "-B", "org.apache.maven.plugins:maven-help-plugin:3.6.0:evaluate", "-Dexpression=project.version", "-DforceStdout"], { cwd: javaDir }).stdout.trim();
    const args = [
      "-B", "-q", `-Dfldlint.version=${ver}`,
      // Keep this version in step with the java:smoke task in Taskfile.yml.
      "org.openrewrite.maven:rewrite-maven-plugin:6.46.1:dryRun",
      `-Drewrite.recipeArtifactCoordinates=io.github.jh125486:fldlint-rewrite:${ver}`,
      "-Drewrite.activeRecipes=io.github.jh125486.fldlint.MigrateLaunchDarklyToOpenFeature,io.github.jh125486.fldlint.FindLaunchDarklyUsage",
    ];
    const times = [];
    for (let i = 0; i < 3 && !note; i++) {
      const s = performance.now();
      const r = sh("../mvnw", args, { cwd: join(javaDir, "smoke") });
      times.push(performance.now() - s);
      if (r.status !== 0) note = `dryRun failed: ${(r.stderr || r.stdout).split("\n").slice(0, 3).join(" | ")}`;
    }
    if (!note) {
      // The first run pays for a cold plugin classloader and Maven startup, like every real run; it is
      // reported separately from the median of all three.
      const sorted = [...times].sort((a, b) => a - b);
      results.push({
        lang: "java", name: "rewrite-dryrun/smoke", ns_per_op: Math.round(sorted[1] * 1e6),
        first_run_ns: Math.round(times[0] * 1e6), runs: times.length, input: { unit: "project", size: 1 },
      });
      log(`java: dryRun on java/smoke: median ${(sorted[1] / 1000).toFixed(1)} s over ${times.length} runs`);
    }
  }
  if (note) {
    log(`java: dryRun not measured (${note})`);
    results.push({ lang: "java", name: "rewrite-dryrun/smoke", skipped: note });
  }
  write("java.json", { env: javaEnv(), results });
}

function report() {
  const parts = {};
  for (const lang of ["go", "js", "java"]) {
    const p = join(outDir, `${lang}.json`);
    if (existsSync(p)) parts[lang] = JSON.parse(readFileSync(p, "utf8"));
  }
  const merged = mergeReports(parts);
  const { guards } = merged;
  write("report.json", merged);
  const failed = guards.filter((g) => !g.ok);
  if (failed.length) {
    log(`WARNING: ${failed.length} scaling guard(s) report super-linear cost (not a failure of the benchmark run):`);
    for (const g of failed) log(`  ${g.name}: ${g.detail}`);
    if (process.env.BENCH_STRICT === "1") process.exitCode = 1;
  }
}

const cmd = process.argv[2];
const tasks = { go: runGo, js: runJs, java: runJava, report };
if (!tasks[cmd]) {
  console.error("usage: node scripts/bench/run.mjs <go|js|java|report>");
  process.exit(2);
}
tasks[cmd]();
