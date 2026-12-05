// Package compilecheck proves that the Go fixer's output compiles against the
// real LaunchDarkly and OpenFeature Go SDKs, not only against the stubs the
// conformance harness uses.
//
// It lives in its own module so that users of the analyzer library never
// depend on the SDKs. The tests copy this module's go.mod and go.sum into a
// throwaway module per fixture case, so the SDK versions are pinned in one
// place. The blank imports keep the requirements in go.mod.
package compilecheck

import (
	// Blank imports only pin the real SDK versions in go.mod.
	_ "github.com/launchdarkly/go-sdk-common/v3/ldcontext"
	_ "github.com/launchdarkly/go-server-sdk/v7"
	_ "github.com/open-feature/go-sdk/openfeature"
)
