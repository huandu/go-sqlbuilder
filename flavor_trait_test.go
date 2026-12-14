// Copyright 2026 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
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
		a.Assert(trait != nil)
		a.Equal(trait.Name(), flavor.String())

		// Trait is a static table lookup, so repeated calls return the same
		// immutable value.
		a.Assert(trait == flavor.Trait())
	}

	a.Assert(invalidFlavor.Trait() == nil)
	a.Assert(Flavor(-1).Trait() == nil)
	a.Assert(Flavor(10000).Trait() == nil)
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
				if MySQL.Trait() == nil || MySQL.Quote("a`b") != "`a``b`" {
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
		Placeholder:              FlavorAtNumber,
		Pagination:               FetchPagination,
		PaginationDefaultOrderBy: true,
		UnionParen:               true,
		Returning:                OutputClause,
		Interpolate: InterpolateConfig{
			Placeholder:             InterpolateAtNumber,
			BracketIdent:            true,
			BracketIdentDoubleClose: true,
		},
		String: StandardString,
		Bytes:  HexNumberBytes,
	}
	flavor := DefineFlavor(config)

	a.Equal(flavor.String(), "BracketSQL")
	a.Assert(flavor >= maxFlavor)
	a.Assert(flavor.Trait() != nil)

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

func TestDefineFlavorNilConfig(t *testing.T) {
	a := assert.New(t)
	flavor := DefineFlavor(nil)

	a.Equal(flavor.String(), "<custom>")
	a.Assert(flavor.Trait() != nil)
	// A zero config disables quoting and pagination.
	a.Equal(flavor.Quote("a`b"), "a`b")

	sb := flavor.NewSelectBuilder()
	sb.Select("id").From("t").Limit(1)
	sql, _ := sb.Build()
	a.Equal(sql, "SELECT id FROM t")
}
