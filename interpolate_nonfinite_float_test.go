// Copyright 2018 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"math"
	"testing"
)

// TestNonFiniteFloatLiteral verifies that interpolation renders non-finite
// floats in each flavor's own syntax. The strconv forms NaN, +Inf and -Inf
// are read as identifiers by these engines, not as float literals.
func TestNonFiniteFloatLiteral(t *testing.T) {
	cases := []struct {
		name   string
		flavor Flavor
		query  string
		arg    interface{}
		want   string
	}{
		{"oracle nan", Oracle, "SELECT :1 FROM DUAL", math.NaN(), "SELECT BINARY_DOUBLE_NAN FROM DUAL"},
		{"oracle positive inf", Oracle, "SELECT :1 FROM DUAL", math.Inf(1), "SELECT BINARY_DOUBLE_INFINITY FROM DUAL"},
		{"oracle negative inf", Oracle, "SELECT :1 FROM DUAL", math.Inf(-1), "SELECT -BINARY_DOUBLE_INFINITY FROM DUAL"},
		{"oracle float32 nan", Oracle, "SELECT :1 FROM DUAL", float32(math.NaN()), "SELECT BINARY_FLOAT_NAN FROM DUAL"},
		{"oracle float32 inf", Oracle, "SELECT :1 FROM DUAL", float32(math.Inf(1)), "SELECT BINARY_FLOAT_INFINITY FROM DUAL"},
		{"oracle finite unchanged", Oracle, "SELECT :1 FROM DUAL", float64(1.5), "SELECT 1.5 FROM DUAL"},

		{"presto nan", Presto, "SELECT ?", math.NaN(), "SELECT nan()"},
		{"presto positive inf", Presto, "SELECT ?", math.Inf(1), "SELECT infinity()"},
		{"presto negative inf", Presto, "SELECT ?", math.Inf(-1), "SELECT -infinity()"},
		{"presto finite unchanged", Presto, "SELECT ?", float64(1.5), "SELECT 1.5"},

		{"cql nan", CQL, "SELECT ?", math.NaN(), "SELECT NaN"},
		{"cql positive inf", CQL, "SELECT ?", math.Inf(1), "SELECT Infinity"},
		{"cql negative inf", CQL, "SELECT ?", math.Inf(-1), "SELECT -Infinity"},
		{"cql finite unchanged", CQL, "SELECT ?", float64(1.5), "SELECT 1.5"},

		{"doris nan", Doris, "SELECT ?", math.NaN(), "SELECT CAST('NaN' AS DOUBLE)"},
		{"doris positive inf", Doris, "SELECT ?", math.Inf(1), "SELECT CAST('Infinity' AS DOUBLE)"},
		{"doris negative inf", Doris, "SELECT ?", math.Inf(-1), "SELECT CAST('-Infinity' AS DOUBLE)"},
		{"doris float32 nan", Doris, "SELECT ?", float32(math.NaN()), "SELECT CAST('NaN' AS FLOAT)"},
		{"doris finite unchanged", Doris, "SELECT ?", float64(1.5), "SELECT 1.5"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.flavor.Interpolate(c.query, []interface{}{c.arg})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
