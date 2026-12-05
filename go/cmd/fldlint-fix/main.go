// Command fldlint-fix is the unitchecker entry point (go vet -vettool).
package main

import (
	"flag"
	"os"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/unitchecker"

	"github.com/jh125486/fldlint/go/analyzer"
	"github.com/jh125486/fldlint/go/internal/cpuprofile"
)

func main() {
	a := analyzer.Analyzer
	if output := os.Getenv(cpuprofile.Env); output != "" {
		dir := flag.String(cpuprofile.VetFlag, output, "write CPU profiles to this directory")
		// unitchecker calls os.Exit itself. The analysis callback is the
		// part of the invocation where the profiler can be stopped cleanly.
		// Protocol queries such as -flags and -V=full skip this callback.
		profiled := *a
		profiled.Run = func(pass *analysis.Pass) (any, error) {
			tool := "fldlint-vet"
			if f := flag.Lookup("fix"); f != nil && f.Value.String() == "true" {
				tool = "fldlint-fix"
			}
			defer cpuprofile.StartInDir(*dir, tool)()
			return a.Run(pass)
		}
		unitchecker.Main(&profiled)
		return
	}
	unitchecker.Main(a)
}
