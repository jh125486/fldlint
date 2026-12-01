package detectcache

import (
	"context"

	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"
	"github.com/open-feature/go-sdk/openfeature"
)

type S struct{}

func Generic[T any](ctx context.Context, v T) {
	_, _ = ld.BoolVariation("generic", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="generic" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
	_ = v
}

func (S) Method(ctx context.Context) {
	_, _ = ld.BoolVariation("method", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="method" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
}

func (s *S) PtrMethod(ctx context.Context) {
	_, _ = ld.BoolVariation("ptr-method", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="ptr-method" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
	_ = s
}

func Deferred(ctx context.Context) {
	defer ld.BoolVariation("defer", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="defer" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
	go ld.BoolVariation("go", ldcontext.New("u"), false)       // want `method=BoolVariation static=true key="go" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
}

// The client is a parameter of the function, in the function's own scope.
func ClientParam(ctx context.Context, c *openfeature.Client) {
	_, _ = ld.BoolVariation("param", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="param" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=c bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
}

// The literal captures the enclosing function's local client; its own (empty)
// parameter list means no context parameter applies.
func ClosureCapture(ctx context.Context) {
	local := openfeature.NewClient("captured")
	func() {
		_, _ = ld.BoolVariation("closure", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="closure" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=local bound=true default=false typed=true goctx=context\.TODO\(\) add=\[\] consumed=1 pure=true local=false`
	}()
	_ = local
}
