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
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// mysqlInterpolate parses query and replace all "?" with encoded args.
// If there are more "?" than len(args), returns ErrMissingArgs.
// Otherwise, if there are less "?" than len(args), the redundant args are omitted.
func mysqlInterpolate(query string, args ...interface{}) (string, error) {
	return mysqlLikeInterpolate(MySQL, query, args...)
}

func mysqlLikeInterpolate(flavor Flavor, query string, args ...interface{}) (string, error) {
	// Roughly estimate the size to avoid useless memory allocation and copy.
	buf := make([]byte, 0, len(query)+len(args)*20)

	var quote rune
	var err error
	cnt := 0
	max := len(args)
	escaping := false
	offset := 0
	target := query
	r, sz := utf8.DecodeRuneInString(target)

	// SQLite, CQL, Presto and Informix follow the SQL standard: a backslash in
	// a quoted string or identifier is an ordinary character.
	backslashEscapes := flavor == MySQL || flavor == ClickHouse || flavor == Doris

	for ; sz != 0; r, sz = utf8.DecodeRuneInString(target) {
		offset += sz
		target = query[offset:]

		if escaping {
			escaping = false
			continue
		}

		switch r {
		case '?':
			if quote != 0 {
				continue
			}

			if cnt >= max {
				return "", ErrInterpolateMissingArgs
			}

			buf = append(buf, query[:offset-sz]...)
			buf, err = encodeValue(buf, args[cnt], flavor)

			if err != nil {
				return "", err
			}

			query = target
			offset = 0
			cnt++

		case '\'':
			if quote == '\'' {
				quote = 0
				continue
			}

			if quote == 0 {
				quote = '\''
			}

		case '"':
			if quote == '"' {
				quote = 0
				continue
			}

			if quote == 0 {
				quote = '"'
			}

		case '`':
			if quote == '`' {
				quote = 0
				continue
			}

			if quote == 0 {
				quote = '`'
			}

		case '-', '/', '#':
			if quote == 0 {
				if n := sqlCommentSize(query[offset-sz:], flavor); n > 0 {
					offset += n - sz
					target = query[offset:]
				}
			}

		case '\\':
			if quote != 0 && backslashEscapes {
				escaping = true
			}
		}
	}

	buf = append(buf, query...)
	return *(*string)(unsafe.Pointer(&buf)), nil
}

// postgresqlInterpolate parses query and replace all "$*" with encoded args.
// If there are more "$*" than len(args), returns ErrMissingArgs.
// Otherwise, if there are less "$*" than len(args), the redundant args are omitted.
func postgresqlInterpolate(query string, args ...interface{}) (string, error) {
	// Roughly estimate the size to avoid useless memory allocation and copy.
	buf := make([]byte, 0, len(query)+len(args)*20)

	var quote rune
	var dollarQuote string
	var err error
	var idx int64
	max := len(args)
	escaping := false
	escapeString := false
	offset := 0
	target := query
	r, sz := utf8.DecodeRuneInString(target)

	for ; sz != 0; r, sz = utf8.DecodeRuneInString(target) {
		offset += sz
		target = query[offset:]

		if escaping {
			escaping = false
			continue
		}

		switch r {
		case '$':
			if quote != 0 {
				if quote != '$' {
					continue
				}

				// Try to find the end of dollar quote.
				pos := offset

				for r, sz = utf8.DecodeRuneInString(target); sz != 0 && r != '$'; r, sz = utf8.DecodeRuneInString(target) {
					pos += sz
					target = query[pos:]
				}

				if sz == 0 {
					break
				}

				if r == '$' {
					dq := query[offset : pos+sz]
					offset = pos
					target = query[offset:]

					if dq == dollarQuote {
						quote = 0
						dollarQuote = ""
						offset += sz
						target = query[offset:]
					}

					continue
				}

				continue
			}

			var tokenStart rune
			for pos := offset - sz; pos > 0; {
				previous, size := utf8.DecodeLastRuneInString(query[:pos])
				if !unicode.IsLetter(previous) && previous != '_' && previous != '$' && (previous < '0' || previous > '9') {
					break
				}
				tokenStart = previous
				pos -= size
			}
			if tokenStart == '_' || unicode.IsLetter(tokenStart) {
				continue
			}

			oldSz := sz
			pos := offset
			r, sz = utf8.DecodeRuneInString(target)

			if '1' <= r && r <= '9' {
				// A placeholder is found.
				pos += sz
				target = query[pos:]

				for r, sz = utf8.DecodeRuneInString(target); sz != 0 && '0' <= r && r <= '9'; r, sz = utf8.DecodeRuneInString(target) {
					pos += sz
					target = query[pos:]
				}

				idx, err = strconv.ParseInt(query[offset:pos], 10, strconv.IntSize)

				if err != nil {
					return "", err
				}

				if int(idx) >= max+1 {
					return "", ErrInterpolateMissingArgs
				}

				buf = append(buf, query[:offset-oldSz]...)
				buf, err = encodeValue(buf, args[idx-1], PostgreSQL)

				if err != nil {
					return "", err
				}

				query = target
				offset = 0

				if sz == 0 {
					break
				}

				continue
			}

			// Try to find the beginning of dollar quote.
			if r != '$' && r != '_' && !unicode.IsLetter(r) {
				continue
			}

			for ; sz != 0 && (unicode.IsLetter(r) || r == '_' || ('0' <= r && r <= '9')); r, sz = utf8.DecodeRuneInString(target) {
				pos += sz
				target = query[pos:]
			}

			if sz == 0 {
				break
			}

			if r != '$' {
				continue
			}

			pos += sz
			quote = '$'
			dollarQuote = query[offset:pos]
			offset = pos
			target = query[offset:]

		case '\'':
			if quote == '\'' {
				// PostgreSQL uses two single quotes to represent one single quote.
				r, sz = utf8.DecodeRuneInString(target)

				if r == '\'' {
					offset += sz
					target = query[offset:]
					continue
				}

				quote = 0
				continue
			}

			if quote == 0 {
				quote = '\''
				escapeString = isPostgreSQLEscapeStringPrefix(query[:offset-sz])
			}

		case '"':
			if quote == '"' {
				quote = 0
				continue
			}

			if quote == 0 {
				quote = '"'
			}

		case '-', '/', '#':
			if quote == 0 {
				if n := sqlCommentSize(query[offset-sz:], PostgreSQL); n > 0 {
					offset += n - sz
					target = query[offset:]
				}
			}

		case '\\':
			// A backslash is an escape character only in E'...' strings.
			if quote == '\'' && escapeString {
				escaping = true
			}
		}
	}

	buf = append(buf, query...)
	return *(*string)(unsafe.Pointer(&buf)), nil
}

// isPostgreSQLEscapeStringPrefix reports whether the text before a quote ends
// with the E or e that starts an escape string constant like E'...'.
func isPostgreSQLEscapeStringPrefix(s string) bool {
	r, sz := utf8.DecodeLastRuneInString(s)

	if r != 'E' && r != 'e' {
		return false
	}

	// The E must not be the last letter of an identifier, e.g. ELSE'...'.
	r, _ = utf8.DecodeLastRuneInString(s[:len(s)-sz])
	return !unicode.IsLetter(r) && r != '_' && r != '$' && (r < '0' || r > '9')
}

// sqlserverInterpolate parses query and replace all "@p*" with encoded args.
// If there are more "@p*" than len(args), returns ErrMissingArgs.
// Otherwise, if there are less "@p*" than len(args), the redundant args are omitted.
func sqlserverInterpolate(query string, args ...interface{}) (string, error) {
	// Roughly estimate the size to avoid useless memory allocation and copy.
	buf := make([]byte, 0, len(query)+len(args)*20)

	var quote rune
	var err error
	var idx int64
	max := len(args)
	offset := 0
	target := query
	r, sz := utf8.DecodeRuneInString(target)

	for ; sz != 0; r, sz = utf8.DecodeRuneInString(target) {
		offset += sz
		target = query[offset:]

		switch r {
		case '@':
			if quote != 0 {
				continue
			}

			oldSz := sz
			pos := offset
			r, sz = utf8.DecodeRuneInString(target)

			// Only parameters starting with @p or @P are interpolated.
			if r != 'p' && r != 'P' {
				continue
			}

			pos += sz
			target = query[pos:]
			r, sz = utf8.DecodeRuneInString(target)

			if '1' <= r && r <= '9' {
				// A placeholder is found.
				pos += sz
				target = query[pos:]

				for r, sz = utf8.DecodeRuneInString(target); sz != 0 && '0' <= r && r <= '9'; r, sz = utf8.DecodeRuneInString(target) {
					pos += sz
					target = query[pos:]
				}

				idx, err = strconv.ParseInt(query[offset+1:pos], 10, strconv.IntSize)

				if err != nil {
					return "", err
				}

				if int(idx) >= max+1 {
					return "", ErrInterpolateMissingArgs
				}

				buf = append(buf, query[:offset-oldSz]...)
				buf, err = encodeValue(buf, args[idx-1], SQLServer)

				if err != nil {
					return "", err
				}

				query = target
				offset = 0

				if sz == 0 {
					break
				}

				continue
			}

		case '\'':
			if quote == '\'' {
				quote = 0
				continue
			}

			if quote == 0 {
				quote = '\''
			}

		case '-', '/', '#':
			if quote == 0 {
				if n := sqlCommentSize(query[offset-sz:], SQLServer); n > 0 {
					offset += n - sz
					target = query[offset:]
				}
			}

		case '"':
			if quote == '"' {
				quote = 0
				continue
			}

			if quote == 0 {
				quote = '"'
			}
		}
	}

	buf = append(buf, query...)
	return *(*string)(unsafe.Pointer(&buf)), nil
}

// mysqlInterpolate works the same as MySQL interpolating.
func sqliteInterpolate(query string, args ...interface{}) (string, error) {
	return mysqlLikeInterpolate(SQLite, query, args...)
}

// cqlInterpolate works the same as MySQL interpolating.
func cqlInterpolate(query string, args ...interface{}) (string, error) {
	return mysqlLikeInterpolate(CQL, query, args...)
}

func clickhouseInterpolate(query string, args ...interface{}) (string, error) {
	return mysqlLikeInterpolate(ClickHouse, query, args...)
}

func prestoInterpolate(query string, args ...interface{}) (string, error) {
	return mysqlLikeInterpolate(Presto, query, args...)
}

func informixInterpolate(query string, args ...interface{}) (string, error) {
	return mysqlLikeInterpolate(Informix, query, args...)
}

func dorisInterpolate(query string, args ...interface{}) (string, error) {
	return mysqlLikeInterpolate(Doris, query, args...)
}

// oraclelInterpolate parses query and replace all ":*" with encoded args.
// If there are more ":*" than len(args), returns ErrMissingArgs.
// Otherwise, if there are less ":*" than len(args), the redundant args are omitted.
func oracleInterpolate(query string, args ...interface{}) (string, error) {
	// Roughly estimate the size to avoid useless memory allocation and copy.
	buf := make([]byte, 0, len(query)+len(args)*20)

	var quote rune
	var dollarQuote string
	var err error
	var idx int64
	max := len(args)
	offset := 0
	target := query
	r, sz := utf8.DecodeRuneInString(target)

	for ; sz != 0; r, sz = utf8.DecodeRuneInString(target) {
		offset += sz
		target = query[offset:]

		switch r {
		case ':':
			if quote != 0 {
				if quote != ':' {
					continue
				}

				// Try to find the end of dollar quote.
				pos := offset

				for r, sz = utf8.DecodeRuneInString(target); sz != 0 && r != ':'; r, sz = utf8.DecodeRuneInString(target) {
					pos += sz
					target = query[pos:]
				}

				if sz == 0 {
					break
				}

				if r == ':' {
					dq := query[offset : pos+sz]
					offset = pos
					target = query[offset:]

					if dq == dollarQuote {
						quote = 0
						dollarQuote = ""
						offset += sz
						target = query[offset:]
					}

					continue
				}

				continue
			}

			oldSz := sz
			pos := offset
			r, sz = utf8.DecodeRuneInString(target)

			if '1' <= r && r <= '9' {
				// A placeholder is found.
				pos += sz
				target = query[pos:]

				for r, sz = utf8.DecodeRuneInString(target); sz != 0 && '0' <= r && r <= '9'; r, sz = utf8.DecodeRuneInString(target) {
					pos += sz
					target = query[pos:]
				}

				idx, err = strconv.ParseInt(query[offset:pos], 10, strconv.IntSize)

				if err != nil {
					return "", err
				}

				if int(idx) >= max+1 {
					return "", ErrInterpolateMissingArgs
				}

				buf = append(buf, query[:offset-oldSz]...)
				buf, err = encodeValue(buf, args[idx-1], Oracle)

				if err != nil {
					return "", err
				}

				query = target
				offset = 0

				if sz == 0 {
					break
				}

				continue
			}

			// Try to find the beginning of dollar quote.
			for ; sz != 0 && r != ':' && unicode.IsLetter(r); r, sz = utf8.DecodeRuneInString(target) {
				pos += sz
				target = query[pos:]
			}

			if sz == 0 {
				break
			}

			if !unicode.IsLetter(r) && r != ':' {
				continue
			}

			pos += sz
			quote = ':'
			dollarQuote = query[offset:pos]
			offset = pos
			target = query[offset:]

		case '\'':
			if quote == '\'' {
				// PostgreSQL uses two single quotes to represent one single quote.
				r, sz = utf8.DecodeRuneInString(target)

				if r == '\'' {
					offset += sz
					target = query[offset:]
					continue
				}

				quote = 0
				continue
			}

			if quote == 0 {
				quote = '\''
			}

		case '-', '/', '#':
			if quote == 0 {
				if n := sqlCommentSize(query[offset-sz:], Oracle); n > 0 {
					offset += n - sz
					target = query[offset:]
				}
			}

		case '"':
			if quote == '"' {
				quote = 0
				continue
			}

			if quote == 0 {
				quote = '"'
			}
		}
	}

	buf = append(buf, query...)
	return *(*string)(unsafe.Pointer(&buf)), nil
}

// sqlCommentSize returns the byte size of the comment at the beginning of s,
// or 0 if s doesn't start with a comment.
//
// Line comments start with "--" and end before the next newline.
// MySQL and Doris also accept "#", and require a whitespace or control
// character after "--". Block comments start with "/*" and end after "*/".
// MySQL and Doris execute the content of "/*! ... */", so it's not skipped.
func sqlCommentSize(s string, flavor Flavor) int {
	mysqlLike := flavor == MySQL || flavor == Doris

	switch {
	case strings.HasPrefix(s, "--"):
		if mysqlLike && len(s) > 2 && s[2] > ' ' && s[2] != 0x7f {
			return 0
		}

	case strings.HasPrefix(s, "#"):
		if !mysqlLike {
			return 0
		}

	case strings.HasPrefix(s, "/*"):
		if mysqlLike && strings.HasPrefix(s, "/*!") {
			return 0
		}

		if end := strings.Index(s[2:], "*/"); end >= 0 {
			return end + 4
		}

		return len(s)

	default:
		return 0
	}

	if end := strings.IndexByte(s, '\n'); end >= 0 {
		return end
	}

	return len(s)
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
