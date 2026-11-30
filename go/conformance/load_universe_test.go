package conformance_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadUniverse(t *testing.T) {
	t.Parallel()

	const broken = "\nvar _ int = \"broken\"\n"
	// extraPkg is a helper package a case could bring in go/extra.
	const extraPkg = "package helper\n"

	tests := []struct {
		name        string
		breakStub   bool
		withExtra   bool
		breakExtra  bool
		wantFailure bool
	}{
		{name: "clean stubs", wantFailure: false},
		{name: "clean stubs and extra helper", withExtra: true, wantFailure: false},
		{name: "broken stub", breakStub: true, wantFailure: true},
		{name: "broken extra helper", withExtra: true, breakExtra: true, wantFailure: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			stubs := filepath.Join(dir, "stubs")
			if err := copyTree(sdkStubs, stubs); err != nil {
				t.Fatal(err)
			}
			if tt.breakStub {
				f := filepath.Join(stubs, "open-feature", "go-sdk", "openfeature", "openfeature.go")
				appendTo(t, f, broken)
			}
			extra := ""
			if tt.withExtra {
				extra = filepath.Join(dir, "extra")
				pkg := filepath.Join(extra, "example.com", "helper")
				if err := os.MkdirAll(pkg, 0o755); err != nil {
					t.Fatal(err)
				}
				src := extraPkg
				if tt.breakExtra {
					src += broken
				}
				if err := os.WriteFile(filepath.Join(pkg, "helper.go"), []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			_, err := loadUniverse(stubs, extra)
			if (err != nil) != tt.wantFailure {
				t.Fatalf("loadUniverse error = %v, want failure %v", err, tt.wantFailure)
			}
		})
	}
}

func appendTo(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
