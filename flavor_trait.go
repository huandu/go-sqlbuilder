// Copyright 2026 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"unsafe"
)

// PaginationStyle selects how LIMIT/OFFSET is rendered by a flavor.
type PaginationStyle int

const (
	// FetchPagination is the SQL standard form
	// "OFFSET m ROWS FETCH NEXT n ROWS ONLY".
	FetchPagination PaginationStyle = iota
	// NoPagination ignores limit and offset.
	NoPagination
	// LimitOffsetPagination renders "LIMIT n [OFFSET m]" and ignores an offset
	// when there is no limit. Used by MySQL, SQLite and ClickHouse.
	LimitOffsetPagination
	// LimitOnlyPagination renders "LIMIT n" and ignores the offset.
	LimitOnlyPagination
	// StandaloneOffsetPagination renders "LIMIT n" and "OFFSET m" independently.
	StandaloneOffsetPagination
	// OffsetLimitPagination renders "OFFSET m" before "LIMIT n".
	OffsetLimitPagination
	// SkipFirstPagination renders "[SKIP m] FIRST n" and ignores an offset
	// when there is no limit.
	SkipFirstPagination
	// InlineLimitPagination renders limit/offset as literal values rather than
	// placeholders, for flavors that do not accept parameters in pagination.
	InlineLimitPagination
)

// DistinctFromStyle selects how IS DISTINCT FROM is rendered by a flavor.
type DistinctFromStyle int

const (
	// NativeDistinctFrom uses the standard "IS [NOT] DISTINCT FROM" operator.
	NativeDistinctFrom DistinctFromStyle = iota
	// CaseDistinctFrom uses a portable CASE expression.
	CaseDistinctFrom
	// NullSafeEqualDistinctFrom uses MySQL's "<=>" null-safe equal operator.
	NullSafeEqualDistinctFrom
)

// BytesLiteralStyle selects how a byte slice is rendered by a flavor.
type BytesLiteralStyle int

const (
	// XHexBytes renders the standard binary string literal "X'...'".
	XHexBytes BytesLiteralStyle = iota
	// UnsupportedBytes rejects byte slice values.
	UnsupportedBytes
	// BinaryStringBytes renders "_binary'...'" (MySQL).
	BinaryStringBytes
	// PostgresByteaBytes renders an E'\\x...'::bytea literal.
	PostgresByteaBytes
	// HexNumberBytes renders "0x...".
	HexNumberBytes
	// UnhexBytes renders "unhex('...')" (ClickHouse).
	UnhexBytes
	// FromHexBytes renders "from_hex('...')" (Presto).
	FromHexBytes
	// HexToRawBytes renders "hextoraw('...')" (Oracle).
	HexToRawBytes
)

// StringLiteralStyle selects how a string value is quoted and escaped.
type StringLiteralStyle int

const (
	// StandardString doubles single quotes and preserves every other byte.
	StandardString StringLiteralStyle = iota
	// UnicodeStandardString is StandardString with an "N" prefix.
	UnicodeStandardString
	// BackslashString uses backslash escapes for quotes and control bytes.
	BackslashString
	// PostgresString is BackslashString with an "E" prefix and PostgreSQL's
	// Ctrl-Z rendering.
	PostgresString
	// SQLiteString keeps control bytes literal and uses char(0) for NUL.
	SQLiteString
	// ClickHouseString is BackslashString with ClickHouse's Ctrl-Z rendering.
	ClickHouseString
	// SafeBackslashString is BackslashString hardened against MySQL legacy
	// multibyte character sets. It doubles single quotes and restarts a string
	// literal before backslash escapes so an inserted backslash cannot become
	// the trailing byte of a multibyte character.
	SafeBackslashString
)

// ReturningStyle selects how a statement returns affected rows.
type ReturningStyle int

const (
	// NoReturning ignores the returning list.
	NoReturning ReturningStyle = iota
	// ReturningClause renders "RETURNING col, ...".
	ReturningClause
	// OutputClause renders "OUTPUT prefix.col, ...".
	OutputClause
)

// FloatLiteralStyle selects how a float value is rendered.
type FloatLiteralStyle int

const (
	// StandardFloat uses strconv's shortest representation.
	StandardFloat FloatLiteralStyle = iota
	// ClickHouseFloat keeps non-finite values lowercase.
	ClickHouseFloat
	// PostgresFloat renders non-finite values as quoted strings with a cast,
	// e.g. 'NaN'::float8. PostgreSQL reads a bare NaN as a column name.
	PostgresFloat
	// SQLiteFloat writes infinities as out-of-range literals and NaN as NULL,
	// as SQLite stores them.
	SQLiteFloat
	// OracleFloat writes non-finite values as the BINARY_FLOAT and
	// BINARY_DOUBLE literals Oracle supplies for them, e.g.
	// BINARY_DOUBLE_NAN and -BINARY_DOUBLE_INFINITY.
	OracleFloat
	// PrestoFloat writes non-finite values with the nan() and infinity()
	// functions, as Presto and Trino read a bare NaN as a column name.
	PrestoFloat
	// CQLFloat writes non-finite values as the NaN and Infinity float
	// constants CQL defines.
	CQLFloat
	// DorisFloat writes non-finite values as casts from strings, the form
	// Doris documents for generating them, e.g. CAST('NaN' AS DOUBLE).
	DorisFloat
)

// ZeroTimeStyle selects how the zero time.Time is rendered by a flavor.
type ZeroTimeStyle int

const (
	// ZeroTimeZeroDate renders MySQL's zero date '0000-00-00'.
	ZeroTimeZeroDate ZeroTimeStyle = iota
	// ZeroTimeYearOne renders 0001-01-01 00:00:00 UTC in the flavor's time
	// format, for servers that reject year 0.
	ZeroTimeYearOne
)

// StringerStyle selects how a bool, number or string whose type implements
// fmt.Stringer, e.g. time.Month, is rendered by a flavor.
type StringerStyle int

const (
	// StringerValue renders the underlying value, as database/sql sends it.
	StringerValue StringerStyle = iota
	// StringerText renders the result of the String method, as the ClickHouse
	// driver sends it.
	StringerText
)

var typeOfDuration = reflect.TypeOf(time.Duration(0))

// FlavorConfig describes the deviations of a flavor from standard SQL. Every
// zero value means standard SQL behavior, so a config that only sets Name is a
// usable ANSI/ISO flavored flavor. Vendor-specific capabilities are opt-in.
//
// Use DefineFlavor to register a config as a new Flavor value.
type FlavorConfig struct {
	// Name is returned by Flavor.String().
	Name string

	// QuoteOpen and QuoteClose delimit quoted identifiers. Both empty select
	// the standard double quote. Occurrences of QuoteClose in a name are
	// doubled. QuoteEscapeBackslash escapes backslashes first, as ClickHouse
	// applies string escape rules inside quoted identifiers.
	QuoteOpen            string
	QuoteClose           string
	QuoteEscapeBackslash bool
	// QuoteRejectUnsafeMultibyte makes Quote fail closed when a name contains
	// both non-ASCII bytes and a byte that is significant to byte-wise
	// identifier quoting: a backslash or the configured quote delimiters.
	// MySQL's legacy multibyte character sets can consume those ASCII bytes as
	// trailing bytes and bypass delimiter doubling. Plain non-ASCII identifiers
	// without those bytes remain unchanged. This option is disabled by default
	// for compatibility; enable it when the connection may use an affected
	// legacy character set.
	QuoteRejectUnsafeMultibyte bool

	// InsertIgnoreVerb replaces "INSERT" for the insert-ignore statement.
	// The default is the standard "INSERT".
	InsertIgnoreVerb string
	// InsertIgnoreSuffix is appended after the values clause.
	InsertIgnoreSuffix string

	// Pagination selects the LIMIT/OFFSET syntax. The default is the standard
	// FetchPagination.
	Pagination PaginationStyle
	// PaginationDefaultOrderBy adds "ORDER BY 1" when pagination is used
	// without an explicit ORDER BY, as required by SQL Server's FETCH.
	PaginationDefaultOrderBy bool

	// BareUnion omits parentheses around UNION members (SQLite).
	BareUnion bool
	// UnionDistinct writes "UNION DISTINCT" instead of a plain "UNION", which
	// ClickHouse rejects by default.
	UnionDistinct bool
	// UnionNestedSelect wraps a paginated UNION in an outer SELECT.
	UnionNestedSelect bool
	// UnionNestedSelectWithoutLimit also wraps a UNION that only has an offset.
	UnionNestedSelectWithoutLimit bool
	// UnionNestedSelectOrderBy also wraps a UNION that has an ORDER BY, for
	// flavors that reject ORDER BY after a parenthesized member (ClickHouse).
	UnionNestedSelectOrderBy bool

	// OmitColumnQualifier suppresses the "table." prefix on selected columns.
	OmitColumnQualifier bool

	// CTETablesAfterUpdate writes CTE table names after UPDATE instead of
	// after FROM, as required by MySQL.
	CTETablesAfterUpdate bool
	// SupportsUpdateFrom enables the vendor "UPDATE ... SET ... FROM ..." form.
	SupportsUpdateFrom bool
	// Returning selects the vendor syntax used to return affected rows.
	Returning ReturningStyle
	// DeleteUsingClause lists extra delete tables in USING instead of in the
	// DELETE FROM target list, as required by PostgreSQL.
	DeleteUsingClause bool
	// MultiRowInsertAll renders multiple VALUES rows with Oracle's
	// "INSERT ALL ... SELECT 1 from DUAL" syntax.
	MultiRowInsertAll bool

	// SupportsILike enables the vendor ILIKE operator. Otherwise it is
	// simulated with LOWER(...) LIKE LOWER(...).
	SupportsILike bool
	// DistinctFrom selects the IS DISTINCT FROM rendering. The default is the
	// standard NativeDistinctFrom.
	DistinctFrom DistinctFromStyle

	// Interpolate holds the lexical rules used by Flavor.Interpolate. A zero
	// Placeholder selects the standard "?" parameter marker.
	Interpolate InterpolateConfig

	// TimeFormat is the layout used for time.Time values. The default is the
	// standard quoted timestamp. TimePrefix and TimeSuffix wrap the formatted
	// value, e.g. Oracle's to_timestamp(...). TimeMillisecond switches rounding
	// from half a nanosecond to half a millisecond.
	TimeFormat      string
	TimePrefix      string
	TimeSuffix      string
	TimeMillisecond bool
	// ZeroTime selects the rendering of the zero time.Time. The default is
	// ZeroTimeZeroDate.
	ZeroTime ZeroTimeStyle

	// Stringer selects the rendering of a bool, number or string whose type
	// implements fmt.Stringer. The default is StringerValue.
	Stringer StringerStyle

	// BoolAsNumber renders booleans as 1/0 instead of the standard TRUE/FALSE.
	BoolAsNumber bool
	// Bytes selects the byte slice literal syntax. The default is XHexBytes.
	Bytes BytesLiteralStyle
	// String selects the string literal syntax. The default is StandardString.
	String StringLiteralStyle
	// Float selects the float literal syntax. The default is StandardFloat.
	Float FloatLiteralStyle
	// FloatWholeNeedsDecimal appends ".0" to whole float values so that the
	// server infers a floating-point type rather than an integer. Needed by
	// flavors such as ClickHouse and SQLite; PostgreSQL must leave it off, as
	// "3.0" is numeric and would prevent index scans on integer columns.
	FloatWholeNeedsDecimal bool
}

// FlavorTrait is the immutable behavior descriptor of a flavor. Obtain one
// from Flavor.Trait; use DefineFlavor to register a FlavorConfig. The zero
// value is not a usable trait.
//
// Like string, FlavorTrait is a small value type holding two pointers. It is
// cheap and safe to copy by value, while the pointed-to config and
// interpolator remain immutable and shared.
type FlavorTrait struct {
	config      *FlavorConfig
	interpolate *Interpolator
}

// Name returns the flavor name.
func (t FlavorTrait) Name() string {
	return t.config.Name
}

// Quote quotes name using the flavor's identifier delimiters.
func (t FlavorTrait) Quote(name string) string {
	quoted, err := t.QuoteChecked(name)
	if err != nil {
		return ""
	}

	return quoted
}

// QuoteChecked quotes name using the flavor's identifier delimiters and
// reports whether the flavor's identifier safety policy rejected it.
func (t FlavorTrait) QuoteChecked(name string) (string, error) {
	if t.config.QuoteRejectUnsafeMultibyte && hasUnsafeMultibyteQuote(name, t.config.QuoteOpen, t.config.QuoteClose) {
		return "", ErrUnsafeIdentifier
	}

	close := t.config.QuoteClose
	if t.config.QuoteOpen == "" || close == "" {
		return name, nil
	}

	if t.config.QuoteEscapeBackslash {
		name = strings.ReplaceAll(name, `\`, `\\`)
	}

	if strings.Contains(name, close) {
		name = strings.ReplaceAll(name, close, close+close)
	}

	return t.config.QuoteOpen + name + close, nil
}

func containsNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return true
		}
	}

	return false
}

func hasUnsafeMultibyteQuote(name, open, close string) bool {
	if !containsNonASCII(name) {
		return false
	}

	if strings.ContainsRune(name, '\\') {
		return true
	}

	return (open != "" && strings.Contains(name, open)) ||
		(close != "" && strings.Contains(name, close))
}

func (t FlavorTrait) writePlaceholder(ctx *argsCompileContext, index int) {
	switch t.config.Interpolate.Placeholder {
	case InterpolateQuestionMark:
		ctx.WriteRune('?')
	case InterpolateDollarNumber:
		ctx.WriteString("$")
		ctx.WriteString(strconv.Itoa(index))
	case InterpolateAtNumber:
		ctx.WriteString("@p")
		ctx.WriteString(strconv.Itoa(index))
	case InterpolateColonNumber:
		ctx.WriteString(":")
		ctx.WriteString(strconv.Itoa(index))
	default:
		panic(fmt.Errorf("Args.CompileWithFlavor: no placeholder for flavor %s", t.config.Name))
	}
}

func (t FlavorTrait) writeInsertIgnore(ib *InsertBuilder) {
	ib.verb = t.config.InsertIgnoreVerb

	if t.config.InsertIgnoreSuffix != "" {
		// Append the suffix after values, e.g. PostgreSQL's
		// "ON CONFLICT DO NOTHING".
		ib.marker = insertMarkerAfterValues
		ib.SQL(t.config.InsertIgnoreSuffix)
	}
}

func (t FlavorTrait) writePagination(buf *stringBuilder, limit, offset string, hasOrderBy bool, valueOf func(string) interface{}) {
	hasLimit := len(limit) > 0
	hasOffset := len(offset) > 0

	switch t.config.Pagination {
	case FetchPagination:
		if t.config.PaginationDefaultOrderBy && !hasOrderBy && (hasLimit || hasOffset) {
			buf.WriteLeadingString("ORDER BY 1")
		}

		if hasOffset {
			buf.WriteLeadingString("OFFSET ")
			buf.WriteString(offset)
			buf.WriteString(" ROWS")
		}

		if hasLimit {
			if !hasOffset {
				buf.WriteLeadingString("OFFSET 0 ROWS")
			}

			buf.WriteLeadingString("FETCH NEXT ")
			buf.WriteString(limit)
			buf.WriteString(" ROWS ONLY")
		}

	case LimitOffsetPagination, InlineLimitPagination:
		if !hasLimit {
			break
		}

		if t.config.Pagination == InlineLimitPagination {
			buf.WriteLeadingString("LIMIT ")
			buf.WriteString(fmt.Sprint(valueOf(limit)))

			if hasOffset {
				buf.WriteLeadingString("OFFSET ")
				buf.WriteString(fmt.Sprint(valueOf(offset)))
			}
		} else {
			buf.WriteLeadingString("LIMIT ")
			buf.WriteString(limit)

			if hasOffset {
				buf.WriteLeadingString("OFFSET ")
				buf.WriteString(offset)
			}
		}

	case LimitOnlyPagination:
		if hasLimit {
			buf.WriteLeadingString("LIMIT ")
			buf.WriteString(limit)
		}

	case StandaloneOffsetPagination:
		if hasLimit {
			buf.WriteLeadingString("LIMIT ")
			buf.WriteString(limit)
		}

		if hasOffset {
			buf.WriteLeadingString("OFFSET ")
			buf.WriteString(offset)
		}

	case OffsetLimitPagination:
		if hasOffset {
			buf.WriteLeadingString("OFFSET ")
			buf.WriteString(offset)
		}

		if hasLimit {
			buf.WriteLeadingString("LIMIT ")
			buf.WriteString(limit)
		}

	case SkipFirstPagination:
		if hasLimit {
			if hasOffset {
				buf.WriteLeadingString("SKIP ")
				buf.WriteString(offset)
			}

			buf.WriteLeadingString("FIRST ")
			buf.WriteString(limit)
		}
	}
}

// NeedsParen reports whether UNION members need parentheses.
func (t FlavorTrait) NeedsParen() bool {
	return !t.config.BareUnion
}

// UnionDistinct reports whether UNION must be written as "UNION DISTINCT".
func (t FlavorTrait) UnionDistinct() bool {
	return t.config.UnionDistinct
}

// NeedsNestedSelect reports whether a paginated UNION needs an outer SELECT.
func (t FlavorTrait) NeedsNestedSelect(hasLimit, hasOffset bool) bool {
	return t.config.UnionNestedSelect &&
		(hasLimit || (hasOffset && t.config.UnionNestedSelectWithoutLimit))
}

// NeedsNestedSelectForOrderBy reports whether a UNION with an ORDER BY needs an
// outer SELECT.
func (t FlavorTrait) NeedsNestedSelectForOrderBy() bool {
	return t.config.UnionNestedSelect && t.config.UnionNestedSelectOrderBy
}

// QualifyColumns reports whether selected columns should be prefixed with the
// table alias.
func (t FlavorTrait) QualifyColumns() bool {
	return !t.config.OmitColumnQualifier
}

// CTETablesAfterUpdate reports whether CTE table names are written after the
// UPDATE keyword instead of after FROM.
func (t FlavorTrait) CTETablesAfterUpdate() bool {
	return t.config.CTETablesAfterUpdate
}

// SupportsUpdateFrom reports whether the flavor accepts "UPDATE ... FROM".
func (t FlavorTrait) SupportsUpdateFrom() bool {
	return t.config.SupportsUpdateFrom
}

// ReturningStyle returns the flavor's returning syntax.
func (t FlavorTrait) ReturningStyle() ReturningStyle {
	return t.config.Returning
}

// writeReturning renders the returning list in the syntax selected by style.
// The caller decides where in the statement the clause belongs.
func writeReturning(buf *stringBuilder, style ReturningStyle, cols []string, outputPrefix string) {
	if len(cols) == 0 {
		return
	}

	switch style {
	case ReturningClause:
		buf.WriteLeadingString("RETURNING ")
		buf.WriteStrings(cols, ", ")
	case OutputClause:
		buf.WriteLeadingString("OUTPUT ")
		buf.WriteStringsPrefixed(outputPrefix, cols, ", ")
	}
}

// DeleteUsingClause reports whether extra delete tables use a USING clause.
func (t FlavorTrait) DeleteUsingClause() bool {
	return t.config.DeleteUsingClause
}

// MultiRowInsertAll reports whether multiple VALUES rows use Oracle's
// INSERT ALL form.
func (t FlavorTrait) MultiRowInsertAll() bool {
	return t.config.MultiRowInsertAll
}

// SupportsILike reports whether the flavor has a native ILIKE operator.
func (t FlavorTrait) SupportsILike() bool {
	return t.config.SupportsILike
}

// DistinctFromStyle returns the flavor's IS DISTINCT FROM syntax.
func (t FlavorTrait) DistinctFromStyle() DistinctFromStyle {
	return t.config.DistinctFrom
}

// WriteTime appends the SQL literal for v.
func (t FlavorTrait) WriteTime(buf []byte, v time.Time) []byte {
	if v.IsZero() {
		if t.config.ZeroTime == ZeroTimeZeroDate {
			return append(buf, "'0000-00-00'"...)
		}

		// West of UTC, the zero time falls in year 0, which is out of range too.
		v = v.UTC()
	}

	round := 500 * time.Nanosecond
	if t.config.TimeMillisecond {
		round = 500 * time.Microsecond
	}

	v = v.Add(round)
	buf = append(buf, t.config.TimePrefix...)
	buf = append(buf, v.Format(t.config.TimeFormat)...)
	return append(buf, t.config.TimeSuffix...)
}

// stringerAsText reports whether a fmt.Stringer of type typ is written as the
// result of its String method.
func (t FlavorTrait) stringerAsText(typ reflect.Type) bool {
	if t.config.Stringer == StringerText {
		return true
	}

	if typ.Kind() == reflect.Ptr {
		typ = typ.Elem()
	}

	// Drivers don't agree on time.Duration. PostgreSQL can read its text as an
	// interval.
	if typ == typeOfDuration {
		return true
	}

	switch typ.Kind() {
	case reflect.Bool, reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return false
	}

	return true
}

// WriteBool appends the SQL literal for v.
func (t FlavorTrait) WriteBool(buf []byte, v bool) []byte {
	if t.config.BoolAsNumber {
		if v {
			return append(buf, '1')
		}
		return append(buf, '0')
	}

	if v {
		return append(buf, "TRUE"...)
	}
	return append(buf, "FALSE"...)
}

// WriteBytes appends the SQL literal for a byte slice.
func (t FlavorTrait) WriteBytes(buf []byte, data []byte) ([]byte, error) {
	switch t.config.Bytes {
	case XHexBytes:
		buf = append(buf, "X'"...)
		buf = appendHex(buf, data)
		return append(buf, '\''), nil
	case BinaryStringBytes:
		buf = append(buf, "_binary"...)
		return t.WriteString(buf, *(*string)(unsafe.Pointer(&data))), nil
	case PostgresByteaBytes:
		buf = append(buf, `E'\\x`...)
		buf = appendHex(buf, data)
		return append(buf, `'::bytea`...), nil
	case HexNumberBytes:
		buf = append(buf, "0x"...)
		return appendHex(buf, data), nil
	case UnhexBytes:
		buf = append(buf, "unhex('"...)
		buf = appendHex(buf, data)
		return append(buf, "')"...), nil
	case FromHexBytes:
		buf = append(buf, "from_hex('"...)
		buf = appendHex(buf, data)
		return append(buf, "')"...), nil
	case HexToRawBytes:
		buf = append(buf, "hextoraw('"...)
		buf = appendHex(buf, data)
		return append(buf, "')"...), nil
	default:
		return nil, fmt.Errorf("%w: unsupported flavor for hex number", ErrInterpolateUnsupportedArgs)
	}
}

// WriteString appends the SQL literal for s.
func (t FlavorTrait) WriteString(buf []byte, s string) []byte {
	switch t.config.String {
	case StandardString, UnicodeStandardString:
		if t.config.String == UnicodeStandardString {
			buf = append(buf, 'N')
		}

		buf = append(buf, '\'')

		for {
			r, sz := utf8.DecodeRuneInString(s)
			if sz == 0 {
				break
			}

			if r == '\'' {
				buf = append(buf, "''"...)
			} else {
				buf = append(buf, s[:sz]...)
			}

			s = s[sz:]
		}

		return append(buf, '\'')
	case SafeBackslashString:
		return quoteSafeBackslashString(buf, s)
	}

	if t.config.String == PostgresString {
		buf = append(buf, 'E')
	}

	buf = append(buf, '\'')

	for {
		r, sz := utf8.DecodeRuneInString(s)
		if sz == 0 {
			break
		}

		switch r {
		case '\x00':
			if t.config.String == SQLiteString {
				buf = append(buf, `'||char(0)||'`...)
			} else {
				buf = append(buf, `\0`...)
			}
		case '\b':
			buf = t.writeControlByte(buf, r, `\b`)
		case '\n':
			buf = t.writeControlByte(buf, r, `\n`)
		case '\r':
			buf = t.writeControlByte(buf, r, `\r`)
		case '\t':
			buf = t.writeControlByte(buf, r, `\t`)
		case '\x1a':
			switch t.config.String {
			case SQLiteString:
				buf = append(buf, '\x1a')
			case PostgresString, ClickHouseString:
				buf = append(buf, `\x1a`...)
			default:
				buf = append(buf, `\Z`...)
			}
		case '\'':
			if t.config.String == SQLiteString {
				buf = append(buf, "''"...)
			} else {
				buf = append(buf, `\'`...)
			}
		case '"':
			if t.config.String == SQLiteString {
				buf = append(buf, '"')
			} else {
				buf = append(buf, `\"`...)
			}
		case '\\':
			if t.config.String == SQLiteString {
				buf = append(buf, '\\')
			} else {
				buf = append(buf, `\\`...)
			}
		default:
			buf = append(buf, s[:sz]...)
		}

		s = s[sz:]
	}

	return append(buf, '\'')
}

func quoteSafeBackslashString(buf []byte, s string) []byte {
	hasNonASCII := containsNonASCII(s)
	buf = append(buf, '\'')
	uncertainBoundary := false

	for len(s) > 0 {
		r, sz := utf8.DecodeRuneInString(s)
		var esc string

		switch r {
		case '\x00':
			esc = `\0`
		case '\b':
			esc = `\b`
		case '\n':
			esc = `\n`
		case '\r':
			esc = `\r`
		case '\t':
			esc = `\t`
		case '\x1a':
			esc = `\Z`
		case '\'':
			esc = `\'`
		case '"':
			esc = `\"`
		case '\\':
			esc = `\\`
		}

		if esc == "" {
			buf = append(buf, s[:sz]...)
			if s[0] >= utf8.RuneSelf {
				uncertainBoundary = true
			}
		} else {
			switch {
			case r == '\'' && hasNonASCII:
				// A single quote cannot be the trailing byte of any affected
				// MySQL multibyte character. Doubling it is effective both
				// with and without backslash escapes enabled.
				buf = append(buf, "''"...)
			case r == '"' && hasNonASCII:
				// Double quotes do not need escaping inside a MySQL
				// single-quoted string.
				buf = append(buf, '"')
			default:
				if uncertainBoundary {
					// Close and reopen the literal. The opening quote gives
					// the following backslash a known character boundary.
					buf = append(buf, '\'', ' ', '\'')
				}
				buf = append(buf, esc...)
			}

			uncertainBoundary = false
		}

		s = s[sz:]
	}

	return append(buf, '\'')
}

func (t FlavorTrait) writeControlByte(buf []byte, v rune, escaped string) []byte {
	if t.config.String == SQLiteString {
		return append(buf, byte(v))
	}
	return append(buf, escaped...)
}

// WriteFloat appends the SQL literal for f.
func (t FlavorTrait) WriteFloat(buf []byte, f float64, bitSize int) []byte {
	if t.config.Float == ClickHouseFloat {
		switch {
		case math.IsNaN(f):
			return append(buf, "nan"...)
		case math.IsInf(f, 1):
			return append(buf, "inf"...)
		case math.IsInf(f, -1):
			return append(buf, "-inf"...)
		}
	}

	if t.config.Float == PostgresFloat {
		switch {
		case math.IsNaN(f):
			return append(buf, "'NaN'::float8"...)
		case math.IsInf(f, 1):
			return append(buf, "'Infinity'::float8"...)
		case math.IsInf(f, -1):
			return append(buf, "'-Infinity'::float8"...)
		}
	}

	if t.config.Float == SQLiteFloat {
		switch {
		case math.IsNaN(f):
			return append(buf, "NULL"...)
		case math.IsInf(f, 1):
			return append(buf, "9e999"...)
		case math.IsInf(f, -1):
			return append(buf, "-9e999"...)
		}
	}

	if t.config.Float == OracleFloat {
		kind := "BINARY_DOUBLE"
		if bitSize == 32 {
			kind = "BINARY_FLOAT"
		}
		switch {
		case math.IsNaN(f):
			return append(buf, kind+"_NAN"...)
		case math.IsInf(f, 1):
			return append(buf, kind+"_INFINITY"...)
		case math.IsInf(f, -1):
			return append(buf, "-"+kind+"_INFINITY"...)
		}
	}

	if t.config.Float == PrestoFloat {
		switch {
		case math.IsNaN(f):
			return append(buf, "nan()"...)
		case math.IsInf(f, 1):
			return append(buf, "infinity()"...)
		case math.IsInf(f, -1):
			return append(buf, "-infinity()"...)
		}
	}

	if t.config.Float == CQLFloat {
		switch {
		case math.IsNaN(f):
			return append(buf, "NaN"...)
		case math.IsInf(f, 1):
			return append(buf, "Infinity"...)
		case math.IsInf(f, -1):
			return append(buf, "-Infinity"...)
		}
	}

	if t.config.Float == DorisFloat {
		kind := "DOUBLE"
		if bitSize == 32 {
			kind = "FLOAT"
		}
		switch {
		case math.IsNaN(f):
			return append(buf, "CAST('NaN' AS "+kind+")"...)
		case math.IsInf(f, 1):
			return append(buf, "CAST('Infinity' AS "+kind+")"...)
		case math.IsInf(f, -1):
			return append(buf, "CAST('-Infinity' AS "+kind+")"...)
		}
	}

	start := len(buf)
	buf = strconv.AppendFloat(buf, f, 'g', -1, bitSize)

	if t.config.FloatWholeNeedsDecimal && !bytes.ContainsAny(buf[start:], ".eE") {
		buf = append(buf, ".0"...)
	}

	return buf
}

func (t FlavorTrait) interpolator() *Interpolator {
	return t.interpolate
}

// flavorConfigs holds one preset per predefined Flavor. Presets only list the
// deviations from standard SQL; everything else inherits FlavorConfig's
// standard defaults. Entries are indexed by the Flavor constants.
var flavorConfigs = []*FlavorConfig{
	invalidFlavor: nil,
	MySQL: {
		Name:                 "MySQL",
		QuoteOpen:            "`",
		QuoteClose:           "`",
		InsertIgnoreVerb:     "INSERT IGNORE",
		Pagination:           LimitOffsetPagination,
		CTETablesAfterUpdate: true,
		DistinctFrom:         NullSafeEqualDistinctFrom,
		Interpolate: InterpolateConfig{
			Placeholder:           InterpolateQuestionMark,
			HashComment:           true,
			DashCommentNeedsSpace: true,
			ExecutableComment:     true,
			BackslashEscape:       true,
			BacktickIdent:         true,
		},
		Bytes:  BinaryStringBytes,
		String: BackslashString,
	},
	PostgreSQL: {
		Name:               "PostgreSQL",
		InsertIgnoreSuffix: "ON CONFLICT DO NOTHING",
		Pagination:         StandaloneOffsetPagination,
		SupportsUpdateFrom: true,
		Returning:          ReturningClause,
		DeleteUsingClause:  true,
		SupportsILike:      true,
		Interpolate: InterpolateConfig{
			Placeholder:        InterpolateDollarNumber,
			BlockCommentNested: true,
			DollarQuote:        true,
			DollarQuoteTag:     true,
			EscapeStringPrefix: true,
		},
		TimeFormat: "'2006-01-02 15:04:05.999999-07:00'",
		ZeroTime:   ZeroTimeYearOne,
		Bytes:      PostgresByteaBytes,
		String:     PostgresString,
		Float:      PostgresFloat,
	},
	SQLite: {
		Name:               "SQLite",
		InsertIgnoreVerb:   "INSERT OR IGNORE",
		Pagination:         LimitOffsetPagination,
		BareUnion:          true,
		SupportsUpdateFrom: true,
		Returning:          ReturningClause,
		Interpolate: InterpolateConfig{
			Placeholder:   InterpolateQuestionMark,
			BacktickIdent: true,
			BracketIdent:  true,
		},
		TimeFormat:             "'2006-01-02 15:04:05.000'",
		TimeMillisecond:        true,
		String:                 SQLiteString,
		Float:                  SQLiteFloat,
		FloatWholeNeedsDecimal: true,
	},
	SQLServer: {
		Name:                     "SQLServer",
		PaginationDefaultOrderBy: true,
		SupportsUpdateFrom:       true,
		Returning:                OutputClause,
		Interpolate: InterpolateConfig{
			Placeholder:             InterpolateAtNumber,
			BlockCommentNested:      true,
			BracketIdent:            true,
			BracketIdentDoubleClose: true,
		},
		TimeFormat: "'2006-01-02 15:04:05.999999 Z07:00'",
		ZeroTime:   ZeroTimeYearOne,
		// T-SQL has no boolean literals. The type of a boolean column is BIT.
		BoolAsNumber: true,
		Bytes:        HexNumberBytes,
		String:       UnicodeStandardString,
	},
	CQL: {
		Name:                "CQL",
		QuoteOpen:           `"`,
		QuoteClose:          `"`,
		Pagination:          LimitOnlyPagination,
		DistinctFrom:        CaseDistinctFrom,
		OmitColumnQualifier: true,
		Interpolate: InterpolateConfig{
			Placeholder:         InterpolateQuestionMark,
			SlashSlashComment:   true,
			LineCommentEndsOnCR: true,
			DollarQuote:         true,
		},
		TimeFormat: "'2006-01-02 15:04:05.999999Z0700'",
		Bytes:      HexNumberBytes,
		Float:      CQLFloat,
	},
	ClickHouse: {
		Name:       "ClickHouse",
		QuoteOpen:  "`",
		QuoteClose: "`",
		// ClickHouse applies string-literal backslash escapes inside
		// backtick-quoted identifiers, so a trailing backslash can consume
		// the doubled delimiter and close the identifier early.
		QuoteEscapeBackslash:     true,
		Pagination:               LimitOffsetPagination,
		UnionDistinct:            true,
		UnionNestedSelect:        true,
		UnionNestedSelectOrderBy: true,
		SupportsILike:            true,
		DistinctFrom:             CaseDistinctFrom,
		Interpolate: InterpolateConfig{
			Placeholder:           InterpolateQuestionMark,
			HashComment:           true,
			HashCommentNeedsSpace: true,
			SlashSlashComment:     true,
			BlockCommentNested:    true,
			BackslashEscape:       true,
			BacktickIdent:         true,
		},
		Bytes:                  UnhexBytes,
		String:                 ClickHouseString,
		Float:                  ClickHouseFloat,
		FloatWholeNeedsDecimal: true,
		Stringer:               StringerText,
	},
	Presto: {
		Name:         "Presto",
		Pagination:   OffsetLimitPagination,
		DistinctFrom: CaseDistinctFrom,
		Interpolate: InterpolateConfig{
			Placeholder: InterpolateQuestionMark,
		},
		TimeFormat:      "'2006-01-02 15:04:05.000'",
		TimeMillisecond: true,
		Bytes:           FromHexBytes,
		Float:           PrestoFloat,
	},
	Oracle: {
		Name:                          "Oracle",
		InsertIgnoreVerb:              "INSERT IGNORE",
		DistinctFrom:                  CaseDistinctFrom,
		UnionNestedSelect:             true,
		UnionNestedSelectWithoutLimit: true,
		MultiRowInsertAll:             true,
		Interpolate: InterpolateConfig{
			Placeholder:    InterpolateColonNumber,
			OracleAltQuote: true,
		},
		TimeFormat:   "2006-01-02 15:04:05.999999",
		TimePrefix:   "to_timestamp('",
		TimeSuffix:   `', 'YYYY-MM-DD HH24:MI:SS.FF')`,
		ZeroTime:     ZeroTimeYearOne,
		BoolAsNumber: true,
		Bytes:        HexToRawBytes,
		Float:        OracleFloat,
	},
	Informix: {
		Name:              "Informix",
		Pagination:        SkipFirstPagination,
		DistinctFrom:      CaseDistinctFrom,
		UnionNestedSelect: true,
		Interpolate: InterpolateConfig{
			Placeholder:  InterpolateQuestionMark,
			BraceComment: true,
		},
		Bytes: UnsupportedBytes,
	},
	Doris: {
		Name:         "Doris",
		QuoteOpen:    "`",
		QuoteClose:   "`",
		Pagination:   InlineLimitPagination,
		DistinctFrom: CaseDistinctFrom,
		Interpolate: InterpolateConfig{
			Placeholder:           InterpolateQuestionMark,
			HashComment:           true,
			DashCommentNeedsSpace: true,
			ExecutableComment:     true,
			BackslashEscape:       true,
			BacktickIdent:         true,
		},
		Bytes:  UnsupportedBytes,
		String: BackslashString,
		Float:  DorisFloat,
	},
}

var flavorTraits = func() []FlavorTrait {
	traits := make([]FlavorTrait, len(flavorConfigs))

	for i, config := range flavorConfigs {
		if config != nil {
			traits[i] = newFlavorTrait(config)
		}
	}

	return traits
}()

func newFlavorTrait(config *FlavorConfig) FlavorTrait {
	c := *config

	if c.Name == "" {
		c.Name = "<custom>"
	}

	// Standard SQL delimited identifiers use double quotes.
	if c.QuoteOpen == "" && c.QuoteClose == "" {
		c.QuoteOpen, c.QuoteClose = `"`, `"`
	} else if c.QuoteOpen == "" {
		c.QuoteOpen = c.QuoteClose
	} else if c.QuoteClose == "" {
		c.QuoteClose = c.QuoteOpen
	}

	if c.InsertIgnoreVerb == "" {
		c.InsertIgnoreVerb = "INSERT"
	}

	// The SQL standard parameter marker is "?".
	if c.Interpolate.Placeholder == InterpolateNoPlaceholder {
		c.Interpolate.Placeholder = InterpolateQuestionMark
	}

	if c.TimeFormat == "" {
		c.TimeFormat = "'2006-01-02 15:04:05.999999'"
	}

	return FlavorTrait{
		config:      &c,
		interpolate: NewInterpolator(&c.Interpolate),
	}
}

// DefineFlavor defines a new flavor from config and returns its Flavor value.
// The config is copied, so callers may reuse or modify it afterwards. Fields
// left at their zero value select standard SQL behavior.
//
// DefineFlavor is NOT thread-safe. Traits are appended after the predefined
// ones, and the returned Flavor is the index of the new trait. Define all
// custom flavors before starting goroutines that use Flavor.Trait or
// Flavor.Interpolate.
func DefineFlavor(config *FlavorConfig) Flavor {
	if config == nil {
		config = &FlavorConfig{}
	}

	flavorTraits = append(flavorTraits, newFlavorTrait(config))
	return Flavor(len(flavorTraits) - 1)
}

// FlavorOption modifies a copy of a flavor config. It is used by Flavor.Derive.
//
// Only the fields an option assigns are changed; every other field keeps the
// base flavor's effective value. Assigning a zero value explicitly resets that
// field to standard SQL behavior. This makes it possible to distinguish "keep
// the base value" from "reset to zero" without a second, pointer-based config.
type FlavorOption func(*FlavorConfig)

// Derive creates a new flavor by copying f's effective config and applying
// options. It is meant for small vendor adjustments that keep most of an
// existing flavor, such as changing only the identifier quoting of SQLServer:
//
//	bracket := SQLServer.Derive(func(c *FlavorConfig) {
//		c.Name = "SQLServerBracket"
//		c.QuoteOpen, c.QuoteClose = "[", "]"
//	})
//
// The new flavor keeps f's name unless an option changes Name.
//
// Derive is NOT thread-safe for the same reason as DefineFlavor: it appends to
// the global trait table. Define derived flavors during initialization.
func (f Flavor) Derive(options ...FlavorOption) Flavor {
	config := *f.Trait().config

	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}

	flavorTraits = append(flavorTraits, newFlavorTrait(&config))
	return Flavor(len(flavorTraits) - 1)
}
