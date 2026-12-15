// Copyright 2018 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"errors"
	"fmt"
)

// Supported flavors.
const (
	invalidFlavor Flavor = iota

	MySQL
	PostgreSQL
	SQLite
	SQLServer
	CQL
	ClickHouse
	Presto
	Oracle
	Informix
	Doris

	// maxFlavor is the sentinel one past the last valid Flavor.
	maxFlavor
)

var (
	// DefaultFlavor is the default flavor for all builders.
	DefaultFlavor = MySQL
)

var (
	// ErrInterpolateNotImplemented means the method or feature is not implemented right now.
	ErrInterpolateNotImplemented = errors.New("go-sqlbuilder: interpolation for this flavor is not implemented")

	// ErrInterpolateMissingArgs means there are some args missing in query, so it's not possible to
	// prepare a query with such args.
	ErrInterpolateMissingArgs = errors.New("go-sqlbuilder: not enough args when interpolating")

	// ErrInterpolateUnsupportedArgs means that some types of the args are not supported.
	ErrInterpolateUnsupportedArgs = errors.New("go-sqlbuilder: unsupported args when interpolating")

	// ErrUnsafeIdentifier means Flavor.QuoteChecked refused an identifier
	// because the flavor cannot quote it safely without character-set
	// information.
	ErrUnsafeIdentifier = errors.New("go-sqlbuilder: unsafe identifier for this flavor")
)

// Flavor is the flag to control the format of compiled sql.
//
// Every predefined flavor has an immutable FlavorTrait that describes its
// behavior. Use DefineFlavor to register additional flavors without changing
// the predefined Flavor constants.
type Flavor int

// Trait returns the immutable behavior descriptor of f. It is a static table
// lookup: it allocates nothing and is safe for concurrent use, provided no
// goroutine calls DefineFlavor at the same time.
//
// Trait panics if f does not identify a defined flavor. Only an unchecked
// integer conversion can produce such a value; a Flavor obtained from this
// package or from DefineFlavor is always valid.
func (f Flavor) Trait() FlavorTrait {
	if !f.valid() {
		panic(fmt.Errorf("go-sqlbuilder: invalid flavor %d", int(f)))
	}

	return flavorTraits[f]
}

func (f Flavor) valid() bool {
	return f > invalidFlavor && int(f) < len(flavorTraits)
}

// String returns the name of f.
func (f Flavor) String() string {
	if !f.valid() {
		return "<invalid>"
	}

	return f.Trait().Name()
}

// Interpolate parses sql returned by `Args#Compile` or `Builder`,
// and interpolate args to replace placeholders in the sql.
//
// Interpolation follows each dialect's default string and identifier syntax on a best-effort basis.
// It does not model non-default server settings or every edge-case syntax; for instance, PostgreSQL
// strings are scanned assuming standard_conforming_strings is on. To handle a custom setup, either
// define a Flavor with DefineFlavor and set FlavorConfig.Interpolate, or create an Interpolator from
// a custom InterpolateConfig and pass the desired Flavor to its Interpolate method for value encoding.
//
// If there are some args missing in sql, e.g. the number of placeholders are larger than len(args),
// returns ErrMissingArgs error.
func (f Flavor) Interpolate(sql string, args []interface{}) (string, error) {
	if !f.valid() {
		return "", ErrInterpolateNotImplemented
	}

	in := f.Trait().interpolator()
	if in == nil {
		return "", ErrInterpolateNotImplemented
	}

	return in.Interpolate(sql, args, f)
}

// NewCreateTableBuilder creates a new CREATE TABLE builder with flavor.
func (f Flavor) NewCreateTableBuilder() *CreateTableBuilder {
	b := newCreateTableBuilder()
	b.SetFlavor(f)
	return b
}

// NewDeleteBuilder creates a new DELETE builder with flavor.
func (f Flavor) NewDeleteBuilder() *DeleteBuilder {
	b := newDeleteBuilder()
	b.SetFlavor(f)
	return b
}

// NewInsertBuilder creates a new INSERT builder with flavor.
func (f Flavor) NewInsertBuilder() *InsertBuilder {
	b := newInsertBuilder()
	b.SetFlavor(f)
	return b
}

// NewSelectBuilder creates a new SELECT builder with flavor.
func (f Flavor) NewSelectBuilder() *SelectBuilder {
	b := newSelectBuilder()
	b.SetFlavor(f)
	return b
}

// NewUpdateBuilder creates a new UPDATE builder with flavor.
func (f Flavor) NewUpdateBuilder() *UpdateBuilder {
	b := newUpdateBuilder()
	b.SetFlavor(f)
	return b
}

// NewUnionBuilder creates a new UNION builder with flavor.
func (f Flavor) NewUnionBuilder() *UnionBuilder {
	b := newUnionBuilder()
	b.SetFlavor(f)
	return b
}

// NewCTEBuilder creates a new CTE builder with flavor.
func (f Flavor) NewCTEBuilder() *CTEBuilder {
	b := newCTEBuilder()
	b.SetFlavor(f)
	return b
}

// NewCTETableBuilder creates a new CTE table builder with flavor.
func (f Flavor) NewCTEQueryBuilder() *CTEQueryBuilder {
	b := newCTEQueryBuilder()
	b.SetFlavor(f)
	return b
}

// Quote quotes name for use as a table or field name.
//
// The quoting rules come from the flavor's trait. Custom flavors can choose
// their identifier delimiters and escaping behavior through DefineFlavor.
//
// When FlavorConfig.QuoteRejectUnsafeMultibyte is enabled, Quote rejects an
// identifier that combines non-ASCII bytes with a backslash or quote
// delimiter. In that case Quote returns an empty string. Use QuoteChecked to
// receive ErrUnsafeIdentifier. The option is disabled by default.
func (f Flavor) Quote(name string) string {
	return f.Trait().Quote(name)
}

// QuoteChecked quotes name for use as a table or field name and reports
// whether the flavor's safety policy rejected it.
//
// It returns ErrUnsafeIdentifier when FlavorConfig.QuoteRejectUnsafeMultibyte
// is enabled and name contains both a non-ASCII byte and a potentially unsafe
// quoting byte (a backslash or identifier delimiter). If the policy is
// disabled, it preserves the legacy byte-wise Quote behavior.
func (f Flavor) QuoteChecked(name string) (string, error) {
	return f.Trait().QuoteChecked(name)
}

// PrepareInsertIgnore prepares the insert builder to build insert ignore SQL statement based on the sql flavor
func (f Flavor) PrepareInsertIgnore(table string, ib *InsertBuilder) {
	// The builder's flavor decides the syntax, matching the historical behavior
	// of this method. In normal use it is the same value as the receiver.
	ib.args.Flavor.Trait().writeInsertIgnore(ib)

	// Set the table and reset the marker right after insert into
	ib.table = Escape(table)
	ib.marker = insertMarkerAfterInsertInto
}
