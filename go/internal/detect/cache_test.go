package detect_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

// TestEnv_Site_caches checks that the per-Env caches (client variables per
// scope, enclosing function per call) do not change what is proven: several
// functions, nested literals, shadowing, ambiguous and late declarations, and
// a second package with a different client name analysed by its own Env.
func TestEnv_Site_caches(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		pkg  string
	}{
		{name: "one package, many functions and scopes", pkg: "detectcache"},
		{name: "another package does not see the first one's client", pkg: "detectcachetwo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			analysistest.Run(t, testdata(t), probe, tt.pkg)
		})
	}
}
