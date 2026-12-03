// Command prepare-release-pr materializes one Release Please candidate into the
// current release worktree. Run it through `task release:prepare`.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jh125486/fldlint/tools/internal/releaseprep"
)

func main() {
	err := releaseprep.Run(context.Background(), releaseprep.Options{Args: os.Args[1:]})
	if err != nil {
		if !errors.Is(err, releaseprep.ErrReported) {
			fmt.Fprintln(os.Stderr, err.Error())
		}
		os.Exit(1)
	}
}
