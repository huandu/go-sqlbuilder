// Copyright 2018 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/huandu/go-assert"
)

func ExampleWhereClause() {
	// Build a SQL to select a user from database.
	sb := Select("name", "level").From("users")
	sb.Where(
		sb.Equal("id", 1234),
	)
	sql, args := sb.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Query database with the sql and update this user's level...

	ub := Update("users")
	ub.Set(
		ub.Add("level", 10),
	)

	// The WHERE clause of UPDATE should be the same as the WHERE clause of SELECT.
	ub.WhereClause = sb.WhereClause

	sql, args = ub.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// SELECT name, level FROM users WHERE id = ?
	// [1234]
	// UPDATE users SET level = level + ? WHERE id = ?
	// [10 1234]
}

func ExampleWhereClause_sharedAmongBuilders() {
	// A WhereClause can be shared among builders.
	// However, as it's not thread-safe, don't use it in a concurrent environment.
	sb1 := Select("level").From("users")
	sb2 := Select("status").From("users")

	// Share the same WhereClause between sb1 and sb2.
	whereClause := NewWhereClause()
	sb1.WhereClause = whereClause
	sb2.WhereClause = whereClause

	// The Where method in sb1 and sb2 will update the same WhereClause.
	// When we call sb1.Where(), the WHERE clause in sb2 will also be updated.
	sb1.Where(
		sb1.Like("name", "Charmy%"),
	)

	// We can get a copy of the WhereClause.
	// The copy is independent from the original.
	sb3 := Select("name").From("users")
	sb3.WhereClause = CopyWhereClause(whereClause)

	// Adding more expressions to sb1 and sb2 will not affect sb3.
	sb2.Where(
		sb2.In("status", 1, 2, 3),
	)

	// Adding more expressions to sb3 will not affect sb1 and sb2.
	sb3.Where(
		sb3.GreaterEqualThan("level", 10),
	)

	sql1, args1 := sb1.Build()
	sql2, args2 := sb2.Build()
	sql3, args3 := sb3.Build()

	fmt.Println(sql1)
	fmt.Println(args1)
	fmt.Println(sql2)
	fmt.Println(args2)
	fmt.Println(sql3)
	fmt.Println(args3)

	// Output:
	// SELECT level FROM users WHERE name LIKE ? AND status IN (?, ?, ?)
	// [Charmy% 1 2 3]
	// SELECT status FROM users WHERE name LIKE ? AND status IN (?, ?, ?)
	// [Charmy% 1 2 3]
	// SELECT name FROM users WHERE name LIKE ? AND level >= ?
	// [Charmy% 10]
}

func ExampleWhereClause_clearWhereClause() {
	db := DeleteFrom("users")
	db.Where(
		db.GreaterThan("level", 10),
	)

	sql, args := db.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Clear WHERE clause.
	db.WhereClause = nil
	sql, args = db.Build()
	fmt.Println(sql)
	fmt.Println(args)

	db.Where(
		db.Equal("id", 1234),
	)
	sql, args = db.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// DELETE FROM users WHERE level > ?
	// [10]
	// DELETE FROM users
	// []
	// DELETE FROM users WHERE id = ?
	// [1234]
}

func ExampleWhereClause_AddWhereExpr() {
	// WhereClause can be used as a standalone builder to build WHERE clause.
	// It's recommended to use it with Cond.
	whereClause := NewWhereClause()
	cond := NewCond()

	whereClause.AddWhereExpr(
		cond.Args,
		cond.In("name", "Charmy", "Huan"),
		cond.LessEqualThan("level", 10),
	)

	// Set the flavor of the WhereClause to PostgreSQL.
	whereClause.SetFlavor(PostgreSQL)

	sql, args := whereClause.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Use this WhereClause in another builder.
	sb := MySQL.NewSelectBuilder()
	sb.Select("name", "level").From("users")
	sb.WhereClause = whereClause

	// The flavor of sb overrides the flavor of the WhereClause.
	sql, args = sb.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// WHERE name IN ($1, $2) AND level <= $3
	// [Charmy Huan 10]
	// SELECT name, level FROM users WHERE name IN (?, ?) AND level <= ?
	// [Charmy Huan 10]
}

func ExampleWhereClause_AddWhereClause() {
	sb := Select("level").From("users")
	sb.Where(
		sb.Equal("id", 1234),
	)

	sql, args := sb.Build()
	fmt.Println(sql)
	fmt.Println(args)

	ub := Update("users")
	ub.Set(
		ub.Add("level", 10),
	)

	// Copy the WHERE clause of sb into ub and add more expressions.
	ub.AddWhereClause(sb.WhereClause).Where(
		ub.Equal("deleted", 0),
	)

	sql, args = ub.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// SELECT level FROM users WHERE id = ?
	// [1234]
	// UPDATE users SET level = level + ? WHERE id = ? AND deleted = ?
	// [10 1234 0]
}

func TestWhereClauseSharedInstances(t *testing.T) {
	a := assert.New(t)
	sb := Select("*").From("t")
	ub := Update("t").Set("foo = 1")
	db := DeleteFrom("t")

	whereClause := NewWhereClause()
	sb.WhereClause = whereClause
	ub.WhereClause = whereClause
	db.WhereClause = whereClause
	sb.Where(sb.Equal("id", 123))
	a.Equal(sb.String(), "SELECT * FROM t WHERE id = ?")
	a.Equal(ub.String(), "UPDATE t SET foo = 1 WHERE id = ?")
	a.Equal(db.String(), "DELETE FROM t WHERE id = ?")

	// Add more WhereClause.
	cond := NewCond()
	moreWhereClause := NewWhereClause().AddWhereExpr(
		cond.Args,
		cond.GreaterEqualThan("credit", 100),
	)

	// The moreWhereClause is added to whereClause.
	// All builders sharing the same WhereClause will have the same new cluase.
	sb.AddWhereClause(moreWhereClause)
	a.Equal(sb.String(), "SELECT * FROM t WHERE id = ? AND credit >= ?")
	a.Equal(ub.String(), "UPDATE t SET foo = 1 WHERE id = ? AND credit >= ?")
	a.Equal(db.String(), "DELETE FROM t WHERE id = ? AND credit >= ?")

	// Copied WhereClause is independent from the original.
	ub.WhereClause = CopyWhereClause(whereClause)
	ub.Where(ub.GreaterEqualThan("level", 10))
	db.Where(db.In("status", 1, 2))
	a.Equal(sb.String(), "SELECT * FROM t WHERE id = ? AND credit >= ? AND status IN (?, ?)")
	a.Equal(ub.String(), "UPDATE t SET foo = 1 WHERE id = ? AND credit >= ? AND level >= ?")
	a.Equal(db.String(), "DELETE FROM t WHERE id = ? AND credit >= ? AND status IN (?, ?)")

	// Clear the WhereClause and add new where clause and expressions.
	db.WhereClause = nil
	db.AddWhereClause(ub.WhereClause)
	db.AddWhereExpr(db.Args, db.Equal("deleted", 0))
	a.Equal(sb.String(), "SELECT * FROM t WHERE id = ? AND credit >= ? AND status IN (?, ?)")
	a.Equal(ub.String(), "UPDATE t SET foo = 1 WHERE id = ? AND credit >= ? AND level >= ?")
	a.Equal(db.String(), "DELETE FROM t WHERE id = ? AND credit >= ? AND level >= ? AND deleted = ?")

	// Nested WhereClause.
	ub.Where(ub.NotIn("id", sb))
	sb.Where(sb.NotEqual("flag", "normal"))
	a.Equal(ub.String(), "UPDATE t SET foo = 1 WHERE id = ? AND credit >= ? AND level >= ? AND id NOT IN (SELECT * FROM t WHERE id = ? AND credit >= ? AND status IN (?, ?) AND flag <> ?)")
}

func TestEmptyWhereExpr(t *testing.T) {
	a := assert.New(t)
	blankExprs := []string{"", ""}
	sb := Select("*").From("t").Where(blankExprs...)
	ub := Update("t").Set("foo = 1").Where(blankExprs...)
	db := DeleteFrom("t").Where(blankExprs...)

	a.Equal(sb.String(), "SELECT * FROM t")
	a.Equal(ub.String(), "UPDATE t SET foo = 1")
	a.Equal(db.String(), "DELETE FROM t")
}

func TestEmptyStringsWhere(t *testing.T) {
	a := assert.New(t)
	emptyExpr := []string{"", "", ""}

	sb := Select("*").From("t").Where(emptyExpr...)
	ub := Update("t").Set("foo = 1").Where(emptyExpr...)
	db := DeleteFrom("t").Where(emptyExpr...)

	a.Equal(sb.String(), "SELECT * FROM t")
	a.Equal(ub.String(), "UPDATE t SET foo = 1")
	a.Equal(db.String(), "DELETE FROM t")
}

func TestEmptyAddWhereExpr(t *testing.T) {
	a := assert.New(t)
	var emptyExpr []string
	sb := Select("*").From("t")
	ub := Update("t").Set("foo = 1")
	db := DeleteFrom("t")

	cond := NewCond()
	whereClause := NewWhereClause().AddWhereExpr(
		cond.Args,
		emptyExpr...,
	)

	sb.AddWhereClause(whereClause)
	ub.AddWhereClause(whereClause)
	db.AddWhereClause(whereClause)

	a.Equal(sb.String(), "SELECT * FROM t ")
	a.Equal(ub.String(), "UPDATE t SET foo = 1 ")
	a.Equal(db.String(), "DELETE FROM t ")
}

func TestEmptyStringsWhereAddWhereExpr(t *testing.T) {
	a := assert.New(t)
	emptyExpr := []string{"", "", ""}
	sb := Select("*").From("t")
	ub := Update("t").Set("foo = 1")
	db := DeleteFrom("t")

	cond := NewCond()
	whereClause := NewWhereClause().AddWhereExpr(
		cond.Args,
		emptyExpr...,
	)

	sb.AddWhereClause(whereClause)
	ub.AddWhereClause(whereClause)
	db.AddWhereClause(whereClause)

	a.Equal(sb.String(), "SELECT * FROM t ")
	a.Equal(ub.String(), "UPDATE t SET foo = 1 ")
	a.Equal(db.String(), "DELETE FROM t ")
}

func TestWhereClauseGetFlavor(t *testing.T) {
	a := assert.New(t)
	wc := NewWhereClause()
	wc.SetFlavor(PostgreSQL)
	flavor := wc.Flavor()
	a.Equal(PostgreSQL, flavor)
}

func TestWhereClauseCondReusesNamedArguments(t *testing.T) {
	for _, referenced := range []bool{true, false} {
		t.Run(fmt.Sprintf("referenced=%v", referenced), func(t *testing.T) {
			a := assert.New(t)
			cond := NewCond()
			first := cond.Var(sql.Named("name", "Alice"))
			second := cond.Var(sql.Named("name", "ignored"))
			wc := NewWhereClause()
			if referenced {
				wc.AddWhereExpr(cond.Args, "owner = "+first, "editor = "+second)
			} else {
				wc.AddWhereExpr(cond.Args, "owner = @name AND editor = @name")
			}
			query, args := wc.BuildWithFlavor(SQLServer)
			a.Equal("WHERE owner = @name AND editor = @name", query)
			a.Equal([]interface{}{sql.Named("name", "Alice")}, args)
		})
	}
}

func TestWhereClauseCopyGetFlavor(t *testing.T) {
	a := assert.New(t)

	wc := NewWhereClause()
	wc.SetFlavor(PostgreSQL)

	wcCopy := CopyWhereClause(wc)
	flavor := wcCopy.Flavor()
	a.Equal(PostgreSQL, flavor)
}

func TestCopyWhereClauseIndependentAppends(t *testing.T) {
	a := assert.New(t)
	cond := NewCond()
	original := NewWhereClause()
	for i := 0; i < 3; i++ {
		original.AddWhereExpr(cond.Args, cond.Equal("id", i))
	}
	copied := CopyWhereClause(original)
	copied.AddWhereExpr(cond.Args, cond.Equal("role", "admin"))
	original.AddWhereExpr(cond.Args, cond.Equal("active", true))
	query, args := copied.BuildWithFlavor(MySQL)
	a.Equal("WHERE id = ? AND id = ? AND id = ? AND role = ?", query)
	a.Equal([]interface{}{0, 1, 2, "admin"}, args)

	query, args = original.BuildWithFlavor(MySQL)
	a.Equal("WHERE id = ? AND id = ? AND id = ? AND active = ?", query)
	a.Equal([]interface{}{0, 1, 2, true}, args)
}

func TestAddWhereClauseIndependentAppends(t *testing.T) {
	a := assert.New(t)
	cond := NewCond()
	base := NewWhereClause()
	base.AddWhereExpr(cond.Args, cond.Equal("tenant_id", 1))
	base.AddWhereExpr(cond.Args, cond.IsNull("deleted_at"))
	base.AddWhereExpr(cond.Args, cond.Equal("status", "active"))

	byOwner := NewWhereClause().AddWhereClause(base).AddWhereExpr(cond.Args, cond.Equal("owner_id", 7))
	byTeam := NewWhereClause().AddWhereClause(base).AddWhereExpr(cond.Args, cond.Equal("team_id", 9))

	query, args := byOwner.BuildWithFlavor(MySQL)
	a.Equal("WHERE tenant_id = ? AND deleted_at IS NULL AND status = ? AND owner_id = ?", query)
	a.Equal([]interface{}{1, "active", 7}, args)

	query, args = byTeam.BuildWithFlavor(MySQL)
	a.Equal("WHERE tenant_id = ? AND deleted_at IS NULL AND status = ? AND team_id = ?", query)
	a.Equal([]interface{}{1, "active", 9}, args)
}

func TestBuildersDoNotShareSliceArguments(t *testing.T) {
	a := assert.New(t)

	// Leave spare capacity, like a slice that is built with append.
	shared := append(make([]string, 0, 4), "a", "b")

	sb1 := Select(shared...).From("t").SelectMore("c")
	sb2 := Select(shared...).From("t").SelectMore("d")
	a.Equal("SELECT a, b, c FROM t", sb1.String())
	a.Equal("SELECT a, b, d FROM t", sb2.String())

	sb1 = Select("*").From("t").Where(shared...).Where("c")
	sb2 = Select("*").From("t").Where(shared...).Where("d")
	a.Equal("SELECT * FROM t WHERE a AND b AND c", sb1.String())
	a.Equal("SELECT * FROM t WHERE a AND b AND d", sb2.String())

	ub1 := Update("t").Set(shared...).SetMore("c")
	ub2 := Update("t").Set(shared...).SetMore("d")
	a.Equal("UPDATE t SET a, b, c", ub1.String())
	a.Equal("UPDATE t SET a, b, d", ub2.String())

	ub1 = Update("t").Set("x = 1").OrderBy(shared...).OrderByAsc("c")
	ub2 = Update("t").Set("x = 1").OrderBy(shared...).OrderByDesc("d")
	a.Equal("UPDATE t SET x = 1 ORDER BY a, b, c ASC", ub1.String())
	a.Equal("UPDATE t SET x = 1 ORDER BY a, b, d DESC", ub2.String())

	db1 := DeleteFrom("t").OrderBy(shared...).OrderByAsc("c")
	db2 := DeleteFrom("t").OrderBy(shared...).OrderByDesc("d")
	a.Equal("DELETE FROM t ORDER BY a, b, c ASC", db1.String())
	a.Equal("DELETE FROM t ORDER BY a, b, d DESC", db2.String())

	un1 := Union(Select("a").From("t")).OrderBy(shared...).OrderByAsc("c")
	un2 := Union(Select("a").From("t")).OrderBy(shared...).OrderByDesc("d")
	a.Equal("(SELECT a FROM t) ORDER BY a, b, c ASC", un1.String())
	a.Equal("(SELECT a FROM t) ORDER BY a, b, d DESC", un2.String())
}

func TestEmptyWhereClauseKeepsArgs(t *testing.T) {
	a := assert.New(t)

	sb := PostgreSQL.NewSelectBuilder()
	sb.Select("*").From("user").Join("team", sb.Equal("team.kind", "core"))
	sb.AddWhereClause(NewWhereClause()).GroupBy("user.id").Having(sb.GreaterThan("COUNT(*)", 1))
	query, args := sb.Build()
	a.Equal("SELECT * FROM user JOIN team ON team.kind = $1  GROUP BY user.id HAVING COUNT(*) > $2", query)
	a.Equal([]interface{}{"core", 1}, args)

	ub := MySQL.NewUpdateBuilder()
	ub.Update("user").Set(ub.Assign("status", "active"))
	ub.AddWhereClause(NewWhereClause()).Limit(10)
	query, args = ub.Build()
	a.Equal("UPDATE user SET status = ?  LIMIT ?", query)
	a.Equal([]interface{}{"active", 10}, args)

	db := PostgreSQL.NewDeleteBuilder()
	db.With(With(CTETable("old").As(Buildf("SELECT id FROM user WHERE age > %v", 90))))
	db.DeleteFrom("user").AddWhereClause(NewWhereClause())
	_, args = db.Build()
	a.Equal([]interface{}{90}, args)

	query, args = NewWhereClause().Build()
	a.Equal("", query)
	a.Equal(0, len(args))
}

func TestBuildersCopyTableJoinAndReturningSlices(t *testing.T) {
	a := assert.New(t)
	names := []string{"a"}
	builders := []Builder{}

	sb := PostgreSQL.NewSelectBuilder()
	builders = append(builders, sb.Select("id").From(names...).Join("t", names...).ForUpdate(names...))
	shared := PostgreSQL.NewSelectBuilder()
	builders = append(builders, shared.Select("id").From("t").ForShare(names...))

	ib := PostgreSQL.NewInsertBuilder()
	builders = append(builders, ib.InsertInto("t").Values(1).Returning(names...))

	ub := PostgreSQL.NewUpdateBuilder()
	ub.Update(names...).Set("x = 1").From(names...).Returning(names...)
	builders = append(builders, ub)

	db := PostgreSQL.NewDeleteBuilder()
	db.DeleteFrom(names...).Using(names...).Returning(names...)
	builders = append(builders, db, CTETable("c", names...).As(Select("1")))

	before := make([]string, 0, len(builders))

	for _, b := range builders {
		sql, _ := b.Build()
		before = append(before, sql)
	}

	names[0] = "b"

	for i, b := range builders {
		sql, _ := b.Build()
		a.Equal(sql, before[i])
	}
}

func TestSQLAfterAddWhereClause(t *testing.T) {
	a := assert.New(t)
	cond := NewCond()
	active := NewWhereClause().AddWhereExpr(cond.Args, cond.Equal("status", 1))

	sb := Select("id").From("user").AddWhereClause(active).SQL("/* after where */").OrderBy("id")
	sql, args := sb.Build()
	a.Equal(sql, "SELECT id FROM user WHERE status = ? /* after where */ ORDER BY id")
	a.Equal(args, []interface{}{1})

	ub := Update("user").Set("level = 1").AddWhereClause(active).SQL("/* after where */").Limit(10)
	sql, args = ub.Build()
	a.Equal(sql, "UPDATE user SET level = 1 WHERE status = ? /* after where */ LIMIT ?")
	a.Equal(args, []interface{}{1, 10})

	db := DeleteFrom("user").AddWhereClause(active).SQL("/* after where */").Limit(10)
	sql, args = db.Build()
	a.Equal(sql, "DELETE FROM user WHERE status = ? /* after where */ LIMIT ?")
	a.Equal(args, []interface{}{1, 10})

	// Like Where, adding nothing leaves the position unchanged.
	sb = Select("id").From("user").AddWhereClause(nil).AddWhereClause(NewWhereClause()).SQL("/* after from */")
	sb.Where("status = 1")
	a.Equal(sb.String(), "SELECT id FROM user /* after from */ WHERE status = 1")
}
