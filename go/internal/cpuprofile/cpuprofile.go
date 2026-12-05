// Package cpuprofile handles opt-in CPU profiling for the Go commands.
package cpuprofile

import (
	"fmt"
	"os"
	"runtime/pprof"
)

// Env controls CPU profiling. Standalone commands accept an output file or an
// existing directory. Unitchecker processes require an existing directory.
const Env = "FLDLINT_CPUPROFILE"

// VetFlag lets the Go command include the profile destination in its vet and
// fix cache keys. The unitchecker entrypoint exposes it during profiling.
const VetFlag = "fldlint-cpuprofile"

// Path returns the requested output file. When the request names a directory,
// each invocation reserves a separate file.
func Path(path, tool string) string {
	if path == "" {
		return ""
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		f, err := os.CreateTemp(path, tool+"-*.pprof")
		if err != nil {
			report(tool, err)
			return ""
		}
		closeFile(tool, f)
		return f.Name()
	}
	return path
}

// Start begins profiling if requested and returns the function that flushes
// the profile before exit. A setup failure leaves the command running.
func Start(path, tool string) func() {
	path = Path(path, tool)
	if path == "" {
		return func() {}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // the caller explicitly chooses the profile path
	return startFile(tool, f, err)
}

// StartInDir gives each process its own output file. A single file path
// would be shared by the parallel processes launched by go vet or go fix.
func StartInDir(dir, tool string) func() {
	if dir == "" {
		return func() {}
	}
	f, err := os.CreateTemp(dir, tool+"-*.pprof")
	return startFile(tool, f, err)
}

func startFile(tool string, f *os.File, err error) func() {
	if err != nil {
		report(tool, err)
		return func() {}
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		report(tool, err)
		closeFile(tool, f)
		return func() {}
	}
	return func() {
		pprof.StopCPUProfile()
		closeFile(tool, f)
	}
}

func closeFile(tool string, f *os.File) {
	if err := f.Close(); err != nil {
		report(tool, err)
	}
}

func report(tool string, err error) {
	fmt.Fprintf(os.Stderr, "%s: %s: %v\n", tool, Env, err)
}
