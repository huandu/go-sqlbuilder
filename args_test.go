// Copyright 2018 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"bytes"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/huandu/go-assert"
)

func TestArgs(t *testing.T) {
	a := assert.New(t)
	start := sql.Named("start", 1234567890)
	end := sql.Named("end", 1234599999)
	named1 := Named("named1", "foo")
	named2 := Named("named2", "bar")

	cases := map[string][]interface{}{
		"abc ? def\n[123]":                   {"abc $? def", 123},
		"abc ? def\n[456]":                   {"abc $0 def", 456},
		"abc /* INVALID ARG $1 */ def\n[]":   {"abc $1 def", 123},
		"abc  def \n[]":                      {"abc ${unknown} def ", 123},
		"abc $ def\n[]":                      {"abc $$ def", 123},
		"abcdef$\n[]":                        {"abcdef$", 123},
		"abc ? ? ? ? def\n[123 456 123 456]": {"abc $? $? $0 $? def", 123, 456, 789},
		"abc ? raw ? raw def\n[123 123]":     {"abc $? $? $0 $? def", 123, Raw("raw"), 789},
		"abc $-1 $a def\n[]":                 {"abc $-1 $a def", 123},

		"abc ? def ? ?\n[foo bar foo]":                                  {"abc ${named1} def ${named2} ${named1}", named2, named1, named2},
		"@end @start @end\n[{{} end 1234599999} {{} start 1234567890}]": {"$? $? $?", end, start, end},
	}

	for expected, c := range cases {
		args := new(Args)

		for i := 1; i < len(c); i++ {
			args.Add(c[i])
		}

		sql, values := args.Compile(c[0].(string))
		actual := fmt.Sprintf("%v\n%v", sql, values)

		a.Equal(actual, expected)
	}

	old := DefaultFlavor
	defer func() {
		DefaultFlavor = old
	}()

	DefaultFlavor = PostgreSQL

	// PostgreSQL flavor compiled sql.
	for expected, c := range cases {
		args := new(Args)

		for i := 1; i < len(c); i++ {
			args.Add(c[i])
		}

		sql, values := args.Compile(c[0].(string))
		actual := fmt.Sprintf("%v\n%v", sql, values)
		expected = toPostgreSQL(expected)

		a.Equal(actual, expected)
	}

	DefaultFlavor = SQLServer

	// SQLServer flavor compiled sql.
	for expected, c := range cases {
		args := new(Args)

		for i := 1; i < len(c); i++ {
			args.Add(c[i])
		}

		sql, values := args.Compile(c[0].(string))
		actual := fmt.Sprintf("%v\n%v", sql, values)
		expected = toSQLServerSQL(expected)

		a.Equal(actual, expected)
	}

	DefaultFlavor = CQL

	for expected, c := range cases {
		args := new(Args)

		for i := 1; i < len(c); i++ {
			args.Add(c[i])
		}

		sql, values := args.Compile(c[0].(string))
		actual := fmt.Sprintf("%v\n%v", sql, values)

		a.Equal(actual, expected)
	}
}

func toPostgreSQL(sql string) string {
	parts := strings.Split(sql, "?")
	buf := &bytes.Buffer{}
	buf.WriteString(parts[0])

	for i, p := range parts[1:] {
		fmt.Fprintf(buf, "$%v", i+1)
		buf.WriteString(p)
	}

	return buf.String()
}

func toSQLServerSQL(sql string) string {
	parts := strings.Split(sql, "?")
	buf := &bytes.Buffer{}
	buf.WriteString(parts[0])

	for i, p := range parts[1:] {
		fmt.Fprintf(buf, "@p%v", i+1)
		buf.WriteString(p)
	}

	return buf.String()
}

func TestArgsAdd(t *testing.T) {
	a := assert.New(t)
	args := &Args{}

	for i := 0; i < maxPredefinedArgs*2; i++ {
		actual := args.Add(i)
		a.Equal(actual, fmt.Sprintf("$%v", i))
	}
}

func TestArgsValue(t *testing.T) {
	a := assert.New(t)
	args := &Args{}

	v1 := 123
	arg1 := args.Add(v1)
	argInvalid := "invalid"
	argLooselyTyped := arg1 + "something else"

	a.Equal(v1, args.Value(arg1))
	a.Equal(nil, args.Value(argInvalid))
	a.Equal(v1, args.Value(argLooselyTyped))
}

func TestArgsCompileWithInitialNamedArgs(t *testing.T) {
	t.Run("WhereClause with SQLServer named and positional args", func(t *testing.T) {
		a := assert.New(t)
		cond := NewCond()
		wc := NewWhereClause().AddWhereExpr(
			cond.Args,
			cond.Equal("created_by", sql.Named("user", "alice")),
		)

		sb := SQLServer.NewSelectBuilder()
		sb.Select("id").From("orders")
		sb.AddWhereClause(wc)
		sb.Where(
			sb.Equal("status", "open"),
			sb.Equal("updated_by", sql.Named("user", "alice")),
		)
		sb.Limit(10)

		query, args := sb.Build()
		a.Equal(query, "SELECT id FROM orders WHERE created_by = @user AND status = @p1 AND updated_by = @user ORDER BY 1 OFFSET 0 ROWS FETCH NEXT @p2 ROWS ONLY")
		a.Equal(args, []interface{}{"open", 10, sql.Named("user", "alice")})
	})

	t.Run("UpdateBuilder with PostgreSQL WhereClause named arg", func(t *testing.T) {
		a := assert.New(t)
		cond := NewCond()
		wc := NewWhereClause().AddWhereExpr(
			cond.Args,
			cond.Equal("owner", sql.Named("owner", "alice")),
		)

		ub := PostgreSQL.NewUpdateBuilder()
		ub.Update("orders").Set(ub.Assign("amount", 100))
		ub.AddWhereClause(wc)
		ub.Where(ub.Equal("status", "open"))

		query, args := ub.Build()
		a.Equal(query, "UPDATE orders SET amount = $1 WHERE owner = @owner AND status = $2")
		a.Equal(args, []interface{}{100, "open", sql.Named("owner", "alice")})
	})

	t.Run("DeleteBuilder with PostgreSQL WhereClause named arg", func(t *testing.T) {
		a := assert.New(t)
		cond := NewCond()
		wc := NewWhereClause().AddWhereExpr(
			cond.Args,
			cond.Equal("owner", sql.Named("owner", "alice")),
		)

		db := PostgreSQL.NewDeleteBuilder()
		db.DeleteFrom("orders")
		db.AddWhereClause(wc)
		db.Where(db.Equal("status", "draft"))
		db.Limit(10)

		query, args := db.Build()
		a.Equal(query, "DELETE FROM orders WHERE owner = @owner AND status = $1 LIMIT $2")
		a.Equal(args, []interface{}{"draft", 10, sql.Named("owner", "alice")})
	})

	t.Run("MySQL keeps positional args before named args", func(t *testing.T) {
		a := assert.New(t)
		cond := NewCond()
		wc := NewWhereClause().AddWhereExpr(
			cond.Args,
			cond.Equal("owner", sql.Named("owner", "alice")),
		)

		sb := MySQL.NewSelectBuilder()
		sb.Select("id").From("orders")
		sb.AddWhereClause(wc)
		sb.Where(sb.Equal("status", "open"))

		query, args := sb.Build()
		a.Equal(query, "SELECT id FROM orders WHERE owner = @owner AND status = ?")
		a.Equal(args, []interface{}{"open", sql.Named("owner", "alice")})
	})

	t.Run("Nested builder with multi-clause WhereClause named args", func(t *testing.T) {
		a := assert.New(t)
		cond := NewCond()
		wc := NewWhereClause().AddWhereExpr(
			cond.Args,
			cond.Equal("owner", sql.Named("user", "bob")),
		)

		inner := PostgreSQL.NewSelectBuilder()
		inner.Select("order_id").From("order_items")
		inner.AddWhereClause(wc)
		inner.Where(inner.Equal("status", "open"))

		outer := PostgreSQL.NewSelectBuilder()
		outer.Select("o.id").From("orders o")
		outer.Join("users u", "o.user_id = u.id", outer.Equal("u.name", sql.Named("user", "alice")))
		outer.Where(outer.In("o.id", inner))
		outer.Limit(5)

		query, args := outer.Build()
		a.Equal(query, "SELECT o.id FROM orders o JOIN users u ON o.user_id = u.id AND u.name = @user WHERE o.id IN (SELECT order_id FROM order_items WHERE owner = @user AND status = $1) LIMIT $2")
		a.Equal(args, []interface{}{"open", 5, sql.Named("user", "alice")})
	})

	t.Run("CompileWithFlavor preserves initial slice and deduplicates named args", func(t *testing.T) {
		a := assert.New(t)
		initial := []interface{}{10, sql.Named("owner", "alice")}

		args := &Args{}
		p0 := args.Add("open")
		p1 := args.Add(sql.Named("owner", "ignored"))
		p2 := args.Add(sql.Named("team", "core"))
		_ = args.Add(sql.Named("unused", "extra"))

		query, values := args.CompileWithFlavor(
			fmt.Sprintf("status = %s AND owner = %s AND team = %s", p0, p1, p2),
			PostgreSQL,
			initial...,
		)

		a.Equal(query, "status = $2 AND owner = @owner AND team = @team")
		a.Equal(values, []interface{}{10, "open", sql.Named("owner", "alice"), sql.Named("team", "core"), sql.Named("unused", "extra")})
		// Caller's initial slice must not be modified by appending new positional args.
		a.Equal(initial, []interface{}{10, sql.Named("owner", "alice")})
	})

	t.Run("CompileWithFlavor with only initial named args and no positional args", func(t *testing.T) {
		a := assert.New(t)
		initial := []interface{}{sql.Named("owner", "alice")}

		args := &Args{}
		_ = args.Add(sql.Named("owner", "ignored"))

		query, values := args.CompileWithFlavor("deleted = 0", PostgreSQL, initial...)
		a.Equal(query, "deleted = 0")
		a.Equal(values, []interface{}{sql.Named("owner", "alice")})
		a.Equal(initial, []interface{}{sql.Named("owner", "alice")})
	})
}

func TestArgsEmptySQLNamedArg(t *testing.T) {
	first, second := sql.Named("", 10), sql.Named("", 20)
	owner := sql.Named("owner", "alice")

	t.Run("only non-empty names are deduplicated", func(t *testing.T) {
		a := assert.New(t)
		b := Build("SELECT $?, $?, $?, $?", first, owner, second, owner)
		query, values := b.BuildWithFlavor(MySQL)
		a.Equal(query, "SELECT ?, @owner, ?, @owner")
		a.Equal(values, []interface{}{first, second, owner})
	})

	t.Run("initial and nested positional arguments", func(t *testing.T) {
		a := assert.New(t)
		b := Build("SELECT $?, $?", Build("$?", second), 30)
		query, values := b.BuildWithFlavor(PostgreSQL, first, owner)
		a.Equal(query, "SELECT $2, $3")
		a.Equal(values, []interface{}{first, second, 30, owner})
	})
}

func TestArgsReplaceSQLNamedArg(t *testing.T) {
	a := assert.New(t)
	args := new(Args)
	p := args.Add(sql.Named("old", 10))
	args.Replace(p, 20)

	query, values := args.CompileWithFlavor("SELECT "+p, SQLite)
	a.Equal(query, "SELECT ?")
	a.Equal(values, []interface{}{20})

	// The old name should be available for a new binding.
	q := args.Add(sql.Named("old", 30))
	query, values = args.CompileWithFlavor(p+", "+q, SQLite)
	a.Equal(query, "?, @old")
	a.Equal(values, []interface{}{20, sql.Named("old", 30)})
}

func TestArgsReplacePreservesOtherSQLNamedArgs(t *testing.T) {
	a := assert.New(t)
	args := NewCond().Args
	first := args.Add(sql.Named("x", 1))
	args.Add(sql.Named("x", 2))
	args.Replace(first, sql.Named("y", 3))

	// Both names still have a slot, even when used directly in the SQL.
	query, values := args.Compile("SELECT @y, @x")
	a.Equal(query, "SELECT @y, @x")
	a.Equal(values, []interface{}{sql.Named("y", 3), sql.Named("x", 1)})
}

func TestArgsReplaceWithSQLNamedArg(t *testing.T) {
	a := assert.New(t)
	args := new(Args)
	args.Replace("$0", sql.Named("missing", 1))
	p := args.Add(10)
	args.Replace(p, sql.Named("n", 20))
	args.Replace(p, sql.Named("n", 30))

	_, values := args.Compile("SELECT @n")
	a.Equal(values, []interface{}{sql.Named("n", 30)})
}
