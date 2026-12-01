package detectcache

import (
	"context"

	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"
)

// A second file of the package: its calls are resolved against its own
// functions, so a per-file cache shared with the first file would lose this
// context parameter.
func Second(ctx context.Context) {
	_, _ = ld.BoolVariation("second", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="second" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[github\.com/open-feature/go-sdk/openfeature\] consumed=1 pure=true local=false`
}
