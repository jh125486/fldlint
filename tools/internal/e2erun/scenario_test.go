package e2erun_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/e2erun"
)

func TestLoadScenario(t *testing.T) {
	t.Parallel()
	zero := 0
	tests := []struct {
		name    string
		json    string
		want    *e2erun.Scenario
		wantErr bool
	}{
		{
			name: "all step fields",
			json: `{"description":"d","projectFrom":"o","git":true,"unknown":1,"steps":[{"name":"s","run":["a","b"],"exit":0,"anyExit":[1,2],
"edit":[{"file":"f","prepend":"p"}],"stdinFrom":"x","tree":"t","contains":["c"],"noRecord":true,"sortLines":true,
"scrub":[["r","s"]],"sameOutputAs":"o","sameFingerprintsAs":"f","writeBaseline":"w","patch":"p","capture":"c"}]}`,
			want: &e2erun.Scenario{Description: "d", ProjectFrom: "o", Git: true, Steps: []e2erun.Step{{
				Name: "s", Run: []string{"a", "b"}, Exit: &zero, AnyExit: []int{1, 2}, Edit: []e2erun.Edit{{File: "f", Prepend: "p"}},
				StdinFrom: "x", Tree: "t", Contains: []string{"c"}, NoRecord: true, SortLines: true, Scrub: [][2]string{{"r", "s"}},
				SameOutputAs: "o", SameFingerprintAs: "f", WriteBaseline: "w", Patch: "p", Capture: "c",
			}}},
		},
		{name: "empty object", json: `{}`, want: &e2erun.Scenario{}},
		{name: "invalid json", json: `{`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := filepath.Join(t.TempDir(), "scenario.json")
			if err := os.WriteFile(p, []byte(tt.json), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := e2erun.LoadScenario(p)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
	if _, err := e2erun.LoadScenario(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("a missing file must be an error")
	}
}
