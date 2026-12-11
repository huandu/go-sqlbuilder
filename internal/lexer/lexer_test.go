// Copyright 2026 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package lexer

import (
	"fmt"
	"testing"

	"github.com/huandu/go-assert"
)

type wantToken struct {
	typ  TokenType
	text string
}

func scanAll(sql string, d *Dialect) []string {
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

func checkTokens(t *testing.T, sql string, d *Dialect, want []wantToken) {
	a := assert.New(t)

	expected := make([]string, 0, len(want))
	for _, w := range want {
		expected = append(expected, fmt.Sprintf("%s:%q", w.typ, w.text))
	}

	a.Equal(scanAll(sql, d), expected)
}

var (
	mysqlDialect = Dialect{
		Placeholder:           QuestionMark,
		HashComment:           true,
		DashCommentNeedsSpace: true,
		ExecutableComment:     true,
		BackslashEscape:       true,
		BacktickIdent:         true,
	}
	sqliteDialect = Dialect{Placeholder: QuestionMark, BacktickIdent: true, BracketIdent: true}
	pgDialect     = Dialect{
		Placeholder:        DollarNumber,
		BlockCommentNested: true,
		DollarQuote:        true,
		DollarQuoteTag:     true,
		EscapeStringPrefix: true,
	}
	ssDialect = Dialect{
		Placeholder:             AtNumber,
		BlockCommentNested:      true,
		BracketIdent:            true,
		BracketIdentDoubleClose: true,
	}
	oracleDialect     = Dialect{Placeholder: ColonNumber, OracleAltQuote: true}
	clickhouseDialect = Dialect{
		Placeholder:           QuestionMark,
		HashComment:           true,
		HashCommentNeedsSpace: true,
		SlashSlashComment:     true,
		BlockCommentNested:    true,
		BackslashEscape:       true,
		BacktickIdent:         true,
	}
	cqlDialect = Dialect{
		Placeholder:         QuestionMark,
		SlashSlashComment:   true,
		LineCommentEndsOnCR: true,
		DollarQuote:         true,
	}
	informixDialect = Dialect{
		Placeholder:  QuestionMark,
		BraceComment: true,
	}
)

func TestMySQLTokens(t *testing.T) {
	checkTokens(t, "SELECT ? -- don't\nWHERE ? = '?' /* c? */ # h?\nAND `?` ?", &mysqlDialect, []wantToken{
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

	checkTokens(t, "SELECT ? /*!40101 ? */, ? /*+ ? */ ?", &mysqlDialect, []wantToken{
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

	checkTokens(t, "SELECT 1--?", &mysqlDialect, []wantToken{
		{Text, "SELECT 1--"},
		{Placeholder, "?"},
	})
}

func TestMySQLComplexEscapes(t *testing.T) {
	checkTokens(t, `SELECT 'a\\b\'c?', "a\"?", `+"`a\\`?`"+`, ?`, &mysqlDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, `'a\\b\'c?'`},
		{Text, ", "},
		{Quoted, `"a\"?"`},
		{Text, ", "},
		{Quoted, "`a\\`?`"},
		{Text, ", "},
		{Placeholder, "?"},
	})

	checkTokens(t, "SELECT 'a''b?', \"c\"\"d?\", `e``f?`, ?", &mysqlDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "'a''b?'"},
		{Text, ", "},
		{Quoted, `"c""d?"`},
		{Text, ", "},
		{Quoted, "`e``f?`"},
		{Text, ", "},
		{Placeholder, "?"},
	})
}

func TestMySQLMultilineAndQuotedColumns(t *testing.T) {
	checkTokens(t, "SELECT 'line1\nline2?', `col\n?`, /* c\n? */ ?", &mysqlDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "'line1\nline2?'"},
		{Text, ", "},
		{Quoted, "`col\n?`"},
		{Text, ", "},
		{Comment, "/* c\n? */"},
		{Text, " "},
		{Placeholder, "?"},
	})

	checkTokens(t, "SELECT `a?b--#c`, \"d?e--#f\", 'g?--#h', ?", &mysqlDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "`a?b--#c`"},
		{Text, ", "},
		{Quoted, `"d?e--#f"`},
		{Text, ", "},
		{Quoted, "'g?--#h'"},
		{Text, ", "},
		{Placeholder, "?"},
	})
}

func TestSQLiteBackslashAndQuotedColumns(t *testing.T) {
	checkTokens(t, `SELECT '\', "\", '\\', ?`, &sqliteDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, `'\'`},
		{Text, ", "},
		{Quoted, `"\"`},
		{Text, ", "},
		{Quoted, `'\\'`},
		{Text, ", "},
		{Placeholder, "?"},
	})

	checkTokens(t, "SELECT `a?`, \"b?\", [c'?], ?", &sqliteDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "`a?`"},
		{Text, ", "},
		{Quoted, `"b?"`},
		{Text, ", "},
		{Quoted, "[c'?]"},
		{Text, ", "},
		{Placeholder, "?"},
	})
}

func TestPostgreSQLEscapeAndUnicodeStrings(t *testing.T) {
	checkTokens(t, `SELECT E'a\\b\'c?$1', e'\\', U&'d\0061t?$2', U&"d\0061t?$3", $4`, &pgDialect, []wantToken{
		{Text, "SELECT E"},
		{Quoted, `'a\\b\'c?$1'`},
		{Text, ", e"},
		{Quoted, `'\\'`},
		{Text, ", U&"},
		{Quoted, `'d\0061t?$2'`},
		{Text, ", U&"},
		{Quoted, `"d\0061t?$3"`},
		{Text, ", "},
		{Placeholder, "$4"},
	})

	checkTokens(t, "SELECT 'a''b?$1', \"c\"\"d?$2\", $3", &pgDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "'a''b?$1'"},
		{Text, ", "},
		{Quoted, `"c""d?$2"`},
		{Text, ", "},
		{Placeholder, "$3"},
	})
}

func TestPostgreSQLDollarQuotes(t *testing.T) {
	checkTokens(t, "SELECT $$a?$1$$, $tag$b?$2$tag$, $_tag_1$c?$3$_tag_1$, $标签1$d?$4$标签1$, $5", &pgDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "$$a?$1$$"},
		{Text, ", "},
		{Quoted, "$tag$b?$2$tag$"},
		{Text, ", "},
		{Quoted, "$_tag_1$c?$3$_tag_1$"},
		{Text, ", "},
		{Quoted, "$标签1$d?$4$标签1$"},
		{Text, ", "},
		{Placeholder, "$5"},
	})

	checkTokens(t, "SELECT $0$, $abc, foo$bar$, foo$$, $6", &pgDialect, []wantToken{
		{Text, "SELECT $0$, $abc, foo$bar$, foo$$, "},
		{Placeholder, "$6"},
	})

	checkTokens(t, "SELECT $tag$abc?$1", &pgDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "$tag$abc?$1"},
	})

	checkTokens(t, "SELECT $a $b$ $a $ $1$b$1$1 $a$ $", &pgDialect, []wantToken{
		{Text, "SELECT $a "},
		{Quoted, "$b$ $a $ $1$b$"},
		{Text, "1"},
		{Placeholder, "$1"},
		{Text, " "},
		{Quoted, "$a$ $"},
	})
}

func TestPostgreSQLBoundariesAndMultiline(t *testing.T) {
	checkTokens(t, "SELECT 1$1, foo1$2, foo$3, $4", &pgDialect, []wantToken{
		{Text, "SELECT 1"},
		{Placeholder, "$1"},
		{Text, ", foo1$2, foo$3, "},
		{Placeholder, "$4"},
	})

	checkTokens(t, `SELECT "a$1", `+"`b$2`"+`, $3`, &pgDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, `"a$1"`},
		{Text, ", `b$2`, "},
		{Placeholder, "$3"},
	})

	checkTokens(t, "SELECT 'line1\nline2?$1', $$line1\n$2\nline2$$, /* c\n$3 */ $4", &pgDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "'line1\nline2?$1'"},
		{Text, ", "},
		{Quoted, "$$line1\n$2\nline2$$"},
		{Text, ", "},
		{Comment, "/* c\n$3 */"},
		{Text, " "},
		{Placeholder, "$4"},
	})

	checkTokens(t, "SELECT /*!40101 $1 */, $2", &pgDialect, []wantToken{
		{Text, "SELECT "},
		{Comment, "/*!40101 $1 */"},
		{Text, ", "},
		{Placeholder, "$2"},
	})
}

func TestSQLServerQuotedIdentifiers(t *testing.T) {
	checkTokens(t, "SELECT @p1, [a@p2], N'@p3', /* @p4 */ @P5", &ssDialect, []wantToken{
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

	checkTokens(t, "SELECT [a@p1], \"b@p2\", 'c@p3', @p4", &ssDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "[a@p1]"},
		{Text, ", "},
		{Quoted, `"b@p2"`},
		{Text, ", "},
		{Quoted, "'c@p3'"},
		{Text, ", "},
		{Placeholder, "@p4"},
	})

	checkTokens(t, "SELECT 'line1\n@p2', /* c\n@p3 */ @p4", &ssDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "'line1\n@p2'"},
		{Text, ", "},
		{Comment, "/* c\n@p3 */"},
		{Text, " "},
		{Placeholder, "@p4"},
	})
}

func TestClickHouseCommentTokens(t *testing.T) {
	checkTokens(t, "SELECT ? -- don't ?\n, ? /* outer /* inner ? */ still ? */, ? // slash?\n, ?", &clickhouseDialect, []wantToken{
		{Text, "SELECT "},
		{Placeholder, "?"},
		{Text, " "},
		{Comment, "-- don't ?"},
		{Text, "\n, "},
		{Placeholder, "?"},
		{Text, " "},
		{Comment, "/* outer /* inner ? */ still ? */"},
		{Text, ", "},
		{Placeholder, "?"},
		{Text, " "},
		{Comment, "// slash?"},
		{Text, "\n, "},
		{Placeholder, "?"},
	})

	checkTokens(t, "SELECT # h?\n?, #! shebang?\n#h? ?", &clickhouseDialect, []wantToken{
		{Text, "SELECT "},
		{Comment, "# h?"},
		{Text, "\n"},
		{Placeholder, "?"},
		{Text, ", "},
		{Comment, "#! shebang?"},
		{Text, "\n#h"},
		{Placeholder, "?"},
		{Text, " "},
		{Placeholder, "?"},
	})
}

func TestCQLCommentTokens(t *testing.T) {
	checkTokens(t, "SELECT ? // don't ?\n, ? -- don't ?\r, ?", &cqlDialect, []wantToken{
		{Text, "SELECT "},
		{Placeholder, "?"},
		{Text, " "},
		{Comment, "// don't ?"},
		{Text, "\n, "},
		{Placeholder, "?"},
		{Text, " "},
		{Comment, "-- don't ?"},
		{Text, "\r, "},
		{Placeholder, "?"},
	})
}

func TestInformixCommentTokens(t *testing.T) {
	checkTokens(t, "SELECT ? { don't ? }, ?", &informixDialect, []wantToken{
		{Text, "SELECT "},
		{Placeholder, "?"},
		{Text, " "},
		{Comment, "{ don't ? }"},
		{Text, ", "},
		{Placeholder, "?"},
	})
}

func TestOracleQuotedStrings(t *testing.T) {
	checkTokens(t, "SELECT :1, q'[:2]', :x::1:x::2", &oracleDialect, []wantToken{
		{Text, "SELECT "},
		{Placeholder, ":1"},
		{Text, ", "},
		{Quoted, "q'[:2]'"},
		{Text, ", "},
		{Quoted, ":x::1:x:"},
		{Placeholder, ":2"},
	})

	checkTokens(t, "SELECT ::1::", &oracleDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "::1::"},
	})

	checkTokens(t, "SELECT \"a:1\", 'b:2', q'[c:3]', :4", &oracleDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, `"a:1"`},
		{Text, ", "},
		{Quoted, "'b:2'"},
		{Text, ", "},
		{Quoted, "q'[c:3]'"},
		{Text, ", "},
		{Placeholder, ":4"},
	})

	checkTokens(t, "SELECT 'line1\n:2', /* c\n:3 */ :4", &oracleDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "'line1\n:2'"},
		{Text, ", "},
		{Comment, "/* c\n:3 */"},
		{Text, " "},
		{Placeholder, ":4"},
	})

	checkTokens(t, "SELECT q'§:1§', :2, q'#:3#', :4", &oracleDialect, []wantToken{
		{Text, "SELECT "},
		{Quoted, "q'§:1§'"},
		{Text, ", "},
		{Placeholder, ":2"},
		{Text, ", "},
		{Quoted, "q'#:3#'"},
		{Text, ", "},
		{Placeholder, ":4"},
	})

	checkTokens(t, "q'", &oracleDialect, []wantToken{
		{Text, "q"},
		{Quoted, "'"},
	})

	checkTokens(t, "q'[", &oracleDialect, []wantToken{
		{Quoted, "q'["},
	})
}

func FuzzScannerNeverPanics(f *testing.F) {
	for _, sql := range []string{
		"",
		"q'",
		"q'[",
		"q'§:1§'",
		"SELECT ? /* outer /* inner ? */ still ? */, ?",
		"SELECT ? // comment?\r, ?",
		"SELECT ? { comment? }, ?",
		"SELECT [unterminated",
		"SELECT $tag$unterminated",
		"SELECT 'unterminated",
	} {
		f.Add(sql)
	}

	dialects := []*Dialect{
		&mysqlDialect,
		&sqliteDialect,
		&pgDialect,
		&ssDialect,
		&oracleDialect,
		&clickhouseDialect,
		&cqlDialect,
		&informixDialect,
	}

	f.Fuzz(func(t *testing.T, sql string) {
		for dialectIndex, d := range dialects {
			s := New(sql, d)
			covered := 0

			for {
				tok, ok := s.Scan()
				if !ok {
					break
				}

				if tok.Start != covered || tok.End <= tok.Start || tok.End > len(sql) {
					t.Fatalf("dialect %d: invalid token range [%d:%d] at offset %d", dialectIndex, tok.Start, tok.End, covered)
				}

				covered = tok.End
			}

			if covered != len(sql) {
				t.Fatalf("dialect %d: unclosed input at offset %d", dialectIndex, covered)
			}
		}
	})
}

func TestDialectConfigurableQuotedRegions(t *testing.T) {
	// Untagged "$$" needs only DollarQuote; tagged "$tag$" needs DollarQuoteTag.
	untagged := Dialect{Placeholder: QuestionMark, DollarQuote: true}
	checkTokens(t, "SELECT $$a?$$, ?", &untagged, []wantToken{
		{Text, "SELECT "},
		{Quoted, "$$a?$$"},
		{Text, ", "},
		{Placeholder, "?"},
	})
	checkTokens(t, "SELECT $tag$a?$tag$, ?", &untagged, []wantToken{
		{Text, "SELECT $tag$a"},
		{Placeholder, "?"},
		{Text, "$tag$, "},
		{Placeholder, "?"},
	})

	tagged := Dialect{Placeholder: QuestionMark, DollarQuote: true, DollarQuoteTag: true}
	checkTokens(t, "SELECT $tag$a?$tag$, ?", &tagged, []wantToken{
		{Text, "SELECT "},
		{Quoted, "$tag$a?$tag$"},
		{Text, ", "},
		{Placeholder, "?"},
	})

	// Bracket identifiers close at the first "]" unless double-close is enabled.
	single := Dialect{Placeholder: QuestionMark, BracketIdent: true}
	checkTokens(t, "SELECT [a]]b?], ?", &single, []wantToken{
		{Text, "SELECT "},
		{Quoted, "[a]"},
		{Text, "]b"},
		{Placeholder, "?"},
		{Text, "], "},
		{Placeholder, "?"},
	})

	double := Dialect{Placeholder: QuestionMark, BracketIdent: true, BracketIdentDoubleClose: true}
	checkTokens(t, "SELECT [a]]b?], ?", &double, []wantToken{
		{Text, "SELECT "},
		{Quoted, "[a]]b?]"},
		{Text, ", "},
		{Placeholder, "?"},
	})

	// Backticks are ordinary text unless BacktickIdent is enabled.
	plain := Dialect{Placeholder: QuestionMark}
	checkTokens(t, "SELECT `a?`, ?", &plain, []wantToken{
		{Text, "SELECT `a"},
		{Placeholder, "?"},
		{Text, "`, "},
		{Placeholder, "?"},
	})
}
