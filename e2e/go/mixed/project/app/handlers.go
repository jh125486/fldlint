package app

import (
	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"

	"example.com/mixed/internal/ldx"
)

// Beta uses the client declared in another package and the OpenFeature
// client declared in client.go (a second file of this package).
func Beta(userKey string) bool {
	on, _ := ldx.Client.BoolVariation("beta-ui", ldcontext.New(userKey), false)
	return on
}

// Sticky reads a computed key and is reported, not rewritten.
func Sticky(userKey, suffix string) bool {
	on, _ := ldx.Client.BoolVariation("sticky-"+suffix, ldcontext.New(userKey), false)
	return on
}
