// Another unrelated edit.
// Package plain has no LaunchDarkly usage and must stay byte-identical.
package plain

import "strings"

// Shout upper-cases s.
func Shout(s string) string { return strings.ToUpper(s) + "!" }
