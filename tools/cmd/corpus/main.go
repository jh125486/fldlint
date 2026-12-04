// Command corpus runs the real-repo corpus (spec/corpus.json): run, compare,
// summary, snapshot and selftest. Run it through `task corpus` and the other
// corpus tasks; see scripts/corpus/README.md.
package main

import (
	"fmt"
	"os"

	"github.com/jh125486/fldlint/tools/internal/corpus"
)

func main() {
	cwd, err := os.Getwd()
	if err == nil {
		var root string
		if root, err = corpus.FindRoot(cwd); err == nil {
			os.Exit(corpus.NewRunner(root, os.Stdout, os.Stderr).Main(os.Args[1:]))
		}
	}
	fmt.Fprintf(os.Stderr, "corpus: %v\n", err)
	os.Exit(2)
}
