// Copyright 2018 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"math"
	"testing"
)

// TestSQLiteFloatLiteral verifies that SQLite interpolation keeps float values
// REAL, e.g. 3.0/2 is 1.5 rather than 1, and that non-finite values are valid
// literals. A bare NaN or +Inf is read as a column name.
func TestSQLiteFloatLiteral(t *testing.T) {
	cases := []struct {
		name string
		arg  interface{}
		want string
	}{
		{"whole", float64(3), "SELECT 3.0"},
		{"whole float32", float32(-3), "SELECT -3.0"},
		{"zero", float64(0), "SELECT 0.0"},
		{"fractional unchanged", float64(1.5), "SELECT 1.5"},
		{"exponent unchanged", float64(1e21), "SELECT 1e+21"},
		{"integer unchanged", 3, "SELECT 3"},
		{"nan", math.NaN(), "SELECT NULL"},
		{"positive inf", math.Inf(1), "SELECT 9e999"},
		{"negative inf", math.Inf(-1), "SELECT -9e999"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := SQLite.Interpolate("SELECT ?", []interface{}{c.arg})

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
