// Command bench runs the repository benchmarks and works with their reports:
// go, js and java run one language, report merges what is in tmp/bench,
// compare diffs two reports and budget checks a report against the budgets.
// Run it through the bench tasks in Taskfile.yml (task bench, task bench:go,
// task bench:compare, task bench:budget, ...). It is never a PR gate.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/jh125486/fldlint/tools/internal/bench"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := bench.CLI{}.Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
