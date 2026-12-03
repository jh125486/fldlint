package bench

import (
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var tolerancePattern = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)

// budgetRow is one budget compared with the measurement of the same name.
type budgetRow struct {
	name   string
	budget float64
	got    *float64
	status string
}

// LoadBudgets reads the budgets file ({"tolerance": n, "budgets": {name: ns}}).
func LoadBudgets(path string) (*Obj, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the path is a command-line argument
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %s", path, errCode(err))
	}
	doc, err := ParseJSON(data)
	if err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", path, err)
	}
	o, ok := doc.(*Obj)
	if !ok {
		return nil, fmt.Errorf("%s is not a budgets file", path)
	}
	return o, nil
}

// BudgetSummary compares a report with the budgets and returns the Markdown
// summary. tolerance overrides the file's factor when it is not empty. A slow
// result is never an error: it is a row in the table. The error is for input
// that cannot be compared at all (a malformed tolerance, a report without a
// results list, a budget that is not a number).
func BudgetSummary(report, cfg *Obj, tolerance string) (string, error) {
	tol, err := toleranceOf(cfg, tolerance)
	if err != nil {
		return "", err
	}
	measured, err := measurements(report)
	if err != nil {
		return "", err
	}
	budgets, ok := objField(cfg, "budgets")
	if !ok {
		return "", errors.New("the budgets file has no \"budgets\" object")
	}
	var rows []budgetRow
	over, unmeasured := 0, 0
	for _, name := range budgets.Keys() {
		v, _ := budgets.Get(name)
		bud, ok := v.(float64)
		if !ok {
			return "", fmt.Errorf("budget %q is not a number", name)
		}
		row := budgetRow{name: name, budget: bud}
		if got, found := measured[name]; found && got != nil {
			row.got = got
		}
		switch {
		case row.got == nil:
			row.status = "not measured"
			unmeasured++
		case *row.got > bud*tol:
			row.status = "OVER"
			over++
		case *row.got > bud:
			row.status = "above budget, within tolerance"
		default:
			row.status = "ok"
		}
		rows = append(rows, row)
	}
	machines, err := environmentLine(report)
	if err != nil {
		return "", err
	}
	red, err := redGuards(report)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	line("### Benchmark budgets (tolerance %sx; informational, never a gate)", FormatNumber(tol))
	line("")
	line("Measured on %s.", machines)
	line("Budgets were set at about 2x the p50 measured on a different machine, so a shared runner can legitimately read slower.")
	line("")
	line("| Benchmark | Measured | Budget | Limit | Status |")
	line("|-----------|---------:|-------:|------:|--------|")
	for _, r := range rows {
		measuredText := "-"
		if r.got != nil {
			measuredText = budgetDuration(*r.got)
		}
		line("| `%s` | %s | %s | %s | %s |", r.name, measuredText, budgetDuration(r.budget), budgetDuration(r.budget*tol), r.status)
	}
	line("")
	line("%d over the limit, %d not measured, of %d budgets.", over, unmeasured, len(rows))
	if len(red) > 0 {
		line("")
		line("Scaling guards red: %s", strings.Join(red, ", "))
	}
	return b.String(), nil
}

func toleranceOf(cfg *Obj, override string) (float64, error) {
	if override != "" {
		if !tolerancePattern.MatchString(override) {
			return 0, fmt.Errorf("BENCH_TOLERANCE %q is not a number", override)
		}
		f, err := strconv.ParseFloat(override, 64)
		if err != nil || math.IsInf(f, 0) {
			return 0, fmt.Errorf("BENCH_TOLERANCE %q is not a number", override)
		}
		return f, nil
	}
	v, _ := cfg.Get("tolerance")
	f, ok := v.(float64)
	if !ok {
		return 0, errors.New("the budgets file has no numeric \"tolerance\"")
	}
	return f, nil
}

// measurements maps each result name to its ns_per_op (nil when it has none);
// a later result with the same name wins.
func measurements(report *Obj) (map[string]*float64, error) {
	list, ok := resultsOf(report)
	if !ok {
		return nil, errors.New("the report has no \"results\" array")
	}
	out := map[string]*float64{}
	for _, r := range list {
		o, ok := r.(*Obj)
		if !ok {
			return nil, errors.New("a result in the report is not an object")
		}
		nv, _ := o.Get("name")
		name, ok := nv.(string)
		if !ok {
			return nil, errors.New("a result in the report has no string name")
		}
		v, _ := o.Get("ns_per_op")
		switch x := v.(type) {
		case nil:
			out[name] = nil
		case float64:
			out[name] = &x
		default:
			return nil, fmt.Errorf("result %q has a non-numeric ns_per_op", name)
		}
	}
	return out, nil
}

func objField(o *Obj, key string) (*Obj, bool) {
	v, _ := o.Get(key)
	r, ok := v.(*Obj)
	return r, ok
}

// environmentLine reads "go: <cpu>; js: <cpu>; ..." from meta.environments.
func environmentLine(report *Obj) (string, error) {
	mv, _ := report.Get("meta")
	if mv == nil {
		return "", nil
	}
	meta, ok := mv.(*Obj)
	if !ok {
		return "", errors.New("the report's meta is not an object")
	}
	ev, _ := meta.Get("environments")
	if !Truthy(ev) {
		return "", nil
	}
	envs, ok := ev.(*Obj)
	if !ok {
		return "", errors.New("the report's meta.environments is not an object")
	}
	parts := []string{}
	for _, lang := range envs.Keys() {
		v, _ := envs.Get(lang)
		cpu := "?"
		if v != nil {
			env, ok := v.(*Obj)
			if !ok {
				return "", fmt.Errorf("the %s environment is not an object", lang)
			}
			if mach, ok := objField(env, "machine"); ok {
				if c, _ := mach.Get("cpu"); Truthy(c) {
					cpu = jsString(c)
				}
			}
		}
		parts = append(parts, lang+": "+cpu)
	}
	return strings.Join(parts, "; "), nil
}

// redGuards names the guards whose ok is exactly false.
func redGuards(report *Obj) ([]string, error) {
	gv, _ := report.Get("guards")
	if gv == nil {
		return nil, nil
	}
	list, ok := gv.([]any)
	if !ok {
		return nil, errors.New("the report's guards is not a list")
	}
	var out []string
	for _, g := range list {
		if g == nil {
			continue
		}
		o, ok := g.(*Obj)
		if !ok {
			return nil, errors.New("a guard in the report is not an object")
		}
		if v, _ := o.Get("ok"); v == false {
			n, _ := o.Get("name")
			if n == nil {
				out = append(out, "")
			} else {
				out = append(out, jsString(n))
			}
		}
	}
	return out, nil
}

// budgetDuration formats nanoseconds for the table: two decimals at most, no
// trailing zeros, the unit chosen like FmtNs.
func budgetDuration(ns float64) string {
	round2 := func(x float64) string { return FormatNumber(math.Round(x*100) / 100) }
	switch {
	case ns >= 1e9:
		return round2(ns/1e9) + " s"
	case ns >= 1e6:
		return round2(ns/1e6) + " ms"
	case ns >= 1e3:
		return round2(ns/1e3) + " us"
	}
	return FormatNumber(math.Round(ns)) + " ns"
}
