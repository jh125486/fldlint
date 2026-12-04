// SPDX-License-Identifier: MIT

/** The file-level diagnostic text of spec/contracts/invalid-utf8.md. */
export const INVALID_UTF8_MESSAGE = "File is not valid UTF-8; not analyzed, left unchanged [file: invalid-utf8]";

/** The same, when the file's bytes could not be found or do not match the text that was given. */
export const UNVERIFIED_UTF8_MESSAGE = "File could not be verified as valid UTF-8; not analyzed, left unchanged [file: invalid-utf8]";

const REPLACEMENT = "�";

/** Whether the file's bytes are valid UTF-8 (RFC 3629). A leading BOM is valid. */
export function isValidUtf8(bytes: Uint8Array): boolean {
  try {
    new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(bytes);
    return true;
  } catch {
    return false;
  }
}

/**
 * Whether decoded text may have come from invalid bytes: decoders turn them into
 * U+FFFD, so text without it is certainly valid (step 1 of the contract).
 */
export function mayBeInvalidUtf8(decoded: string): boolean {
  return decoded.includes(REPLACEMENT);
}
