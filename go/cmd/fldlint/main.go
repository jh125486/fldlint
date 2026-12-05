// Command fldlint runs the fldlint analyzer standalone.
package main

import (
	"os"

	"golang.org/x/tools/go/analysis/singlechecker"

	"github.com/jh125486/fldlint/go/analyzer"
	"github.com/jh125486/fldlint/go/internal/cpuprofile"
)

func main() {
	// The driver flushes its profile before exiting. A command-line
	// -cpuprofile flag, if present, overrides the environment value.
	if path := cpuprofile.Path(os.Getenv(cpuprofile.Env), "fldlint"); path != "" {
		os.Args = append([]string{os.Args[0], "-cpuprofile=" + path}, os.Args[1:]...)
	}
	singlechecker.Main(analyzer.Analyzer)
}
