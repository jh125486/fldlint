package dependabot_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/dependabot"
)

type obj = map[string]any

func good(over obj) obj {
	c := obj{
		"sha":       strings.Repeat("a", 40),
		"author":    obj{"login": "dependabot[bot]"},
		"committer": obj{"login": "web-flow"},
		"commit":    obj{"verification": obj{"verified": true}},
	}
	for k, v := range over {
		c[k] = v
	}
	return c
}

func TestVerifyCommits(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input any
		want  []string
	}{
		{"single good commit", []any{good(nil)}, nil},
		{"paged input (slurp)", []any{[]any{good(nil)}, []any{good(obj{"sha": strings.Repeat("b", 40)})}}, nil},
		{"dependabot committer", []any{good(obj{"committer": obj{"login": "dependabot[bot]"}})}, nil},
		{"human author on top", []any{good(nil), good(obj{"author": obj{"login": "someone"}})},
			[]string{"aaaaaaaaaaaa: author is someone, not dependabot[bot]"}},
		{"human committer, spoofed author", []any{good(obj{"committer": obj{"login": "someone"}})},
			[]string{"aaaaaaaaaaaa: committer is someone"}},
		{"unverified signature", []any{good(obj{"commit": obj{"verification": obj{"verified": false}}})},
			[]string{"aaaaaaaaaaaa: signature is not verified"}},
		{"verified as a string is not verified", []any{good(obj{"commit": obj{"verification": obj{"verified": "true"}}})},
			[]string{"aaaaaaaaaaaa: signature is not verified"}},
		{"missing verification", []any{good(obj{"commit": obj{}})}, []string{"aaaaaaaaaaaa: signature is not verified"}},
		{"null author (unlinked email)", []any{good(obj{"author": nil})},
			[]string{"aaaaaaaaaaaa: author is unknown, not dependabot[bot]"}},
		{"everything wrong", []any{obj{}}, []string{
			"?: author is unknown, not dependabot[bot]", "?: committer is unknown", "?: signature is not verified",
		}},
		{"non-object entries are commits without data", []any{nil, 5.0, "x"}, []string{
			"?: author is unknown, not dependabot[bot]", "?: committer is unknown", "?: signature is not verified",
			"?: author is unknown, not dependabot[bot]", "?: committer is unknown", "?: signature is not verified",
			"?: author is unknown, not dependabot[bot]", "?: committer is unknown", "?: signature is not verified",
		}},
		{"empty list", []any{}, []string{"no commits found on the pull request"}},
		{"empty page", []any{[]any{}}, []string{"no commits found on the pull request"}},
		{"not an array", obj{}, []string{"no commits found on the pull request"}},
		{"null", nil, []string{"no commits found on the pull request"}},
		{"numeric values are printed", []any{good(obj{"sha": 5.0, "author": obj{"login": 7.0}})},
			[]string{"5: author is 7, not dependabot[bot]"}},
		{"object sha", []any{good(obj{"sha": obj{"a": 1.0}, "committer": nil})},
			[]string{"map[a:1]: committer is unknown"}},
		{"the id is twelve characters", []any{good(obj{"sha": "😀😀😀😀😀😀😀😀😀😀😀😀😀😀", "committer": nil})},
			[]string{"😀😀😀😀😀😀😀😀😀😀😀😀: committer is unknown"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := dependabot.VerifyCommits(tt.input)
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Fatalf("VerifyCommits =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestRunCommits(t *testing.T) {
	t.Parallel()
	marshal := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	tests := []struct {
		name       string
		stdin      string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"verified commit", marshal([]any{[]any{good(nil)}}), 0, "every commit is a verified Dependabot commit\n", ""},
		{"human commit", marshal([]any{[]any{good(obj{"author": obj{"login": "someone"}})}}), 1, "",
			"::error::aaaaaaaaaaaa: author is someone, not dependabot[bot]\n"},
		{"empty stdin", "", 1, "", "::error::cannot parse commit list: unexpected end of JSON input\n"},
		{"blank stdin", " \n\t", 1, "", "::error::cannot parse commit list: unexpected end of JSON input\n"},
		{"a percent sequence cannot decode into a second command", marshal([]any{good(obj{"author": obj{"login": "%0A::warning::x 100%"}})}), 1, "",
			"::error::aaaaaaaaaaaa: author is %250A::warning::x 100%25, not dependabot[bot]\n"},
		{"U+2028 and U+0085 stay on one line", marshal([]any{good(obj{"author": obj{"login": "a\u2028b\u0085c"}})}), 1, "",
			"::error::aaaaaaaaaaaa: author is a\u2028b\u0085c, not dependabot[bot]\n"},
		{"empty list", "[]", 1, "", "::error::no commits found on the pull request\n"},
		{"a line break in untrusted text cannot start a second command",
			marshal([]any{good(obj{"author": obj{"login": "x\n::add-mask::y\r::set-env name=A::b"}})}), 1, "",
			"::error::aaaaaaaaaaaa: author is x%0A::add-mask::y%0D::set-env name=A::b, not dependabot[bot]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := dependabot.RunCommits(strings.NewReader(tt.stdin), &stdout, &stderr)
			if code != tt.wantCode || stdout.String() != tt.wantStdout || stderr.String() != tt.wantStderr {
				t.Fatalf("RunCommits = (%d, %q, %q), want (%d, %q, %q)", code, stdout.String(), stderr.String(), tt.wantCode, tt.wantStdout, tt.wantStderr)
			}
		})
	}

	t.Run("invalid JSON fails closed with an annotation", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := dependabot.RunCommits(strings.NewReader("not json"), &stdout, &stderr)
		if code != 1 || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "::error::cannot parse commit list: ") || strings.Count(stderr.String(), "\n") != 1 {
			t.Fatalf("RunCommits = (%d, %q, %q)", code, stdout.String(), stderr.String())
		}
	})

	t.Run("a read error fails closed", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		code := dependabot.RunCommits(errReader{}, &stdout, &stderr)
		if code != 1 || stdout.Len() != 0 || stderr.String() != "::error::cannot read the commit list: boom\n" {
			t.Fatalf("RunCommits = (%d, %q, %q)", code, stdout.String(), stderr.String())
		}
	})
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }
