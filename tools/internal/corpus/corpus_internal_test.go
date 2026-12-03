// Whitebox: the finding counters are unexported.
package corpus

import (
	"reflect"
	"testing"
)

func TestCountsAddFromMessage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		rule    string
		message string
		want    Counts
	}{
		{"a rewrite carries neither marker", "bool-variation", "replace this", Counts{Total: 1, Rewrites: map[string]int{"bool-variation": 1}}},
		{"skip", "bool-variation", "x [skip: dynamic-key] y", Counts{Total: 1, Skips: map[string]int{"dynamic-key": 1}}},
		{"no-fix is keyed rule:category", "bool-variation", "[no-fix: comment]", Counts{Total: 1, NoFix: map[string]int{"bool-variation:comment": 1}}},
		{"skip wins over no-fix", "r", "[skip: a] [no-fix: b]", Counts{Total: 1, Skips: map[string]int{"a": 1}}},
		{"uppercase categories are not markers", "r", "[skip: Dynamic]", Counts{Total: 1, Rewrites: map[string]int{"r": 1}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := NewCounts()
			c.addFromMessage(tt.rule, tt.message)
			for _, m := range []*map[string]int{&tt.want.Rewrites, &tt.want.Skips, &tt.want.NoFix} {
				if *m == nil {
					*m = map[string]int{}
				}
			}
			if !reflect.DeepEqual(*c, tt.want) {
				t.Errorf("got %+v, want %+v", *c, tt.want)
			}
		})
	}
}

func TestCountsErrorMaps(t *testing.T) {
	t.Parallel()
	c := NewCounts()
	if c.ParseErrors != nil || c.AnalysisErrors != nil {
		t.Fatal("the error maps start absent")
	}
	c.bumpParseError("parse-error")
	c.bumpParseError("parse-error")
	c.bumpAnalysisError("pkg")
	if c.ParseErrors["parse-error"] != 2 || c.AnalysisErrors["pkg"] != 1 {
		t.Errorf("%+v", c)
	}
}
