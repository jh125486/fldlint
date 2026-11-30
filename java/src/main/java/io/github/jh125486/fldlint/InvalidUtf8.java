package io.github.jh125486.fldlint;

import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.charset.CharacterCodingException;
import java.nio.charset.CodingErrorAction;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.Collections;
import java.util.HashSet;
import java.util.Set;
import java.util.logging.Level;
import java.util.logging.Logger;
import org.openrewrite.SourceFile;

/**
 * Files that are not valid UTF-8 are never modified (spec/contracts/invalid-utf8.md). OpenRewrite
 * decodes the file before a recipe sees it, and an invalid byte arrives as U+FFFD; printing that
 * tree back would write U+FFFD over the original byte. So a recipe skips such a file, reports it
 * once per run, and leaves it byte for byte unchanged.
 */
final class InvalidUtf8 {
  /** The file-level diagnostic text shared by every ecosystem. */
  static final String MESSAGE =
      "File is not valid UTF-8; not analyzed, left unchanged [file: invalid-utf8]";

  /** U+FFFD, what a decoder substitutes for an invalid byte. */
  static final String REPLACEMENT = String.valueOf((char) 0xFFFD);

  private static final Set<String> REPORTED = Collections.synchronizedSet(new HashSet<String>());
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

  /**
   * Whether the recipe must skip this file. Text without U+FFFD was valid. Otherwise the bytes on
   * disk decide, found by resolving the source path against the working directory; a file that
   * cannot be read (an in-memory source, another base directory) cannot be verified and counts as
   * invalid, so it is never modified.
   */
  static boolean shouldSkip(SourceFile file) {
    if (!file.printAll().contains(REPLACEMENT)) {
      return false;
    }
    Path path = file.getSourcePath();
    try {
      Path onDisk = Paths.get("").toAbsolutePath().resolve(path);
      if (Files.isRegularFile(onDisk) && isValid(Files.readAllBytes(onDisk))) {
        return false;
      }
    } catch (IOException | RuntimeException e) {
      // unreadable: not verifiable, so skipped
    }
    report(path.toString());
    return true;
  }

  /**
   * Logs the diagnostic once per file, whichever recipe sees it first. The set is static because a
   * recipe must not write to the execution context, and the recipes of one run share no other
   * state.
   */
  private static void report(String path) {
    if (REPORTED.add(path)) {
      LOG.log(Level.WARNING, "{0}: {1}", new Object[] {path, MESSAGE});
    }
  }
}
