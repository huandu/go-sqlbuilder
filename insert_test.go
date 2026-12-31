// Copyright 2018 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"fmt"
	"testing"

	"github.com/huandu/go-assert"
)

func ExampleInsertInto() {
	sql, args := InsertInto("demo.user").
		Cols("id", "name", "status").
		Values(4, "Sample", 2).
		Build()

	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT INTO demo.user (id, name, status) VALUES (?, ?, ?)
	// [4 Sample 2]
}

func ExampleInsertIgnoreInto() {
	sql, args := InsertIgnoreInto("demo.user").
		Cols("id", "name", "status").
		Values(4, "Sample", 2).
		Build()

	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT IGNORE INTO demo.user (id, name, status) VALUES (?, ?, ?)
	// [4 Sample 2]
}

func ExampleReplaceInto() {
	sql, args := ReplaceInto("demo.user").
		Cols("id", "name", "status").
		Values(4, "Sample", 2).
		Build()

	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// REPLACE INTO demo.user (id, name, status) VALUES (?, ?, ?)
	// [4 Sample 2]
}

func ExampleInsertBuilder() {
	ib := NewInsertBuilder()
	ib.InsertInto("demo.user")
	ib.Cols("id", "name", "status", "created_at", "updated_at")
	ib.Values(1, "Huan Du", 1, Raw("UNIX_TIMESTAMP(NOW())"))
	ib.Values(2, "Charmy Liu", 1, 1234567890)

	sql, args := ib.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT INTO demo.user (id, name, status, created_at, updated_at) VALUES (?, ?, ?, UNIX_TIMESTAMP(NOW())), (?, ?, ?, ?)
	// [1 Huan Du 1 2 Charmy Liu 1 1234567890]
}

func ExampleInsertBuilder_flavorOracle() {
	ib := Oracle.NewInsertBuilder()
	ib.InsertInto("demo.user")
	ib.Cols("id", "name", "status")
	ib.Values(1, "Huan Du", 1)
	ib.Values(2, "Charmy Liu", 1)

	sql, args := ib.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT ALL INTO demo.user (id, name, status) VALUES (:1, :2, :3) INTO demo.user (id, name, status) VALUES (:4, :5, :6) SELECT 1 from DUAL
	// [1 Huan Du 1 2 Charmy Liu 1]
}

func ExampleInsertBuilder_insertIgnore() {
	ib := NewInsertBuilder()
	ib.InsertIgnoreInto("demo.user")
	ib.Cols("id", "name", "status", "created_at", "updated_at")
	ib.Values(1, "Huan Du", 1, Raw("UNIX_TIMESTAMP(NOW())"))
	ib.Values(2, "Charmy Liu", 1, 1234567890)

	sql, args := ib.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT IGNORE INTO demo.user (id, name, status, created_at, updated_at) VALUES (?, ?, ?, UNIX_TIMESTAMP(NOW())), (?, ?, ?, ?)
	// [1 Huan Du 1 2 Charmy Liu 1 1234567890]
}

func ExampleInsertBuilder_insertIgnore_postgres() {
	ib := PostgreSQL.NewInsertBuilder()
	ib.InsertIgnoreInto("demo.user")
	ib.Cols("id", "name", "status", "created_at")
	ib.Values(1, "Huan Du", 1, Raw("UNIX_TIMESTAMP(NOW())"))
	ib.Values(2, "Charmy Liu", 1, 1234567890)

	sql, args := ib.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT INTO demo.user (id, name, status, created_at) VALUES ($1, $2, $3, UNIX_TIMESTAMP(NOW())), ($4, $5, $6, $7) ON CONFLICT DO NOTHING
	// [1 Huan Du 1 2 Charmy Liu 1 1234567890]
}

func ExampleInsertBuilder_insertIgnore_sqlite() {
	ib := SQLite.NewInsertBuilder()
	ib.InsertIgnoreInto("demo.user")
	ib.Cols("id", "name", "status", "created_at")
	ib.Values(1, "Huan Du", 1, Raw("UNIX_TIMESTAMP(NOW())"))
	ib.Values(2, "Charmy Liu", 1, 1234567890)

	sql, args := ib.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT OR IGNORE INTO demo.user (id, name, status, created_at) VALUES (?, ?, ?, UNIX_TIMESTAMP(NOW())), (?, ?, ?, ?)
	// [1 Huan Du 1 2 Charmy Liu 1 1234567890]
}

func ExampleInsertBuilder_insertIgnore_clickhouse() {
	ib := ClickHouse.NewInsertBuilder()
	ib.InsertIgnoreInto("demo.user")
	ib.Cols("id", "name", "status", "created_at")
	ib.Values(1, "Huan Du", 1, Raw("UNIX_TIMESTAMP(NOW())"))
	ib.Values(2, "Charmy Liu", 1, 1234567890)

	sql, args := ib.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT INTO demo.user (id, name, status, created_at) VALUES (?, ?, ?, UNIX_TIMESTAMP(NOW())), (?, ?, ?, ?)
	// [1 Huan Du 1 2 Charmy Liu 1 1234567890]
}

func ExampleInsertBuilder_replaceInto() {
	ib := NewInsertBuilder()
	ib.ReplaceInto("demo.user")
	ib.Cols("id", "name", "status", "created_at", "updated_at")
	ib.Values(1, "Huan Du", 1, Raw("UNIX_TIMESTAMP(NOW())"))
	ib.Values(2, "Charmy Liu", 1, 1234567890)

	sql, args := ib.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// REPLACE INTO demo.user (id, name, status, created_at, updated_at) VALUES (?, ?, ?, UNIX_TIMESTAMP(NOW())), (?, ?, ?, ?)
	// [1 Huan Du 1 2 Charmy Liu 1 1234567890]
}

func ExampleInsertBuilder_SQL() {
	ib := NewInsertBuilder()
	ib.SQL("/* before */")
	ib.InsertInto("demo.user")
	ib.SQL("PARTITION (p0)")
	ib.Cols("id", "name", "status", "created_at")
	ib.SQL("/* after cols */")
	ib.Values(3, "Shawn Du", 1, 1234567890)
	ib.SQL(ib.Var(Build("ON DUPLICATE KEY UPDATE status = $?", 1)))

	sql, args := ib.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// /* before */ INSERT INTO demo.user PARTITION (p0) (id, name, status, created_at) /* after cols */ VALUES (?, ?, ?, ?) ON DUPLICATE KEY UPDATE status = ?
	// [3 Shawn Du 1 1234567890 1]
}

func ExampleInsertBuilder_SQL_onConflict() {
	ib := InsertInto("inventory").Cols("sku", "quantity").Values("A12", 3)
	// Bind the update argument on the same builder as the inserted values.
	ib.SQL("ON CONFLICT (sku) DO UPDATE SET quantity = inventory.quantity + " + ib.Var(2))
	ib.Returning("quantity")

	sql, args := ib.BuildWithFlavor(PostgreSQL)
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT INTO inventory (sku, quantity) VALUES ($1, $2) ON CONFLICT (sku) DO UPDATE SET quantity = inventory.quantity + $3 RETURNING quantity
	// [A12 3 2]
}

func ExampleInsertBuilder_SQL_onDuplicateKey() {
	ib := InsertInto("inventory").Cols("sku", "quantity").Values("A12", 3)
	ib.SQL("ON DUPLICATE KEY UPDATE quantity = quantity + " + ib.Var(2))

	sql, args := ib.BuildWithFlavor(MySQL)
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT INTO inventory (sku, quantity) VALUES (?, ?) ON DUPLICATE KEY UPDATE quantity = quantity + ?
	// [A12 3 2]
}

func ExampleInsertBuilder_subSelect() {
	ib := NewInsertBuilder()
	ib.InsertInto("demo.user")
	ib.Cols("id", "name")
	sb := ib.Select("id", "name").From("demo.test")
	sb.Where(sb.EQ("id", 1))

	sql, args := ib.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT INTO demo.user (id, name) SELECT id, name FROM demo.test WHERE id = ?
	// [1]
}

func ExampleInsertBuilder_subSelect_oracle() {
	ib := Oracle.NewInsertBuilder()
	ib.InsertInto("demo.user")
	ib.Cols("id", "name")
	sb := ib.Select("id", "name").From("demo.test")
	sb.Where(sb.EQ("id", 1))

	sql, args := ib.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT INTO demo.user (id, name) SELECT id, name FROM demo.test WHERE id = :1
	// [1]
}

func ExampleInsertBuilder_subSelect_informix() {
	ib := Informix.NewInsertBuilder()
	ib.InsertInto("demo.user")
	ib.Cols("id", "name")
	sb := ib.Select("id", "name").From("demo.test")
	sb.Where(sb.EQ("id", 1))

	sql, args := ib.Build()
	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT INTO demo.user (id, name) SELECT id, name FROM demo.test WHERE id = ?
	// [1]
}

func ExampleInsertBuilder_NumValue() {
	ib := NewInsertBuilder()
	ib.InsertInto("demo.user")
	ib.Cols("id", "name")
	ib.Values(1, "Huan Du")
	ib.Values(2, "Charmy Liu")

	// Count the number of values.
	fmt.Println(ib.NumValue())

	// Output:
	// 2
}

func ExampleInsertBuilder_Returning() {
	sql, args := InsertInto("user").
		Cols("name").Values("Huan Du").
		Returning("id").
		BuildWithFlavor(PostgreSQL)

	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// INSERT INTO user (name) VALUES ($1) RETURNING id
	// [Huan Du]
}

func TestInsertBuilderReturning(test *testing.T) {
	a := assert.New(test)
	ib := InsertInto("user").
		Cols("name").Values("Huan Du").
		Returning("id")

	sql, _ := ib.BuildWithFlavor(MySQL)
	a.Equal("INSERT INTO user (name) VALUES (?)", sql)

	sql, _ = ib.BuildWithFlavor(PostgreSQL)
	a.Equal("INSERT INTO user (name) VALUES ($1) RETURNING id", sql)

	sql, _ = ib.BuildWithFlavor(SQLite)
	a.Equal("INSERT INTO user (name) VALUES (?) RETURNING id", sql)

	sql, _ = ib.BuildWithFlavor(SQLServer)
	a.Equal("INSERT INTO user (name) OUTPUT INSERTED.id VALUES (@p1)", sql)

	sql, _ = ib.BuildWithFlavor(CQL)
	a.Equal("INSERT INTO user (name) VALUES (?)", sql)

	sql, _ = ib.BuildWithFlavor(ClickHouse)
	a.Equal("INSERT INTO user (name) VALUES (?)", sql)

	sql, _ = ib.BuildWithFlavor(Presto)
	a.Equal("INSERT INTO user (name) VALUES (?)", sql)

	sql, _ = ib.BuildWithFlavor(Oracle)
	a.Equal("INSERT INTO user (name) VALUES (:1)", sql)

	sql, _ = ib.BuildWithFlavor(Informix)
	a.Equal("INSERT INTO user (name) VALUES (?)", sql)
}

func TestInsertBuilderGetFlavor(t *testing.T) {
	a := assert.New(t)
	ib := newInsertBuilder()

	ib.SetFlavor(PostgreSQL)
	flavor := ib.Flavor()
	a.Equal(PostgreSQL, flavor)

	ibClick := ClickHouse.NewInsertBuilder()
	flavor = ibClick.Flavor()
	a.Equal(ClickHouse, flavor)
}

func TestIssue200(t *testing.T) {
	a := assert.New(t)
	ib := PostgreSQL.NewInsertBuilder()
	ib.InsertIgnoreInto("table")
	ib.Cols("data")
	sb := ib.Select("id", "data").From("table")
	sb.Where(sb.Equal("id", 1))

	query, _ := ib.Build()
	a.Equal(query, "INSERT INTO table (data) SELECT id, data FROM table WHERE id = $1 ON CONFLICT DO NOTHING")
}

func TestInsertBuilderClone(t *testing.T) {
	a := assert.New(t)

	ib := InsertInto("demo.user").Cols("id", "name")
	ib.Values(1, "A")

	clone := ib.Clone()

	s1, args1 := ib.Build()
	s2, args2 := clone.Build()
	a.Equal(s1, s2)
	a.Equal(args1, args2)

	// mutate clone and verify original unchanged
	clone.Values(2, "B")
	a.NotEqual(ib.String(), clone.String())
}

func TestInsertBuilderBuildWithDifferentFlavor(t *testing.T) {
	for _, tc := range []struct {
		name          string
		stored, build Flavor
		want          string
	}{
		{"MySQL to Oracle", MySQL, Oracle, "INSERT ALL INTO t (id) VALUES (:1) INTO t (id) VALUES (:2) SELECT 1 from DUAL"},
		{"Oracle to MySQL", Oracle, MySQL, "INSERT INTO t (id) VALUES (?), (?)"},
		{"Oracle unchanged", Oracle, Oracle, "INSERT ALL INTO t (id) VALUES (:1) INTO t (id) VALUES (:2) SELECT 1 from DUAL"},
		{"MySQL unchanged", MySQL, MySQL, "INSERT INTO t (id) VALUES (?), (?)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := assert.New(t)
			ib := tc.stored.NewInsertBuilder()
			ib.InsertInto("t").Cols("id").Values(1).Values(2)
			sql, args := ib.BuildWithFlavor(tc.build)
			a.Equal(tc.want, sql)
			a.Equal([]interface{}{1, 2}, args)
			a.Equal(tc.stored, ib.Flavor())
		})
	}
}

func TestInsertIgnoreBuildWithFlavor(t *testing.T) {
	for _, tc := range []struct {
		stored, build Flavor
		want          string
	}{
		{MySQL, PostgreSQL, "INSERT INTO dst (id) VALUES ($1) ON CONFLICT DO NOTHING RETURNING id"},
		{MySQL, SQLite, "INSERT OR IGNORE INTO dst (id) VALUES (?) RETURNING id"},
		{PostgreSQL, SQLite, "INSERT OR IGNORE INTO dst (id) VALUES (?) RETURNING id"},
		{SQLite, MySQL, "INSERT IGNORE INTO dst (id) VALUES (?)"},
	} {
		t.Run(tc.stored.String()+" to "+tc.build.String(), func(t *testing.T) {
			a := assert.New(t)
			ib := tc.stored.NewInsertBuilder().InsertIgnoreInto("dst").Cols("id").Values(7).Returning("id")
			original := ib.String()
			sql, args := ib.BuildWithFlavor(tc.build)
			a.Equal(tc.want, sql)
			a.Equal([]interface{}{7}, args)
			a.Equal(original, ib.String())
		})
	}

	t.Run("select after SetFlavor", func(t *testing.T) {
		a := assert.New(t)
		ib := MySQL.NewInsertBuilder().InsertIgnoreInto("dst").Cols("id")
		sb := ib.Select("id").From("src")
		sb.Where(sb.GT("id", 7))
		ib.SQL("RETURNING id")
		ib.SetFlavor(PostgreSQL)

		sql, args := ib.Build()
		a.Equal("INSERT INTO dst (id) SELECT id FROM src WHERE id > $1 ON CONFLICT DO NOTHING RETURNING id", sql)
		a.Equal([]interface{}{7}, args)
	})
}

func TestInsertBuilderSQLAfterSelect(t *testing.T) {
	t.Run("PostgreSQL", func(t *testing.T) {
		a := assert.New(t)
		ib := PostgreSQL.NewInsertBuilder().InsertInto("dst").Cols("id")
		ib.SQL("/* before select */")
		sb := ib.Select("id").From("src")
		sb.Where(sb.GT("id", 7))
		ib.SQL("ON CONFLICT (id) DO NOTHING")
		ib.Returning("id").SQL("/* after returning */")

		sql, args := ib.Build()
		a.Equal("INSERT INTO dst (id) /* before select */ SELECT id FROM src WHERE id > $1 ON CONFLICT (id) DO NOTHING RETURNING id /* after returning */", sql)
		a.Equal([]interface{}{7}, args)
	})

	t.Run("MySQL without columns", func(t *testing.T) {
		a := assert.New(t)
		ib := MySQL.NewInsertBuilder().InsertInto("dst")
		ib.SQL("/* before select */")
		sb := ib.Select("id").From("src")
		sb.Where(sb.GT("id", 7))
		ib.SQL(ib.Var(Build("ON DUPLICATE KEY UPDATE id = $?", 9)))

		sql, args := ib.Build()
		a.Equal("INSERT INTO dst /* before select */ SELECT id FROM src WHERE id > ? ON DUPLICATE KEY UPDATE id = ?", sql)
		a.Equal([]interface{}{7, 9}, args)
	})

	t.Run("raw returning", func(t *testing.T) {
		a := assert.New(t)
		ib := PostgreSQL.NewInsertBuilder().InsertInto("dst").Cols("id")
		ib.Select("id").From("src")
		ib.SQL("RETURNING id")

		sql, args := ib.Build()
		a.Equal("INSERT INTO dst (id) SELECT id FROM src RETURNING id", sql)
		a.Equal(0, len(args))
	})

	t.Run("SQLServer output", func(t *testing.T) {
		a := assert.New(t)
		ib := SQLServer.NewInsertBuilder().InsertInto("dst").Cols("id")
		ib.Returning("id").SQL("/* after output */")
		sb := ib.Select("id").From("src")
		sb.Where(sb.GT("id", 7))
		ib.SQL("/* after select */")

		sql, args := ib.Build()
		a.Equal("INSERT INTO dst (id) OUTPUT INSERTED.id /* after output */ SELECT id FROM src WHERE id > @p1 /* after select */", sql)
		a.Equal([]interface{}{7}, args)
	})

	t.Run("values", func(t *testing.T) {
		a := assert.New(t)
		ib := PostgreSQL.NewInsertBuilder().InsertInto("dst").Cols("id")
		ib.SQL("/* before values */")
		ib.Values(7).SQL("ON CONFLICT (id) DO NOTHING")
		ib.Returning("id").SQL("/* after returning */")

		sql, args := ib.Build()
		a.Equal("INSERT INTO dst (id) /* before values */ VALUES ($1) ON CONFLICT (id) DO NOTHING RETURNING id /* after returning */", sql)
		a.Equal([]interface{}{7}, args)
	})

	// SELECT takes precedence over VALUES except for multi-row INSERT ALL.
	t.Run("select with existing values", func(t *testing.T) {
		a := assert.New(t)
		ib := PostgreSQL.NewInsertBuilder().InsertInto("dst").Cols("id")
		ib.Values(99).SQL("ON CONFLICT (id) DO NOTHING")
		ib.Select("id").From("src")
		ib.SQL("RETURNING id")

		sql, args := ib.Build()
		a.Equal("INSERT INTO dst (id) SELECT id FROM src ON CONFLICT (id) DO NOTHING RETURNING id", sql)
		a.Equal(0, len(args))
	})

	t.Run("insert ignore with raw returning", func(t *testing.T) {
		a := assert.New(t)
		ib := PostgreSQL.NewInsertBuilder().InsertIgnoreInto("dst").Cols("id")
		sb := ib.Select("id").From("src")
		sb.Where(sb.GT("id", 7))
		ib.SQL("RETURNING id")

		sql, args := ib.Build()
		a.Equal("INSERT INTO dst (id) SELECT id FROM src WHERE id > $1 ON CONFLICT DO NOTHING RETURNING id", sql)
		a.Equal([]interface{}{7}, args)
	})

	t.Run("Oracle multi-row", func(t *testing.T) {
		a := assert.New(t)
		ib := Oracle.NewInsertBuilder().InsertInto("dst").Cols("id").Values(1).Values(2)
		ib.Select("id").From("src")
		ib.SQL("/* suffix */")

		sql, args := ib.Build()
		a.Equal("INSERT ALL INTO dst (id) VALUES (:1) INTO dst (id) VALUES (:2) SELECT 1 from DUAL /* suffix */", sql)
		a.Equal([]interface{}{1, 2}, args)
	})

	t.Run("Oracle multi-row flavor override", func(t *testing.T) {
		a := assert.New(t)
		ib := MySQL.NewInsertBuilder().InsertInto("dst").Cols("id").Values(1).Values(2)
		sb := ib.Select("id").From("src")
		sb.Where(sb.GT("id", 7))
		ib.SQL(ib.Var(Build("WHERE 1 = $?", 3)))

		sql, args := ib.BuildWithFlavor(Oracle)
		a.Equal("INSERT ALL INTO dst (id) VALUES (:1) INTO dst (id) VALUES (:2) SELECT 1 from DUAL WHERE 1 = :3", sql)
		a.Equal([]interface{}{1, 2, 3}, args)
	})
}

func TestInsertBuilderSQLAfterSelectClone(t *testing.T) {
	a := assert.New(t)
	ib := PostgreSQL.NewInsertBuilder().InsertInto("dst").Cols("id")
	sb := ib.Select("id").From("src")
	sb.Where(sb.GT("id", 7))
	ib.SQL("/* after select */")

	cloned := ib.Clone()
	ib.SQL("ON CONFLICT (id) DO NOTHING")
	cloned.SQL("RETURNING id")

	sql, args := ib.Build()
	a.Equal("INSERT INTO dst (id) SELECT id FROM src WHERE id > $1 /* after select */ ON CONFLICT (id) DO NOTHING", sql)
	a.Equal([]interface{}{7}, args)

	sql, args = cloned.Build()
	a.Equal("INSERT INTO dst (id) SELECT id FROM src WHERE id > $1 /* after select */ RETURNING id", sql)
	a.Equal([]interface{}{7}, args)
}

func BenchmarkOracleInsertAll(b *testing.B) {
	ib := Oracle.NewInsertBuilder()
	ib.InsertInto("events").Cols("id", "name", "active")
	for i := 0; i < 250; i++ {
		ib.Values(i, "login", true)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ib.Build()
	}
}
