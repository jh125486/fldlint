// Command verify-action-pins fails unless every `uses: owner/repo@<sha> # vX.Y.Z`
// line a pull request diff adds pins the commit that the upstream tag points
// at. It reads `gh pr diff <pr>` on stdin and asks the GitHub API through
// `gh api` (GH_TOKEN must be set).
//
// It is built from the base commit by the build-verifier job of
// dependabot-auto-merge.yml (task verifiers:build) and run by the privileged
// job; see CONTRIBUTING.md, "Dependabot auto-merge".
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/jh125486/fldlint/tools/internal/dependabot"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := dependabot.RunPins(ctx, os.Stdin, os.Stdout, os.Stderr, dependabot.GH{})
	stop()
	os.Exit(code)
}
