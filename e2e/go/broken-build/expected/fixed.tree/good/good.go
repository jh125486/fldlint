package good

import (
	"context"

	"github.com/launchdarkly/go-server-sdk/v7"
	"github.com/open-feature/go-sdk/openfeature"
)

var client = openfeature.NewClient("good")

var ld *ldclient.LDClient

// Enabled is rewritable.
func Enabled(userKey string) bool {
	on, _ := client.BooleanValue(context.TODO(), "good-flag", false, openfeature.NewEvaluationContext(userKey, nil))
	return on
}
