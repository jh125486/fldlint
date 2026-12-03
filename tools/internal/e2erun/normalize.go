package e2erun

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// SortPatch sorts the per-file diffs of a rewrite patch: the plugin emits them
// in filesystem order, which differs between operating systems.
func SortPatch(text string) string {
	var chunks []string
	start := 0
	for i := 1; i < len(text); i++ {
		if strings.HasPrefix(text[i:], "diff --git ") && atLineStart(text, i) {
			chunks = append(chunks, text[start:i])
			start = i
		}
	}
	chunks = append(chunks, text[start:])
	kept := chunks[:0]
	for _, c := range chunks {
		c = trimEndJS(c) + "\n"
		if trimJS(c) != "" {
			kept = append(kept, c)
		}
	}
	sortUTF16(kept)
	return strings.Join(kept, "\n")
}

// SortCSV sorts the data rows of a datatable CSV; the leading comment lines and
// the column header stay first.
func SortCSV(text string) string {
	var lines []string
	for l := range strings.SplitSeq(text, "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	i := 0
	for i < len(lines) && strings.HasPrefix(lines[i], "#") {
		i++
	}
	head := lines[:min(i+1, len(lines))]
	rest := append([]string(nil), lines[len(head):]...)
	sortUTF16(rest)
	return strings.Join(append(append([]string(nil), head...), rest...), "\n") + "\n"
}

// Normalize makes recorded output independent of the machine: the temporary
// directory (real path first, since on macOS the temp dir is a symlink) becomes
// <tmp>, each scrub pair [regexp, replacement] is applied in order, and with
// sortLines the lines are sorted. Scrub regexps follow Go's RE2 semantics, not
// JavaScript's: no lookaround or backreferences, `.` matches `\r` and is
// rune-based, `\s` and `\w` are ASCII-only, `(?m)` is accepted, and an empty
// match right after a match is skipped.
func Normalize(text, tmp string, scrub [][2]string, sortLines bool) (string, error) {
	realTmp, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return "", err
	}
	t := strings.ReplaceAll(strings.ReplaceAll(text, realTmp, "<tmp>"), tmp, "<tmp>")
	for _, s := range scrub {
		re, err := regexp.Compile(s[0])
		if err != nil {
			return "", fmt.Errorf("scrub %s: %w", jsonString(s[0]), err)
		}
		t = replaceJS(re, t, s[1])
	}
	if sortLines {
		lines := strings.Split(strings.TrimSuffix(t, "\n"), "\n")
		sortUTF16(lines)
		t = strings.Join(lines, "\n") + "\n"
	}
	return t, nil
}

// Fingerprints returns the distinct 32-hex-digit fingerprints in text (at a line
// start or after a comma, followed by a space, comma or line end), sorted.
func Fingerprints(text string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for i := 0; i < len(text); {
		end := -1
		if atLineStart(text, i) && isHex32(text, i) && fingerprintEnd(text, i+32) {
			end = i + 32
		} else if text[i] == ',' && isHex32(text, i+1) && fingerprintEnd(text, i+33) {
			end = i + 33
		}
		if end < 0 {
			i++
			continue
		}
		add(text[end-32 : end])
		i = end
	}
	sortUTF16(out)
	return out
}

func isHex32(s string, i int) bool {
	if i+32 > len(s) {
		return false
	}
	for _, c := range []byte(s[i : i+32]) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func fingerprintEnd(s string, i int) bool {
	return i >= len(s) || strings.IndexByte(" ,\r\n", s[i]) >= 0 || atLineEnd(s, i)
}

// atLineStart is the multiline ^ of a JavaScript regexp.
func atLineStart(s string, i int) bool {
	return i == 0 || s[i-1] == '\n' || s[i-1] == '\r' || strings.HasSuffix(s[:i], "\u2028") || strings.HasSuffix(s[:i], "\u2029")
}

// atLineEnd is the multiline $ of a JavaScript regexp.
func atLineEnd(s string, i int) bool {
	return i >= len(s) || s[i] == '\n' || s[i] == '\r' || strings.HasPrefix(s[i:], "\u2028") || strings.HasPrefix(s[i:], "\u2029")
}
