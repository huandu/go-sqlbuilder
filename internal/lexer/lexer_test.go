// Copyright 2026 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package lexer

import (
	"fmt"
	"reflect"
	"testing"
)

type wantToken struct {
	typ  TokenType
	text string
}

func scanAll(sql string, d Dialect) []string {
	s := New(sql, d)
	var got []string
	covered := 0

	for {
		tok, ok := s.Scan()
		if !ok {
			break
		}

		if tok.Start != covered || tok.End <= tok.Start || tok.End > len(sql) {
			got = append(got, fmt.Sprintf("BAD[%d:%d]", tok.Start, tok.End))
		}

		covered = tok.End
		got = append(got, fmt.Sprintf("%s:%q", tok.Type, sql[tok.Start:tok.End]))
	}

	if covered != len(sql) {
		got = append(got, fmt.Sprintf("UNCLOSED[%d]", covered))
	}

	return got
}

func checkTokens(t *testing.T, sql string, d Dialect, want []wantToken) {
	t.Helper()

	expected := make([]string, 0, len(want))
	for _, w := range want {
		expected = append(expected, fmt.Sprintf("%s:%q", w.typ, w.text))
	}

	got := scanAll(sql, d)
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("unexpected tokens for %q\n got: %q\nwant: %q", sql, got, expected)
	}
}

func TestMySQLTokens(t *testing.T) {
	d := Dialect{
		Placeholder:           QuestionMark,
		HashComment:           true,
		DashCommentNeedsSpace: true,
		ExecutableComment:     true,
		BackslashEscape:       true,
		BacktickIdent:         true,
	}

	checkTokens(t, "SELECT ? -- don't\nWHERE ? = '?' /* c? */ # h?\nAND `?` ?", d, []wantToken{
		{Text, "SELECT "},
		{Placeholder, "?"},
		{Text, " "},
		{Comment, "-- don't"},
		{Text, "\nWHERE "},
		{Placeholder, "?"},
		{Text, " = "},
		{Quoted, "'?'"},
		{Text, " "},
		{Comment, "/* c? */"},
		{Text, " "},
		{Comment, "# h?"},
		{Text, "\nAND "},
		{Quoted, "`?`"},
		{Text, " "},
		{Placeholder, "?"},
	})

	checkTokens(t, "SELECT ? /*!40101 ? */, ? /*+ ? */ ?", d, []wantToken{
		{Text, "SELECT "},
		{Placeholder, "?"},
		{Text, " /*!40101 "},
		{Placeholder, "?"},
		{Text, " */, "},
		{Placeholder, "?"},
		{Text, " "},
		{Comment, "/*+ ? */"},
		{Text, " "},
		{Placeholder, "?"},
	})

	checkTokens(t, "SELECT 1--?", d, []wantToken{
		{Text, "SELECT 1--"},
		{Placeholder, "?"},
	})
}

func TestPostgreSQLTokens(t *testing.T) {
	d := Dialect{Placeholder: DollarNumber, BlockCommentNested: true, PGStyle: true}

	checkTokens(t, "SELECT $1, $$a $2 b$$, $tag$c $3$tag$, E'\\'$4', /* x /* $5 */ y */ $6", d, []wantToken{
		{Text, "SELECT "},
		{Placeholder, "$1"},
		{Text, ", "},
		{Quoted, "$$a $2 b$$"},
		{Text, ", "},
		{Quoted, "$tag$c $3$tag$"},
		{Text, ", E"},
		{Quoted, "'\\'$4'"},
		{Text, ", "},
		{Comment, "/* x /* $5 */ y */"},
		{Text, " "},
		{Placeholder, "$6"},
	})

	checkTokens(t, "SELECT $a, $b$ $1", d, []wantToken{
		{Text, "SELECT $a, "},
		{Quoted, "$b$ $1"},
	})
}

func TestSQLServerTokens(t *testing.T) {
	d := Dialect{Placeholder: AtNumber, BlockCommentNested: true, BracketIdent: true}

	checkTokens(t, "SELECT @p1, [a@p2], N'@p3', /* @p4 */ @P5", d, []wantToken{
		{Text, "SELECT "},
		{Placeholder, "@p1"},
		{Text, ", "},
		{Quoted, "[a@p2]"},
		{Text, ", N"},
		{Quoted, "'@p3'"},
		{Text, ", "},
		{Comment, "/* @p4 */"},
		{Text, " "},
		{Placeholder, "@P5"},
	})
}

func TestOracleTokens(t *testing.T) {
	d := Dialect{Placeholder: ColonNumber, OracleAltQuote: true}

	checkTokens(t, "SELECT :1, q'[:2]', :x::1:x::2", d, []wantToken{
		{Text, "SELECT "},
		{Placeholder, ":1"},
		{Text, ", "},
		{Quoted, "q'[:2]'"},
		{Text, ", "},
		{Quoted, ":x::1:x:"},
		{Placeholder, ":2"},
	})

	checkTokens(t, "SELECT ::1::", d, []wantToken{
		{Text, "SELECT "},
		{Quoted, "::1::"},
	})
}

func TestSQLiteTokens(t *testing.T) {
	d := Dialect{Placeholder: QuestionMark, BacktickIdent: true}

	checkTokens(t, "SELECT ?, `?`, -- ?\n?", d, []wantToken{
		{Text, "SELECT "},
		{Placeholder, "?"},
		{Text, ", "},
		{Quoted, "`?`"},
		{Text, ", "},
		{Comment, "-- ?"},
		{Text, "\n"},
		{Placeholder, "?"},
	})
}
