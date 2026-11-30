package crlf

import (
	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"
	"github.com/launchdarkly/go-server-sdk/v7"
	"github.com/open-feature/go-sdk/openfeature"
)

var client = openfeature.NewClient("crlf")

var ld *ldclient.LDClient

// Enabled is rewritable.
func Enabled(userKey string) bool {
	on, _ := ld.BoolVariation("crlf-flag", ldcontext.New(userKey), false)
	return on
}
