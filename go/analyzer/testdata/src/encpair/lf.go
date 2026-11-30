package encpair

import "github.com/launchdarkly/go-sdk-common/v3/ldcontext"

func EnabledLF() bool {
	on, _ := ld.BoolVariation("k2", ldcontext.New("u"), false) // want `Migrate boolean flag "k2" to OpenFeature`
	return on
}
