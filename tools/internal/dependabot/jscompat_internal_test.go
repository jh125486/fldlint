package dependabot

import (
	"errors"
	"testing"
)

func TestJSString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"null", nil, "null"},
		{"undefined", undefined, "undefined"},
		{"string", "x", "x"},
		{"true", true, "true"},
		{"integer", 5.0, "5"},
		{"negative integer", -3.0, "-3"},
		{"fraction", 1.5, "1.5"},
		{"huge", 1e21, "1e+21"},
		{"array", []any{1.0, nil, "a", []any{2.0}}, "1,,a,2"},
		{"object", map[string]any{"a": 1.0}, "[object Object]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := jsString(tt.in); got != tt.want {
				t.Fatalf("jsString(%v) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestJSTrim(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"  a b \t\n", "a b"},
		{"\u00a0\ufeff\u2028x\u3000", "x"},
		{"\x0bx\x0b", "x"},
		{"\u0085x\u0085", "\u0085x\u0085"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := jsTrim(tt.in); got != tt.want {
			t.Errorf("jsTrim(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestJSSlice(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		n    int
		want string
	}{
		{"abcdef", 3, "abc"},
		{"abc", 12, "abc"},
		{"😀😀😀", 4, "😀😀"},
		{"", 0, ""},
	}
	for _, tt := range tests {
		if got := jsSlice(tt.in, tt.n); got != tt.want {
			t.Errorf("jsSlice(%q, %d) = %q, want %q", tt.in, tt.n, got, tt.want)
		}
	}
}

func TestDecodeUTF8(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   []byte
		want string
	}{
		{"valid", []byte("héllo 😀"), "héllo 😀"},
		{"lone continuation", []byte("a\x80b"), "a�b"},
		{"invalid lead", []byte("a\xffb\xfe"), "a�b�"},
		{"truncated 3-byte sequence is one replacement", []byte("a\xe2\x82b"), "a�b"},
		{"truncated 4-byte sequence is one replacement", []byte("\xf0\x9f\x98"), "�"},
		{"overlong lead", []byte("\xc0\x80"), "��"},
		{"surrogate", []byte("\xed\xa0\x80"), "���"},
		{"E0 needs A0..BF", []byte("\xe0\x80\x80"), "���"},
		{"F4 needs 80..8F", []byte("\xf4\x90\x80\x80"), "����"},
		{"truncated at the end", []byte("\xe2\x82"), "�"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := decodeUTF8(tt.in); got != tt.want {
				t.Fatalf("decodeUTF8(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestEncodeURIComponent(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"v1.2.3", "v1.2.3"},
		{"v1.0.0+build", "v1.0.0%2Bbuild"},
		{"a b/c?d#e", "a%20b%2Fc%3Fd%23e"},
		{"-_.!~*'()", "-_.!~*'()"},
		{"é", "%C3%A9"},
	}
	for _, tt := range tests {
		if got := encodeURIComponent(tt.in); got != tt.want {
			t.Errorf("encodeURIComponent(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestProperty(t *testing.T) {
	t.Parallel()
	obj := map[string]any{"a": "x", "n": nil}
	tests := []struct {
		name    string
		v       any
		key     string
		want    any
		wantErr string
	}{
		{"present", obj, "a", "x", ""},
		{"present null", obj, "n", nil, ""},
		{"missing", obj, "z", undefined, ""},
		{"string has no property", "abc", "a", undefined, ""},
		{"null", nil, "a", nil, "Cannot read properties of null (reading 'a')"},
		{"undefined", undefined, "a", nil, "Cannot read properties of undefined (reading 'a')"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := property(tt.v, tt.key)
			if tt.wantErr != "" {
				var je jsError
				if !errors.As(err, &je) || err.Error() != tt.wantErr {
					t.Fatalf("property error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("property = (%v, %v), want %v", got, err, tt.want)
			}
		})
	}
}
