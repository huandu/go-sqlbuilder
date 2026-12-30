// Copyright 2018 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/huandu/go-sqlbuilder/internal/lexer"
)

// InterpolatePlaceholder is the placeholder syntax recognized by an Interpolator.
type InterpolatePlaceholder int

const (
	// InterpolateNoPlaceholder disables placeholder recognition.
	InterpolateNoPlaceholder InterpolatePlaceholder = iota
	// InterpolateQuestionMark recognizes sequential "?" placeholders.
	InterpolateQuestionMark
	// InterpolateDollarNumber recognizes numbered "$1" placeholders.
	InterpolateDollarNumber
	// InterpolateAtNumber recognizes numbered "@p1" placeholders.
	InterpolateAtNumber
	// InterpolateColonNumber recognizes numbered ":1" placeholders.
	InterpolateColonNumber
)

// InterpolateConfig contains every settable lexical rule used by an
// Interpolator. It is defined in this package so callers do not need to know
// about the internal lexer.
type InterpolateConfig struct {
	// Placeholder selects the parameter syntax to look for.
	Placeholder InterpolatePlaceholder

	// HashComment enables "#" line comments.
	HashComment bool
	// HashCommentNeedsSpace requires a space or "!" after "#" for a comment.
	HashCommentNeedsSpace bool
	// DashCommentNeedsSpace requires whitespace, a control character or end of
	// line after "--" for a comment.
	DashCommentNeedsSpace bool
	// SlashSlashComment enables "//" line comments.
	SlashSlashComment bool
	// BraceComment enables "{ ... }" comments.
	BraceComment bool
	// LineCommentEndsOnCR treats a carriage return as a line comment terminator.
	LineCommentEndsOnCR bool
	// BlockCommentNested enables nested "/* ... */" comments.
	BlockCommentNested bool
	// ExecutableComment treats "/*! ... */" as code rather than as a comment.
	ExecutableComment bool

	// BackslashEscape treats backslash as an escape inside quoted strings.
	BackslashEscape bool
	// BacktickIdent treats "`...`" as a quoted identifier.
	BacktickIdent bool
	// BracketIdent treats "[...]" as a quoted identifier.
	BracketIdent bool
	// BracketIdentDoubleClose treats "]]" inside a bracket-quoted identifier
	// as one escaped "]" instead of the end of the identifier. SQL Server uses
	// the doubled form; SQLite ends the identifier at the first "]".
	BracketIdentDoubleClose bool
	// DollarQuote enables untagged "$$...$$" quoted strings.
	DollarQuote bool
	// DollarQuoteTag enables tagged "$tag$...$tag$" quoted strings in addition
	// to the untagged form. PostgreSQL supports tagged strings; CQL only
	// supports "$$...$$".
	DollarQuoteTag bool
	// EscapeStringPrefix enables PostgreSQL E'...' strings, in which backslash
	// escapes are recognized.
	EscapeStringPrefix bool
	// OracleAltQuote enables Oracle q'...' alternative quoted strings.
	OracleAltQuote bool
}

func toLexerPlaceholder(p InterpolatePlaceholder) lexer.PlaceholderStyle {
	switch p {
	case InterpolateQuestionMark:
		return lexer.QuestionMark
	case InterpolateDollarNumber:
		return lexer.DollarNumber
	case InterpolateAtNumber:
		return lexer.AtNumber
	case InterpolateColonNumber:
		return lexer.ColonNumber
	}

	return lexer.NoPlaceholder
}

func (c *InterpolateConfig) lexerDialect() *lexer.Dialect {
	return &lexer.Dialect{
		Placeholder:             toLexerPlaceholder(c.Placeholder),
		HashComment:             c.HashComment,
		HashCommentNeedsSpace:   c.HashCommentNeedsSpace,
		DashCommentNeedsSpace:   c.DashCommentNeedsSpace,
		SlashSlashComment:       c.SlashSlashComment,
		BraceComment:            c.BraceComment,
		LineCommentEndsOnCR:     c.LineCommentEndsOnCR,
		BlockCommentNested:      c.BlockCommentNested,
		ExecutableComment:       c.ExecutableComment,
		BackslashEscape:         c.BackslashEscape,
		BacktickIdent:           c.BacktickIdent,
		BracketIdent:            c.BracketIdent,
		BracketIdentDoubleClose: c.BracketIdentDoubleClose,
		DollarQuote:             c.DollarQuote,
		DollarQuoteTag:          c.DollarQuoteTag,
		EscapeStringPrefix:      c.EscapeStringPrefix,
		OracleAltQuote:          c.OracleAltQuote,
	}
}

// Interpolator is an immutable interpolation dialect. It holds only lexical
// rules and is safe for concurrent use by multiple goroutines.
type Interpolator struct {
	dialect *lexer.Dialect
}

var emptyLexerDialect lexer.Dialect

// NewInterpolator creates a reusable Interpolator from config. A pointer is
// used to avoid copying the fairly large config. The config is converted into
// an internal dialect owned by the returned value; neither is retained by the
// caller's config, so callers may reuse or modify their config afterwards. The
// returned value holds no flavor-specific state; Flavor is supplied only when
// values are interpolated, where it controls value encoding. A nil config
// creates an Interpolator with no placeholder style.
func NewInterpolator(config *InterpolateConfig) *Interpolator {
	if config == nil {
		return &Interpolator{dialect: &emptyLexerDialect}
	}

	return &Interpolator{dialect: config.lexerDialect()}
}

// Interpolate replaces every placeholder in sql with the encoded value of the
// corresponding argument. flavor controls value encoding only; lexical rules
// come from the config passed to NewInterpolator. flavor must be valid;
// an unchecked integer conversion that produces an unknown Flavor panics.
func (in *Interpolator) Interpolate(sql string, args []interface{}, flavor Flavor) (string, error) {
	if in == nil {
		return "", ErrInterpolateNotImplemented
	}

	return interpolateSQL(sql, args, flavor, in.dialect)
}

// Per-flavor lexical presets live in flavorConfigs: each FlavorConfig carries
// its InterpolateConfig and the trait owns the resulting Interpolator. This
// keeps a custom Flavor usable for both compilation and interpolation.

// interpolateSQL replaces every placeholder token found by the lexer with the
// encoded value of the corresponding argument. All other tokens are copied
// verbatim. Value encoding is deliberately kept independent from tokenizing.
func interpolateSQL(query string, args []interface{}, flavor Flavor, d *lexer.Dialect) (string, error) {
	if d.Placeholder == lexer.NoPlaceholder {
		return "", ErrInterpolateNotImplemented
	}

	trait := flavor.Trait()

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

		start := len(buf)
		var err error
		buf, err = encodeValue(buf, args[idx-1], trait)
		if err != nil {
			return "", err
		}

		// A leading "-" in an encoded value must not be absorbed into a
		// preceding operator or comment marker. "5-?" with -1 forms "--", a
		// line comment in most databases (GHSA-2764-hvvv-v58f); in PostgreSQL,
		// "id%?" with -1 forms the single operator "%-". Whitespace separates
		// tokens in every SQL dialect, so insert a space whenever the preceding
		// operator can absorb a "-".
		negative := len(buf) > start && buf[start] == '-'
		if negative {
			// In PostgreSQL, "::" binds tighter than unary minus, so
			// "-32768::smallint" means "-(32768::smallint)" and overflows.
			// Parenthesize the value, except "-0" which would lose its sign.
			if strings.HasPrefix(strings.TrimLeft(query[tok.End:], " \t\r\n\f\v"), "::") && string(buf[start:]) != "-0" {
				buf = append(buf, 0, ')')
				copy(buf[start+1:], buf[start:len(buf)-2])
				buf[start] = '('
			} else if start > 0 && endsWithOperatorAbsorbingDash(buf[:start]) {
				buf = append(buf, 0)
				copy(buf[start+1:], buf[start:])
				buf[start] = ' '
			}
		}

		last = tok.End
	}

	buf = append(buf, query[last:]...)
	return *(*string)(unsafe.Pointer(&buf)), nil
}

// endsWithOperatorAbsorbingDash reports whether buf ends with "-" (which would
// form a "--" comment or an operator ending in "-") or an operator that would
// absorb a following "-" (such as "%-" in PostgreSQL). The check is applied
// uniformly to all flavors: whitespace is always a safe token separator, so an
// extra space is harmless in dialects that do not define such operators.
func endsWithOperatorAbsorbingDash(buf []byte) bool {
	if buf[len(buf)-1] == '-' {
		return true
	}

	for i := len(buf) - 1; i >= 0; i-- {
		switch buf[i] {
		case '~', '!', '@', '#', '%', '^', '&', '|', '`', '?':
			// PostgreSQL allows an operator to end with "-" if it contains
			// one of these characters, e.g. "%-", "@>-", "!=-".
			return true
		case '+', '-', '*', '/', '<', '>', '=':
			// The operator may continue to the left.
		default:
			return false
		}
	}

	return false
}

func encodeValue(buf []byte, arg interface{}, trait FlavorTrait) ([]byte, error) {
	switch v := arg.(type) {
	case nil:
		buf = append(buf, "NULL"...)

	case sql.NamedArg:
		// database/sql ignores the name when converting an argument to a driver
		// value, so only the wrapped value needs to be encoded.
		return encodeValue(buf, v.Value, trait)

	case driver.Valuer:
		// A nil pointer cannot call a Value method with a value receiver.
		// Treat it as NULL, the same as database/sql.
		if rv := reflect.ValueOf(arg); rv.Kind() == reflect.Ptr && rv.IsNil() && rv.Type().Elem().Implements(typeOfSQLDriverValuer) {
			buf = append(buf, "NULL"...)
			return buf, nil
		}

		if val, err := v.Value(); err != nil {
			return nil, err
		} else {
			return encodeValue(buf, val, trait)
		}

	case time.Time:
		buf = trait.WriteTime(buf, v)

	case *time.Time:
		if v == nil {
			buf = append(buf, "NULL"...)
		} else {
			buf = trait.WriteTime(buf, *v)
		}

	case json.RawMessage:
		// Write JSON as a string because JSON columns reject binary literals.
		// Since Go 1.27, it's also a fmt.Stringer that turns a nil value into "null".
		if v == nil {
			buf = append(buf, "NULL"...)
		} else {
			buf = trait.WriteString(buf, string(v))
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
		if stringer, ok := arg.(fmt.Stringer); ok && trait.stringerAsText(primative.Type()) {
			buf = trait.WriteString(buf, stringer.String())
			return buf, nil
		}

		switch k := primative.Kind(); k {
		case reflect.Ptr:
			return encodeValue(buf, primative.Elem().Interface(), trait)

		case reflect.Bool:
			buf = trait.WriteBool(buf, primative.Bool())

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
			buf = trait.WriteFloat(buf, primative.Float(), 32)

		case reflect.Float64:
			buf = trait.WriteFloat(buf, primative.Float(), 64)

		case reflect.String:
			buf = trait.WriteString(buf, primative.String())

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

			var err error
			if buf, err = trait.WriteBytes(buf, data); err != nil {
				return nil, err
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
