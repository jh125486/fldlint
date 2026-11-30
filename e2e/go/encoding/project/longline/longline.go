package longline

import (
	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"
	"github.com/launchdarkly/go-server-sdk/v7"
	"github.com/open-feature/go-sdk/openfeature"
)

var client = openfeature.NewClient("longline")

var ld *ldclient.LDClient

// Enabled is rewritable.

// Long has a very long line with non-ASCII text before the call.
func Long(userKey string) bool {
	/* café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 café 😀 */ on, _ := ld.BoolVariation("longline-flag", ldcontext.New(userKey), false)
	return on
}
