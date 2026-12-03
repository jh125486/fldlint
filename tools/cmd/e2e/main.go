// Command e2e runs the JS and Java end-to-end scenarios under e2e/ from the
// repository root. Run it through `task e2e:js`, `task e2e:java` or
// `task e2e:update`; see docs/e2e.md.
package main

import (
	"context"
	"os"

	"github.com/jh125486/fldlint/tools/internal/e2erun"
)

func main() {
	os.Exit(e2erun.Run(context.Background(), e2erun.Options{Args: os.Args[1:]}))
}
