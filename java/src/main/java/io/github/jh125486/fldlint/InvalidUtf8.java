package io.github.jh125486.fldlint;

import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.charset.CharacterCodingException;
import java.nio.charset.Charset;
import java.nio.charset.CodingErrorAction;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.WeakHashMap;
import java.util.concurrent.ConcurrentHashMap;
import java.util.logging.Level;
import java.util.logging.Logger;
import org.openrewrite.ExecutionContext;
import org.openrewrite.SourceFile;

/**
 * Files that are not valid UTF-8 are never modified (spec/contracts/invalid-utf8.md). OpenRewrite
 * decodes the file before a recipe sees it: an invalid byte arrives as U+FFFD when the charset is
 * UTF-8, or the whole file is decoded as Windows-1252 when no charset was given (a project without
 * {@code project.build.sourceEncoding}). Printing that tree back would write different bytes over
 * the original. So a recipe skips such a file, reports it, and leaves it byte for byte unchanged.
 */
final class InvalidUtf8 {
  /** The file-level diagnostic text shared by every ecosystem. */
  static final String MESSAGE =
      "File is not valid UTF-8; not analyzed, left unchanged [file: invalid-utf8]";

  /** Used when the file's bytes could not be found to check them. */
  static final String UNVERIFIED =
      "File could not be verified as valid UTF-8; not analyzed, left unchanged [file: invalid-utf8]";

  /** U+FFFD, what a decoder substitutes for an invalid byte. */
  static final String REPLACEMENT = String.valueOf((char) 0xFFFD);

  private static final String BOM = String.valueOf((char) 0xFEFF);

  // The verdict per file, decided once on first sight in a run: keyed by the run's execution
  // context (shared by that run's recipes and cycles), weakly so a finished run is forgotten.
  // Later recipes and cycles see a tree that earlier recipes may already have edited, which no
  // longer matches the bytes on disk, so they must reuse the first verdict. A recipe must not write
  // to the context itself. The empty string means the file may be processed.
  private static final String PROCEED = "";
  private static final Map<ExecutionContext, Map<UUID, String>> VERDICTS =
      Collections.synchronizedMap(new WeakHashMap<ExecutionContext, Map<UUID, String>>());
  private static final Logger LOG = Logger.getLogger(InvalidUtf8.class.getName());

  private InvalidUtf8() {}

  /** Whether the bytes are valid UTF-8 (RFC 3629). A leading BOM is valid. */
  static boolean isValid(byte[] bytes) {
    try {
      StandardCharsets.UTF_8
          .newDecoder()
          .onMalformedInput(CodingErrorAction.REPORT)
          .onUnmappableCharacter(CodingErrorAction.REPORT)
          .decode(ByteBuffer.wrap(bytes));
      return true;
    } catch (CharacterCodingException e) {
      return false;
    }
  }

  /** Whether the recipe must skip this file (see {@link #skipReason}). */
  static boolean shouldSkip(SourceFile file, ExecutionContext ctx) {
    return skipReason(file, ctx) != null;
  }

  /**
   * The diagnostic text when the file must be skipped, else null. A file is a candidate when its
   * text contains U+FFFD or its charset is not UTF-8 (Windows-1252 was guessed). The bytes on disk
   * then decide; they are found by resolving the source path against several base directories and
   * accepting a file only if its bytes decode to the very text the recipe sees. A file whose bytes
   * cannot be found cannot be verified and is skipped too, so it is never modified.
   */
  static String skipReason(SourceFile file, ExecutionContext ctx) {
    Map<UUID, String> verdicts = VERDICTS.computeIfAbsent(ctx, k -> new ConcurrentHashMap<>());
    String verdict = verdicts.get(file.getId());
    if (verdict == null) {
      String reason = decide(file);
      if (reason != null) {
        LOG.log(Level.WARNING, "{0}: {1}", new Object[] {file.getSourcePath(), reason});
      }
      verdict = reason == null ? PROCEED : reason;
      verdicts.put(file.getId(), verdict);
    }
    return PROCEED.equals(verdict) ? null : verdict;
  }

  private static String decide(SourceFile file) {
    Charset charset = file.getCharset();
    boolean guessed = charset != null && !StandardCharsets.UTF_8.equals(charset);
    String text = file.printAll();
    if (!guessed && !text.contains(REPLACEMENT)) {
      return null;
    }
    Path path = file.getSourcePath();
    byte[] bytes = locate(path, charset == null ? StandardCharsets.UTF_8 : charset, text);
    return bytes == null ? UNVERIFIED : isValid(bytes) ? null : MESSAGE;
  }

  /** The bytes of the file the text came from, or null when no candidate matches it. */
  private static byte[] locate(Path path, Charset charset, String text) {
    List<Path> bases = new ArrayList<Path>();
    Path dir = Paths.get("").toAbsolutePath();
    bases.add(dir);
    String root = System.getProperty("maven.multiModuleProjectDirectory");
    if (root != null) {
      bases.add(Paths.get(root).toAbsolutePath());
    }
    for (Path up = dir.getParent(); up != null; up = up.getParent()) {
      bases.add(up);
    }
    for (Path base : bases) {
      try {
        Path candidate = base.resolve(path);
        if (Files.isRegularFile(candidate)) {
          byte[] bytes = Files.readAllBytes(candidate);
          if (strip(new String(bytes, charset)).equals(strip(text))) {
            return bytes;
          }
        }
      } catch (IOException | RuntimeException e) {
        // try the next base
      }
    }
    return null;
  }

  private static String strip(String s) {
    return s.startsWith(BOM) ? s.substring(1) : s;
  }
}
