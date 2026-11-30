package detectcache

import (
	"context"

	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"
	"github.com/launchdarkly/go-server-sdk/v7"
	"github.com/open-feature/go-sdk/openfeature"
)

var client = openfeature.NewClient("pkg")

var ld *ldclient.LDClient

// Outside any function: no enclosing context parameter.
var _, _ = ld.BoolVariation("init", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="init" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=context\.TODO\(\) add=\[\] consumed=1 pure=true local=false`

func One(ctx context.Context) {
	_, _ = ld.BoolVariation("one", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="one" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
}

func TwoCtx(a, b context.Context) {
	_, _ = ld.BoolVariation("two", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="two" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=context\.TODO\(\) add=\[\] consumed=1 pure=true local=false`
}

func Lit(ctx context.Context) {
	_, _ = ld.BoolVariation("outer-before", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="outer-before" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
	func() {
		_, _ = ld.BoolVariation("lit", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="lit" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=context\.TODO\(\) add=\[\] consumed=1 pure=true local=false`
	}()
	func(inner context.Context) {
		_, _ = ld.BoolVariation("lit-own", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="lit-own" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=inner add=\[\] consumed=1 pure=true local=false`
	}(ctx)
	_, _ = ld.BoolVariation("outer-after", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="outer-after" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
}

func Shadowed(ctx context.Context) {
	{
		ctx := context.Background()
		_ = ctx
		_, _ = ld.BoolVariation("shadowed", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="shadowed" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=context\.TODO\(\) add=\[\] consumed=1 pure=true local=false`
	}
	_, _ = ld.BoolVariation("unshadowed", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="unshadowed" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
}

func LocalClient(ctx context.Context) {
	local := openfeature.NewClient("local")
	_, _ = ld.BoolVariation("local", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="local" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=local bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
	{
		_, _ = ld.BoolVariation("local-nested", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="local-nested" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=local bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
	}
	_ = local
}

func Ambiguous(ctx context.Context) {
	a := openfeature.NewClient("a")
	b := openfeature.NewClient("b")
	_, _ = ld.BoolVariation("ambiguous", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="ambiguous" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client= bound=false default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
	_, _ = a, b
}

func PackageAgain(ctx context.Context) {
	_, _ = ld.BoolVariation("package", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="package" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
}

func BeforeDecl(ctx context.Context) {
	_, _ = ld.BoolVariation("before", ldcontext.New("u"), false) // want `method=BoolVariation static=true key="before" ctx=true eval=openfeature\.NewEvaluationContext\("u", nil\) client=client bound=true default=false typed=true goctx=ctx add=\[\] consumed=1 pure=true local=false`
	client := openfeature.NewClient("late")
	_ = client
}
