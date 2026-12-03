package e2erun

import (
	"errors"
	"slices"
	"strings"
)

// Usage is printed (with exit code 2) for bad arguments.
const Usage = "usage: e2e js|java [--update] [--only name,name]"

// ErrUsage means the command line is not valid.
var ErrUsage = errors.New(Usage)

// Args is a parsed command line.
type Args struct {
	// Lang is "js" or "java".
	Lang string
	// Update rewrites the expected files from the observed output.
	Update bool
	// Only restricts the run to these scenarios; nil runs all of them.
	Only []string
}

// ParseArgs parses `js|java [--update] [--only name,name]`. Like the runner it
// replaces, it looks for the flags anywhere after the language and ignores
// arguments it does not know; --only without a value is a usage error.
func ParseArgs(argv []string) (Args, error) {
	var a Args
	if len(argv) > 0 {
		a.Lang = argv[0]
	}
	a.Update = slices.Contains(argv, "--update")
	if i := slices.Index(argv, "--only"); i >= 0 {
		val := ""
		if i+1 < len(argv) {
			val = argv[i+1]
		}
		a.Only = []string{}
		for n := range strings.SplitSeq(val, ",") {
			if n != "" {
				a.Only = append(a.Only, n)
			}
		}
		if len(a.Only) == 0 {
			return Args{}, ErrUsage
		}
	}
	if a.Lang != "js" && a.Lang != "java" {
		return Args{}, ErrUsage
	}
	return a, nil
}
