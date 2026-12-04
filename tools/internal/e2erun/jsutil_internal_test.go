// Whitebox: these helpers are unexported on purpose (they only exist to match
// JavaScript string behavior) and have no exported entry point that isolates them.
package e2erun

import "testing"

func TestDecodeLossy(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, in, want string }{
		{"valid", "aé€\U0001F600", "aé€\U0001F600"},
		{"a literal replacement character", "�", "�"},
		{"lone continuation byte", "\x80", "�"},
		{"each invalid byte", "\xff\xfe", "��"},
		{"truncated three-byte sequence is one replacement", "\xe2\x82 ", "� "},
		{"truncated four-byte sequence is one replacement", "\xf0\x9f\x98x", "�x"},
		{"overlong two-byte lead", "\xc0\x80", "��"},
		{"surrogate", "\xed\xa0\x80", "���"},
		{"above U+10FFFF", "\xf4\x90\x80\x80", "����"},
		{"lead at the end", "a\xe2", "a�"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := decodeLossy([]byte(tt.in)); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSortUTF16(t *testing.T) {
	t.Parallel()
	// U+FF5E (BMP) sorts after U+1F600 (a surrogate pair starting at 0xD83D) in UTF-16 order, before it in UTF-8 order.
	in := []string{"～", "\U0001F600", "b", "a"}
	sortUTF16(in)
	want := []string{"a", "b", "\U0001F600", "～"}
	for i := range want {
		if in[i] != want[i] {
			t.Fatalf("got %q, want %q", in, want)
		}
	}
}

func TestJSONString(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"plain", `"plain"`},
		{`a "q" <b> & c`, `"a \"q\" <b> & c"`},
		{"line\nbreak\u2028", "\"line\\nbreak\u2028\""},
	}
	for _, tt := range tests {
		if got := jsonString(tt.in); got != tt.want {
			t.Errorf("jsonString(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
