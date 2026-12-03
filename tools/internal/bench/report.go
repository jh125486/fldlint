package bench

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// Langs are the languages a report is assembled from, in report order.
var Langs = []string{"go", "js", "java"}

// LoadReport reads and parses a report. The error is a plain message for a
// missing or unreadable file, invalid JSON, or JSON that is not a report.
func LoadReport(path string) (*Obj, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the path is a command-line argument
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %s", path, errCode(err))
	}
	doc, err := ParseJSON(data)
	if err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", path, err)
	}
	if o, ok := doc.(*Obj); ok {
		if _, ok := resultsOf(o); ok {
			return o, nil
		}
	}
	return nil, fmt.Errorf("%s is not a benchmark report (no \"results\" array)", path)
}

// errCode names a file error the way Node does (ENOENT, EACCES, ...).
func errCode(err error) string {
	var errno syscall.Errno
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "ENOENT"
	case errors.Is(err, fs.ErrPermission):
		return "EACCES"
	case errors.As(err, &errno) && errno == syscall.EISDIR:
		return "EISDIR"
	case errors.As(err, &errno) && errno == syscall.ENOTDIR:
		return "ENOTDIR"
	}
	return err.Error()
}

func resultsOf(rep *Obj) ([]any, bool) {
	v, _ := rep.Get("results")
	r, ok := v.([]any)
	return r, ok
}

// FailedGuards returns the guards of a report that did not pass.
func FailedGuards(rep *Obj) []*Obj {
	var out []*Obj
	v, _ := rep.Get("guards")
	list, _ := v.([]any)
	for _, g := range list {
		if o, ok := g.(*Obj); ok {
			if ok, _ := o.Get("ok"); !Truthy(ok) {
				out = append(out, o)
			}
		}
	}
	return out
}

// MergeReports merges the per-language files into one report. parts maps a
// language to its parsed file, or lacks it when it was not run. Each language
// keeps the environment (machine, tool versions, time) recorded when it was
// measured, so a report assembled later never labels old numbers with newer
// tools; a file without one (an older run) gets null rather than a guess.
func MergeReports(parts map[string]*Obj) (*Obj, error) {
	status := NewObj()
	environments := NewObj()
	results := []any{}
	guards := []any{}
	for _, lang := range Langs {
		d, ok := parts[lang]
		if !ok || d == nil {
			status.Set(lang, "not run")
			continue
		}
		skipped, _ := d.Get("skipped")
		if Truthy(skipped) {
			status.Set(lang, fmt.Sprintf("skipped (%s)", jsString(skipped)))
		} else {
			status.Set(lang, "ok")
		}
		env, ok := d.Get("env")
		if !ok {
			env = nil
		}
		environments.Set(lang, env)
		list, ok := resultsOf(d)
		if !ok {
			return nil, fmt.Errorf("%s results is not a list", lang)
		}
		results = append(results, list...)
		if g, ok := d.Get("guards"); ok && g != nil {
			gl, ok := g.([]any)
			if !ok {
				return nil, fmt.Errorf("%s guards is not a list", lang)
			}
			guards = append(guards, gl...)
		}
	}
	meta := NewObj().Set("parts", status).Set("environments", environments)
	return NewObj().Set("schema", 2).Set("meta", meta).Set("results", results).Set("guards", guards), nil
}

// jsString formats a JSON value the way a JavaScript template literal does for
// the scalar cases that occur in reports.
func jsString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return FormatNumber(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case nil:
		return "null"
	}
	return fmt.Sprint(v)
}
