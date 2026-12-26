// Copyright 2018 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"math"
	"testing"
)

// TestPostgreSQLFloatLiteral verifies that PostgreSQL interpolation quotes
// non-finite floats. A bare NaN or +Inf is read as a column name.
func TestPostgreSQLFloatLiteral(t *testing.T) {
	cases := []struct {
		name string
		arg  interface{}
		want string
	}{
		{"nan", math.NaN(), "SELECT 'NaN'::float8"},
		{"positive inf", math.Inf(1), "SELECT 'Infinity'::float8"},
		{"negative inf", math.Inf(-1), "SELECT '-Infinity'::float8"},
		{"float32 nan", float32(math.NaN()), "SELECT 'NaN'::float8"},
		{"whole unchanged", float64(1), "SELECT 1"},
		{"fractional unchanged", float32(1.5), "SELECT 1.5"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := PostgreSQL.Interpolate("SELECT $1", []interface{}{c.arg})

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
