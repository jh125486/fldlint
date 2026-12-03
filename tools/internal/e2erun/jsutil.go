package e2erun

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// The runner this package replaces was JavaScript, and the recorded expected
// files were produced by it. These helpers keep the places where Go and
// JavaScript strings behave differently byte-identical: string order (UTF-16
// code units), lossy UTF-8 decoding (WHATWG), trimming, regexp replacement
// templates and JSON.stringify.

func utf16Units(s string) []uint16 { return utf16.Encode([]rune(s)) }

func compareUTF16(a, b string) int { return slices.Compare(utf16Units(a), utf16Units(b)) }

// sortUTF16 sorts like JavaScript's default Array.prototype.sort on strings.
func sortUTF16(s []string) { slices.SortStableFunc(s, compareUTF16) }

// isJSSpace reports whether JavaScript's String.prototype.trim removes r.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

func trimEndJS(s string) string { return strings.TrimRightFunc(s, isJSSpace) }

func trimJS(s string) string { return strings.TrimFunc(s, isJSSpace) }

// decodeLossy decodes UTF-8 the way Node's Buffer.toString does: one U+FFFD per
// maximal invalid subsequence.
func decodeLossy(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || n != 1 {
			sb.Write(b[i : i+n])
			i += n
			continue
		}
		i += maximalSubpart(b[i:])
		sb.WriteRune(utf8.RuneError)
	}
	return sb.String()
}

func maximalSubpart(b []byte) int {
	lo, hi := byte(0x80), byte(0xBF)
	var need int
	switch c := b[0]; {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		need, lo = 2, 0xA0
	case c == 0xED:
		need, hi = 2, 0x9F
	case c >= 0xE1 && c <= 0xEF:
		need = 2
	case c == 0xF0:
		need, lo = 3, 0x90
	case c == 0xF4:
		need, hi = 3, 0x8F
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	default:
		return 1
	}
	n := 1
	for k := 0; k < need && n < len(b); k++ {
		if b[n] < lo || b[n] > hi {
			break
		}
		lo, hi = 0x80, 0xBF
		n++
	}
	return n
}

// replaceJS is String.prototype.replace with a global regexp and a string
// replacement: $$, $&, $`, $' and $n are expanded, anything else stays literal.
func replaceJS(re *regexp.Regexp, s, repl string) string {
	var sb strings.Builder
	last := 0
	for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
		sb.WriteString(s[last:m[0]])
		sb.WriteString(expandJS(repl, s, m))
		last = m[1]
	}
	sb.WriteString(s[last:])
	return sb.String()
}

func expandJS(repl, s string, m []int) string {
	groups := len(m)/2 - 1
	group := func(n int) string {
		if m[2*n] < 0 {
			return ""
		}
		return s[m[2*n]:m[2*n+1]]
	}
	var sb strings.Builder
	for i := 0; i < len(repl); i++ {
		c := repl[i]
		if c != '$' || i+1 >= len(repl) {
			sb.WriteByte(c)
			continue
		}
		switch d := repl[i+1]; {
		case d == '$':
			sb.WriteByte('$')
			i++
		case d == '&':
			sb.WriteString(group(0))
			i++
		case d == '`':
			sb.WriteString(s[:m[0]])
			i++
		case d == '\'':
			sb.WriteString(s[m[1]:])
			i++
		case d >= '0' && d <= '9':
			if i+2 < len(repl) && repl[i+2] >= '0' && repl[i+2] <= '9' {
				if n, _ := strconv.Atoi(repl[i+1 : i+3]); n >= 1 && n <= groups {
					sb.WriteString(group(n))
					i += 2
					continue
				}
			}
			if n := int(d - '0'); n >= 1 && n <= groups {
				sb.WriteString(group(n))
				i++
				continue
			}
			sb.WriteByte(c)
		default:
			sb.WriteByte(c)
		}
	}
	return sb.String()
}

// jsonString is JSON.stringify for a string.
func jsonString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	out := strings.TrimSuffix(buf.String(), "\n")
	return strings.NewReplacer("\\u2028", "\u2028", "\\u2029", "\u2029").Replace(out)
}
