package broken

import (
	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"
	"github.com/launchdarkly/go-server-sdk/v7"
	"github.com/open-feature/go-sdk/openfeature"
)

var client = openfeature.NewClient("broken")

var ld *ldclient.LDClient

// Enabled is rewritable.
func Enabled(userKey string) bool {
	on, _ := ld.BoolVariation("broken-flag", ldcontext.New(userKey), false)
	return on
}

// Missing does not compile: the symbol does not exist.
func Missing() int { return undefinedSymbol }
