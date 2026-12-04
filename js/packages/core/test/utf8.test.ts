import { describe, expect, it } from "vitest";
import { isValidUtf8, mayBeInvalidUtf8 } from "../src/index.js";

const b = (...bytes: number[]) => Uint8Array.from(bytes);

describe("isValidUtf8", () => {
  const cases: [string, Uint8Array, boolean][] = [
    ["empty", b(), true],
    ["ASCII", b(0x61), true],
    ["a 4-byte sequence", b(0xf0, 0x9f, 0x98, 0x80), true],
    ["a BOM then text", b(0xef, 0xbb, 0xbf, 0x61), true],
    ["U+FFFD as its own bytes", b(0xef, 0xbf, 0xbd), true],
    ["a Latin-1 byte", b(0x63, 0x61, 0x66, 0xe9), false],
    ["a lone continuation byte", b(0x80), false],
    ["a truncated sequence", b(0xe2, 0x82), false],
    ["an overlong NUL", b(0xc0, 0x80), false],
    ["an encoded surrogate", b(0xed, 0xa0, 0x80), false],
    ["above U+10FFFF", b(0xf4, 0x90, 0x80, 0x80), false],
    ["UTF-16 text", b(0xff, 0xfe, 0x61, 0x00), false],
  ];
  it.each(cases)("%s", (_name, bytes, want) => expect(isValidUtf8(bytes)).toBe(want));
});

describe("mayBeInvalidUtf8", () => {
  it.each([
    ["plain", false],
    ["with �", true],
  ])("%j", (text, want) => expect(mayBeInvalidUtf8(text)).toBe(want));
});
