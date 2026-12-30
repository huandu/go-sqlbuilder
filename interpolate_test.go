package sqlbuilder

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huandu/go-assert"
)

type errorValuer int

var ErrErrorValuer = errors.New("error valuer")

func (v errorValuer) Value() (driver.Value, error) {
	return 0, ErrErrorValuer
}

type nilSafeValuer struct{}

func (v *nilSafeValuer) Value() (driver.Value, error) {
	if v == nil {
		return "nil receiver", nil
	}

	return "value", nil
}

func TestFlavorInterpolate(t *testing.T) {
	dt := time.Date(2019, 4, 24, 12, 23, 34, 123456789, time.FixedZone("CST", 8*60*60)) // 2019-04-24 12:23:34.987654321 CST
	_, errOutOfRange := strconv.ParseInt("12345678901234567890", 10, 32)
	byteArr := [...]byte{'f', 'o', 'o'}
	cases := []struct {
		Flavor Flavor
		SQL    string
		Args   []interface{}
		Query  string
		Err    error
	}{
		{
			MySQL,
			"SELECT * FROM a WHERE name = ? AND state IN (?, ?, ?, ?, ?)", []interface{}{"I'm fine", 42, int8(8), int16(-16), int32(32), int64(64)},
			"SELECT * FROM a WHERE name = 'I\\'m fine' AND state IN (42, 8, -16, 32, 64)", nil,
		},
		{
			MySQL,
			"SELECT * FROM `a?` WHERE name = \"?\" AND state IN (?, '?', ?, ?, ?, ?, ?)", []interface{}{"\r\n\b\t\x1a\x00\\\"'", uint(42), uint8(8), uint16(16), uint32(32), uint64(64), "useless"},
			"SELECT * FROM `a?` WHERE name = \"?\" AND state IN ('\\r\\n\\b\\t\\Z\\0\\\\\\\"\\'', '?', 42, 8, 16, 32, 64)", nil,
		},
		{
			MySQL,
			"SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?", []interface{}{true, false, float32(1.234567), float64(9.87654321), []byte(nil), []byte("I'm bytes"), dt, time.Time{}, nil},
			"SELECT TRUE, FALSE, 1.234567, 9.87654321, NULL, _binary'I\\'m bytes', '2019-04-24 12:23:34.123457', '0000-00-00', NULL", nil,
		},
		{
			MySQL,
			"SELECT '\\'?', \"\\\"?\", `\\`?`, \\?", []interface{}{MySQL.String()},
			"SELECT '\\'?', \"\\\"?\", `\\`?`, \\'MySQL'", nil,
		},
		{
			MySQL,
			"SELECT ?", []interface{}{byteArr},
			"SELECT _binary'foo'", nil,
		},
		{
			MySQL,
			"SELECT ?", nil,
			"", ErrInterpolateMissingArgs,
		},
		{
			MySQL,
			"SELECT ?", []interface{}{complex(1, 2)},
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			MySQL,
			"SELECT ?", []interface{}{[]complex128{complex(1, 2)}},
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			MySQL,
			"SELECT ?", []interface{}{errorValuer(1)},
			"", ErrErrorValuer,
		},

		{
			PostgreSQL,
			"SELECT * FROM a WHERE name = $3 AND state IN ($2, $4, $1, $6, $5)", []interface{}{"I'm fine", 42, int8(8), int16(-16), int32(32), int64(64)},
			"SELECT * FROM a WHERE name = 8 AND state IN (42, -16, E'I\\'m fine', 64, 32)", nil,
		},
		{
			PostgreSQL,
			"SELECT * FROM $abc$$1$abc$1$1 WHERE name = \"$1\" AND state IN ($2, '$1', $3, $6, $5, $4, $2) $3", []interface{}{"\r\n\b\t\x1a\x00\\\"'", uint(42), uint8(8), uint16(16), uint32(32), uint64(64), "useless"},
			"SELECT * FROM $abc$$1$abc$1E'\\r\\n\\b\\t\\x1a\\0\\\\\\\"\\'' WHERE name = \"$1\" AND state IN (42, '$1', 8, 64, 32, 16, 42) 8", nil,
		},
		{
			PostgreSQL,
			"SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $11, $a", []interface{}{true, false, float32(1.234567), float64(9.87654321), []byte(nil), []byte("I'm bytes"), dt, time.Time{}, nil, 10, 11, 12},
			"SELECT TRUE, FALSE, 1.234567, 9.87654321, NULL, E'\\\\x49276D206279746573'::bytea, '2019-04-24 12:23:34.123457+08:00', '0001-01-01 00:00:00+00:00', NULL, 11, $a", nil,
		},
		{
			PostgreSQL,
			"SELECT E'\\'$1', '''$1', \"\"\"$1\", '\\', `$1`, \\$1a, $$1$$, $a $b$ $a $ $1$b$1$1 $a$ $", []interface{}{MySQL.String()},
			"SELECT E'\\'$1', '''$1', \"\"\"$1\", '\\', `E'MySQL'`, \\E'MySQL'a, $$1$$, $a $b$ $a $ $1$b$1E'MySQL' $a$ $", nil,
		},
		{
			PostgreSQL,
			"SELECT * FROM a WHERE name = 'Huan''Du''$1' AND desc = $1", []interface{}{"c'mon"},
			"SELECT * FROM a WHERE name = 'Huan''Du''$1' AND desc = E'c\\'mon'", nil,
		},
		{
			PostgreSQL,
			"SELECT $1", nil,
			"", ErrInterpolateMissingArgs,
		},
		{
			PostgreSQL,
			"SELECT $1", []interface{}{complex(1, 2)},
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			PostgreSQL,
			"SELECT $12345678901234567890", nil,
			"", errOutOfRange,
		},

		{
			SQLite,
			"SELECT * FROM a WHERE name = ? AND state IN (?, ?, ?, ?, ?)", []interface{}{"I'm fine", 42, int8(8), int16(-16), int32(32), int64(64)},
			"SELECT * FROM a WHERE name = 'I''m fine' AND state IN (42, 8, -16, 32, 64)", nil,
		},
		{
			SQLite,
			"SELECT * FROM `a?` WHERE name = \"?\" AND state IN (?, '?', ?, ?, ?, ?, ?)", []interface{}{"\r\n\b\t\x1a\x00\\\"'", uint(42), uint8(8), uint16(16), uint32(32), uint64(64), "useless"},
			"SELECT * FROM `a?` WHERE name = \"?\" AND state IN ('\r\n\b\t\x1a'||char(0)||'\\\"''', '?', 42, 8, 16, 32, 64)", nil,
		},
		{
			SQLite,
			"SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?", []interface{}{true, false, float32(1.234567), float64(9.87654321), []byte(nil), []byte("I'm bytes"), dt, time.Time{}, nil},
			"SELECT TRUE, FALSE, 1.234567, 9.87654321, NULL, X'49276D206279746573', '2019-04-24 12:23:34.123', '0000-00-00', NULL", nil,
		},
		{
			SQLite,
			"SELECT '''?', \"\"\"?\", `?`, '\\', \\?", []interface{}{SQLite.String()},
			"SELECT '''?', \"\"\"?\", `?`, '\\', \\'SQLite'", nil,
		},

		{
			SQLServer,
			"SELECT * FROM a WHERE name = @p1 AND state IN (@p3, @P2, @p4, @P6, @p5)", []interface{}{"I'm fine", 42, int8(8), int16(-16), int32(32), int64(64)},
			"SELECT * FROM a WHERE name = N'I''m fine' AND state IN (8, 42, -16, 64, 32)", nil,
		},
		{
			SQLServer,
			"SELECT * FROM \"a@p1\" WHERE name = '@p1' AND state IN (@p2, '@p1', @p1, @p3, @p4, @p5, @p6)", []interface{}{"\r\n\b\t\x1a\x00\\\"'", uint(42), uint8(8), uint16(16), uint32(32), uint64(64), "useless"},
			"SELECT * FROM \"a@p1\" WHERE name = '@p1' AND state IN (42, '@p1', N'\r\n\b\t\x1a\x00\\\"''', 8, 16, 32, 64)", nil,
		},
		{
			SQLServer,
			"SELECT @p1, @p2, @p3, @p4, @p5, @p6, @p7, @p8, @p9", []interface{}{true, false, float32(1.234567), float64(9.87654321), []byte(nil), []byte("I'm bytes"), dt, time.Time{}, nil},
			"SELECT 1, 0, 1.234567, 9.87654321, NULL, 0x49276D206279746573, '2019-04-24 12:23:34.123457 +08:00', '0001-01-01 00:00:00 Z', NULL", nil,
		},
		{
			SQLServer,
			"SELECT '''@p1', \"\"\"@p1\", '\\', \\@p1, @abc", []interface{}{SQLServer.String()},
			"SELECT '''@p1', \"\"\"@p1\", '\\', \\N'SQLServer', @abc", nil,
		},
		{
			SQLServer,
			"SELECT @p1", nil,
			"", ErrInterpolateMissingArgs,
		},
		{
			CQL,
			"SELECT * FROM a WHERE name = ? AND state IN (?, ?, ?, ?, ?)", []interface{}{"I'm fine", 42, int8(8), int16(-16), int32(32), int64(64)},
			"SELECT * FROM a WHERE name = 'I''m fine' AND state IN (42, 8, -16, 32, 64)", nil,
		},
		{
			CQL,
			"SELECT * FROM \"a?\" WHERE name = \"?\" AND state IN (?, '?', ?, ?, ?, ?, ?)", []interface{}{"\r\n\b\t\x1a\x00\\\"'", uint(42), uint8(8), uint16(16), uint32(32), uint64(64), "useless"},
			"SELECT * FROM \"a?\" WHERE name = \"?\" AND state IN ('\r\n\b\t\x1a\x00\\\"''', '?', 42, 8, 16, 32, 64)", nil,
		},
		{
			CQL,
			"SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?", []interface{}{true, false, float32(1.234567), float64(9.87654321), []byte(nil), []byte("I'm bytes"), dt, time.Time{}, nil},
			"SELECT TRUE, FALSE, 1.234567, 9.87654321, NULL, 0x49276D206279746573, '2019-04-24 12:23:34.123457+0800', '0000-00-00', NULL", nil,
		},
		{
			CQL,
			"SELECT '''?', \"\"\"?\", \"?\", '\\', \\?", []interface{}{CQL.String()},
			"SELECT '''?', \"\"\"?\", \"?\", '\\', \\'CQL'", nil,
		},
		{
			CQL,
			"SELECT ?", nil,
			"", ErrInterpolateMissingArgs,
		},
		{
			CQL,
			"SELECT ?", []interface{}{complex(1, 2)},
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			ClickHouse,
			"SELECT * FROM a WHERE name = ? AND state IN (?, ?, ?, ?, ?)", []interface{}{"I'm fine", 42, int8(8), int16(-16), int32(32), int64(64)},
			"SELECT * FROM a WHERE name = 'I\\'m fine' AND state IN (42, 8, -16, 32, 64)", nil,
		},
		{
			ClickHouse,
			"SELECT * FROM `a?` WHERE name = \"?\" AND state IN (?, '?', ?, ?, ?, ?, ?)", []interface{}{"\r\n\b\t\x1a\x00\\\"'", uint(42), uint8(8), uint16(16), uint32(32), uint64(64), "useless"},
			"SELECT * FROM `a?` WHERE name = \"?\" AND state IN ('\\r\\n\\b\\t\\x1a\\0\\\\\\\"\\'', '?', 42, 8, 16, 32, 64)", nil,
		},
		{
			ClickHouse,
			"SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?", []interface{}{true, false, float32(1.234567), 9.87654321, []byte(nil), []byte("I'm bytes"), dt, time.Time{}, nil},
			"SELECT TRUE, FALSE, 1.234567, 9.87654321, NULL, unhex('49276D206279746573'), '2019-04-24 12:23:34.123457', '0000-00-00', NULL", nil,
		},
		{
			ClickHouse,
			"SELECT '\\'?', \"\\\"?\", `\\`?`, \\?", []interface{}{MySQL},
			"SELECT '\\'?', \"\\\"?\", `\\`?`, \\'MySQL'", nil,
		},
		{
			ClickHouse,
			"SELECT ?", []interface{}{byteArr},
			"SELECT unhex('666F6F')", nil,
		},
		{
			ClickHouse,
			"SELECT ?", nil,
			"", ErrInterpolateMissingArgs,
		},
		{
			ClickHouse,
			"SELECT ?", []interface{}{complex(1, 2)},
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			ClickHouse,
			"SELECT ?", []interface{}{[]complex128{complex(1, 2)}},
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			ClickHouse,
			"SELECT ?", []interface{}{errorValuer(1)},
			"", ErrErrorValuer,
		},
		{
			Presto,
			"SELECT * FROM a WHERE name = ? AND state IN (?, ?, ?, ?, ?)", []interface{}{"I'm fine", 42, int8(8), int16(-16), int32(32), int64(64)},
			"SELECT * FROM a WHERE name = 'I''m fine' AND state IN (42, 8, -16, 32, 64)", nil,
		},
		{
			Presto,
			"SELECT * FROM \"a?\" WHERE name = \"?\" AND state IN (?, '?', ?, ?, ?, ?, ?)", []interface{}{"\r\n\b\t\x1a\x00\\\"'", uint(42), uint8(8), uint16(16), uint32(32), uint64(64), "useless"},
			"SELECT * FROM \"a?\" WHERE name = \"?\" AND state IN ('\r\n\b\t\x1a\x00\\\"''', '?', 42, 8, 16, 32, 64)", nil,
		},
		{
			Presto,
			"SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?", []interface{}{true, false, float32(1.234567), 9.87654321, []byte(nil), []byte("I'm bytes"), dt, time.Time{}, nil},
			"SELECT TRUE, FALSE, 1.234567, 9.87654321, NULL, from_hex('49276D206279746573'), '2019-04-24 12:23:34.123', '0000-00-00', NULL", nil,
		},
		{
			Presto,
			"SELECT '''?', \"\"\"?\", \"?\", '\\', \\?", []interface{}{MySQL.String()},
			"SELECT '''?', \"\"\"?\", \"?\", '\\', \\'MySQL'", nil,
		},
		{
			Presto,
			"SELECT ?", []interface{}{byteArr},
			"SELECT from_hex('666F6F')", nil,
		},
		{
			Presto,
			"SELECT ?", nil,
			"", ErrInterpolateMissingArgs,
		},
		{
			Presto,
			"SELECT ?", []interface{}{complex(1, 2)},
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			Presto,
			"SELECT ?", []interface{}{[]complex128{complex(1, 2)}},
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			Presto,
			"SELECT ?", []interface{}{errorValuer(1)},
			"", ErrErrorValuer,
		},

		{
			Oracle,
			"SELECT * FROM a WHERE name = :3 AND state IN (:2, :4, :1, :6, :5)", []interface{}{"I'm fine", 42, int8(8), int16(-16), int32(32), int64(64)},
			"SELECT * FROM a WHERE name = 8 AND state IN (42, -16, 'I''m fine', 64, 32)", nil,
		},
		{
			Oracle,
			"SELECT * FROM :abc::1:abc:1:1 WHERE name = \":1\" AND state IN (:2, ':1', :3, :6, :5, :4, :2) :3", []interface{}{"\r\n\b\t\x1a\x00\\\"'", uint(42), uint8(8), uint16(16), uint32(32), uint64(64), "useless"},
			"SELECT * FROM :abc::1:abc:1'\r\n\b\t\x1a\x00\\\"''' WHERE name = \":1\" AND state IN (42, ':1', 8, 64, 32, 16, 42) 8", nil,
		},
		{
			Oracle,
			"SELECT :1, :2, :3, :4, :5, :6, :7, :8, :9, :11, :a", []interface{}{true, false, float32(1.234567), float64(9.87654321), []byte(nil), []byte("I'm bytes"), dt, time.Time{}, nil, 10, 11, 12},
			"SELECT 1, 0, 1.234567, 9.87654321, NULL, hextoraw('49276D206279746573'), to_timestamp('2019-04-24 12:23:34.123457', 'YYYY-MM-DD HH24:MI:SS.FF'), to_timestamp('0001-01-01 00:00:00', 'YYYY-MM-DD HH24:MI:SS.FF'), NULL, 11, :a", nil,
		},
		{
			Oracle,
			"SELECT ''':1', \"\"\":1\", '\\', `:1`, \\:1a, ::1::, :a :b: :a : :1:b:1:1 :a: :", []interface{}{Oracle.String()},
			"SELECT ''':1', \"\"\":1\", '\\', `'Oracle'`, \\'Oracle'a, ::1::, :a :b: :a : :1:b:1'Oracle' :a: :", nil,
		},
		{
			Oracle,
			"SELECT * FROM a WHERE name = 'Huan''Du'':1' AND desc = :1", []interface{}{"c'mon"},
			"SELECT * FROM a WHERE name = 'Huan''Du'':1' AND desc = 'c''mon'", nil,
		},
		{
			Oracle,
			"SELECT :1", nil,
			"", ErrInterpolateMissingArgs,
		},
		{
			Oracle,
			"SELECT :1", []interface{}{complex(1, 2)},
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			Oracle,
			"SELECT :12345678901234567890", nil,
			"", errOutOfRange,
		},
		{
			Informix,
			"SELECT * FROM a WHERE name = ? AND state IN (?, ?, ?, ?, ?)", []interface{}{"I'm fine", 42, int8(8), int16(-16), int32(32), int64(64)},
			"SELECT * FROM a WHERE name = 'I''m fine' AND state IN (42, 8, -16, 32, 64)", nil,
		},
		{
			Informix,
			"SELECT * FROM \"a?\" WHERE name = \"?\" AND state IN (?, '?', ?, ?, ?, ?, ?)", []interface{}{"\r\n\b\t\x1a\x00\\\"'", uint(42), uint8(8), uint16(16), uint32(32), uint64(64), "useless"},
			"SELECT * FROM \"a?\" WHERE name = \"?\" AND state IN ('\r\n\b\t\x1a\x00\\\"''', '?', 42, 8, 16, 32, 64)", nil,
		},
		{
			Informix,
			"SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?", []interface{}{true, false, float32(1.234567), float64(9.87654321), []byte(nil), []byte("I'm bytes"), dt, time.Time{}, nil},
			// "SELECT TRUE, FALSE, 1.234567, 9.87654321, NULL, _binary'I\\'m bytes', '2019-04-24 12:23:34.123457', '0000-00-00', NULL", nil,
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			Informix,
			"SELECT '''?', \"\"\"?\", \"?\", '\\', \\?", []interface{}{Informix.String()},
			"SELECT '''?', \"\"\"?\", \"?\", '\\', \\'Informix'", nil,
		},
		{
			Informix,
			"SELECT ?", []interface{}{byteArr},
			// "SELECT _binary'foo'", nil,
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			Informix,
			"SELECT ?", nil,
			"", ErrInterpolateMissingArgs,
		},
		{
			Informix,
			"SELECT ?", []interface{}{complex(1, 2)},
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			Informix,
			"SELECT ?", []interface{}{[]complex128{complex(1, 2)}},
			"", ErrInterpolateUnsupportedArgs,
		},
		{
			Informix,
			"SELECT ?", []interface{}{errorValuer(1)},
			"", ErrErrorValuer,
		},
		{
			Doris,
			"SELECT ?", []interface{}{errorValuer(1)},
			"", ErrErrorValuer,
		},
	}

	for idx, c := range cases {
		t.Run(fmt.Sprintf("%s: %s", c.Flavor.String(), c.Query), func(t *testing.T) {
			a := assert.New(t)
			a.Use(&idx, &c)
			query, err := c.Flavor.Interpolate(c.SQL, c.Args)

			a.Equal(query, c.Query)
			a.Assert(errors.Is(err, c.Err) || strings.Contains(err.Error(), c.Err.Error()))
		})
	}
}

func TestMySQLInterpolateSafeBackslashStringOptIn(t *testing.T) {
	hardenedMySQL := MySQL.Derive(func(c *FlavorConfig) {
		c.String = SafeBackslashString
	})

	cases := []struct {
		name string
		arg  interface{}
		want string
	}{
		{
			name: "ASCII output is unchanged",
			arg:  "I'm fine",
			want: `SELECT 'I\'m fine'`,
		},
		{
			name: "UTF-8 apostrophe",
			arg:  "䀿' OR 1=1 -- ",
			want: `SELECT '䀿'' OR 1=1 -- '`,
		},
		{
			name: "UTF-8 backslash before apostrophe",
			// These bytes are valid UTF-8 and valid SJIS/CP932/GBK/GB18030.
			// Before SafeBackslashString, the inserted backslash completed the
			// multibyte character starting at 0x81 and the apostrophe escaped.
			arg:  "䀁\\' OR 1=1 -- ",
			want: `SELECT '䀁' '\\'' OR 1=1 -- '`,
		},
		{
			name: "UTF-8 and Big5 backslash before apostrophe",
			arg:  "䡡\\' OR 1=1 -- ",
			want: `SELECT '䡡' '\\'' OR 1=1 -- '`,
		},
		{
			name: "UTF-8 control byte",
			arg:  "䀿\nx",
			want: "SELECT '䀿' '\\nx'",
		},
		{
			name: "byte slice",
			arg:  []byte{0xe4, 0x80, 0x81, 0x5c, 0x27},
			want: `SELECT _binary'䀁' '\\'''`,
		},
		{
			name: "invalid UTF-8 bytes",
			arg:  string([]byte{0xe4, 0x80, 0x5c, 0x27}),
			want: "SELECT '\xe4\x80' '\\\\'''",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := hardenedMySQL.Interpolate("SELECT ?", []interface{}{tc.arg})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("Interpolate() = %q, want %q", got, tc.want)
			}
		})
	}

	// Default behavior remains byte-compatible with previous releases.
	payload := "䀁\\' OR 1=1 -- "
	got, err := MySQL.Interpolate("SELECT ?", []interface{}{payload})
	if err != nil {
		t.Fatal(err)
	}
	const wantLegacy = `SELECT '䀁\\\' OR 1=1 -- '`
	if got != wantLegacy {
		t.Fatalf("default Interpolate() = %q, want %q", got, wantLegacy)
	}

	hardenedDoris := Doris.Derive(func(c *FlavorConfig) {
		c.String = SafeBackslashString
	})
	got, err = hardenedDoris.Interpolate("SELECT ?", []interface{}{payload})
	if err != nil {
		t.Fatal(err)
	}
	const wantSafe = `SELECT '䀁' '\\'' OR 1=1 -- '`
	if got != wantSafe {
		t.Fatalf("hardened Doris Interpolate() = %q, want %q", got, wantSafe)
	}
}

func TestPostgreSQLInterpolateDollarQuoteTags(t *testing.T) {
	for _, tag := range []string{"", "tag", "_", "tag_name", "tag1", "_tag_1", "标签1"} {
		t.Run("tag="+tag, func(t *testing.T) {
			delimiter := "$" + tag + "$"
			quoted := delimiter + "literal $2" + delimiter
			query, err := PostgreSQL.Interpolate("SELECT "+quoted+", $1", []interface{}{42})
			if err != nil {
				t.Fatal(err)
			}
			if want := "SELECT " + quoted + ", 42"; query != want {
				t.Fatalf("unexpected query: got %q, want %q", query, want)
			}
		})
	}

	// $0$ is invalid SQL; this only checks that a digit cannot start a quote tag.
	query, err := PostgreSQL.Interpolate("SELECT $0$, $1", []interface{}{42})
	if err != nil {
		t.Fatal(err)
	}
	if want := "SELECT $0$, 42"; query != want {
		t.Fatalf("unexpected query: got %q, want %q", query, want)
	}
}

func TestPostgreSQLInterpolateDollarQuoteIdentifiers(t *testing.T) {
	for _, identifier := range []string{"foo$_bar$", "foo$bar$", "foo$$", "foo1$_bar$", "foo$2$_bar$", "标签$_bar$"} {
		t.Run(identifier, func(t *testing.T) {
			query, err := PostgreSQL.Interpolate("SELECT "+identifier+", $1", []interface{}{42})
			if err != nil {
				t.Fatal(err)
			}
			if want := "SELECT " + identifier + ", 42"; query != want {
				t.Fatalf("unexpected query: got %q, want %q", query, want)
			}
		})
	}
}

func TestANSIInterpolationEscapesQuotes(t *testing.T) {
	payload := "x'; DROP TABLE users; --"
	cases := []struct {
		flavor   Flavor
		sql      string
		expected string
	}{
		{SQLServer, "SELECT @p1", "SELECT N'x''; DROP TABLE users; --'"},
		{Oracle, "SELECT :1", "SELECT 'x''; DROP TABLE users; --'"},
		{Presto, "SELECT ?", "SELECT 'x''; DROP TABLE users; --'"},
		{Informix, "SELECT ?", "SELECT 'x''; DROP TABLE users; --'"},
	}

	for _, tc := range cases {
		t.Run(tc.flavor.String(), func(t *testing.T) {
			query, err := tc.flavor.Interpolate(tc.sql, []interface{}{payload})
			if err != nil {
				t.Fatal(err)
			}
			if query != tc.expected {
				t.Fatalf("unexpected query: %q", query)
			}
		})
	}
}

func TestInterpolateBackslashInStandardStrings(t *testing.T) {
	pattern := `a\_%`
	cases := []struct {
		flavor   Flavor
		sql      string
		args     []interface{}
		expected string
	}{
		// A backslash is an ordinary character in these dialects, so '\' is a
		// complete literal.
		{SQLite, `SELECT * FROM t WHERE name LIKE ? ESCAPE '\' AND id = ?`, []interface{}{pattern, 1}, `SELECT * FROM t WHERE name LIKE 'a\_%' ESCAPE '\' AND id = 1`},
		{SQLite, `SELECT '\', '?', ?`, []interface{}{1}, `SELECT '\', '?', 1`},
		{CQL, `SELECT '\', "\", ?`, []interface{}{1}, `SELECT '\', "\", 1`},
		{Presto, `SELECT * FROM t WHERE name LIKE ? ESCAPE '\' AND id = ?`, []interface{}{pattern, 1}, `SELECT * FROM t WHERE name LIKE 'a\_%' ESCAPE '\' AND id = 1`},
		{Informix, `SELECT * FROM t WHERE name LIKE ? ESCAPE '\' AND id = ?`, []interface{}{pattern, 1}, `SELECT * FROM t WHERE name LIKE 'a\_%' ESCAPE '\' AND id = 1`},
		{SQLServer, `SELECT * FROM t WHERE name LIKE @p1 ESCAPE '\' AND id = @p2`, []interface{}{pattern, 1}, `SELECT * FROM t WHERE name LIKE N'a\_%' ESCAPE '\' AND id = 1`},
		{Oracle, `SELECT * FROM t WHERE name LIKE :1 ESCAPE '\' AND id = :2`, []interface{}{pattern, 1}, `SELECT * FROM t WHERE name LIKE 'a\_%' ESCAPE '\' AND id = 1`},
		{PostgreSQL, `SELECT * FROM t WHERE name LIKE $1 ESCAPE '\' AND id = $2`, []interface{}{pattern, 1}, `SELECT * FROM t WHERE name LIKE E'a\\_%' ESCAPE '\' AND id = 1`},
		{PostgreSQL, `SELECT "a\", $1`, []interface{}{1}, `SELECT "a\", 1`},
		{PostgreSQL, `SELECT CASE WHEN TRUE THEN 'x' ELSE'\' END, $1`, []interface{}{1}, `SELECT CASE WHEN TRUE THEN 'x' ELSE'\' END, 1`},

		// A backslash still escapes a quote where the dialect says so.
		{MySQL, `SELECT '\'?', ?`, []interface{}{1}, `SELECT '\'?', 1`},
		{ClickHouse, `SELECT '\'?', ?`, []interface{}{1}, `SELECT '\'?', 1`},
		{Doris, `SELECT '\'?', ?`, []interface{}{1}, `SELECT '\'?', 1`},
		{PostgreSQL, `SELECT E'\'$1', e'\\', $1`, []interface{}{1}, `SELECT E'\'$1', e'\\', 1`},
	}

	for _, tc := range cases {
		t.Run(tc.flavor.String()+" "+tc.sql, func(t *testing.T) {
			query, err := tc.flavor.Interpolate(tc.sql, tc.args)
			if err != nil {
				t.Fatal(err)
			}
			if query != tc.expected {
				t.Fatalf("unexpected query: got %q, want %q", query, tc.expected)
			}
		})
	}
}

func TestTypedNilInterpolation(t *testing.T) {
	a := assert.New(t)

	// Test various typed nil pointers
	cases := []struct {
		name     string
		flavor   Flavor
		sql      string
		args     []interface{}
		expected string
	}{
		{
			name:     "string pointer nil",
			flavor:   MySQL,
			sql:      "SELECT ?",
			args:     []interface{}{(*string)(nil)},
			expected: "SELECT NULL",
		},
		{
			name:     "int pointer nil",
			flavor:   MySQL,
			sql:      "SELECT ?",
			args:     []interface{}{(*int)(nil)},
			expected: "SELECT NULL",
		},
		{
			name:     "float64 pointer nil",
			flavor:   MySQL,
			sql:      "SELECT ?",
			args:     []interface{}{(*float64)(nil)},
			expected: "SELECT NULL",
		},
		{
			name:     "time.Time pointer nil",
			flavor:   MySQL,
			sql:      "SELECT ?",
			args:     []interface{}{(*time.Time)(nil)},
			expected: "SELECT NULL",
		},
		{
			name:     "byte slice pointer nil",
			flavor:   MySQL,
			sql:      "SELECT ?",
			args:     []interface{}{(*[]byte)(nil)},
			expected: "SELECT NULL",
		},
		{
			name:     "PostgreSQL string pointer nil",
			flavor:   PostgreSQL,
			sql:      "SELECT $1",
			args:     []interface{}{(*string)(nil)},
			expected: "SELECT NULL",
		},
		{
			name:     "SQLite int pointer nil",
			flavor:   SQLite,
			sql:      "SELECT ?",
			args:     []interface{}{(*int)(nil)},
			expected: "SELECT NULL",
		},
		{
			name:     "Oracle float pointer nil",
			flavor:   Oracle,
			sql:      "SELECT :1",
			args:     []interface{}{(*float64)(nil)},
			expected: "SELECT NULL",
		},
		{
			name:     "mixed nil types",
			flavor:   MySQL,
			sql:      "SELECT ?, ?, ?, ?",
			args:     []interface{}{(*string)(nil), nil, (*int)(nil), (*[]byte)(nil)},
			expected: "SELECT NULL, NULL, NULL, NULL",
		},
		{
			name:     "interface pointer nil",
			flavor:   MySQL,
			sql:      "SELECT ?",
			args:     []interface{}{(*fmt.Stringer)(nil)},
			expected: "SELECT NULL",
		},
		{
			name:     "slice pointer nil",
			flavor:   MySQL,
			sql:      "SELECT ?",
			args:     []interface{}{(*[]int)(nil)},
			expected: "SELECT NULL",
		},
		{
			name:     "map pointer nil",
			flavor:   MySQL,
			sql:      "SELECT ?",
			args:     []interface{}{(*map[string]int)(nil)},
			expected: "SELECT NULL",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			query, err := tc.flavor.Interpolate(tc.sql, tc.args)
			a.NilError(err)
			a.Equal(tc.expected, query)
		})
	}
}

func TestInterpolateTimePointer(t *testing.T) {
	a := assert.New(t)
	tm := time.Date(2019, 4, 24, 12, 23, 34, 123456789, time.UTC)
	flavors := []Flavor{MySQL, PostgreSQL, SQLite, SQLServer, CQL, ClickHouse, Presto, Oracle, Informix, Doris}

	for _, flavor := range flavors {
		sql := "SELECT ?"

		switch flavor {
		case PostgreSQL:
			sql = "SELECT $1"
		case SQLServer:
			sql = "SELECT @p1"
		case Oracle:
			sql = "SELECT :1"
		}

		want, err := flavor.Interpolate(sql, []interface{}{tm})
		a.NilError(err)

		got, err := flavor.Interpolate(sql, []interface{}{&tm})
		a.NilError(err)
		a.Equal(got, want)
	}

	query, err := MySQL.Interpolate("SELECT ?", []interface{}{&tm})
	a.NilError(err)
	a.Equal(query, "SELECT '2019-04-24 12:23:34.123457'")
}

func TestInterpolatePointer(t *testing.T) {
	type named string

	str := "I'm fine"
	pstr := &str
	name := named("foo")
	num := -42
	unsigned := uint8(8)
	float := float32(1.234567)
	yes, no := true, false
	data := []byte("I'm bytes")
	var nilData []byte
	arr := [...]byte{'f', 'o', 'o'}
	tm := time.Date(2019, 4, 24, 12, 23, 34, 123456789, time.UTC)
	ptm := &tm
	dur := 3 * time.Second
	valuer := sql.NullString{String: "bar", Valid: true}
	var iface interface{} = "baz"
	var nilStr *string
	var nilIface interface{}

	cases := []struct {
		name    string
		pointer interface{}
		value   interface{}
	}{
		{"string", &str, str},
		{"pointer to pointer", &pstr, str},
		{"named type", &name, name},
		{"int", &num, num},
		{"uint8", &unsigned, unsigned},
		{"float32", &float, float},
		{"true", &yes, yes},
		{"false", &no, no},
		{"bytes", &data, data},
		{"nil bytes", &nilData, nil},
		{"byte array", &arr, arr},
		{"pointer to *time.Time", &ptm, tm},
		{"stringer", &dur, dur},
		{"valuer", &valuer, valuer},
		{"interface", &iface, iface},
		{"pointer to nil pointer", &nilStr, nil},
		{"pointer to nil interface", &nilIface, nil},
	}
	flavors := []Flavor{MySQL, PostgreSQL, SQLite, SQLServer, CQL, ClickHouse, Presto, Oracle, Informix, Doris}

	for _, tc := range cases {
		for _, flavor := range flavors {
			t.Run(tc.name+" "+flavor.String(), func(t *testing.T) {
				a := assert.New(t)
				want, wantErr := encodeValue(nil, tc.value, flavor.Trait())
				got, err := encodeValue(nil, tc.pointer, flavor.Trait())
				a.Equal(err, wantErr)
				a.Equal(string(got), string(want))
			})
		}
	}

	a := assert.New(t)
	query, err := MySQL.Interpolate("SELECT ?, ?, ?", []interface{}{&str, &num, &yes})
	a.NilError(err)
	a.Equal(query, "SELECT 'I\\'m fine', -42, TRUE")

	// A pointer method set is checked before the pointer is followed.
	query, err = MySQL.Interpolate("SELECT ?", []interface{}{big.NewInt(42)})
	a.NilError(err)
	a.Equal(query, "SELECT '42'")

	unsupported := complex(1, 2)
	_, err = MySQL.Interpolate("SELECT ?", []interface{}{&unsupported})
	a.Assert(errors.Is(err, ErrInterpolateUnsupportedArgs))
}

func TestInterpolateNilValuer(t *testing.T) {
	a := assert.New(t)

	// The Value method of these types has a value receiver.
	query, err := MySQL.Interpolate("SELECT ?, ?", []interface{}{(*sql.NullString)(nil), (*errorValuer)(nil)})
	a.NilError(err)
	a.Equal(query, "SELECT NULL, NULL")

	// A Value method with a pointer receiver can handle nil by itself.
	query, err = MySQL.Interpolate("SELECT ?, ?", []interface{}{(*nilSafeValuer)(nil), &nilSafeValuer{}})
	a.NilError(err)
	a.Equal(query, "SELECT 'nil receiver', 'value'")

	type row struct {
		ID   int             `db:"id"`
		Name *sql.NullString `db:"name"`
	}
	query, args := NewStruct(new(row)).InsertInto("t", row{ID: 1}).Build()
	query, err = MySQL.Interpolate(query, args)
	a.NilError(err)
	a.Equal(query, "INSERT INTO t (id, name) VALUES (1, NULL)")
}

func TestInterpolateMillisecondRound(t *testing.T) {
	half := time.Date(2019, 4, 24, 12, 23, 34, 123500000, time.UTC)
	carry := time.Date(2019, 4, 24, 12, 23, 34, 999500000, time.UTC)
	under := time.Date(2019, 4, 24, 12, 23, 34, 123456789, time.UTC)
	cases := []struct {
		flavor Flavor
		tm     time.Time
		want   string
	}{
		{SQLite, half, "SELECT '2019-04-24 12:23:34.124'"},
		{Presto, half, "SELECT '2019-04-24 12:23:34.124'"},
		{SQLite, carry, "SELECT '2019-04-24 12:23:35.000'"},
		{Presto, carry, "SELECT '2019-04-24 12:23:35.000'"},
		{SQLite, under, "SELECT '2019-04-24 12:23:34.123'"},
		{Presto, under, "SELECT '2019-04-24 12:23:34.123'"},
		{MySQL, half, "SELECT '2019-04-24 12:23:34.1235'"},
		{MySQL, carry, "SELECT '2019-04-24 12:23:34.9995'"},
	}
	for _, tc := range cases {
		got, err := tc.flavor.Interpolate("SELECT ?", []interface{}{tc.tm})
		if err != nil {
			t.Fatalf("%v %s: %s", tc.flavor, tc.tm, err)
		}
		if got != tc.want {
			t.Errorf("%v %s: got %s, want %s", tc.flavor, tc.tm, got, tc.want)
		}
	}
}

func TestInterpolatePostgreSQLTimeZoneOffset(t *testing.T) {
	// Zone abbreviations are ambiguous in PostgreSQL: it reads "IST" as
	// Israel (+02:00) and "CST" as US Central (-06:00), and rejects ones it
	// doesn't know such as "WIB". Times must carry a numeric offset instead.
	cases := []struct {
		tm   time.Time
		want string
	}{
		{time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC), "SELECT '2024-01-01 10:00:00+00:00'"},
		{time.Date(2024, 1, 1, 10, 0, 0, 0, time.FixedZone("IST", 5*60*60+30*60)), "SELECT '2024-01-01 10:00:00+05:30'"},
		{time.Date(2024, 1, 1, 10, 0, 0, 0, time.FixedZone("CST", 8*60*60)), "SELECT '2024-01-01 10:00:00+08:00'"},
		{time.Date(2024, 1, 1, 10, 0, 0, 0, time.FixedZone("WIB", 7*60*60)), "SELECT '2024-01-01 10:00:00+07:00'"},
		{time.Date(2024, 1, 1, 10, 0, 0, 0, time.FixedZone("CST", -6*60*60)), "SELECT '2024-01-01 10:00:00-06:00'"},
	}

	for _, tc := range cases {
		got, err := PostgreSQL.Interpolate("SELECT $1", []interface{}{tc.tm})
		if err != nil {
			t.Fatalf("%s: %s", tc.tm, err)
		}

		if got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.tm, got, tc.want)
		}
	}
}

func TestInterpolateZeroTime(t *testing.T) {
	a := assert.New(t)
	// The same instant is in year 0 in New York.
	west := time.Time{}.In(time.FixedZone("EST", -5*60*60))
	inherited := PostgreSQL.Derive(func(c *FlavorConfig) { c.Name = "inherited" })
	optOut := PostgreSQL.Derive(func(c *FlavorConfig) { c.ZeroTime = ZeroTimeZeroDate })
	optIn := MySQL.Derive(func(c *FlavorConfig) { c.ZeroTime = ZeroTimeYearOne })
	defaults := DefineFlavor(&FlavorConfig{Name: "ZeroTimeDefaults"})
	cases := []struct {
		flavor Flavor
		sql    string
		want   string
	}{
		{PostgreSQL, "SELECT $1", "SELECT '0001-01-01 00:00:00+00:00'"},
		{inherited, "SELECT $1", "SELECT '0001-01-01 00:00:00+00:00'"},
		{optOut, "SELECT $1", "SELECT '0000-00-00'"},
		{optIn, "SELECT ?", "SELECT '0001-01-01 00:00:00'"},
		{defaults, "SELECT ?", "SELECT '0000-00-00'"},
		{SQLServer, "SELECT @p1", "SELECT '0001-01-01 00:00:00 Z'"},
		{Oracle, "SELECT :1", "SELECT to_timestamp('0001-01-01 00:00:00', 'YYYY-MM-DD HH24:MI:SS.FF')"},
		{MySQL, "SELECT ?", "SELECT '0000-00-00'"},
		{Doris, "SELECT ?", "SELECT '0000-00-00'"},
	}

	for _, c := range cases {
		for _, v := range []interface{}{time.Time{}, &time.Time{}, west} {
			got, err := c.flavor.Interpolate(c.sql, []interface{}{v})
			a.NilError(err)
			a.Equal(got, c.want)
		}
	}
}

type (
	stringerBool   bool
	stringerInt    int8
	stringerUint   uint64
	stringerFloat  float64
	stringerString string
	stringerPtr    int
)

func (stringerBool) String() string   { return "text" }
func (stringerInt) String() string    { return "text" }
func (stringerUint) String() string   { return "text" }
func (stringerFloat) String() string  { return "text" }
func (stringerString) String() string { return "text" }
func (*stringerPtr) String() string   { return "text" }

func TestInterpolateStringer(t *testing.T) {
	a := assert.New(t)
	yes, i, u, f, s, p := stringerBool(true), stringerInt(-2), stringerUint(math.MaxUint64), stringerFloat(1.5), stringerString("it's"), stringerPtr(3)
	month := time.December
	args := []interface{}{time.December, &month, yes, &yes, i, &i, u, &u, f, &f, s, &s, p, &p, 3 * time.Second, net.IPv4(10, 0, 0, 1), big.NewInt(42), (*stringerInt)(nil)}
	query := "SELECT " + strings.Repeat("?, ", len(args)-1) + "?"
	values := "SELECT 12, 12, TRUE, TRUE, -2, -2, 18446744073709551615, 18446744073709551615, 1.5, 1.5, 'it''s', 'it''s', 3, 3, '3s', '10.0.0.1', '42', NULL"
	texts := "SELECT 'December', 'December', 'text', 'text', 'text', 'text', 'text', 'text', 'text', 'text', 'text', 'text', 3, 'text', '3s', '10.0.0.1', '42', NULL"
	optIn := Presto.Derive(func(c *FlavorConfig) { c.Stringer = StringerText })
	optOut := ClickHouse.Derive(func(c *FlavorConfig) { c.Stringer = StringerValue })
	cases := []struct {
		flavor Flavor
		want   string
	}{
		{SQLite, values},
		{Presto, values},
		{optIn, texts},
		{ClickHouse, texts},
		{optOut, strings.ReplaceAll(values, "''", "\\'")},
		{MySQL, strings.ReplaceAll(values, "''", "\\'")},
	}

	for _, c := range cases {
		got, err := c.flavor.Interpolate(query, args)
		a.NilError(err)
		a.Equal(got, c.want)
	}

	got, err := PostgreSQL.Interpolate("SELECT $1, $2", []interface{}{time.December, 3 * time.Second})
	a.NilError(err)
	a.Equal(got, "SELECT 12, E'3s'")
}

func TestInterpolateSkipsComments(t *testing.T) {
	cases := []struct {
		flavor   Flavor
		sql      string
		args     []interface{}
		expected string
	}{
		{MySQL, "SELECT * FROM t -- don't\nWHERE id = ?", []interface{}{1}, "SELECT * FROM t -- don't\nWHERE id = 1"},
		{MySQL, "SELECT * FROM t # don't\nWHERE id = ?", []interface{}{1}, "SELECT * FROM t # don't\nWHERE id = 1"},
		{Doris, "SELECT * FROM t # don't\nWHERE id = ?", []interface{}{1}, "SELECT * FROM t # don't\nWHERE id = 1"},
		{SQLite, "SELECT * FROM t -- don't\nWHERE id = ?", []interface{}{1}, "SELECT * FROM t -- don't\nWHERE id = 1"},
		{ClickHouse, "SELECT * FROM t /* don't */ WHERE id = ?", []interface{}{1}, "SELECT * FROM t /* don't */ WHERE id = 1"},
		{ClickHouse, "SELECT ? # don't ?\n, ?", []interface{}{1, 2}, "SELECT 1 # don't ?\n, 2"},
		{ClickHouse, "SELECT 1--?\n, ?", []interface{}{2}, "SELECT 1--?\n, 2"},
		{ClickHouse, "SELECT ? // don't ?\n, ?", []interface{}{1, 2}, "SELECT 1 // don't ?\n, 2"},
		{PostgreSQL, "SELECT * FROM t -- don't\nWHERE id = $1", []interface{}{1}, "SELECT * FROM t -- don't\nWHERE id = 1"},
		{SQLServer, "SELECT * FROM t /* don't */ WHERE id = @p1", []interface{}{1}, "SELECT * FROM t /* don't */ WHERE id = 1"},
		{Oracle, "SELECT * FROM t -- don't\nWHERE id = :1", []interface{}{1}, "SELECT * FROM t -- don't\nWHERE id = 1"},
		{CQL, "SELECT ? // don't ?\n, ?", []interface{}{1, 2}, "SELECT 1 // don't ?\n, 2"},
		{CQL, "SELECT ? -- don't ?\r, ?", []interface{}{1, 2}, "SELECT 1 -- don't ?\r, 2"},
		{Informix, "SELECT ? { don't ? }, ?", []interface{}{1, 2}, "SELECT 1 { don't ? }, 2"},

		{MySQL, "SELECT ? /* why? */, ? -- or?", []interface{}{1, 2}, "SELECT 1 /* why? */, 2 -- or?"},
		{SQLite, "SELECT ? /* why? */, ?", []interface{}{1, 2}, "SELECT 1 /* why? */, 2"},
		{PostgreSQL, "SELECT $1 /* $2 */, $2 -- $3", []interface{}{1, 2}, "SELECT 1 /* $2 */, 2 -- $3"},
		{SQLServer, "SELECT @p1 -- @p3\n, @p2", []interface{}{1, 2}, "SELECT 1 -- @p3\n, 2"},
		{Oracle, "SELECT :1 /* :3 */, :2", []interface{}{1, 2}, "SELECT 1 /* :3 */, 2"},
		{MySQL, "SELECT ? /* unterminated ?", []interface{}{1}, "SELECT 1 /* unterminated ?"},

		// Comment markers are ordinary text inside quotes.
		{MySQL, "SELECT '--?' AS a, '/*?' AS b, ?", []interface{}{1}, "SELECT '--?' AS a, '/*?' AS b, 1"},
		{MySQL, "SELECT ? -- it's ?\n, ?", []interface{}{1, 2}, "SELECT 1 -- it's ?\n, 2"},

		// MySQL and Doris execute the content of /*! ... */; it is not a comment.
		{MySQL, "SELECT /*!40101 ? */, ?", []interface{}{1, 2}, "SELECT /*!40101 1 */, 2"},
		{MySQL, "SELECT /*+ ? */ ?", []interface{}{1}, "SELECT /*+ ? */ 1"},

		// MySQL requires whitespace/control after --; PostgreSQL and ClickHouse do not.
		{MySQL, "SELECT 1--?", []interface{}{1}, "SELECT 1--1"},
		{PostgreSQL, "SELECT 1--?", []interface{}{1}, "SELECT 1--?"},
		{ClickHouse, "SELECT 1--?", []interface{}{1}, "SELECT 1--?"},

		// # has different rules between MySQL/Doris and ClickHouse.
		{PostgreSQL, "SELECT 5 # $1, 4 / $2, '--', $3", []interface{}{1, 2, 3}, "SELECT 5 # 1, 4 / 2, '--', 3"},
		{SQLite, "SELECT '#', ? # ?", []interface{}{1, 2}, "SELECT '#', 1 # 2"},

		// PostgreSQL, SQL Server and ClickHouse support nested block comments.
		{PostgreSQL, "SELECT $1 /* outer /* inner $2 */ still $3 */ , $4", []interface{}{1, 2, 3, 4}, "SELECT 1 /* outer /* inner $2 */ still $3 */ , 4"},
		{SQLServer, "SELECT @p1 /* outer /* inner @p2 */ still @p3 */ , @p4", []interface{}{1, 2, 3, 4}, "SELECT 1 /* outer /* inner @p2 */ still @p3 */ , 4"},
		{ClickHouse, "SELECT ? /* outer /* inner ? */ still ? */ , ?", []interface{}{1, 2}, "SELECT 1 /* outer /* inner ? */ still ? */ , 2"},

		// Other opaque regions must suppress placeholders too.
		{PostgreSQL, "SELECT $tag$-- $1 /*?*/$tag$, $2", []interface{}{1, 2}, "SELECT $tag$-- $1 /*?*/$tag$, 2"},
		{Oracle, "SELECT q'[:1 -- ?]', :2", []interface{}{1, 2}, "SELECT q'[:1 -- ?]', 2"},
		{Oracle, "SELECT q'§:1§', :2", []interface{}{1, 2}, "SELECT q'§:1§', 2"},
		{Oracle, "SELECT q'", nil, "SELECT q'"},
		{Oracle, "SELECT q'[", nil, "SELECT q'["},
		{SQLServer, "SELECT [a@p1], @p2", []interface{}{1, 2}, "SELECT [a@p1], 2"},
		{SQLite, "SELECT [a?], ?", []interface{}{1}, "SELECT [a?], 1"},
		{SQLite, "SELECT [owner's name], [a--b], [c/*d], ?", []interface{}{1}, "SELECT [owner's name], [a--b], [c/*d], 1"},
		{Presto, "SELECT ARRAY[?, ?][?]", []interface{}{1, 2, 1}, "SELECT ARRAY[1, 2][1]"},
		{CQL, "SELECT $$a?$$, ?", []interface{}{1}, "SELECT $$a?$$, 1"},
		{CQL, "SELECT $$O'Reilly?$$, ?", []interface{}{1}, "SELECT $$O'Reilly?$$, 1"},
	}

	for _, tc := range cases {
		t.Run(tc.flavor.String()+" "+tc.sql, func(t *testing.T) {
			query, err := tc.flavor.Interpolate(tc.sql, tc.args)
			if err != nil {
				t.Fatal(err)
			}

			if query != tc.expected {
				t.Fatalf("unexpected query: got %q, want %q", query, tc.expected)
			}
		})
	}
}

func TestInterpolateExecutableCommentMissingArgs(t *testing.T) {
	_, err := MySQL.Interpolate("SELECT /*! ? */, ?", []interface{}{1})
	if !errors.Is(err, ErrInterpolateMissingArgs) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestInterpolatorWithCustomConfig(t *testing.T) {
	a := assert.New(t)

	// MySQL does not use bracket identifiers by default. Enable them in a
	// custom config for SQL that uses SQL Server style brackets.
	in := NewInterpolator(&InterpolateConfig{
		Placeholder:  InterpolateQuestionMark,
		BracketIdent: true,
	})

	query, err := in.Interpolate("SELECT [a?], ?", []interface{}{1}, MySQL)
	a.NilError(err)
	a.Equal("SELECT [a?], 1", query)

	// The same dialect can be reused with a different flavor for value encoding.
	query, err = in.Interpolate("SELECT [a?], ?", []interface{}{"x"}, SQLite)
	a.NilError(err)
	a.Equal("SELECT [a?], 'x'", query)

	// With the default MySQL dialect the same ? is treated as a placeholder.
	query, err = MySQL.Interpolate("SELECT [a?], ?", []interface{}{1, 2})
	a.NilError(err)
	a.Equal("SELECT [a1], 2", query)
}

func TestFlavorInterpolatorsUsePresets(t *testing.T) {
	a := assert.New(t)
	flavors := []Flavor{MySQL, PostgreSQL, SQLite, SQLServer, CQL, ClickHouse, Presto, Oracle, Informix, Doris}

	for _, flavor := range flavors {
		sql := "SELECT ?"

		switch flavor {
		case PostgreSQL:
			sql = "SELECT $1"
		case SQLServer:
			sql = "SELECT @p1"
		case Oracle:
			sql = "SELECT :1"
		}

		a.Assert(flavor < maxFlavor)
		trait := flavor.Trait()
		in := trait.interpolator()
		a.Assert(in != nil)

		want, err := flavor.Interpolate(sql, []interface{}{1})
		a.NilError(err)

		got, err := in.Interpolate(sql, []interface{}{1}, flavor)
		a.NilError(err)
		a.Equal(got, want)
	}
}

func TestInterpolateUnsupportedFlavor(t *testing.T) {
	for _, flavor := range []Flavor{invalidFlavor, Flavor(-1), Flavor(1000)} {
		_, err := flavor.Interpolate("SELECT ?", []interface{}{1})
		if !errors.Is(err, ErrInterpolateNotImplemented) {
			t.Fatalf("flavor %d: unexpected error: %v", flavor, err)
		}
	}
}

func TestFlavorInterpolateWithNilInterpolator(t *testing.T) {
	trait := &flavorTraits[MySQL]
	saved := trait.interpolate
	trait.interpolate = nil
	defer func() { trait.interpolate = saved }()

	_, err := MySQL.Interpolate("SELECT ?", []interface{}{1})
	if !errors.Is(err, ErrInterpolateNotImplemented) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestInterpolatorWithoutPlaceholder(t *testing.T) {
	for _, config := range []*InterpolateConfig{nil, &InterpolateConfig{}} {
		_, err := NewInterpolator(config).Interpolate("SELECT 1", nil, MySQL)
		if !errors.Is(err, ErrInterpolateNotImplemented) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
}

func TestInterpolatorConcurrentUse(t *testing.T) {
	a := assert.New(t)
	in := NewInterpolator(&InterpolateConfig{
		Placeholder:  InterpolateQuestionMark,
		BracketIdent: true,
	})

	const goroutines = 16
	errs := make(chan error, goroutines)
	var wg sync.WaitGroup

	for i := 0; i < goroutines; i++ {
		wg.Add(1)

		go func(n int) {
			defer wg.Done()

			got, err := in.Interpolate("SELECT [a?], ?", []interface{}{n}, MySQL)
			if err != nil {
				errs <- err
				return
			}

			want := fmt.Sprintf("SELECT [a?], %d", n)
			if got != want {
				errs <- fmt.Errorf("unexpected query: got %q, want %q", got, want)
			}
		}(i)
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		a.NilError(err)
	}
}

func TestInterpolationPresetDialectDifferences(t *testing.T) {
	cases := []struct {
		name   string
		flavor Flavor
		sql    string
		args   []interface{}
		want   string
	}{
		// CQL supports only untagged $$ strings, so $tag$ content is code.
		{"cql tagged dollar quote is code", CQL, "SELECT $tag$a?$tag$, ?", []interface{}{1, 2}, "SELECT $tag$a1$tag$, 2"},
		// PostgreSQL supports tagged dollar quotes, so their content is opaque.
		{"pg tagged dollar quote is opaque", PostgreSQL, "SELECT $tag$a$1$tag$, $2", []interface{}{1, 2}, "SELECT $tag$a$1$tag$, 2"},
		// Backticks are not identifiers in CQL, Presto or Informix.
		{"cql backtick is code", CQL, "SELECT `a?`, ?", []interface{}{1, 2}, "SELECT `a1`, 2"},
		{"presto backtick is code", Presto, "SELECT `a?`, ?", []interface{}{1, 2}, "SELECT `a1`, 2"},
		{"informix backtick is code", Informix, "SELECT `a?`, ?", []interface{}{1, 2}, "SELECT `a1`, 2"},
		// MySQL, Doris, ClickHouse and SQLite do use backtick identifiers.
		{"mysql backtick is identifier", MySQL, "SELECT `a?`, ?", []interface{}{1}, "SELECT `a?`, 1"},
		{"sqlite backtick is identifier", SQLite, "SELECT `a?`, ?", []interface{}{1}, "SELECT `a?`, 1"},
		// SQLite bracket identifiers end at the first "]".
		{"sqlite bracket single close", SQLite, "SELECT [a]]b?], ?", []interface{}{1, 2}, "SELECT [a]]b1], 2"},
		// SQL Server treats "]]" as an escaped "]" inside bracket identifiers.
		{"sqlserver bracket double close", SQLServer, "SELECT [a]]b@p1], @p2", []interface{}{1, 2}, "SELECT [a]]b@p1], 2"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := assert.New(t)
			got, err := tc.flavor.Interpolate(tc.sql, tc.args)
			a.NilError(err)
			a.Equal(got, tc.want)
		})
	}
}

func TestCQLStringValuesUseStandardEscapes(t *testing.T) {
	a := assert.New(t)

	// CQL has no backslash escape syntax: single quotes are doubled and every
	// other byte is kept verbatim, including backslashes and control bytes.
	query, err := CQL.Interpolate("SELECT ?", []interface{}{"a\\b\nc\"d'e\x00\x1a"})
	a.NilError(err)
	a.Equal(query, "SELECT 'a\\b\nc\"d''e\x00\x1a'")

	// A trailing backslash must not be doubled either.
	query, err = CQL.Interpolate("SELECT ?", []interface{}{`C:\path\`})
	a.NilError(err)
	a.Equal(query, `SELECT 'C:\path\'`)
}

func TestCQLInterpolationPreservesQuotedIdentifiers(t *testing.T) {
	a := assert.New(t)

	// Double quotes delimit CQL identifiers. A placeholder inside one must
	// stay untouched while real placeholders are still interpolated.
	query, err := CQL.Interpolate(`SELECT * FROM "t?able" WHERE "c?l" = ?`, []interface{}{1})
	a.NilError(err)
	a.Equal(query, `SELECT * FROM "t?able" WHERE "c?l" = 1`)

	// Identifiers produced by Quote work the same way, including doubled
	// double quotes and a question mark inside the identifier.
	name := CQL.Quote(`a"?b`)
	query, err = CQL.Interpolate("SELECT * FROM "+name+" WHERE id = ?", []interface{}{2})
	a.NilError(err)
	a.Equal(query, `SELECT * FROM "a""?b" WHERE id = 2`)
}

func TestCtrlZEscapeByFlavor(t *testing.T) {
	cases := []struct {
		flavor Flavor
		sql    string
		want   string
	}{
		{MySQL, "SELECT ?", `SELECT '\Z'`},
		{Doris, "SELECT ?", `SELECT '\Z'`},
		{PostgreSQL, "SELECT $1", `SELECT E'\x1a'`},
		{ClickHouse, "SELECT ?", `SELECT '\x1a'`},
		{SQLite, "SELECT ?", "SELECT '\x1a'"},
	}

	for _, tc := range cases {
		t.Run(tc.flavor.String(), func(t *testing.T) {
			a := assert.New(t)
			got, err := tc.flavor.Interpolate(tc.sql, []interface{}{"\x1a"})
			a.NilError(err)
			a.Equal(got, tc.want)
		})
	}
}

func TestInterpolatorLexerConfigFields(t *testing.T) {
	a := assert.New(t)

	// A custom config can opt into tagged dollar quotes.
	in := NewInterpolator(&InterpolateConfig{
		Placeholder:    InterpolateQuestionMark,
		DollarQuote:    true,
		DollarQuoteTag: true,
	})
	got, err := in.Interpolate("SELECT $tag$a?$tag$, ?", []interface{}{1}, MySQL)
	a.NilError(err)
	a.Equal(got, "SELECT $tag$a?$tag$, 1")

	// A custom config can opt into SQL Server style bracket double-close.
	in = NewInterpolator(&InterpolateConfig{
		Placeholder:             InterpolateQuestionMark,
		BracketIdent:            true,
		BracketIdentDoubleClose: true,
	})
	got, err = in.Interpolate("SELECT [a]]b?], ?", []interface{}{1}, MySQL)
	a.NilError(err)
	a.Equal(got, "SELECT [a]]b?], 1")

	// A custom config can opt into backtick identifiers for any flavor.
	in = NewInterpolator(&InterpolateConfig{
		Placeholder:   InterpolateQuestionMark,
		BacktickIdent: true,
	})
	got, err = in.Interpolate("SELECT `a?`, ?", []interface{}{1}, CQL)
	a.NilError(err)
	a.Equal(got, "SELECT `a?`, 1")
}

type negativeValuer int

func (v negativeValuer) Value() (driver.Value, error) {
	return int64(v), nil
}

// GHSA-2764-hvvv-v58f: a negative value interpolated right after "-" must not
// form a "--" line comment, which would comment out the rest of the query line.
func TestInterpolateNegativeValueAfterDash(t *testing.T) {
	a := assert.New(t)

	flavors := []struct {
		flavor Flavor
		first  string
		second string
	}{
		{MySQL, "?", "?"},
		{PostgreSQL, "$1", "$2"},
		{SQLite, "?", "?"},
		{SQLServer, "@p1", "@p2"},
		{CQL, "?", "?"},
		{ClickHouse, "?", "?"},
		{Presto, "?", "?"},
		{Oracle, ":1", ":2"},
		{Informix, "?", "?"},
		{Doris, "?", "?"},
	}

	negativeArgs := []interface{}{-1, int8(-1), int16(-1), int32(-1), int64(-1), float32(-1.5), -1.5, negativeValuer(-1)}

	for _, tc := range flavors {
		query := "SELECT name FROM notes WHERE score > 5-" + tc.first + " AND owner = " + tc.second

		for _, arg := range negativeArgs {
			got, err := tc.flavor.Interpolate(query, []interface{}{arg, "me"})
			a.NilError(err)

			if strings.Contains(got, "5--") ||
				!strings.HasPrefix(got, "SELECT name FROM notes WHERE score > 5- -") ||
				!strings.Contains(got, " AND owner = ") {
				t.Fatalf("flavor %v arg %#v: unsafe interpolation %q", tc.flavor, arg, got)
			}
		}

		// Non-negative values and values preceded by a space are unchanged.
		got, err := tc.flavor.Interpolate(query, []interface{}{1, "me"})
		a.NilError(err)

		if !strings.HasPrefix(got, "SELECT name FROM notes WHERE score > 5-1") ||
			!strings.Contains(got, " AND owner = ") {
			t.Fatalf("flavor %v: positive value changed to %q", tc.flavor, got)
		}

		spaced := "SELECT name FROM notes WHERE score > 5 - " + tc.first + " AND owner = " + tc.second
		got, err = tc.flavor.Interpolate(spaced, []interface{}{-1, "me"})
		a.NilError(err)

		if !strings.Contains(got, "5 - -1") || !strings.Contains(got, " AND owner = ") {
			t.Fatalf("flavor %v: spaced dash changed to %q", tc.flavor, got)
		}
	}

	// Exact PoC output from the advisory.
	got, err := SQLite.Interpolate(
		"SELECT name FROM notes WHERE score > 5-? AND owner = ?",
		[]interface{}{-1, "me"},
	)
	a.NilError(err)
	a.Equal(got, "SELECT name FROM notes WHERE score > 5- -1 AND owner = 'me'")

	// Multiple adjacent placeholders after "-".
	got, err = SQLite.Interpolate("SELECT 5-?-?", []interface{}{-1, -2})
	a.NilError(err)
	a.Equal(got, "SELECT 5- -1- -2")

	// Numbered placeholders used out of order.
	got, err = PostgreSQL.Interpolate("SELECT 5-$2 AND 1-$1", []interface{}{-1, -2})
	a.NilError(err)
	a.Equal(got, "SELECT 5- -2 AND 1- -1")

	// Custom interpolators share the same protection.
	in := NewInterpolator(&InterpolateConfig{Placeholder: InterpolateQuestionMark})
	got, err = in.Interpolate("SELECT 5-?", []interface{}{-1}, SQLite)
	a.NilError(err)
	a.Equal(got, "SELECT 5- -1")
}

// TestInterpolateJSONRawMessage verifies that json.RawMessage is written as a string.
// JSON columns reject binary literals, e.g. _binary'{}' in MySQL and '\x7b7d'::bytea in PostgreSQL.
func TestInterpolateJSONRawMessage(t *testing.T) {
	a := assert.New(t)
	raw := json.RawMessage(`{"name":"it's"}`)
	cases := map[Flavor]string{
		MySQL:      `'{\"name\":\"it\'s\"}'`,
		PostgreSQL: `E'{\"name\":\"it\'s\"}'`,
		SQLite:     `'{"name":"it''s"}'`,
		SQLServer:  `N'{"name":"it''s"}'`,
		CQL:        `'{"name":"it''s"}'`,
		ClickHouse: `'{\"name\":\"it\'s\"}'`,
		Presto:     `'{"name":"it''s"}'`,
		Oracle:     `'{"name":"it''s"}'`,
		Informix:   `'{"name":"it''s"}'`,
		Doris:      `'{\"name\":\"it\'s\"}'`,
	}

	for flavor, expected := range cases {
		ib := flavor.NewInsertBuilder().InsertInto("docs").Cols("a", "b", "c", "d")
		ib.Values(raw, &raw, json.RawMessage(nil), (*json.RawMessage)(nil))
		actual, err := flavor.Interpolate(ib.Build())
		a.NilError(err)
		a.Equal(actual, "INSERT INTO docs (a, b, c, d) VALUES ("+expected+", "+expected+", NULL, NULL)")
	}
}

// TestInterpolateNegativeValueTokenBoundary verifies that a negative value is
// never absorbed into a preceding operator or comment marker, nor into a
// following "::" cast. The protection applies uniformly to all flavors,
// placeholder styles and custom flavors.
func TestInterpolateNegativeValueTokenBoundary(t *testing.T) {
	a := assert.New(t)
	flavors := []struct {
		flavor Flavor
		first  string
		second string
	}{
		{MySQL, "?", "?"},
		{PostgreSQL, "$1", "$2"},
		{SQLite, "?", "?"},
		{SQLServer, "@p1", "@p2"},
		{CQL, "?", "?"},
		{ClickHouse, "?", "?"},
		{Presto, "?", "?"},
		{Oracle, ":1", ":2"},
		{Informix, "?", "?"},
		{Doris, "?", "?"},
	}

	// Any operator ending in "-" or containing a character that lets it end
	// with "-" must not absorb the "-" of a negative value.
	absorbing := []string{"-", "%", "&", "|", "#", "~", "!", "@", "^", "`", "%-", "@>", "!=", "->-"}
	// Operators that cannot end with "-", plus token boundaries, stay intact.
	nonAbsorbing := []string{"+", "*", "/", "<", ">", "=", ">=", "->", "(", " "}

	negativeArgs := []interface{}{-1, int16(math.MinInt16), -1.5, negativeValuer(-1)}

	for _, tc := range flavors {
		strLit, err := tc.flavor.Interpolate("SELECT "+strings.Replace(tc.second, "2", "1", 1), []interface{}{"me"})
		a.NilError(err)
		strLit = strings.TrimPrefix(strLit, "SELECT ")

		for _, op := range absorbing {
			// "#" starts a line comment and "`" quotes an identifier in some
			// flavors, so the placeholder would never be tokenized there.
			if op == "#" && tc.flavor.Trait().config.Interpolate.HashComment ||
				op == "`" && tc.flavor.Trait().config.Interpolate.BacktickIdent {
				continue
			}

			query := "SELECT " + op + tc.first + " AND owner = " + tc.second

			for _, arg := range negativeArgs {
				got, err := tc.flavor.Interpolate(query, []interface{}{arg, "me"})
				a.NilError(err)
				if !strings.Contains(got, op+" -") || !strings.Contains(got, " AND owner = ") || strings.Contains(got, op+"--") {
					t.Fatalf("flavor %v op %q arg %#v: unsafe interpolation %q", tc.flavor, op, arg, got)
				}
			}

			// Non-negative values and quoted strings are unaffected.
			got, err := tc.flavor.Interpolate(query, []interface{}{1, "me"})
			a.NilError(err)
			a.Equal(got, "SELECT "+op+"1 AND owner = "+strLit)

			got, err = tc.flavor.Interpolate(query, []interface{}{"-1", "me"})
			a.NilError(err)
			a.Assert(strings.Contains(got, " AND owner = "+strLit))
		}

		for _, op := range nonAbsorbing {
			got, err := tc.flavor.Interpolate("SELECT "+op+tc.first+" AND owner = "+tc.second, []interface{}{-1, "me"})
			a.NilError(err)
			a.Equal(got, "SELECT "+op+"-1 AND owner = "+strLit)
		}
	}

	// "::" binds tighter than unary minus, so negative values need parentheses.
	castCases := []struct {
		query string
		arg   interface{}
		want  string
	}{
		{"SELECT $1::smallint", int16(math.MinInt16), "SELECT (-32768)::smallint"},
		{"SELECT $1::bigint", int64(math.MinInt64), "SELECT (-9223372036854775808)::bigint"},
		{"SELECT $1::text", -1.5, "SELECT (-1.5)::text"},
		{"SELECT $1::text", negativeValuer(-1), "SELECT (-1)::text"},
		{"SELECT $1 \n\t::text", -1, "SELECT (-1) \n\t::text"},
		{"SELECT 5-$1::int", -1, "SELECT 5-(-1)::int"},
		{"SELECT id%$1::int", -1, "SELECT id%(-1)::int"},
		{"SELECT $1::float8", math.Copysign(0, -1), "SELECT -0::float8"}, // "(-0)" would lose the sign
		{"SELECT $1::int", 1, "SELECT 1::int"},
		{"SELECT $1::text", "-1", "SELECT E'-1'::text"},
	}

	for _, cc := range castCases {
		got, err := PostgreSQL.Interpolate(cc.query, []interface{}{cc.arg})
		a.NilError(err)
		a.Equal(got, cc.want)
	}

	// The protection must not depend on FlavorConfig.Float being PostgresFloat.
	custom := PostgreSQL.Derive(func(c *FlavorConfig) {
		c.Float = StandardFloat
	})

	got, err := custom.Interpolate("SELECT id%$1::smallint", []interface{}{int16(math.MinInt16)})
	a.NilError(err)
	a.Equal(got, "SELECT id%(-32768)::smallint")

	got, err = custom.Interpolate("SELECT id%$1", []interface{}{-1})
	a.NilError(err)
	a.Equal(got, "SELECT id% -1")
}

func TestEndsWithOperatorAbsorbingDash(t *testing.T) {
	a := assert.New(t)
	a.Assert(endsWithOperatorAbsorbingDash([]byte("-")))
	a.Assert(endsWithOperatorAbsorbingDash([]byte("5-")))
	a.Assert(endsWithOperatorAbsorbingDash([]byte("%")))
	a.Assert(endsWithOperatorAbsorbingDash([]byte("@>")))
	a.Assert(endsWithOperatorAbsorbingDash([]byte("!=-")))
	a.Assert(!endsWithOperatorAbsorbingDash([]byte(">=")))
	a.Assert(!endsWithOperatorAbsorbingDash([]byte("->")))
	a.Assert(!endsWithOperatorAbsorbingDash([]byte("+*<>=/")))
	a.Assert(!endsWithOperatorAbsorbingDash([]byte(" ")))
}

// TestInterpolateNamedArg verifies that sql.NamedArg values are unwrapped before
// encoding, matching database/sql's behavior where the name is ignored when
// converting an argument to a driver value.
func TestInterpolateNamedArg(t *testing.T) {
	a := assert.New(t)
	flavors := []struct {
		flavor Flavor
		query  string
		want   string
	}{
		{MySQL, "SELECT ?, ?, ?", "SELECT 3, 'alice', NULL"},
		{PostgreSQL, "SELECT $1, $2, $3", "SELECT 3, E'alice', NULL"},
		{SQLite, "SELECT ?, ?, ?", "SELECT 3, 'alice', NULL"},
		{SQLServer, "SELECT @p1, @p2, @p3", "SELECT 3, N'alice', NULL"},
		{CQL, "SELECT ?, ?, ?", "SELECT 3, 'alice', NULL"},
		{ClickHouse, "SELECT ?, ?, ?", "SELECT 3, 'alice', NULL"},
		{Presto, "SELECT ?, ?, ?", "SELECT 3, 'alice', NULL"},
		{Oracle, "SELECT :1, :2, :3", "SELECT 3, 'alice', NULL"},
		{Informix, "SELECT ?, ?, ?", "SELECT 3, 'alice', NULL"},
		{Doris, "SELECT ?, ?, ?", "SELECT 3, 'alice', NULL"},
	}

	args := []interface{}{sql.Named("", 3), sql.Named("owner", "alice"), sql.Named("missing", nil)}

	for _, tc := range flavors {
		got, err := tc.flavor.Interpolate(tc.query, args)
		a.NilError(err)
		a.Equal(got, tc.want)
	}

	// Named args respect the same value encoding and token-boundary rules as
	// plain values, including negative numbers next to operators.
	got, err := PostgreSQL.Interpolate("SELECT id%$1", []interface{}{sql.Named("", -1)})
	a.NilError(err)
	a.Equal(got, "SELECT id% -1")

	got, err = PostgreSQL.Interpolate("SELECT $1::smallint", []interface{}{sql.Named("n", int16(math.MinInt16))})
	a.NilError(err)
	a.Equal(got, "SELECT (-32768)::smallint")

	// Pointers to NamedArg are dereferenced like other pointer values.
	named := sql.Named("", "it's")
	got, err = MySQL.Interpolate("SELECT ?", []interface{}{&named, (*sql.NamedArg)(nil)})
	a.NilError(err)
	a.Equal(got, "SELECT 'it\\'s'")

	// End-to-end: values returned by BuildWithFlavor can be interpolated.
	b := Build("SELECT $?, $?, $? FROM t WHERE x = $?", 1, sql.Named("", -2), sql.Named("owner", "alice"), sql.Named("", 4))
	query, values := b.BuildWithFlavor(PostgreSQL)
	got, err = PostgreSQL.Interpolate(query, values)
	a.NilError(err)
	a.Equal(got, "SELECT 1, -2, @owner FROM t WHERE x = 4")

	query, values = b.BuildWithFlavor(MySQL)
	got, err = MySQL.Interpolate(query, values)
	a.NilError(err)
	a.Equal(got, "SELECT 1, -2, @owner FROM t WHERE x = 4")
}
