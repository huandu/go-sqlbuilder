// Copyright 2018 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"bytes"
	"database/sql/driver"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/huandu/go-sqlbuilder/internal/lexer"
)

// InterpolateDialect describes the lexical rules used to locate placeholders.
// It aliases the internal lexer dialect so callers can adjust every rule.
type InterpolateDialect = lexer.Dialect

// InterpolatePlaceholder is the placeholder syntax recognized by an Interpolator.
type InterpolatePlaceholder = lexer.PlaceholderStyle

// Placeholder styles accepted by InterpolateDialect.
const (
	InterpolateNoPlaceholder = lexer.NoPlaceholder
	InterpolateQuestionMark  = lexer.QuestionMark
	InterpolateDollarNumber  = lexer.DollarNumber
	InterpolateAtNumber      = lexer.AtNumber
	InterpolateColonNumber   = lexer.ColonNumber
)

// InterpolateDialectForFlavor returns the default dialect used by f.Interpolate.
// The result can be tweaked and passed to NewInterpolator.
func InterpolateDialectForFlavor(flavor Flavor) InterpolateDialect {
	switch flavor {
	case MySQL, Doris:
		return InterpolateDialect{
			Placeholder:           InterpolateQuestionMark,
			HashComment:           true,
			DashCommentNeedsSpace: true,
			ExecutableComment:     true,
			BackslashEscape:       true,
			BacktickIdent:         true,
		}

	case PostgreSQL:
		return InterpolateDialect{
			Placeholder:        InterpolateDollarNumber,
			BlockCommentNested: true,
			DollarQuote:        true,
			EscapeStringPrefix: true,
		}

	case SQLServer:
		return InterpolateDialect{
			Placeholder:        InterpolateAtNumber,
			BlockCommentNested: true,
			BracketIdent:       true,
		}

	case Oracle:
		return InterpolateDialect{
			Placeholder:    InterpolateColonNumber,
			OracleAltQuote: true,
		}

	case ClickHouse:
		return InterpolateDialect{
			Placeholder:           InterpolateQuestionMark,
			HashComment:           true,
			HashCommentNeedsSpace: true,
			SlashSlashComment:     true,
			BlockCommentNested:    true,
			BackslashEscape:       true,
			BacktickIdent:         true,
		}

	case SQLite:
		// SQLite also accepts [name] as a quoted identifier.
		return InterpolateDialect{
			Placeholder:   InterpolateQuestionMark,
			BacktickIdent: true,
			BracketIdent:  true,
		}

	case Presto:
		return InterpolateDialect{
			Placeholder:   InterpolateQuestionMark,
			BacktickIdent: true,
		}

	case CQL:
		// CQL supports both '...' and $$...$$ string literals.
		return InterpolateDialect{
			Placeholder:         InterpolateQuestionMark,
			SlashSlashComment:   true,
			LineCommentEndsOnCR: true,
			BacktickIdent:       true,
			DollarQuote:         true,
		}

	case Informix:
		return InterpolateDialect{
			Placeholder:   InterpolateQuestionMark,
			BraceComment:  true,
			BacktickIdent: true,
		}
	}

	return InterpolateDialect{}
}

// Interpolator interpolates arguments into SQL. Flavor controls how values are
// encoded, while Dialect controls how placeholders, quoted regions and
// comments are found.
type Interpolator struct {
	Flavor  Flavor
	Dialect InterpolateDialect
}

// NewInterpolator creates an Interpolator with explicit value and lexical
// rules. InterpolateDialectForFlavor is a convenient starting point when only
// a few rules need to change.
func NewInterpolator(flavor Flavor, dialect InterpolateDialect) *Interpolator {
	return &Interpolator{Flavor: flavor, Dialect: dialect}
}

// Interpolate replaces every placeholder in sql with the encoded value of the
// corresponding argument.
func (in *Interpolator) Interpolate(sql string, args []interface{}) (string, error) {
	return interpolateSQL(sql, args, in.Flavor, in.Dialect)
}

// interpolateSQL replaces every placeholder token found by the lexer with the
// encoded value of the corresponding argument. All other tokens are copied
// verbatim. Value encoding is deliberately kept independent from tokenizing.
func interpolateSQL(query string, args []interface{}, flavor Flavor, d InterpolateDialect) (string, error) {
	if d.Placeholder == InterpolateNoPlaceholder {
		return "", ErrInterpolateNotImplemented
	}

	buf := make([]byte, 0, len(query)+len(args)*20)
	last := 0
	seq := 0
	s := lexer.New(query, d)

	for {
		tok, ok := s.Scan()
		if !ok {
			break
		}

		if tok.Type != lexer.Placeholder {
			continue
		}

		idx := 0

		switch d.Placeholder {
		case lexer.QuestionMark:
			seq++
			idx = seq

		case lexer.DollarNumber:
			n, err := strconv.ParseInt(query[tok.Start+1:tok.End], 10, strconv.IntSize)
			if err != nil {
				return "", err
			}

			idx = int(n)

		case lexer.AtNumber:
			n, err := strconv.ParseInt(query[tok.Start+2:tok.End], 10, strconv.IntSize)
			if err != nil {
				return "", err
			}

			idx = int(n)

		case lexer.ColonNumber:
			n, err := strconv.ParseInt(query[tok.Start+1:tok.End], 10, strconv.IntSize)
			if err != nil {
				return "", err
			}

			idx = int(n)
		}

		if idx < 1 || idx > len(args) {
			return "", ErrInterpolateMissingArgs
		}

		buf = append(buf, query[last:tok.Start]...)

		var err error
		buf, err = encodeValue(buf, args[idx-1], flavor)
		if err != nil {
			return "", err
		}

		last = tok.End
	}

	buf = append(buf, query[last:]...)
	return *(*string)(unsafe.Pointer(&buf)), nil
}

func encodeValue(buf []byte, arg interface{}, flavor Flavor) ([]byte, error) {
	switch v := arg.(type) {
	case nil:
		buf = append(buf, "NULL"...)

	case driver.Valuer:
		if val, err := v.Value(); err != nil {
			return nil, err
		} else {
			return encodeValue(buf, val, flavor)
		}

	case time.Time:
		if v.IsZero() {
			buf = append(buf, "'0000-00-00'"...)
			break
		}

		// Round to the digits this literal keeps. Adding half a unit and then
		// formatting truncates the rest. SQLite and Presto print milliseconds,
		// so half a millisecond is the cutoff. 12:23:34.9995 was printed as
		// 12:23:34.999.
		round := 500 * time.Nanosecond
		switch flavor {
		case SQLite, Presto:
			round = 500 * time.Microsecond
		}
		v = v.Add(round)

		switch flavor {
		case MySQL, ClickHouse, Informix, Doris:
			buf = append(buf, v.Format("'2006-01-02 15:04:05.999999'")...)

		case PostgreSQL:
			buf = append(buf, v.Format("'2006-01-02 15:04:05.999999 MST'")...)

		case SQLite:
			buf = append(buf, v.Format("'2006-01-02 15:04:05.000'")...)

		case SQLServer:
			buf = append(buf, v.Format("'2006-01-02 15:04:05.999999 Z07:00'")...)

		case CQL:
			buf = append(buf, v.Format("'2006-01-02 15:04:05.999999Z0700'")...)

		case Presto:
			buf = append(buf, v.Format("'2006-01-02 15:04:05.000'")...)

		case Oracle:
			buf = append(buf, "to_timestamp('"...)
			buf = append(buf, v.Format("2006-01-02 15:04:05.999999")...)
			buf = append(buf, "', 'YYYY-MM-DD HH24:MI:SS.FF')"...)
		}

	default:
		primative := reflect.ValueOf(arg)

		// Handle typed nil values (e.g. (*string)(nil), (*time.Time)(nil))
		// This check must come before fmt.Stringer check since nil pointers may implement interfaces
		if !primative.IsValid() || (primative.Kind() == reflect.Ptr && primative.IsNil()) {
			buf = append(buf, "NULL"...)
			return buf, nil
		}

		// Check for fmt.Stringer after nil pointer check
		if stringer, ok := arg.(fmt.Stringer); ok {
			buf = quoteStringValue(buf, stringer.String(), flavor)
			return buf, nil
		}

		switch k := primative.Kind(); k {
		case reflect.Bool:
			switch flavor {
			case Oracle:
				if primative.Bool() {
					buf = append(buf, '1')
				} else {
					buf = append(buf, '0')
				}
			default:
				if primative.Bool() {
					buf = append(buf, "TRUE"...)
				} else {
					buf = append(buf, "FALSE"...)
				}
			}

		case reflect.Int:
			buf = strconv.AppendInt(buf, primative.Int(), 10)

		case reflect.Int8:
			buf = strconv.AppendInt(buf, primative.Int(), 10)

		case reflect.Int16:
			buf = strconv.AppendInt(buf, primative.Int(), 10)

		case reflect.Int32:
			buf = strconv.AppendInt(buf, primative.Int(), 10)

		case reflect.Int64:
			buf = strconv.AppendInt(buf, primative.Int(), 10)

		case reflect.Uint:
			buf = strconv.AppendUint(buf, primative.Uint(), 10)

		case reflect.Uint8:
			buf = strconv.AppendUint(buf, primative.Uint(), 10)

		case reflect.Uint16:
			buf = strconv.AppendUint(buf, primative.Uint(), 10)

		case reflect.Uint32:
			buf = strconv.AppendUint(buf, primative.Uint(), 10)

		case reflect.Uint64:
			buf = strconv.AppendUint(buf, primative.Uint(), 10)

		case reflect.Float32:
			buf = encodeFloat(buf, primative.Float(), 32, flavor)

		case reflect.Float64:
			buf = encodeFloat(buf, primative.Float(), 64, flavor)

		case reflect.String:
			buf = quoteStringValue(buf, primative.String(), flavor)

		case reflect.Slice, reflect.Array:
			if k == reflect.Slice && primative.IsNil() {
				buf = append(buf, "NULL"...)
				break
			}

			if elem := primative.Type().Elem(); elem.Kind() != reflect.Uint8 {
				return nil, fmt.Errorf("%w: only byte slices are supported", ErrInterpolateUnsupportedArgs)
			}

			var data []byte

			// Bytes() will panic if primative is an array and cannot be addressed.
			// Copy all bytes to data as a fallback.
			if k == reflect.Array && !primative.CanAddr() {
				l := primative.Len()
				data = make([]byte, l)

				for i := 0; i < l; i++ {
					data[i] = byte(primative.Index(i).Uint())
				}
			} else {
				data = primative.Bytes()
			}

			switch flavor {
			case MySQL:
				buf = append(buf, "_binary"...)
				buf = quoteStringValue(buf, *(*string)(unsafe.Pointer(&data)), flavor)

			case PostgreSQL:
				buf = append(buf, "E'\\\\x"...)
				buf = appendHex(buf, data)
				buf = append(buf, "'::bytea"...)

			case SQLite:
				buf = append(buf, "X'"...)
				buf = appendHex(buf, data)
				buf = append(buf, '\'')

			case SQLServer, CQL:
				buf = append(buf, "0x"...)
				buf = appendHex(buf, data)

			case ClickHouse:
				buf = append(buf, "unhex('"...)
				buf = appendHex(buf, data)
				buf = append(buf, "')"...)

			case Presto:
				buf = append(buf, "from_hex('"...)
				buf = appendHex(buf, data)
				buf = append(buf, "')"...)

			case Oracle:
				buf = append(buf, "hextoraw('"...)
				buf = appendHex(buf, data)
				buf = append(buf, "')"...)

			default:
				return nil, fmt.Errorf("%w: unsupported flavor for hex number", ErrInterpolateUnsupportedArgs)
			}

		default:
			return nil, fmt.Errorf("%w: %s", ErrInterpolateUnsupportedArgs, primative.Type().Name())
		}
	}

	return buf, nil
}

var hexDigits = [16]byte{'0', '1', '2', '3', '4', '5', '6', '7', '8', '9', 'A', 'B', 'C', 'D', 'E', 'F'}

func appendHex(buf, v []byte) []byte {
	for _, b := range v {
		buf = append(buf, hexDigits[(b>>4)&0xF], hexDigits[b&0xF])
	}

	return buf
}

func quoteStringValue(buf []byte, s string, flavor Flavor) []byte {
	// These dialects follow the SQL standard for string literals. A backslash
	// is an ordinary character, so quotes must be escaped by doubling them and
	// all other input bytes must be preserved literally.
	if flavor == SQLServer || flavor == Oracle || flavor == Presto || flavor == Informix {
		if flavor == SQLServer {
			buf = append(buf, 'N')
		}

		buf = append(buf, '\'')
		r, sz := utf8.DecodeRuneInString(s)

		for ; sz != 0; r, sz = utf8.DecodeRuneInString(s) {
			if r == '\'' {
				buf = append(buf, "''"...)
			} else {
				buf = append(buf, s[:sz]...)
			}

			s = s[sz:]
		}

		return append(buf, '\'')
	}

	switch flavor {
	case PostgreSQL:
		buf = append(buf, 'E')
	case SQLServer:
		buf = append(buf, 'N')
	}

	buf = append(buf, '\'')
	r, sz := utf8.DecodeRuneInString(s)

	for ; sz != 0; r, sz = utf8.DecodeRuneInString(s) {
		switch r {
		case '\x00':
			switch flavor {
			case SQLite:
				buf = append(buf, `'||char(0)||'`...)
			default:
				buf = append(buf, `\0`...)
			}
		case '\b':
			switch flavor {
			case SQLite:
				buf = append(buf, '\b')
			default:
				buf = append(buf, `\b`...)
			}
		case '\n':
			switch flavor {
			case SQLite:
				buf = append(buf, '\n')
			default:
				buf = append(buf, `\n`...)
			}
		case '\r':
			switch flavor {
			case SQLite:
				buf = append(buf, '\r')
			default:
				buf = append(buf, `\r`...)
			}
		case '\t':
			switch flavor {
			case SQLite:
				buf = append(buf, '\t')
			default:
				buf = append(buf, `\t`...)
			}
		case '\x1a':
			switch flavor {
			case SQLite:
				buf = append(buf, '\x1a')
			default:
				buf = append(buf, `\Z`...)
			}
		case '\'':
			switch flavor {
			case SQLite, CQL:
				buf = append(buf, "''"...)
			default:
				buf = append(buf, `\'`...)
			}
		case '"':
			switch flavor {
			case SQLite:
				buf = append(buf, '"')
			default:
				buf = append(buf, `\"`...)
			}
		case '\\':
			switch flavor {
			case SQLite:
				buf = append(buf, '\\')
			default:
				buf = append(buf, `\\`...)
			}
		default:
			buf = append(buf, s[:sz]...)
		}

		s = s[sz:]
	}

	buf = append(buf, '\'')
	return buf
}

// encodeFloat appends the SQL literal for a float value to buf.
//
// For every flavor except ClickHouse the value is rendered exactly as
// strconv.AppendFloat produces it, preserving the existing behavior. For
// ClickHouse the output is adjusted so the literal keeps its floating-point
// type and parses correctly:
//
//   - Non-finite values are emitted in lowercase (nan, inf, -inf) because
//     ClickHouse's SQL parser only accepts the lowercase spellings and rejects
//     Go's default NaN/+Inf/-Inf as unknown identifiers.
//   - Whole numbers such as 1 gain a ".0" suffix so ClickHouse does not infer
//     them as integers and silently narrow a Float column. Values that already
//     carry a decimal point or an exponent (for example 1e+21) are left as-is.
func encodeFloat(buf []byte, f float64, bitSize int, flavor Flavor) []byte {
	if flavor == ClickHouse {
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

	// For ClickHouse, ensure a whole-number float keeps a decimal point so the
	// literal is inferred as a float rather than an integer. A rendering that
	// already contains "." or an exponent (e.g. 1e+21) is unambiguous.
	if flavor == ClickHouse && !bytes.ContainsAny(buf[start:], ".eE") {
		buf = append(buf, ".0"...)
	}

	return buf
}
