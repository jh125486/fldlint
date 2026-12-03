// Package bench orchestrates the repository benchmarks: it runs the Go, JS and
// Java workloads, parses and merges their results into the schema-2 report,
// compares two reports and checks a report against the budgets. The workloads
// themselves stay in their own language; this package only drives them.
package bench

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Obj is a JSON object that remembers the order its keys were first set in, so
// a report is written with the field order the producers chose (JavaScript
// objects behave the same way and the report format is defined by that order).
type Obj struct {
	keys []string
	vals map[string]any
}

// NewObj returns an empty object.
func NewObj() *Obj { return &Obj{vals: map[string]any{}} }

// Set stores v under key. A key that already exists keeps its position.
func (o *Obj) Set(key string, v any) *Obj {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = v
	return o
}

// Get returns the value under key and whether it is present.
func (o *Obj) Get(key string) (any, bool) {
	v, ok := o.vals[key]
	return v, ok
}

// Keys returns the keys in insertion order.
func (o *Obj) Keys() []string { return append([]string(nil), o.keys...) }

// Len returns the number of keys.
func (o *Obj) Len() int { return len(o.keys) }

// Truthy reports whether v is truthy the way JavaScript sees it: false, null,
// zero, NaN and the empty string are not.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && !math.IsNaN(x)
	case string:
		return x != ""
	}
	return true
}

// ParseJSON decodes one JSON document into *Obj, []any, string, float64, bool
// or nil, keeping object key order. Anything after the document is an error.
func ParseJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after the top-level value")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		if t == '{' {
			o := NewObj()
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				o.Set(kt.(string), v)
			}
			_, err := dec.Token()
			return o, err
		}
		arr := []any{}
		for dec.More() {
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		_, err := dec.Token()
		return arr, err
	case json.Number:
		f, err := t.Float64()
		if err != nil {
			return nil, fmt.Errorf("number %s out of range", t)
		}
		return f, nil
	}
	return tok, nil
}

// Render writes v the way JSON.stringify(v, null, 2) does, plus a final
// newline: two-space indent, "[]" and "{}" for empty containers, numbers in
// JavaScript notation and no HTML escaping.
func Render(v any) []byte {
	var b bytes.Buffer
	render(&b, v, "")
	b.WriteByte('\n')
	return b.Bytes()
}

func render(b *bytes.Buffer, v any, indent string) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case int:
		b.WriteString(strconv.Itoa(x))
	case float64:
		// JSON.stringify writes non-finite numbers as null.
		if math.IsNaN(x) || math.IsInf(x, 0) {
			b.WriteString("null")
			return
		}
		b.WriteString(FormatNumber(x))
	case string:
		quote(b, x)
	case *Obj:
		if x.Len() == 0 {
			b.WriteString("{}")
			return
		}
		in := indent + "  "
		b.WriteString("{\n")
		for i, k := range x.keys {
			b.WriteString(in)
			quote(b, k)
			b.WriteString(": ")
			render(b, x.vals[k], in)
			if i < len(x.keys)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(indent + "}")
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		in := indent + "  "
		b.WriteString("[\n")
		for i, e := range x {
			b.WriteString(in)
			render(b, e, in)
			if i < len(x)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(indent + "]")
	default:
		panic(fmt.Sprintf("bench: cannot render %T", v))
	}
}

// quote writes s as a JSON string with JSON.stringify's escapes: the short
// forms for control characters, \u00xx for the rest below 0x20, and invalid
// UTF-8 as �.
func quote(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteString(`�`)
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20:
			fmt.Fprintf(b, `\u%04x`, r)
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	b.WriteByte('"')
}

// FormatNumber formats f like JavaScript's Number to string conversion:
// shortest round-trip digits, an exponent only below 1e-6 or from 1e21 on, and
// "Infinity" or "NaN" for the values JSON cannot hold.
func FormatNumber(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	abs := math.Abs(f)
	if abs >= 1e-6 && abs < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	s := strconv.FormatFloat(f, 'e', -1, 64) // 1.5e-07
	mant, exp, _ := strings.Cut(s, "e")
	sign := exp[0]
	exp = strings.TrimLeft(exp[1:], "0")
	if sign == '-' {
		return mant + "e-" + exp
	}
	return mant + "e+" + exp
}

// ToFixed formats f with the given number of decimals like
// Number.prototype.toFixed: the exact binary value is rounded half up, so 1.125
// with two decimals is "1.13" (Go's own formatting gives "1.12").
func ToFixed(f float64, decimals int) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	neg := f < 0
	if neg {
		f = -f
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	r := new(big.Rat).SetFloat64(f)
	r.Mul(r, new(big.Rat).SetInt(scale))
	r.Add(r, big.NewRat(1, 2))
	n := new(big.Int).Quo(r.Num(), r.Denom()) // floor: r is non-negative
	s := n.String()
	if decimals > 0 {
		if len(s) <= decimals {
			s = strings.Repeat("0", decimals-len(s)+1) + s
		}
		s = s[:len(s)-decimals] + "." + s[len(s)-decimals:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

// JSRound rounds half up like Math.round.
func JSRound(f float64) float64 { return math.Floor(f + 0.5) }
