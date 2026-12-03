// Whitebox: stringify, quote and the generic decoder are unexported. The
// expected text is what Node's JSON.stringify(value, null, 2) printed.
package corpus

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStringify(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"scalars", ordered{{"n", json.Number("12")}, {"s", "x"}, {"b", true}, {"z", nil}, {"i", 3}}, "{\n  \"n\": 12,\n  \"s\": \"x\",\n  \"b\": true,\n  \"z\": null,\n  \"i\": 3\n}"},
		{"empty containers stay on one line", map[string]any{"a": map[string]any{}, "b": []any{}}, "{\n  \"a\": {},\n  \"b\": []\n}"},
		{"maps print with sorted keys, ordered keeps order", ordered{{"z", map[string]any{"b": 1, "a": 2}}, {"a", 0}}, "{\n  \"z\": {\n    \"a\": 2,\n    \"b\": 1\n  },\n  \"a\": 0\n}"},
		{"arrays", []any{json.Number("1"), []any{"x"}, map[string]any{"k": nil}}, "[\n  1,\n  [\n    \"x\"\n  ],\n  {\n    \"k\": null\n  }\n]"},
		{"top-level empty", ordered{}, "{}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := stringify(tt.in); got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestQuote(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"plain", `"plain"`},
		{"a\"b\\c", `"a\"b\\c"`},
		{"\b\f\n\r\t", `"\b\f\n\r\t"`},
		{"\x00\x01\x1f", `"\u0000\u0001\u001f"`},
		{"<tag> &   é \x7f", "\"<tag> &   é \x7f\""}, // no HTML escaping, U+2028 raw, DEL raw
		{"bad\xffbyte", "\"bad�byte\""},
		{"\U0001F600", "\"\U0001F600\""},
	}
	for _, tt := range tests {
		if got := quote(tt.in); got != tt.want {
			t.Errorf("quote(%q) = %s, want %s", tt.in, got, tt.want)
		}
	}
}

func TestDecodeGeneric(t *testing.T) {
	t.Parallel()
	v, err := decodeGeneric([]byte(`{"b":1.50,"a":[true,null,"x"],"big":12345678901234567890}`))
	if err != nil {
		t.Fatal(err)
	}
	// Numbers are kept verbatim (no float rounding) and objects print sorted.
	want := "{\n  \"a\": [\n    true,\n    null,\n    \"x\"\n  ],\n  \"b\": 1.50,\n  \"big\": 12345678901234567890\n}"
	if got := stringify(v); got != want {
		t.Errorf("got\n%s", got)
	}
	if _, err := decodeGeneric([]byte(`{`)); err == nil {
		t.Error("invalid JSON must fail")
	}
}

// The verdicts are those of Node's JSON.parse on the same texts.
func TestDecodeGenericTrailingData(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		ok   bool
	}{
		{"value", `{"a":1}`, true},
		{"value and whitespace", "{\"a\":1} \n\t\r\n", true},
		{"leading whitespace", "\n {\"a\":1}", true},
		{"a second value", `{"a":1}{"b":2}`, false},
		{"a second value after whitespace", "{\"a\":1}\n{\"b\":2}", false},
		{"trailing text", `{"a":1} x`, false},
		{"a stray brace", `{"a":1}}`, false},
		{"a scalar and text", `1 2`, false},
		{"empty", ``, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, err := decodeGeneric([]byte(tt.in)); (err == nil) != tt.ok {
				t.Errorf("err %v, want ok=%v", err, tt.ok)
			}
		})
	}
}

func TestToGeneric(t *testing.T) {
	t.Parallel()
	exit := 1
	ok := false
	r := &RepoResult{Name: "n", SHA: "s", Status: "ok", Counts: NewCounts(), Build: BuildPair{Pre: &Build{Cmd: "c", OK: &ok, Exit: &exit, Log: "l\n<x>"}, Post: &Build{Skipped: "nothing changed"}}}
	g, err := toGeneric(r)
	if err != nil {
		t.Fatal(err)
	}
	got := stringify(g)
	for _, want := range []string{`"log": "l\n<x>"`, `"skipped": "nothing changed"`, `"noFix": {}`, `"rewrites": {}`, `"exit": 1`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	for _, absent := range []string{"errorKind", "durationMs", "deps", "tidied", "fixedFiles", "patch", "parseErrors"} {
		if strings.Contains(got, absent) {
			t.Errorf("%s must be absent:\n%s", absent, got)
		}
	}
}
