// Copyright 2018 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"errors"
	"fmt"
	"testing"

	"github.com/huandu/go-assert"
)

func TestFlavor(t *testing.T) {
	a := assert.New(t)
	cases := map[Flavor]string{
		0:          "<invalid>",
		MySQL:      "MySQL",
		PostgreSQL: "PostgreSQL",
		SQLite:     "SQLite",
		SQLServer:  "SQLServer",
		CQL:        "CQL",
		ClickHouse: "ClickHouse",
		Oracle:     "Oracle",
		Informix:   "Informix",
		Doris:      "Doris",
	}

	for f, expected := range cases {
		actual := f.String()
		a.Equal(actual, expected)
	}
}

func TestFlavorQuoteEscapesDelimiters(t *testing.T) {
	cases := []struct {
		flavor Flavor
		input  string
		want   string
	}{
		{MySQL, "name` DESC", "`name`` DESC`"},
		{ClickHouse, "name` DESC", "`name`` DESC`"},
		{Doris, "name` DESC", "`name`` DESC`"},
		{PostgreSQL, `name" DESC`, `"name"" DESC"`},
		{SQLServer, `name" DESC`, `"name"" DESC"`},
		{SQLite, `name" DESC`, `"name"" DESC"`},
		{Presto, `name" DESC`, `"name"" DESC"`},
		{Oracle, `name" DESC`, `"name"" DESC"`},
		{Informix, `name" DESC`, `"name"" DESC"`},
		{CQL, `name" DESC`, `"name"" DESC"`},
	}

	for _, tc := range cases {
		t.Run(tc.flavor.String(), func(t *testing.T) {
			if got := tc.flavor.Quote(tc.input); got != tc.want {
				t.Fatalf("Quote(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestFlavorQuoteClickHouseEscapesBackslashes(t *testing.T) {
	// ClickHouse string-literal escaping also applies inside backtick-quoted
	// identifiers. Doubling the backslash first keeps a backtick from being
	// consumed as an escaped byte, so doubling the delimiter cannot be
	// bypassed. Verified against the official SQL playground: the unescaped
	// form closes the identifier early and injects SQL; these forms produce a
	// single identifier containing the original bytes.
	cases := []struct {
		input string
		want  string
	}{
		{"name\\`tail", "`name\\\\``tail`"},
		{`C:\temp`, "`C:\\\\temp`"},
		{"a\\nb", "`a\\\\nb`"},
		{"abc\\", "`abc\\\\`"},
		{"a\\`b`c", "`a\\\\``b``c`"},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			if got := ClickHouse.Quote(tc.input); got != tc.want {
				t.Fatalf("Quote(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}

	// Other backtick flavors do not share this lexer rule; leave them alone.
	if got := MySQL.Quote(`C:\temp`); got != "`C:\\temp`" {
		t.Fatalf("MySQL.Quote() = %q, want %q", got, "`C:\\temp`")
	}
	if got := Doris.Quote(`C:\temp`); got != "`C:\\temp`" {
		t.Fatalf("Doris.Quote() = %q, want %q", got, "`C:\\temp`")
	}
}

func TestMySQLQuoteUnsafeMultibyteOptIn(t *testing.T) {
	payloads := []string{
		"\xe4\x80\x8c` , 'PWNED' AS pwn -- ",
		"表\\name",
	}

	for _, base := range []Flavor{MySQL, Doris} {
		t.Run(base.String(), func(t *testing.T) {
			// The default remains byte-compatible with previous releases.
			if got := base.Quote("表"); got != "`表`" {
				t.Fatalf("default Quote(%q) = %q, want %q", "表", got, "`表`")
			}
			if got := base.Quote(payloads[0]); got == "" {
				t.Fatalf("default Quote(%q) unexpectedly rejected the name", payloads[0])
			}

			flavor := base.Derive(func(c *FlavorConfig) {
				c.QuoteRejectUnsafeMultibyte = true
			})

			for _, payload := range payloads {
				if got := flavor.Quote(payload); got != "" {
					t.Fatalf("Quote(%q) = %q, want empty string", payload, got)
				}

				got, err := flavor.QuoteChecked(payload)
				if got != "" {
					t.Fatalf("QuoteChecked(%q) = %q, want empty string", payload, got)
				}
				if !errors.Is(err, ErrUnsafeIdentifier) {
					t.Fatalf("QuoteChecked(%q) error = %v, want ErrUnsafeIdentifier", payload, err)
				}
			}

			// Ordinary CJK identifiers without delimiter/escape bytes remain
			// unchanged even when the strict option is enabled.
			for _, safeName := range []string{"表", "用户表", "表 名", "表'名"} {
				want := "`" + safeName + "`"
				if got := flavor.Quote(safeName); got != want {
					t.Fatalf("Quote(%q) = %q, want %q", safeName, got, want)
				}
				if got, err := flavor.QuoteChecked(safeName); err != nil || got != want {
					t.Fatalf("QuoteChecked(%q) = %q, %v; want %q, nil", safeName, got, err, want)
				}
			}

			// ASCII bytes cannot participate in multibyte character grouping.
			const ascii = "a`b\\c"
			const wantASCII = "`a``b\\c`"
			if got := flavor.Quote(ascii); got != wantASCII {
				t.Fatalf("Quote(%q) = %q, want %q", ascii, got, wantASCII)
			}
			if got, err := flavor.QuoteChecked(ascii); err != nil || got != wantASCII {
				t.Fatalf("QuoteChecked(%q) = %q, %v; want %q, nil", ascii, got, err, wantASCII)
			}
		})
	}
}

func TestMySQLQuoteRejectUnsafeMultibyteDoesNotAffectASCII(t *testing.T) {
	strict := MySQL.Derive(func(c *FlavorConfig) {
		c.QuoteRejectUnsafeMultibyte = true
	})

	const input = "a`b\\c"
	const want = "`a``b\\c`"
	if got := strict.Quote(input); got != want {
		t.Fatalf("Quote(%q) = %q, want %q", input, got, want)
	}
	if got, err := strict.QuoteChecked(input); err != nil || got != want {
		t.Fatalf("QuoteChecked(%q) = %q, %v; want %q, nil", input, got, err, want)
	}
}

func TestCQLQuoteUsesQuotedIdentifiers(t *testing.T) {
	// In CQL, double quotes delimit identifiers and single quotes delimit
	// string constants. Quote must produce an identifier, not a string.
	cases := []struct {
		input string
		want  string
	}{
		{`name' DESC`, `"name' DESC"`},
		{`name" DESC`, `"name"" DESC"`},
		{`a\b`, `"a\b"`},
		{`a"b"c`, `"a""b""c"`},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			if got := CQL.Quote(tc.input); got != tc.want {
				t.Fatalf("Quote(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func ExampleFlavor() {
	// Create a flavored builder.
	sb := PostgreSQL.NewSelectBuilder()
	sb.Select("name").From("user").Where(
		sb.E("id", 1234),
		sb.G("rank", 3),
	)
	sql, args := sb.Build()

	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// SELECT name FROM user WHERE id = $1 AND rank > $2
	// [1234 3]
}

func ExampleFlavor_Interpolate_mySQL() {
	sb := MySQL.NewSelectBuilder()
	sb.Select("name").From("user").Where(
		sb.NE("id", 1234),
		sb.E("name", "Charmy Liu"),
		sb.Like("desc", "%mother's day%"),
	)
	sql, args := sb.Build()
	query, err := MySQL.Interpolate(sql, args)

	fmt.Println(query)
	fmt.Println(err)

	// Output:
	// SELECT name FROM user WHERE id <> 1234 AND name = 'Charmy Liu' AND desc LIKE '%mother\'s day%'
	// <nil>
}

func ExampleFlavor_Interpolate_postgreSQL() {
	// Only the last `$1` is interpolated.
	// Others are not interpolated as they are inside dollar quote (the `$$`).
	query, err := PostgreSQL.Interpolate(`
CREATE FUNCTION dup(in int, out f1 int, out f2 text) AS $$
    SELECT $1, CAST($1 AS text) || ' is text'
$$
LANGUAGE SQL;

SELECT * FROM dup($1);`, []interface{}{42})

	fmt.Println(query)
	fmt.Println(err)

	// Output:
	//
	// CREATE FUNCTION dup(in int, out f1 int, out f2 text) AS $$
	//     SELECT $1, CAST($1 AS text) || ' is text'
	// $$
	// LANGUAGE SQL;
	//
	// SELECT * FROM dup(42);
	// <nil>
}

func ExampleFlavor_Interpolate_sqlite() {
	sb := SQLite.NewSelectBuilder()
	sb.Select("name").From("user").Where(
		sb.NE("id", 1234),
		sb.E("name", "Charmy Liu"),
		sb.Like("desc", "%mother's day%"),
	)
	sql, args := sb.Build()
	query, err := SQLite.Interpolate(sql, args)

	fmt.Println(query)
	fmt.Println(err)

	// Output:
	// SELECT name FROM user WHERE id <> 1234 AND name = 'Charmy Liu' AND desc LIKE '%mother''s day%'
	// <nil>
}

func ExampleFlavor_Interpolate_sqlServer() {
	sb := SQLServer.NewSelectBuilder()
	sb.Select("name").From("user").Where(
		sb.NE("id", 1234),
		sb.E("name", "Charmy Liu"),
		sb.Like("desc", "%mother's day%"),
	)
	sql, args := sb.Build()
	query, err := SQLServer.Interpolate(sql, args)

	fmt.Println(query)
	fmt.Println(err)

	// Output:
	// SELECT name FROM user WHERE id <> 1234 AND name = N'Charmy Liu' AND desc LIKE N'%mother''s day%'
	// <nil>
}

func ExampleFlavor_Interpolate_cql() {
	sb := CQL.NewSelectBuilder()
	sb.Select("name").From("user").Where(
		sb.E("id", 1234),
		sb.E("name", "Charmy Liu"),
	)
	sql, args := sb.Build()
	query, err := CQL.Interpolate(sql, args)

	fmt.Println(query)
	fmt.Println(err)

	// Output:
	// SELECT name FROM user WHERE id = 1234 AND name = 'Charmy Liu'
	// <nil>
}

func ExampleFlavor_Interpolate_oracle() {
	sb := Oracle.NewSelectBuilder()
	sb.Select("name").From("user").Where(
		sb.E("id", 1234),
		sb.E("name", "Charmy Liu"),
		sb.E("enabled", true),
	)
	sql, args := sb.Build()
	query, err := Oracle.Interpolate(sql, args)

	fmt.Println(query)
	fmt.Println(err)

	// Output:
	// SELECT name FROM user WHERE id = 1234 AND name = 'Charmy Liu' AND enabled = 1
	// <nil>
}

func ExampleFlavor_Interpolate_infomix() {
	sb := Informix.NewSelectBuilder()
	sb.Select("name").From("user").Where(
		sb.NE("id", 1234),
		sb.E("name", "Charmy Liu"),
		sb.E("enabled", true),
	)
	sql, args := sb.Build()
	query, err := Informix.Interpolate(sql, args)

	fmt.Println(query)
	fmt.Println(err)

	// Output:
	// SELECT name FROM user WHERE id <> 1234 AND name = 'Charmy Liu' AND enabled = TRUE
	// <nil>
}
