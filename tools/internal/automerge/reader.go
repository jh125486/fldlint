// Package automerge guards the structure of .github/workflows/dependabot-auto-merge.yml,
// the workflow whose privileged job arms squash auto-merge. The guard is a
// strict whitelist: the workflow must read as a small, fixed subset of YAML,
// and once its comments are removed (and the action SHAs, the Task and Go
// versions and their recorded hashes are replaced by placeholders) it must equal
// the expected text line for line. So a changed step, key, condition, command,
// permission, trigger or job fails the guard, and so does any line the reader
// does not recognise (flow style, anchors, merge keys, tags, tabs). The pinned
// action SHAs are tied to the ones ci.yml and release-npm.yml use, which a
// Dependabot bump of all of them moves together. `task workflows:test` runs it.
package automerge

import (
	"fmt"
	"regexp"
	"strings"
)

// Line is one recognised line of the workflow: `key: value`, `- key: value`, or
// a key that opens a block scalar (`|` or `>-`) with its content lines.
type Line struct {
	// Num is the 1-based line number of the key.
	Num int
	// Indent counts the spaces before the key's dash, or before the key without one.
	Indent int
	// Dash is true for the first key of a sequence item.
	Dash bool
	Key  string
	// Value is the plain scalar (without its trailing comment), "" when the
	// key opens a mapping or a sequence, or the block indicator ("|", ">-").
	Value string
	// Comment is the trailing comment of the line, without the `#`.
	Comment string
	// Block holds the content lines of a block scalar, as written.
	Block []string
}

// Indicators that start a YAML construct this reader does not accept in a plain
// scalar: flow collections, anchors, aliases, tags, quoted scalars, directives,
// reserved characters and block indicators other than the two below.
const forbiddenStart = "{[&*!|>'\"%@`"

var (
	keyRe     = regexp.MustCompile(`^( *)(- )?([A-Za-z_][A-Za-z0-9_-]*):(?: (.*))?$`)
	flowSeqRe = regexp.MustCompile(`^\[[A-Za-z_]+(, [A-Za-z_]+)*\]$`)
)

// Read parses the workflow text. It fails on the first line that is not one of
// the shapes the workflow uses.
func Read(text string) ([]Line, error) {
	if strings.Contains(text, "\r") {
		return nil, fmt.Errorf("carriage returns are not allowed")
	}
	raws := strings.Split(text, "\n")
	var lines []Line
	for i := 0; i < len(raws); i++ {
		raw := strings.TrimRight(raws[i], " ")
		trimmed := strings.TrimLeft(raw, " ")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(raw, "\t") {
			return nil, fmt.Errorf("line %d: tab character: %q", i+1, raw)
		}
		m := keyRe.FindStringSubmatch(raw)
		if m == nil {
			return nil, fmt.Errorf("line %d: unrecognised workflow line (not in the reader's whitelist): %s", i+1, raw)
		}
		l := Line{Num: i + 1, Indent: len(m[1]), Dash: m[2] != "", Key: m[3]}
		if l.Indent%2 != 0 {
			return nil, fmt.Errorf("line %d: odd indentation: %s", i+1, raw)
		}
		value, comment, ok := splitComment(m[4])
		if !ok {
			return nil, fmt.Errorf("line %d: unrecognised workflow line (not in the reader's whitelist): %s", i+1, raw)
		}
		l.Value, l.Comment = value, comment
		if err := checkValue(value); err != nil {
			return nil, fmt.Errorf("line %d: %w: %s", i+1, err, raw)
		}
		if value == "|" || value == ">-" {
			parent := l.Indent
			if l.Dash {
				parent += 2
			}
			j := i + 1
			for ; j < len(raws); j++ {
				r := strings.TrimRight(raws[j], " ")
				if r != "" && len(r)-len(strings.TrimLeft(r, " ")) <= parent {
					break
				}
				l.Block = append(l.Block, r)
			}
			for len(l.Block) > 0 && l.Block[len(l.Block)-1] == "" {
				l.Block = l.Block[:len(l.Block)-1]
			}
			if len(l.Block) == 0 {
				return nil, fmt.Errorf("line %d: block scalar without content: %s", i+1, raw)
			}
			i = j - 1
		}
		lines = append(lines, l)
	}
	return lines, nil
}

// splitComment splits what follows `key:` into the value and the trailing
// comment. ok is false when the value starts with a space.
func splitComment(rest string) (value, comment string, ok bool) {
	if strings.HasPrefix(rest, " ") {
		return "", "", false
	}
	if strings.HasPrefix(rest, "#") {
		return "", strings.TrimSpace(rest[1:]), true
	}
	if at := strings.Index(rest, " #"); at >= 0 {
		return strings.TrimRight(rest[:at], " "), strings.TrimSpace(rest[at+2:]), true
	}
	return rest, "", true
}

func checkValue(v string) error {
	switch {
	case v == "", v == "|", v == ">-", v == "{}":
		return nil
	case flowSeqRe.MatchString(v):
		return nil
	case strings.ContainsRune(forbiddenStart, rune(v[0])):
		return fmt.Errorf("value starts with a YAML indicator")
	case strings.HasPrefix(v, "- "), strings.HasPrefix(v, "? "), strings.HasPrefix(v, ": "):
		return fmt.Errorf("value starts with a YAML indicator")
	case strings.Contains(v, ": "):
		return fmt.Errorf("value contains a nested mapping")
	}
	return nil
}

// Render writes the lines back as the canonical text: comments and blank lines
// gone, every other line as written.
func Render(lines []Line) string {
	var sb strings.Builder
	for _, l := range lines {
		sb.WriteString(strings.Repeat(" ", l.Indent))
		if l.Dash {
			sb.WriteString("- ")
		}
		sb.WriteString(l.Key)
		sb.WriteString(":")
		if l.Value != "" {
			sb.WriteString(" ")
			sb.WriteString(l.Value)
		}
		sb.WriteString("\n")
		for _, b := range l.Block {
			sb.WriteString(b)
			sb.WriteString("\n")
		}
	}
	return sb.String()
}
