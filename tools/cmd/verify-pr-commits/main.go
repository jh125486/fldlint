// Command verify-pr-commits fails unless every commit of a pull request is
// authored by dependabot[bot], committed by dependabot[bot] or web-flow, and
// verified. It reads the output of
// `gh api repos/<repo>/pulls/<n>/commits --paginate --slurp` on stdin.
//
// It is built from the base commit by the build-verifier job of
// dependabot-auto-merge.yml (task verifiers:build) and run by the privileged
// job; see CONTRIBUTING.md, "Dependabot auto-merge".
package main

import (
	"os"

	"github.com/jh125486/fldlint/tools/internal/dependabot"
)

func main() {
	os.Exit(dependabot.RunCommits(os.Stdin, os.Stdout, os.Stderr))
}
