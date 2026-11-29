// Package ldx owns the shared LaunchDarkly client.
package ldx

import (
	"time"

	ldclient "github.com/launchdarkly/go-server-sdk/v7"
)

// Client is shared by the other packages.
var Client, _ = ldclient.MakeClient("sdk-key", 5*time.Second)
