package e2erun_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/e2erun"
)

func TestParseArgs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		argv    []string
		want    e2erun.Args
		wantErr bool
	}{
		{name: "js", argv: []string{"js"}, want: e2erun.Args{Lang: "js"}},
		{name: "java update", argv: []string{"java", "--update"}, want: e2erun.Args{Lang: "java", Update: true}},
		{name: "only list", argv: []string{"js", "--only", "a,b"}, want: e2erun.Args{Lang: "js", Only: []string{"a", "b"}}},
		{name: "only empty items are dropped", argv: []string{"js", "--only", ",a,,"}, want: e2erun.Args{Lang: "js", Only: []string{"a"}}},
		{name: "flags in any order and unknown flags ignored", argv: []string{"js", "--bogus", "--only", "x", "--update"}, want: e2erun.Args{Lang: "js", Update: true, Only: []string{"x"}}},
		{name: "only takes the next argument even when it is a flag", argv: []string{"js", "--only", "--update"}, want: e2erun.Args{Lang: "js", Update: true, Only: []string{"--update"}}},
		{name: "no arguments", wantErr: true},
		{name: "unknown language", argv: []string{"go"}, wantErr: true},
		{name: "only without a value", argv: []string{"js", "--only"}, wantErr: true},
		{name: "only with an empty value", argv: []string{"js", "--only", ","}, wantErr: true},
		{name: "only with an empty string", argv: []string{"js", "--only", ""}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := e2erun.ParseArgs(tt.argv)
			if tt.wantErr {
				if !errors.Is(err, e2erun.ErrUsage) {
					t.Fatalf("err = %v, want ErrUsage", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
