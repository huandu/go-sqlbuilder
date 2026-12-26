// Copyright 2026 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"reflect"
	"sync"
	"testing"

	"github.com/huandu/go-assert"
)

func TestFlavorTraitPresets(t *testing.T) {
	a := assert.New(t)
	flavors := []Flavor{
		MySQL, PostgreSQL, SQLite, SQLServer, CQL,
		ClickHouse, Presto, Oracle, Informix, Doris,
	}

	for _, flavor := range flavors {
		trait := flavor.Trait()
		a.Equal(trait.Name(), flavor.String())

		// Trait is a static table lookup, so repeated calls return the same
		// immutable value.
		a.Assert(trait == flavor.Trait())
	}

	for _, flavor := range []Flavor{invalidFlavor, Flavor(-1), Flavor(10000)} {
		assertPanics(t, func() {
			_ = flavor.Trait()
		})
	}
}

func assertPanics(t *testing.T, f func()) {
	t.Helper()

	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()

	f()
}

func TestFlavorTraitNoAllocation(t *testing.T) {
	if allocs := testing.AllocsPerRun(1000, func() {
		_ = MySQL.Trait()
	}); allocs != 0 {
		t.Fatalf("Flavor.Trait allocates %v objects per call, want 0", allocs)
	}

	if allocs := testing.AllocsPerRun(1000, func() {
		_ = PostgreSQL.String()
	}); allocs != 0 {
		t.Fatalf("Flavor.String allocates %v objects per call, want 0", allocs)
	}
}

func TestFlavorTraitConcurrentRead(t *testing.T) {
	var wg sync.WaitGroup

	for i := 0; i < 16; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for j := 0; j < 1000; j++ {
				if MySQL.Trait().Quote("a`b") != "`a``b`" {
					t.Error("unexpected trait result")
					return
				}
			}
		}()
	}

	wg.Wait()
}

func TestDefineFlavor(t *testing.T) {
	a := assert.New(t)
	config := &FlavorConfig{
		Name:                     "BracketSQL",
		QuoteOpen:                "[",
		QuoteClose:               "]",
		PaginationDefaultOrderBy: true,
		Returning:                OutputClause,
		Interpolate: InterpolateConfig{
			Placeholder:             InterpolateAtNumber,
			BracketIdent:            true,
			BracketIdentDoubleClose: true,
		},
		Bytes: HexNumberBytes,
	}
	flavor := DefineFlavor(config)

	a.Equal(flavor.String(), "BracketSQL")
	a.Assert(flavor >= maxFlavor)

	// Bracket quoting is independent of QUOTED_IDENTIFIER.
	a.Equal(flavor.Quote("a]b"), "[a]]b]")
	a.Equal(flavor.Quote("plain"), "[plain]")

	// The custom flavor is usable by every builder.
	sb := flavor.NewSelectBuilder()
	sb.Select("id").From("t").Limit(10)
	sql, args := sb.Build()
	a.Equal(sql, "SELECT id FROM t ORDER BY 1 OFFSET 0 ROWS FETCH NEXT @p1 ROWS ONLY")
	a.Equal(len(args), 1)
	a.Equal(args[0], 10)

	ub := flavor.NewUnionBuilder()
	ub.Union(Select("id").From("a"), Select("id").From("b")).Limit(5)
	sql, args = ub.Build()
	a.Equal(sql, "(SELECT id FROM a) UNION (SELECT id FROM b) ORDER BY 1 OFFSET 0 ROWS FETCH NEXT @p1 ROWS ONLY")
	a.Equal(args, []interface{}{5})

	ib := flavor.NewInsertBuilder()
	ib.InsertInto("t").Cols("a").Values(1)
	sql, args = ib.Build()
	a.Equal(sql, "INSERT INTO t (a) VALUES (@p1)")
	a.Equal(args, []interface{}{1})

	// Interpolation uses the custom lexical rules and value encoding.
	query, err := flavor.Interpolate("SELECT [a?b] WHERE id = @p1", []interface{}{1})
	a.NilError(err)
	a.Equal(query, "SELECT [a?b] WHERE id = 1")
}

func TestDefineFlavorCopiesConfig(t *testing.T) {
	a := assert.New(t)
	config := &FlavorConfig{
		Name:       "CopyMe",
		QuoteOpen:  "<",
		QuoteClose: ">",
	}
	flavor := DefineFlavor(config)

	config.Name = "Changed"
	config.QuoteOpen = "{"
	config.QuoteClose = "}"

	a.Equal(flavor.String(), "CopyMe")
	a.Equal(flavor.Quote("a>b"), "<a>>b>")
}

func TestDefineFlavorStandardDefaults(t *testing.T) {
	a := assert.New(t)
	flavor := DefineFlavor(&FlavorConfig{Name: "Standard"})
	trait := flavor.Trait()

	// Zero config selects standard SQL behavior.
	a.Equal(trait.Quote("a`b"), "\"a`b\"")
	a.Equal(trait.Quote(`a"b`), `"a""b"`)
	a.Equal(trait.ReturningStyle(), NoReturning)
	a.Equal(trait.DistinctFromStyle(), NativeDistinctFrom)
	a.Assert(!trait.SupportsILike())
	a.Assert(trait.QualifyColumns())
	a.Assert(trait.NeedsParen())
	a.Assert(!trait.SupportsUpdateFrom())
	a.Assert(!trait.DeleteUsingClause())
	a.Assert(!trait.CTETablesAfterUpdate())
	a.Assert(!trait.MultiRowInsertAll())

	a.Equal(string(trait.WriteBool(nil, true)), "TRUE")

	buf, err := trait.WriteBytes(nil, []byte{0x00, 0x01, 0xab})
	a.NilError(err)
	a.Equal(string(buf), "X'0001AB'")

	sb := flavor.NewSelectBuilder()
	sb.Select("id").From("t").Limit(1)
	sql, args := sb.Build()
	a.Equal(sql, "SELECT id FROM t OFFSET 0 ROWS FETCH NEXT ? ROWS ONLY")
	a.Equal(args, []interface{}{1})
}

func TestDefineFlavorNilConfig(t *testing.T) {
	a := assert.New(t)
	flavor := DefineFlavor(nil)

	a.Equal(flavor.String(), "<custom>")
	a.Equal(flavor.Quote("a`b"), "\"a`b\"")

	sb := flavor.NewSelectBuilder()
	sb.Select("id").From("t").Limit(1)
	sql, _ := sb.Build()
	a.Equal(sql, "SELECT id FROM t OFFSET 0 ROWS FETCH NEXT ? ROWS ONLY")
}

func TestFlavorDerive(t *testing.T) {
	a := assert.New(t)
	bracket := SQLServer.Derive(func(c *FlavorConfig) {
		c.Name = "SQLServerBracket"
		c.QuoteOpen, c.QuoteClose = "[", "]"
	})

	a.Equal(bracket.String(), "SQLServerBracket")
	a.Equal(bracket.Quote("a]b"), "[a]]b]")

	// Everything not touched by the option keeps SQLServer behavior.
	sb := bracket.NewSelectBuilder()
	sb.Select("id").From("t").Limit(10)
	sql, args := sb.Build()
	a.Equal(sql, "SELECT id FROM t ORDER BY 1 OFFSET 0 ROWS FETCH NEXT @p1 ROWS ONLY")
	a.Equal(args, []interface{}{10})

	ib := bracket.NewInsertBuilder()
	ib.InsertInto("t").Cols("a").Values(1).Returning("a")
	sql, _ = ib.Build()
	a.Equal(sql, "INSERT INTO t (a) OUTPUT INSERTED.a VALUES (@p1)")

	query, err := bracket.Interpolate("SELECT @p1, @p2", []interface{}{"a'b", []byte{0xab}})
	a.NilError(err)
	a.Equal(query, "SELECT N'a''b', 0xAB")
}

func TestFlavorDeriveResetsToStandard(t *testing.T) {
	a := assert.New(t)

	// MySQL deviates from standard SQL in several ways. Reset the string,
	// binary, distinct-from and insert-ignore behaviors explicitly.
	derived := MySQL.Derive(func(c *FlavorConfig) {
		c.Name = "MySQLStandardLiterals"
		c.String = StandardString
		c.Bytes = XHexBytes
		c.DistinctFrom = NativeDistinctFrom
		c.InsertIgnoreVerb = "INSERT"
		c.CTETablesAfterUpdate = false
	})

	// Quoting was not touched and stays MySQL-specific.
	a.Equal(derived.Quote("a`b"), "`a``b`")

	query, err := derived.Interpolate("SELECT ?, ?", []interface{}{"a'b", []byte{0xab}})
	a.NilError(err)
	a.Equal(query, "SELECT 'a''b', X'AB'")
	a.Equal(derived.Trait().DistinctFromStyle(), NativeDistinctFrom)
}

func TestFlavorDeriveChained(t *testing.T) {
	a := assert.New(t)
	first := PostgreSQL.Derive(func(c *FlavorConfig) {
		c.Name = "PG1"
		c.Pagination = LimitOffsetPagination
	})
	second := first.Derive(func(c *FlavorConfig) {
		c.Name = "PG2"
		c.SupportsILike = false
	})

	a.Equal(second.String(), "PG2")
	a.Assert(!second.Trait().SupportsILike())

	// Pagination set by the first derivation survives the second one.
	sb := second.NewSelectBuilder()
	sb.Select("id").From("t").Limit(1).Offset(2)
	sql, _ := sb.Build()
	a.Equal(sql, "SELECT id FROM t LIMIT $1 OFFSET $2")
}

func TestFlavorDeriveDefaults(t *testing.T) {
	a := assert.New(t)

	// No options keeps the base name and behavior.
	derived := MySQL.Derive()
	a.Equal(derived.String(), "MySQL")
	a.Equal(derived.Quote("a`b"), "`a``b`")
}

func TestFloatWholeNeedsDecimal(t *testing.T) {
	// Only flavors that infer an integer for a whole numeric literal need ".0".
	// PostgreSQL must keep "3": "3.0" is numeric and prevents index scans on
	// integer columns in WHERE / IN.
	flavors := []Flavor{
		MySQL, PostgreSQL, SQLite, SQLServer, CQL,
		ClickHouse, Presto, Oracle, Informix, Doris,
	}

	for _, flavor := range flavors {
		got := flavor.Trait().WriteFloat(nil, 3, 64)
		want := "3"
		if flavor == SQLite || flavor == ClickHouse {
			want = "3.0"
		}

		if string(got) != want {
			t.Errorf("%s.WriteFloat(3) = %q, want %q", flavor, got, want)
		}
	}

	// The option can be adjusted independently of FloatLiteralStyle.
	pgDecimal := PostgreSQL.Derive(func(c *FlavorConfig) {
		c.FloatWholeNeedsDecimal = true
	})
	if got := pgDecimal.Trait().WriteFloat(nil, 3, 64); string(got) != "3.0" {
		t.Errorf("derived PostgreSQL WriteFloat(3) = %q, want 3.0", got)
	}

	sqlitePlain := SQLite.Derive(func(c *FlavorConfig) {
		c.FloatWholeNeedsDecimal = false
	})
	if got := sqlitePlain.Trait().WriteFloat(nil, 3, 64); string(got) != "3" {
		t.Errorf("derived SQLite WriteFloat(3) = %q, want 3", got)
	}
}

func TestFlavorTraitLayout(t *testing.T) {
	// FlavorTrait is deliberately a two-pointer value, like string, so that
	// Flavor.Trait can return it by value without copying the config.
	typ := reflect.TypeOf(FlavorTrait{})
	if typ.NumField() != 2 {
		t.Fatalf("FlavorTrait has %d fields, want 2 pointers", typ.NumField())
	}

	for i := 0; i < typ.NumField(); i++ {
		if kind := typ.Field(i).Type.Kind(); kind != reflect.Ptr {
			t.Fatalf("FlavorTrait field %d has kind %v, want pointer", i, kind)
		}
	}
}
