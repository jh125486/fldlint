package bench_test

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/bench"
)

func TestNewObj(t *testing.T) {
	t.Parallel()
	o := bench.NewObj()
	if o == nil || o.Len() != 0 || len(o.Keys()) != 0 {
		t.Fatalf("NewObj() = %v, want empty", o)
	}
}

func TestObj_Set(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		sets     [][2]any
		wantKeys []string
		wantVal  map[string]any
	}{
		{name: "keeps insertion order", sets: [][2]any{{"b", 1.0}, {"a", 2.0}}, wantKeys: []string{"b", "a"}, wantVal: map[string]any{"b": 1.0, "a": 2.0}},
		{name: "overwrite keeps the first position", sets: [][2]any{{"b", 1.0}, {"a", 2.0}, {"b", 3.0}}, wantKeys: []string{"b", "a"}, wantVal: map[string]any{"b": 3.0, "a": 2.0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			o := bench.NewObj()
			for _, s := range tt.sets {
				o.Set(s[0].(string), s[1])
			}
			if !reflect.DeepEqual(o.Keys(), tt.wantKeys) {
				t.Errorf("Keys() = %v, want %v", o.Keys(), tt.wantKeys)
			}
			if o.Len() != len(tt.wantKeys) {
				t.Errorf("Len() = %d, want %d", o.Len(), len(tt.wantKeys))
			}
			for k, want := range tt.wantVal {
				if got, ok := o.Get(k); !ok || got != want {
					t.Errorf("Get(%q) = %v, %v; want %v", k, got, ok, want)
				}
			}
		})
	}
}

func TestObj_Get(t *testing.T) {
	t.Parallel()
	o := bench.NewObj().Set("a", nil)
	if v, ok := o.Get("a"); !ok || v != nil {
		t.Errorf("Get(a) = %v, %v; want nil, true", v, ok)
	}
	if _, ok := o.Get("b"); ok {
		t.Error("Get(b) found a key that was never set")
	}
}

func TestObj_Keys(t *testing.T) {
	t.Parallel()
	o := bench.NewObj().Set("a", 1.0)
	o.Keys()[0] = "changed"
	if got := o.Keys(); got[0] != "a" {
		t.Errorf("Keys() exposed the object's own slice: %v", got)
	}
}

func TestObj_Len(t *testing.T) {
	t.Parallel()
	if got := bench.NewObj().Set("a", 1.0).Set("b", 2.0).Set("a", 3.0).Len(); got != 2 {
		t.Errorf("Len() = %d, want 2", got)
	}
}

func TestTruthy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		v    any
		want bool
	}{
		{"nil", nil, false},
		{"false", false, false},
		{"true", true, true},
		{"zero", 0.0, false},
		{"nan", math.NaN(), false},
		{"number", 3.0, true},
		{"empty string", "", false},
		{"string", "x", true},
		{"empty list", []any{}, true},
		{"empty object", bench.NewObj(), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := bench.Truthy(tt.v); got != tt.want {
				t.Errorf("Truthy(%v) = %v, want %v", tt.v, got, tt.want)
			}
		})
	}
}

func TestParseJSON(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		in      string
		want    string // Render of the parsed value, "" when an error is wanted
		wantErr string
	}{
		{name: "object keeps key order", in: `{"b":1,"a":[true,null,"x"],"c":{}}`, want: "{\n  \"b\": 1,\n  \"a\": [\n    true,\n    null,\n    \"x\"\n  ],\n  \"c\": {}\n}\n"},
		{name: "duplicate key keeps first position, last value", in: `{"a":1,"b":2,"a":3}`, want: "{\n  \"a\": 3,\n  \"b\": 2\n}\n"},
		{name: "scalar", in: ` 12.50 `, want: "12.5\n"},
		{name: "empty input", in: "", wantErr: "unexpected EOF"},
		{name: "truncated", in: `{"a":`, wantErr: "unexpected EOF"},
		{name: "invalid", in: `{nope`, wantErr: "invalid character"},
		{name: "trailing data", in: `{} {}`, wantErr: "unexpected data after"},
		{name: "number out of range", in: `1e999`, wantErr: "out of range"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := bench.ParseJSON([]byte(tt.in))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ParseJSON(%q) error = %v, want one containing %q", tt.in, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseJSON(%q) error = %v", tt.in, err)
			}
			if out := string(bench.Render(got)); out != tt.want {
				t.Errorf("Render(ParseJSON(%q)) = %q, want %q", tt.in, out, tt.want)
			}
		})
	}
}

func TestRender(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		v    any
		want string
	}{
		{"null", nil, "null\n"},
		{"bool", true, "true\n"},
		{"int", 2, "2\n"},
		{"non-finite numbers are null", []any{math.NaN(), math.Inf(1)}, "[\n  null,\n  null\n]\n"},
		{"empty containers", bench.NewObj().Set("a", []any{}).Set("b", bench.NewObj()), "{\n  \"a\": [],\n  \"b\": {}\n}\n"},
		{"escapes", "q\" b\\ \b\f\n\r\t \x01 <>&   é \xff", `"q\" b\\ \b\f\n\r\t \u0001 <>& ` + "  é " + `�"` + "\n"},
		{"nested indent", bench.NewObj().Set("a", []any{bench.NewObj().Set("b", 1.5)}), "{\n  \"a\": [\n    {\n      \"b\": 1.5\n    }\n  ]\n}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := string(bench.Render(tt.v)); got != tt.want {
				t.Errorf("Render() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormatNumber(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   float64
		want string
	}{
		{0, "0"}, {1, "1"}, {-2.5, "-2.5"}, {7277, "7277"}, {0.2345, "0.2345"}, {99999999999, "99999999999"},
		{0.30000000000000004, "0.30000000000000004"}, {1e-6, "0.000001"}, {1e-7, "1e-7"}, {1.5e-7, "1.5e-7"},
		{1e20, "100000000000000000000"}, {1e21, "1e+21"}, {1.25e30, "1.25e+30"}, {-1e-9, "-1e-9"},
		{math.NaN(), "NaN"}, {math.Inf(1), "Infinity"}, {math.Inf(-1), "-Infinity"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			if got := bench.FormatNumber(tt.in); got != tt.want {
				t.Errorf("FormatNumber(%v) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestToFixed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in       float64
		decimals int
		want     string
	}{
		{1.125, 2, "1.13"}, // an exact tie rounds up, unlike Go's %.2f
		{2.5, 0, "3"}, {1.005, 2, "1.00"}, {0, 2, "0.00"}, {0.004, 2, "0.00"}, {0.005, 2, "0.01"},
		{12.3456, 2, "12.35"}, {99.999, 2, "100.00"}, {8.35, 2, "8.35"}, {3.04, 1, "3.0"}, {3.05, 1, "3.0"},
		{-1.125, 2, "-1.13"}, {-0.001, 2, "-0.00"}, {math.Inf(1), 2, "Infinity"}, {math.NaN(), 2, "NaN"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			if got := bench.ToFixed(tt.in, tt.decimals); got != tt.want {
				t.Errorf("ToFixed(%v, %d) = %q, want %q", tt.in, tt.decimals, got, tt.want)
			}
		})
	}
}

func TestJSRound(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want float64 }{{0.5, 1}, {1.5, 2}, {2.5, 3}, {-0.5, 0}, {-1.5, -1}, {2.4, 2}, {1e6 + 0.4, 1e6}}
	for _, tt := range tests {
		t.Run(bench.FormatNumber(tt.in), func(t *testing.T) {
			t.Parallel()
			if got := bench.JSRound(tt.in); got != tt.want {
				t.Errorf("JSRound(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
