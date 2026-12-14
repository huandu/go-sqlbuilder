// Copyright 2026 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"unsafe"
)

// FlavorPlaceholder selects how a value placeholder is rendered by a flavor.
type FlavorPlaceholder int

const (
	// FlavorQuestionMark renders sequential "?" placeholders.
	FlavorQuestionMark FlavorPlaceholder = iota
	// FlavorDollarNumber renders numbered "$1" placeholders.
	FlavorDollarNumber
	// FlavorAtNumber renders numbered "@p1" placeholders.
	FlavorAtNumber
	// FlavorColonNumber renders numbered ":1" placeholders.
	FlavorColonNumber
)

// PaginationStyle selects how LIMIT/OFFSET is rendered by a flavor.
type PaginationStyle int

const (
	// NoPagination ignores limit and offset.
	NoPagination PaginationStyle = iota
	// LimitOffsetPagination renders "LIMIT n [OFFSET m]" and ignores an offset
	// when there is no limit. Used by MySQL, SQLite and ClickHouse.
	LimitOffsetPagination
	// LimitOnlyPagination renders "LIMIT n" and ignores the offset.
	LimitOnlyPagination
	// StandaloneOffsetPagination renders "LIMIT n" and "OFFSET m" independently.
	StandaloneOffsetPagination
	// OffsetLimitPagination renders "OFFSET m" before "LIMIT n".
	OffsetLimitPagination
	// FetchPagination renders "OFFSET m ROWS FETCH NEXT n ROWS ONLY".
	FetchPagination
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
	// CaseDistinctFrom uses a portable CASE expression.
	CaseDistinctFrom DistinctFromStyle = iota
	// NativeDistinctFrom uses the native "IS [NOT] DISTINCT FROM" operator.
	NativeDistinctFrom
	// NullSafeEqualDistinctFrom uses MySQL's "<=>" null-safe equal operator.
	NullSafeEqualDistinctFrom
)

// BytesLiteralStyle selects how a byte slice is rendered by a flavor.
type BytesLiteralStyle int

const (
	// UnsupportedBytes rejects byte slice values.
	UnsupportedBytes BytesLiteralStyle = iota
	// BinaryStringBytes renders "_binary'...'" (MySQL).
	BinaryStringBytes
	// PostgresByteaBytes renders an E'\\x...'::bytea literal.
	PostgresByteaBytes
	// SQLiteHexBytes renders "X'...'".
	SQLiteHexBytes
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
	// ClickHouseFloat keeps non-finite values lowercase and whole numbers
	// floating-point typed.
	ClickHouseFloat
)

// FlavorConfig is the complete set of configurable behaviors of a flavor.
// Use DefineFlavor to register a config as a new Flavor value.
//
// The zero value is deliberately minimal: identifiers are not quoted,
// pagination is ignored and values use standard SQL literals. Set the fields
// you need, or copy the behavior of a predefined flavor through its Trait.
type FlavorConfig struct {
	// Name is returned by Flavor.String().
	Name string

	// QuoteOpen and QuoteClose delimit quoted identifiers. Both must be set to
	// enable quoting; if QuoteClose is set, occurrences of it in a name are
	// doubled. Set QuoteEscapeBackslash to escape backslashes first, as
	// ClickHouse applies string escape rules inside quoted identifiers.
	QuoteOpen            string
	QuoteClose           string
	QuoteEscapeBackslash bool

	// Placeholder selects the parameter syntax used when compiling builders.
	Placeholder FlavorPlaceholder

	// InsertIgnoreVerb replaces "INSERT" for the insert-ignore statement.
	InsertIgnoreVerb string
	// InsertIgnoreSuffix is appended after the values clause.
	InsertIgnoreSuffix string

	// Pagination selects the LIMIT/OFFSET syntax.
	Pagination PaginationStyle
	// PaginationDefaultOrderBy adds "ORDER BY 1" when pagination is used
	// without an explicit ORDER BY, as required by SQL Server's FETCH.
	PaginationDefaultOrderBy bool

	// UnionParen wraps each SELECT of a UNION in parentheses.
	UnionParen bool
	// UnionNestedSelect wraps a paginated UNION in an outer SELECT.
	UnionNestedSelect bool
	// UnionNestedSelectWithoutLimit also wraps a UNION that only has an offset.
	UnionNestedSelectWithoutLimit bool

	// OmitColumnQualifier suppresses the "table." prefix on selected columns.
	OmitColumnQualifier bool

	// CTETablesAfterUpdate writes CTE table names after UPDATE instead of
	// after FROM, as required by MySQL.
	CTETablesAfterUpdate bool
	// SupportsUpdateFrom enables "UPDATE ... SET ... FROM ..." table lists.
	SupportsUpdateFrom bool
	// Returning selects the syntax used to return affected rows.
	Returning ReturningStyle
	// DeleteUsingClause lists extra delete tables in USING instead of in the
	// DELETE FROM target list, as required by PostgreSQL.
	DeleteUsingClause bool
	// MultiRowInsertAll renders multiple VALUES rows with Oracle's
	// "INSERT ALL ... SELECT 1 from DUAL" syntax.
	MultiRowInsertAll bool

	// SupportsILike enables the native ILIKE operator. Otherwise it is
	// simulated with LOWER(...) LIKE LOWER(...).
	SupportsILike bool
	// DistinctFrom selects the IS DISTINCT FROM rendering.
	DistinctFrom DistinctFromStyle

	// Interpolate holds the lexical rules used by Flavor.Interpolate.
	Interpolate InterpolateConfig

	// TimeFormat is the layout used for time.Time values. TimePrefix and
	// TimeSuffix wrap the formatted value, e.g. Oracle's to_timestamp(...).
	// TimeMillisecond switches rounding from half a nanosecond to half a
	// millisecond.
	TimeFormat      string
	TimePrefix      string
	TimeSuffix      string
	TimeMillisecond bool

	// BoolAsNumber renders booleans as 1/0 instead of TRUE/FALSE.
	BoolAsNumber bool
	// Bytes selects the byte slice literal syntax.
	Bytes BytesLiteralStyle
	// String selects the string literal syntax.
	String StringLiteralStyle
	// Float selects the float literal syntax.
	Float FloatLiteralStyle
}

// FlavorTrait exposes the behavior differences between SQL flavors. Values
// returned by Flavor.Trait are immutable and safe for concurrent use.
//
// The interface is sealed: define a new flavor with DefineFlavor rather than
// implementing this interface directly.
type FlavorTrait interface {
	Name() string
	Quote(name string) string
	writePlaceholder(ctx *argsCompileContext, index int)
	writeInsertIgnore(ib *InsertBuilder)
	writePagination(buf *stringBuilder, limit, offset string, hasOrderBy bool, valueOf func(string) interface{})
	NeedsParen() bool
	NeedsNestedSelect(hasLimit, hasOffset bool) bool
	QualifyColumns() bool
	CTETablesAfterUpdate() bool
	SupportsUpdateFrom() bool
	ReturningStyle() ReturningStyle
	DeleteUsingClause() bool
	MultiRowInsertAll() bool
	SupportsILike() bool
	DistinctFromStyle() DistinctFromStyle
	WriteTime(buf []byte, v time.Time) []byte
	WriteBool(buf []byte, v bool) []byte
	WriteBytes(buf []byte, data []byte) ([]byte, error)
	WriteString(buf []byte, s string) []byte
	WriteFloat(buf []byte, f float64, bitSize int) []byte
	interpolator() *Interpolator
}

type flavorTrait struct {
	config      FlavorConfig
	interpolate *Interpolator
}

func (t *flavorTrait) Name() string {
	return t.config.Name
}

func (t *flavorTrait) Quote(name string) string {
	close := t.config.QuoteClose
	if t.config.QuoteOpen == "" || close == "" {
		return name
	}

	if t.config.QuoteEscapeBackslash {
		name = strings.ReplaceAll(name, `\`, `\\`)
	}

	if strings.Contains(name, close) {
		name = strings.ReplaceAll(name, close, close+close)
	}

	return t.config.QuoteOpen + name + close
}

func (t *flavorTrait) writePlaceholder(ctx *argsCompileContext, index int) {
	switch t.config.Placeholder {
	case FlavorQuestionMark:
		ctx.WriteRune('?')
	case FlavorDollarNumber:
		ctx.WriteString("$")
		ctx.WriteString(strconv.Itoa(index))
	case FlavorAtNumber:
		ctx.WriteString("@p")
		ctx.WriteString(strconv.Itoa(index))
	case FlavorColonNumber:
		ctx.WriteString(":")
		ctx.WriteString(strconv.Itoa(index))
	default:
		panic(fmt.Errorf("Args.CompileWithFlavor: invalid placeholder for flavor %s", t.config.Name))
	}
}

func (t *flavorTrait) writeInsertIgnore(ib *InsertBuilder) {
	ib.verb = t.config.InsertIgnoreVerb

	if t.config.InsertIgnoreSuffix != "" {
		// Append the suffix after values, e.g. PostgreSQL's
		// "ON CONFLICT DO NOTHING".
		ib.marker = insertMarkerAfterValues
		ib.SQL(t.config.InsertIgnoreSuffix)
	}
}

func (t *flavorTrait) writePagination(buf *stringBuilder, limit, offset string, hasOrderBy bool, valueOf func(string) interface{}) {
	hasLimit := len(limit) > 0
	hasOffset := len(offset) > 0

	switch t.config.Pagination {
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

func (t *flavorTrait) NeedsParen() bool {
	return t.config.UnionParen
}

func (t *flavorTrait) NeedsNestedSelect(hasLimit, hasOffset bool) bool {
	return t.config.UnionNestedSelect &&
		(hasLimit || (hasOffset && t.config.UnionNestedSelectWithoutLimit))
}

func (t *flavorTrait) QualifyColumns() bool {
	return !t.config.OmitColumnQualifier
}

func (t *flavorTrait) CTETablesAfterUpdate() bool {
	return t.config.CTETablesAfterUpdate
}

func (t *flavorTrait) SupportsUpdateFrom() bool {
	return t.config.SupportsUpdateFrom
}

func (t *flavorTrait) ReturningStyle() ReturningStyle {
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

func (t *flavorTrait) DeleteUsingClause() bool {
	return t.config.DeleteUsingClause
}

func (t *flavorTrait) MultiRowInsertAll() bool {
	return t.config.MultiRowInsertAll
}

func (t *flavorTrait) SupportsILike() bool {
	return t.config.SupportsILike
}

func (t *flavorTrait) DistinctFromStyle() DistinctFromStyle {
	return t.config.DistinctFrom
}

func (t *flavorTrait) WriteTime(buf []byte, v time.Time) []byte {
	if v.IsZero() {
		return append(buf, "'0000-00-00'"...)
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

func (t *flavorTrait) WriteBool(buf []byte, v bool) []byte {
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

func (t *flavorTrait) WriteBytes(buf []byte, data []byte) ([]byte, error) {
	switch t.config.Bytes {
	case BinaryStringBytes:
		buf = append(buf, "_binary"...)
		return t.WriteString(buf, *(*string)(unsafe.Pointer(&data))), nil
	case PostgresByteaBytes:
		buf = append(buf, `E'\\x`...)
		buf = appendHex(buf, data)
		return append(buf, `'::bytea`...), nil
	case SQLiteHexBytes:
		buf = append(buf, "X'"...)
		buf = appendHex(buf, data)
		return append(buf, '\''), nil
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

func (t *flavorTrait) WriteString(buf []byte, s string) []byte {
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

func (t *flavorTrait) writeControlByte(buf []byte, v rune, escaped string) []byte {
	if t.config.String == SQLiteString {
		return append(buf, byte(v))
	}
	return append(buf, escaped...)
}

func (t *flavorTrait) WriteFloat(buf []byte, f float64, bitSize int) []byte {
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

	start := len(buf)
	buf = strconv.AppendFloat(buf, f, 'g', -1, bitSize)

	if t.config.Float == ClickHouseFloat && !bytes.ContainsAny(buf[start:], ".eE") {
		buf = append(buf, ".0"...)
	}

	return buf
}

func (t *flavorTrait) interpolator() *Interpolator {
	return t.interpolate
}

// flavorConfigs holds one preset per predefined Flavor. The entries are
// indexed by the Flavor constants so Flavor.Trait is a slice lookup.
var flavorConfigs = []*FlavorConfig{
	invalidFlavor: nil,
	MySQL: {
		Name:                 "MySQL",
		QuoteOpen:            "`",
		QuoteClose:           "`",
		Placeholder:          FlavorQuestionMark,
		InsertIgnoreVerb:     "INSERT IGNORE",
		UnionParen:           true,
		CTETablesAfterUpdate: true,
		Pagination:           LimitOffsetPagination,
		DistinctFrom:         NullSafeEqualDistinctFrom,
		Interpolate: InterpolateConfig{
			Placeholder:           InterpolateQuestionMark,
			HashComment:           true,
			DashCommentNeedsSpace: true,
			ExecutableComment:     true,
			BackslashEscape:       true,
			BacktickIdent:         true,
		},
		TimeFormat: "'2006-01-02 15:04:05.999999'",
		Bytes:      BinaryStringBytes,
		String:     BackslashString,
	},
	PostgreSQL: {
		Name:               "PostgreSQL",
		QuoteOpen:          `"`,
		QuoteClose:         `"`,
		Placeholder:        FlavorDollarNumber,
		InsertIgnoreVerb:   "INSERT",
		InsertIgnoreSuffix: "ON CONFLICT DO NOTHING",
		UnionParen:         true,
		Pagination:         StandaloneOffsetPagination,
		SupportsUpdateFrom: true,
		Returning:          ReturningClause,
		DeleteUsingClause:  true,
		SupportsILike:      true,
		DistinctFrom:       NativeDistinctFrom,
		Interpolate: InterpolateConfig{
			Placeholder:        InterpolateDollarNumber,
			BlockCommentNested: true,
			DollarQuote:        true,
			DollarQuoteTag:     true,
			EscapeStringPrefix: true,
		},
		TimeFormat: "'2006-01-02 15:04:05.999999 MST'",
		Bytes:      PostgresByteaBytes,
		String:     PostgresString,
	},
	SQLite: {
		Name:             "SQLite",
		QuoteOpen:        `"`,
		QuoteClose:       `"`,
		Placeholder:      FlavorQuestionMark,
		InsertIgnoreVerb: "INSERT OR IGNORE",
		// SQLite is the only flavor that does not parenthesize union members.
		Pagination:         LimitOffsetPagination,
		SupportsUpdateFrom: true,
		Returning:          ReturningClause,
		DistinctFrom:       NativeDistinctFrom,
		Interpolate: InterpolateConfig{
			Placeholder:   InterpolateQuestionMark,
			BacktickIdent: true,
			BracketIdent:  true,
		},
		TimeFormat:      "'2006-01-02 15:04:05.000'",
		TimeMillisecond: true,
		Bytes:           SQLiteHexBytes,
		String:          SQLiteString,
	},
	SQLServer: {
		Name:                     "SQLServer",
		QuoteOpen:                `"`,
		QuoteClose:               `"`,
		Placeholder:              FlavorAtNumber,
		InsertIgnoreVerb:         "INSERT",
		UnionParen:               true,
		Pagination:               FetchPagination,
		PaginationDefaultOrderBy: true,
		SupportsUpdateFrom:       true,
		Returning:                OutputClause,
		DistinctFrom:             NativeDistinctFrom,
		Interpolate: InterpolateConfig{
			Placeholder:             InterpolateAtNumber,
			BlockCommentNested:      true,
			BracketIdent:            true,
			BracketIdentDoubleClose: true,
		},
		TimeFormat: "'2006-01-02 15:04:05.999999 Z07:00'",
		Bytes:      HexNumberBytes,
		String:     UnicodeStandardString,
	},
	CQL: {
		Name:                "CQL",
		QuoteOpen:           "'",
		QuoteClose:          "'",
		Placeholder:         FlavorQuestionMark,
		InsertIgnoreVerb:    "INSERT",
		UnionParen:          true,
		OmitColumnQualifier: true,
		Pagination:          LimitOnlyPagination,
		Interpolate: InterpolateConfig{
			Placeholder:         InterpolateQuestionMark,
			SlashSlashComment:   true,
			LineCommentEndsOnCR: true,
			DollarQuote:         true,
		},
		TimeFormat: "'2006-01-02 15:04:05.999999Z0700'",
		Bytes:      HexNumberBytes,
		String:     StandardString,
	},
	ClickHouse: {
		Name:             "ClickHouse",
		QuoteOpen:        "`",
		QuoteClose:       "`",
		Placeholder:      FlavorQuestionMark,
		InsertIgnoreVerb: "INSERT",
		UnionParen:       true,
		Pagination:       LimitOffsetPagination,
		SupportsILike:    true,
		DistinctFrom:     CaseDistinctFrom,
		Interpolate: InterpolateConfig{
			Placeholder:           InterpolateQuestionMark,
			HashComment:           true,
			HashCommentNeedsSpace: true,
			SlashSlashComment:     true,
			BlockCommentNested:    true,
			BackslashEscape:       true,
			BacktickIdent:         true,
		},
		TimeFormat: "'2006-01-02 15:04:05.999999'",
		Bytes:      UnhexBytes,
		String:     ClickHouseString,
		Float:      ClickHouseFloat,
	},
	Presto: {
		Name:             "Presto",
		QuoteOpen:        `"`,
		QuoteClose:       `"`,
		Placeholder:      FlavorQuestionMark,
		InsertIgnoreVerb: "INSERT",
		UnionParen:       true,
		Pagination:       OffsetLimitPagination,
		Interpolate: InterpolateConfig{
			Placeholder: InterpolateQuestionMark,
		},
		TimeFormat:      "'2006-01-02 15:04:05.000'",
		TimeMillisecond: true,
		Bytes:           FromHexBytes,
		String:          StandardString,
	},
	Oracle: {
		Name:                          "Oracle",
		QuoteOpen:                     `"`,
		QuoteClose:                    `"`,
		Placeholder:                   FlavorColonNumber,
		InsertIgnoreVerb:              "INSERT IGNORE",
		UnionParen:                    true,
		UnionNestedSelect:             true,
		UnionNestedSelectWithoutLimit: true,
		Pagination:                    FetchPagination,
		MultiRowInsertAll:             true,
		Interpolate: InterpolateConfig{
			Placeholder:    InterpolateColonNumber,
			OracleAltQuote: true,
		},
		TimeFormat:   "2006-01-02 15:04:05.999999",
		TimePrefix:   "to_timestamp('",
		TimeSuffix:   `', 'YYYY-MM-DD HH24:MI:SS.FF')`,
		BoolAsNumber: true,
		Bytes:        HexToRawBytes,
		String:       StandardString,
	},
	Informix: {
		Name:              "Informix",
		QuoteOpen:         `"`,
		QuoteClose:        `"`,
		Placeholder:       FlavorQuestionMark,
		InsertIgnoreVerb:  "INSERT",
		UnionParen:        true,
		UnionNestedSelect: true,
		Pagination:        SkipFirstPagination,
		Interpolate: InterpolateConfig{
			Placeholder:  InterpolateQuestionMark,
			BraceComment: true,
		},
		TimeFormat: "'2006-01-02 15:04:05.999999'",
		Bytes:      UnsupportedBytes,
		String:     StandardString,
	},
	Doris: {
		Name:             "Doris",
		QuoteOpen:        "`",
		QuoteClose:       "`",
		Placeholder:      FlavorQuestionMark,
		InsertIgnoreVerb: "INSERT",
		UnionParen:       true,
		Pagination:       InlineLimitPagination,
		Interpolate: InterpolateConfig{
			Placeholder:           InterpolateQuestionMark,
			HashComment:           true,
			DashCommentNeedsSpace: true,
			ExecutableComment:     true,
			BackslashEscape:       true,
			BacktickIdent:         true,
		},
		TimeFormat: "'2006-01-02 15:04:05.999999'",
		Bytes:      UnsupportedBytes,
		String:     BackslashString,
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

// invalidFlavorTrait encodes values the way the old switch-based code did for
// an unknown flavor. It is only reachable through Interpolator.Interpolate,
// because Flavor.Interpolate rejects an unknown flavor up front.
var invalidFlavorTrait = &flavorTrait{
	config: FlavorConfig{
		Name:   "<invalid>",
		String: BackslashString,
		Bytes:  UnsupportedBytes,
	},
}

func newFlavorTrait(config *FlavorConfig) *flavorTrait {
	c := *config
	if c.Name == "" {
		c.Name = "<custom>"
	}
	if c.InsertIgnoreVerb == "" {
		c.InsertIgnoreVerb = "INSERT"
	}
	if c.TimeFormat == "" {
		c.TimeFormat = "2006-01-02 15:04:05.999999"
	}

	return &flavorTrait{
		config:      c,
		interpolate: NewInterpolator(&c.Interpolate),
	}
}

// DefineFlavor defines a new flavor from config and returns its Flavor value.
// The config is copied, so callers may reuse or modify it afterwards.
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
