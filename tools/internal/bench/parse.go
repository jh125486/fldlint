package bench

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	pkgLine     = regexp.MustCompile(`^pkg:\s+(\S+)`)
	pkgPrefix   = regexp.MustCompile(`^.*/go/`)
	benchLine   = regexp.MustCompile(`^Benchmark(\S+?)(?:-\d+)?\s+(\d+)\s+(.*)$`)
	guardDetail = regexp.MustCompile(`bench_test\.go:\d+: scaling (\S+): (factor=[^\n]*)`)
	guardResult = regexp.MustCompile(`(?m)^\s*--- (PASS|FAIL): (\S+/\S+)`)
	crashOutput = regexp.MustCompile(`(?m)^panic:|^fatal error:|\[build failed\]|test timed out`)
)

// goUnits maps the units go test always reports to their report field.
var goUnits = map[string]string{"ns/op": "ns_per_op", "B/op": "bytes_per_op", "allocs/op": "allocs_per_op"}

// goSizeUnits are the custom metrics the Go benchmarks report; the value is
// the size of the input.
var goSizeUnits = map[string]bool{"calls": true, "diags": true}

// ExpectedGuards are the scaling guards `task bench:go` must see finish, by
// subtest name.
var ExpectedGuards = []string{
	"TestAnalyzerScaling/one_function",
	"TestAnalyzerScaling/function_per_call",
	"TestConvertScaling/files",
	"TestConvertScaling/onefile",
}

// ParseGoBench parses `go test -bench -benchmem` text into result objects.
// `pkg` lines set the package of the benchmarks that follow; lines that are not
// benchmark results are ignored.
func ParseGoBench(text string) []any {
	out := []any{}
	pkg := ""
	for line := range strings.SplitSeq(text, "\n") {
		if m := pkgLine.FindStringSubmatch(line); m != nil {
			pkg = pkgPrefix.ReplaceAllString(m[1], "")
			continue
		}
		m := benchLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		iterations, _ := strconv.ParseFloat(m[2], 64)
		metrics := NewObj()
		r := NewObj().Set("lang", "go").Set("name", pkg+"/"+m[1]).Set("iterations", iterations).Set("metrics", metrics)
		fields := strings.Fields(m[3])
		for i := 0; i+1 < len(fields); i += 2 {
			v, err := strconv.ParseFloat(fields[i], 64)
			if err != nil {
				continue
			}
			unit := fields[i+1]
			switch {
			case goUnits[unit] != "":
				r.Set(goUnits[unit], v)
			case goSizeUnits[unit]:
				r.Set("input", NewObj().Set("unit", unit).Set("size", v))
			default:
				metrics.Set(unit, v)
			}
		}
		if _, ok := r.Get("ns_per_op"); !ok {
			continue
		}
		out = append(out, r)
	}
	return out
}

// ParseGuards parses `go test -v` output of the scaling guards into
// {name, ok, detail}, one per subtest. Each guard logs
// `scaling <subtest name>: factor=...` and the result line names the same
// subtest, so the two are paired by name, never by position: a subtest that
// fails before logging has an empty detail and cannot shift the others.
func ParseGuards(text string) []any {
	details := map[string]string{}
	for _, m := range guardDetail.FindAllStringSubmatch(text, -1) {
		details[m[1]] = m[2]
	}
	out := []any{}
	for _, m := range guardResult.FindAllStringSubmatch(text, -1) {
		out = append(out, NewObj().Set("name", m[2]).Set("ok", m[1] == "PASS").Set("detail", details[m[2]]))
	}
	return out
}

// GuardRunProblems lists what makes a guard run unusable: an expected guard
// that never reported (a panic, a timeout, a build failure, a package that did
// not run) or crash output in the text. A guard that ran and found super-linear
// cost is not a problem here; that stays informational.
func GuardRunProblems(guards []any, text string, expected []string) []string {
	problems := []string{}
	seen := map[string]bool{}
	for _, g := range guards {
		if o, ok := g.(*Obj); ok {
			if n, ok := o.Get("name"); ok {
				if s, ok := n.(string); ok {
					seen[s] = true
				}
			}
		}
	}
	for _, name := range expected {
		if !seen[name] {
			problems = append(problems, "guard did not finish: "+name)
		}
	}
	if crashOutput.MatchString(text) {
		problems = append(problems, "go test reported a panic, timeout or build failure")
	}
	return problems
}
