package e2erun_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/e2erun"
)

func TestSortPatch(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, in, want string }{
		{"sorted by file", "diff --git a/b b/b\n+x\n\ndiff --git a/a b/a\n+y\n", "diff --git a/a b/a\n+y\n\ndiff --git a/b b/b\n+x\n"},
		{"already sorted", "diff --git a/a b/a\n+y\n\ndiff --git a/b b/b\n+x\n", "diff --git a/a b/a\n+y\n\ndiff --git a/b b/b\n+x\n"},
		{"trailing blank lines are trimmed", "diff --git a/b b/b\n+x\n\n\n\ndiff --git a/a b/a\n+y", "diff --git a/a b/a\n+y\n\ndiff --git a/b b/b\n+x\n"},
		{"preamble sorts with the chunks", "note\ndiff --git a/a b/a\n+y\n", "diff --git a/a b/a\n+y\n\nnote\n"},
		{"diff text not at a line start does not split", "x diff --git a/a b/a\n", "x diff --git a/a b/a\n"},
		{"carriage return starts a line", "diff --git a/b b/b\r\ndiff --git a/a b/a\r\n", "diff --git a/a b/a\n\ndiff --git a/b b/b\n"},
		{"empty", "", ""},
		{"whitespace only", " \n\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := e2erun.SortPatch(tt.in); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSortCSV(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, in, want string }{
		{"rows sorted, header first", "# n\nh,f\nz,1\na,2\n", "# n\nh,f\na,2\nz,1\n"},
		{"no comment", "h,f\nz,1\na,2\n", "h,f\na,2\nz,1\n"},
		{"several comments", "# a\n# b\nh\nb\na\n", "# a\n# b\nh\na\nb\n"},
		{"blank lines dropped", "h\n\nb\n\na\n", "h\na\nb\n"},
		{"header only", "h\n", "h\n"},
		{"only comments", "# a\n", "# a\n"},
		{"empty", "", "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := e2erun.SortCSV(tt.in); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNormalize(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	tests := []struct {
		name      string
		in        string
		scrub     [][2]string
		sortLines bool
		want      string
		wantErr   bool
	}{
		{name: "temp dir", in: "at " + tmp + "/project/a\n", want: "at <tmp>/project/a\n"},
		{name: "scrub in order", in: "Workflow started 12-ab\nWorkflow still running 3s\nend\n", scrub: [][2]string{{"Workflow started [0-9a-f-]+", "Workflow started <id>"}, {"Workflow still running[^\\n]*\\n", ""}}, want: "Workflow started <id>\nend\n"},
		{name: "javascript replacement templates", in: "c 12", scrub: [][2]string{{"(c) (\\d+)", "$2-$1 [$&] $$ $9"}}, want: "12-c [c 12] $ $9"},
		{name: "sort lines", in: "b\na\nc\n", sortLines: true, want: "a\nb\nc\n"},
		{name: "sort lines adds the final newline", in: "b\na", sortLines: true, want: "a\nb\n"},
		{name: "invalid scrub", in: "x", scrub: [][2]string{{"(", ""}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := e2erun.Normalize(tt.in, tmp, tt.scrub, tt.sortLines)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
	if _, err := e2erun.Normalize("x", tmp+"/missing", nil, false); err == nil {
		t.Error("a missing temp dir must be an error")
	}
}

func TestFingerprints(t *testing.T) {
	t.Parallel()
	a, b := strings.Repeat("a", 32), strings.Repeat("b", 32)
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"line start", a + " rule path:1:1 -\n", []string{a}},
		{"after a comma, deduplicated and sorted", "x," + b + ",y\n" + a + "\n" + b + "\n", []string{a, b}},
		{"two in a row share a comma", a + "," + b + "\n", []string{a, b}},
		{"crlf", a + "\r\n", []string{a}},
		{"end of text", "k," + a, []string{a}},
		{"too long", a + "a rule\n", nil},
		{"uppercase is not a fingerprint", strings.ToUpper(a) + "\n", nil},
		{"mid-line without a comma", "x " + a + "\n", nil},
		{"followed by text", a + "x\n", nil},
		{"empty", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := e2erun.Fingerprints(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
