package encbomcrlf

import (
	"github.com/launchdarkly/go-sdk-common/v3/ldcontext"
	"github.com/launchdarkly/go-server-sdk/v7"
	"github.com/open-feature/go-sdk/openfeature"
)

var client = openfeature.NewClient("encbomcrlf")

var ld *ldclient.LDClient

func Enabled() bool {
	on, _ := ld.BoolVariation("k", ldcontext.New("u"), false) // want `Migrate boolean flag "k" to OpenFeature \[no-fix: encoding\]`
	return on
}
