package crlf

import (
	"context"

	"github.com/launchdarkly/go-server-sdk/v7"
	"github.com/open-feature/go-sdk/openfeature"
)

var client = openfeature.NewClient("crlf")

var ld *ldclient.LDClient

// Enabled is rewritable.
func Enabled(userKey string) bool {
	on, _ := client.BooleanValue(context.TODO(), "crlf-flag", false, openfeature.NewEvaluationContext(userKey, nil))
	return on
}
