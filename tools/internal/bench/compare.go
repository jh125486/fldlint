package bench

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Row is one result both reports have: Ratio is After / Before, above 1 is
// slower.
type Row struct {
	Name          string
	Before, After float64
	Ratio         float64
}

// Comparison is the outcome of CompareReports.
type Comparison struct {
	Rows       []Row
	OnlyBefore []string
	OnlyAfter  []string
}

// indexResults maps a result name to its ns_per_op, in first-seen order, for
// the results that carry one.
func indexResults(rep *Obj) (names []string, ns map[string]float64) {
	ns = map[string]float64{}
	list, _ := resultsOf(rep)
	for _, r := range list {
		o, ok := r.(*Obj)
		if !ok {
			continue
		}
		v, ok := o.Get("ns_per_op")
		if !ok {
			continue
		}
		f, ok := v.(float64)
		if !ok {
			continue
		}
		name, _ := o.Get("name")
		key := jsString(name)
		if _, seen := ns[key]; !seen {
			names = append(names, key)
		}
		ns[key] = f
	}
	return names, ns
}

// CompareReports compares two reports: a row for every result both have,
// sorted by name, plus the names only one of them has.
func CompareReports(before, after *Obj) Comparison {
	na, ia := indexResults(before)
	nb, ib := indexResults(after)
	var c Comparison
	for _, name := range na {
		b, ok := ib[name]
		if !ok {
			c.OnlyBefore = append(c.OnlyBefore, name)
			continue
		}
		c.Rows = append(c.Rows, Row{Name: name, Before: ia[name], After: b, Ratio: b / ia[name]})
	}
	for _, name := range nb {
		if _, ok := ia[name]; !ok {
			c.OnlyAfter = append(c.OnlyAfter, name)
		}
	}
	slices.SortStableFunc(c.Rows, func(x, y Row) int { return localeCompare(x.Name, y.Name) })
	return c
}

// FmtNs formats a duration given in nanoseconds for people.
func FmtNs(ns float64) string {
	switch {
	case ns >= 1e9:
		return ToFixed(ns/1e9, 2) + " s"
	case ns >= 1e6:
		return ToFixed(ns/1e6, 2) + " ms"
	case ns >= 1e3:
		return ToFixed(ns/1e3, 2) + " us"
	}
	return FormatNumber(ns) + " ns"
}

// WriteComparison prints the comparison table, the names only one report has
// and every scaling guard that was red in either report.
func WriteComparison(w io.Writer, before, after *Obj) {
	c := CompareReports(before, after)
	width := 4
	for _, r := range c.Rows {
		width = max(width, utf16Len(r.Name))
	}
	_, _ = fmt.Fprintf(w, "%s  %s  %s  %s\n", padEnd("name", width), padStart("before", 10), padStart("after", 10), padStart("after/before", 12))
	for _, r := range c.Rows {
		_, _ = fmt.Fprintf(w, "%s  %s  %s  %s\n", padEnd(r.Name, width), padStart(FmtNs(r.Before), 10), padStart(FmtNs(r.After), 10), padStart(ToFixed(r.Ratio, 2), 12))
	}
	if len(c.OnlyBefore) > 0 {
		_, _ = fmt.Fprintf(w, "\nonly in before: %s\n", strings.Join(c.OnlyBefore, ", "))
	}
	if len(c.OnlyAfter) > 0 {
		_, _ = fmt.Fprintf(w, "only in after: %s\n", strings.Join(c.OnlyAfter, ", "))
	}
	for _, side := range []struct {
		label string
		rep   *Obj
	}{{"before", before}, {"after", after}} {
		for _, g := range FailedGuards(side.rep) {
			name, _ := g.Get("name")
			detail, _ := g.Get("detail")
			d := ""
			if Truthy(detail) {
				d = fmt.Sprintf(" (%s)", jsString(detail))
			}
			_, _ = fmt.Fprintf(w, "\nscaling guard red in %s: %s%s\n", side.label, jsString(name), d)
		}
	}
}

func padEnd(s string, n int) string {
	if k := utf16Len(s); k < n {
		return s + strings.Repeat(" ", n-k)
	}
	return s
}

func padStart(s string, n int) string {
	if k := utf16Len(s); k < n {
		return strings.Repeat(" ", n-k) + s
	}
	return s
}

// collationOrder is the order of printable ASCII in the default ICU collation
// (the one String.prototype.localeCompare uses): punctuation, then digits, then
// letters with the two cases sharing one primary weight.
const collationOrder = " _-,;:!?.'\"()[]{}@*/\\&#%`^+<=>|~$0123456789abcdefghijklmnopqrstuvwxyz"

// latin1Base maps the Latin-1 letters with diacritics (U+00C0 to U+00FF) to
// their base letter; 0 where the code point is not a letter.
const latin1Base = "AAAAAA\x00CEEEEIIII" + "DNOOOOO\x00OUUUUY\x00\x00" + "aaaaaa\x00ceeeeiiii" + "dnooooo\x00ouuuuy\x00y"

// fold returns the base letter of r and whether r carried a diacritic.
func fold(r rune) (rune, bool) {
	if r >= 0xC0 && r <= 0xFF {
		if b := latin1Base[r-0xC0]; b != 0 {
			return rune(b), true
		}
	}
	return r, false
}

// primary is the weight of r at the first collation level: case and diacritics
// do not count. Other symbols sort between the punctuation and the digits and
// anything else after the letters.
func primary(r rune) int {
	r, _ = fold(r)
	if r >= 'A' && r <= 'Z' {
		r += 'a' - 'A'
	}
	if i := strings.IndexRune(collationOrder, r); i >= 0 {
		return 2 * i
	}
	if r > 0x7f && (unicode.IsSymbol(r) || unicode.IsPunct(r)) {
		return 2*strings.IndexRune(collationOrder, '0') - 1
	}
	return 2000 + int(r)
}

// localeCompare orders names like localeCompare does for the names benchmarks
// have: by primary weight, then unaccented before accented, then lower case
// before upper case. Characters outside ASCII and Latin-1 sort by code point
// after the letters.
func localeCompare(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	for i := 0; i < len(ra) && i < len(rb); i++ {
		if pa, pb := primary(ra[i]), primary(rb[i]); pa != pb {
			return pa - pb
		}
	}
	if len(ra) != len(rb) {
		return len(ra) - len(rb)
	}
	for i := range ra {
		_, aa := fold(ra[i])
		_, ab := fold(rb[i])
		if aa != ab {
			if aa {
				return 1
			}
			return -1
		}
	}
	for i := range ra {
		if ra[i] != rb[i] {
			if ra[i] > rb[i] { // lower case sorts first, and is the larger code point
				return -1
			}
			return 1
		}
	}
	return 0
}

// utf16Len is the length JavaScript's String.length reports: UTF-16 code units,
// so a character outside the BMP counts as two.
func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }
