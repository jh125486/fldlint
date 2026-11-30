package detectcachetwo

import (
	"context"

	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"
	"github.com/launchdarkly/go-server-sdk/v7"
	"github.com/open-feature/go-sdk/openfeature"
)

var ld *ldclient.LDClient

// This package names its client differently from detectcache, so a cache
// shared between packages would show the wrong client here.
var flags = openfeature.NewClient("two")

func One(ctx context.Context) {
	_, _ = ld.BoolVariation("one", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="one" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=flags bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
}
