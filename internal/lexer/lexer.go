// Copyright 2026 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

// Package lexer implements a small, allocation-free SQL lexer for the
// interpolation package. It only recognizes lexical regions that matter when
// locating placeholders: quoted strings and identifiers, comments and the
// placeholders themselves. It does not parse SQL grammar.
package lexer

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// TokenType identifies a lexical region in a SQL query.
type TokenType int

const (
	// Text is an ordinary part of the query.
	Text TokenType = iota
	// Quoted is a string literal, quoted identifier, dollar-quoted string or
	// another region in which placeholders must not be interpreted.
	Quoted
	// Comment is a line or block comment.
	Comment
	// Placeholder is a parameter to be replaced by a value.
	Placeholder
)

func (t TokenType) String() string {
	switch t {
	case Text:
		return "Text"
	case Quoted:
		return "Quoted"
	case Comment:
		return "Comment"
	case Placeholder:
		return "Placeholder"
	}

	return "Unknown"
}

// Token is a half-open byte range [Start, End) of the original SQL query.
type Token struct {
	Type       TokenType
	Start, End int
}

// PlaceholderStyle selects the parameter syntax recognized by the scanner.
type PlaceholderStyle int

const (
	// NoPlaceholder disables placeholder recognition.
	NoPlaceholder PlaceholderStyle = iota
	// QuestionMark recognizes sequential "?" parameters.
	QuestionMark
	// DollarNumber recognizes numbered "$1" parameters.
	DollarNumber
	// AtNumber recognizes numbered "@p1" parameters.
	AtNumber
	// ColonNumber recognizes numbered ":1" parameters.
	ColonNumber
)

// Dialect describes the lexical rules that vary between SQL flavors.
type Dialect struct {
	Placeholder           PlaceholderStyle
	HashComment           bool
	HashCommentNeedsSpace bool
	DashCommentNeedsSpace bool
	SlashSlashComment     bool
	BraceComment          bool
	LineCommentEndsOnCR   bool
	BlockCommentNested    bool
	ExecutableComment     bool
	BackslashEscape       bool
	BacktickIdent         bool
	BracketIdent          bool
	// BracketIdentDoubleClose treats "]]" inside a bracket-quoted identifier
	// as one escaped "]" rather than the end of the identifier followed by a
	// second "]". SQL Server uses the doubled form; SQLite does not.
	BracketIdentDoubleClose bool
	DollarQuote             bool
	// DollarQuoteTag enables tagged "$tag$...$tag$" strings in addition to
	// untagged "$$...$$" strings. PostgreSQL supports both; CQL only supports
	// the untagged form.
	DollarQuoteTag     bool
	EscapeStringPrefix bool
	OracleAltQuote     bool
}

// Scanner walks a SQL query once and emits tokens covering the whole input.
type Scanner struct {
	sql        string
	d          *Dialect
	pos        int
	codeStart  int
	pending    Token
	hasPending bool
}

var zeroDialect Dialect

// New creates a scanner for sql using the rules in d. The dialect is kept by
// pointer and must not be modified while the scanner is in use. A nil dialect
// is treated as an empty one.
func New(sql string, d *Dialect) *Scanner {
	if d == nil {
		d = &zeroDialect
	}

	return &Scanner{sql: sql, d: d}
}

// Scan returns the next token. The second return value is false when the
// entire query has been consumed.
func (s *Scanner) Scan() (Token, bool) {
	if s.hasPending {
		s.hasPending = false
		tok := s.pending
		s.codeStart = tok.End
		s.pos = tok.End
		return tok, true
	}

	for s.pos < len(s.sql) {
		tok, ok := s.nextSpecial()
		if !ok {
			if s.sql[s.pos] < utf8.RuneSelf {
				s.pos++
			} else {
				_, size := utf8.DecodeRuneInString(s.sql[s.pos:])
				s.pos += size
			}

			continue
		}

		if tok.Start > s.codeStart {
			out := Token{Type: Text, Start: s.codeStart, End: tok.Start}
			s.codeStart = tok.Start
			s.pending = tok
			s.hasPending = true
			return out, true
		}

		s.codeStart = tok.End
		s.pos = tok.End
		return tok, true
	}

	if s.codeStart < len(s.sql) {
		out := Token{Type: Text, Start: s.codeStart, End: len(s.sql)}
		s.codeStart = len(s.sql)
		return out, true
	}

	return Token{}, false
}

func (s *Scanner) nextSpecial() (Token, bool) {
	switch s.sql[s.pos] {
	case '-', '/', '#', '{':
		if tok, ok := s.scanComment(); ok {
			return tok, true
		}

	case '?', '$', '@', ':':
		if tok, ok := s.scanPlaceholder(); ok {
			return tok, true
		}

		if tok, ok := s.scanQuoted(); ok {
			return tok, true
		}

	case '\'', '"', '`', '[', 'q', 'Q':
		if tok, ok := s.scanQuoted(); ok {
			return tok, true
		}
	}

	return Token{}, false
}

func (s *Scanner) scanComment() (Token, bool) {
	rest := s.sql[s.pos:]

	switch {
	case strings.HasPrefix(rest, "--"):
		if s.d.DashCommentNeedsSpace && len(rest) > 2 && rest[2] > ' ' && rest[2] != 0x7f {
			return Token{}, false
		}

		return s.scanLineComment(rest), true

	case s.d.HashComment && rest[0] == '#':
		if s.d.HashCommentNeedsSpace && (len(rest) < 2 || (rest[1] != ' ' && rest[1] != '!')) {
			return Token{}, false
		}

		return s.scanLineComment(rest), true

	case s.d.SlashSlashComment && strings.HasPrefix(rest, "//"):
		return s.scanLineComment(rest), true

	case strings.HasPrefix(rest, "/*"):
		// MySQL executes the content of /*! ... */, so it must be lexed as code.
		if s.d.ExecutableComment && strings.HasPrefix(rest, "/*!") {
			return Token{}, false
		}

		if !s.d.BlockCommentNested {
			if end := strings.Index(rest[2:], "*/"); end >= 0 {
				return Token{Type: Comment, Start: s.pos, End: s.pos + end + 4}, true
			}

			return Token{Type: Comment, Start: s.pos, End: len(s.sql)}, true
		}

		depth := 1

		for i := 2; i < len(rest); {
			if strings.HasPrefix(rest[i:], "/*") {
				depth++
				i += 2
				continue
			}

			if strings.HasPrefix(rest[i:], "*/") {
				depth--
				i += 2

				if depth == 0 {
					return Token{Type: Comment, Start: s.pos, End: s.pos + i}, true
				}

				continue
			}

			_, size := utf8.DecodeRuneInString(rest[i:])
			i += size
		}

		return Token{Type: Comment, Start: s.pos, End: len(s.sql)}, true

	case s.d.BraceComment && rest[0] == '{':
		if end := strings.IndexByte(rest[1:], '}'); end >= 0 {
			return Token{Type: Comment, Start: s.pos, End: s.pos + end + 2}, true
		}

		return Token{Type: Comment, Start: s.pos, End: len(s.sql)}, true
	}

	return Token{}, false
}

func (s *Scanner) scanLineComment(rest string) Token {
	end := len(rest)

	if newline := strings.IndexByte(rest, '\n'); newline >= 0 {
		end = newline
	}

	if s.d.LineCommentEndsOnCR {
		if carriageReturn := strings.IndexByte(rest, '\r'); carriageReturn >= 0 && carriageReturn < end {
			end = carriageReturn
		}
	}

	return Token{Type: Comment, Start: s.pos, End: s.pos + end}
}

func (s *Scanner) scanPlaceholder() (Token, bool) {
	pos := s.pos
	rest := s.sql[pos:]

	switch s.d.Placeholder {
	case QuestionMark:
		if rest[0] == '?' {
			return Token{Type: Placeholder, Start: pos, End: pos + 1}, true
		}

	case DollarNumber:
		if rest[0] != '$' || !s.pgBoundaryOK(pos) {
			return Token{}, false
		}

		if end := scanDigits(s.sql, pos+1); end > pos+1 {
			return Token{Type: Placeholder, Start: pos, End: end}, true
		}

	case AtNumber:
		if len(rest) < 3 || rest[0] != '@' || (rest[1] != 'p' && rest[1] != 'P') {
			return Token{}, false
		}

		if end := scanDigits(s.sql, pos+2); end > pos+2 {
			return Token{Type: Placeholder, Start: pos, End: end}, true
		}

	case ColonNumber:
		if len(rest) < 2 || rest[0] != ':' {
			return Token{}, false
		}

		if end := scanDigits(s.sql, pos+1); end > pos+1 {
			return Token{Type: Placeholder, Start: pos, End: end}, true
		}
	}

	return Token{}, false
}

func scanDigits(sql string, pos int) int {
	if pos >= len(sql) || sql[pos] < '1' || sql[pos] > '9' {
		return pos
	}

	for pos < len(sql) && sql[pos] >= '0' && sql[pos] <= '9' {
		pos++
	}

	return pos
}

func (s *Scanner) scanQuoted() (Token, bool) {
	pos := s.pos
	rest := s.sql[pos:]

	switch {
	case rest[0] == '\'' || rest[0] == '"':
		return s.scanSimpleQuoted(rest[0]), true

	case s.d.BacktickIdent && rest[0] == '`':
		return s.scanSimpleQuoted('`'), true

	case s.d.BracketIdent && rest[0] == '[':
		return s.scanBracket(), true

	case s.d.DollarQuote && rest[0] == '$':
		return s.scanDollarQuote()

	case s.d.OracleAltQuote && len(rest) > 2 && (rest[0] == 'q' || rest[0] == 'Q') && rest[1] == '\'':
		return s.scanOracleQuoted(), true

	case s.d.Placeholder == ColonNumber && rest[0] == ':':
		return s.scanOracleNamedBind()
	}

	return Token{}, false
}

func (s *Scanner) scanSimpleQuoted(delimiter byte) Token {
	pos := s.pos
	backslash := s.d.BackslashEscape || (s.d.EscapeStringPrefix && delimiter == '\'' && s.isEscapeStringPrefix(pos))

	for i := pos + 1; i < len(s.sql); {
		ch := s.sql[i]

		if backslash && ch == '\\' {
			if i+1 < len(s.sql) {
				_, size := utf8.DecodeRuneInString(s.sql[i+1:])
				i += 1 + size
			} else {
				i++
			}

			continue
		}

		if ch != delimiter {
			_, size := utf8.DecodeRuneInString(s.sql[i:])
			i += size
			continue
		}

		if i+1 < len(s.sql) && s.sql[i+1] == delimiter {
			i += 2
			continue
		}

		return Token{Type: Quoted, Start: pos, End: i + 1}
	}

	return Token{Type: Quoted, Start: pos, End: len(s.sql)}
}

func (s *Scanner) scanBracket() Token {
	pos := s.pos

	for i := pos + 1; i < len(s.sql); {
		if s.sql[i] != ']' {
			_, size := utf8.DecodeRuneInString(s.sql[i:])
			i += size
			continue
		}

		if s.d.BracketIdentDoubleClose && i+1 < len(s.sql) && s.sql[i+1] == ']' {
			i += 2
			continue
		}

		return Token{Type: Quoted, Start: pos, End: i + 1}
	}

	return Token{Type: Quoted, Start: pos, End: len(s.sql)}
}

func (s *Scanner) scanDollarQuote() (Token, bool) {
	pos := s.pos

	if !s.pgBoundaryOK(pos) {
		return Token{}, false
	}

	i := pos + 1

	if i >= len(s.sql) {
		return Token{}, false
	}

	if s.sql[i] != '$' {
		if !s.d.DollarQuoteTag {
			return Token{}, false
		}

		r, size := utf8.DecodeRuneInString(s.sql[i:])
		if !unicode.IsLetter(r) && r != '_' {
			return Token{}, false
		}

		i += size

		for i < len(s.sql) {
			r, size = utf8.DecodeRuneInString(s.sql[i:])

			if !unicode.IsLetter(r) && r != '_' && (r < '0' || r > '9') {
				break
			}

			i += size
		}

		if i >= len(s.sql) || s.sql[i] != '$' {
			return Token{}, false
		}
	}

	delimiter := s.sql[pos : i+1]
	end := strings.Index(s.sql[i+1:], delimiter)

	if end < 0 {
		return Token{Type: Quoted, Start: pos, End: len(s.sql)}, true
	}

	return Token{Type: Quoted, Start: pos, End: i + 1 + end + len(delimiter)}, true
}

func (s *Scanner) scanOracleQuoted() Token {
	pos := s.pos
	delimiter, delimiterSize := utf8.DecodeRuneInString(s.sql[pos+2:])
	closing := delimiter

	switch delimiter {
	case '[':
		closing = ']'
	case '(':
		closing = ')'
	case '{':
		closing = '}'
	case '<':
		closing = '>'
	}

	for i := pos + 2 + delimiterSize; i < len(s.sql); {
		r, size := utf8.DecodeRuneInString(s.sql[i:])

		if r != closing {
			i += size
			continue
		}

		if i+size < len(s.sql) && s.sql[i+size] == '\'' {
			return Token{Type: Quoted, Start: pos, End: i + size + 1}
		}

		i += size
	}

	return Token{Type: Quoted, Start: pos, End: len(s.sql)}
}

func (s *Scanner) scanOracleNamedBind() (Token, bool) {
	pos := s.pos
	i := pos + 1

	for i < len(s.sql) {
		r, size := utf8.DecodeRuneInString(s.sql[i:])
		if !unicode.IsLetter(r) {
			break
		}

		i += size
	}

	if i >= len(s.sql) || s.sql[i] != ':' {
		return Token{}, false
	}

	marker := s.sql[pos+1 : i+1]
	end := strings.Index(s.sql[i+1:], ":"+marker)

	if end < 0 {
		return Token{Type: Quoted, Start: pos, End: len(s.sql)}, true
	}

	return Token{Type: Quoted, Start: pos, End: i + 2 + end + len(marker)}, true
}

func (s *Scanner) pgBoundaryOK(pos int) bool {
	i := pos
	var first rune

	for i > 0 {
		r, size := utf8.DecodeLastRuneInString(s.sql[:i])

		if !unicode.IsLetter(r) && r != '_' && r != '$' && (r < '0' || r > '9') {
			break
		}

		first = r
		i -= size
	}

	return first == 0 || (first != '_' && !unicode.IsLetter(first))
}

func (s *Scanner) isEscapeStringPrefix(pos int) bool {
	if pos == 0 {
		return false
	}

	r, size := utf8.DecodeLastRuneInString(s.sql[:pos])
	if r != 'E' && r != 'e' {
		return false
	}

	if pos == size {
		return true
	}

	previous, _ := utf8.DecodeLastRuneInString(s.sql[:pos-size])
	return !unicode.IsLetter(previous) && previous != '_' && previous != '$' && (previous < '0' || previous > '9')
}
