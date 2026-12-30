package sqlbuilder

import (
	"testing"

	"github.com/huandu/go-assert"
)

// A returning column containing $ must not be treated as an arg placeholder,
// matching how Cols and Assign already escape their column names.
func TestReturningEscapesDollarSigns(t *testing.T) {
	a := assert.New(t)

	ib := PostgreSQL.NewInsertBuilder()
	ib.InsertInto("t").Cols("a$1").Values(10).Returning("a$1", "id")
	sql, args := ib.Build()
	a.Equal(sql, "INSERT INTO t (a$1) VALUES ($1) RETURNING a$1, id")
	a.Equal(args, []interface{}{10})

	ub := PostgreSQL.NewUpdateBuilder()
	ub.Update("t").Set(ub.Assign("a$1", 10)).Returning("a$1")
	sql, args = ub.Build()
	a.Equal(sql, "UPDATE t SET a$1 = $1 RETURNING a$1")
	a.Equal(args, []interface{}{10})

	db := PostgreSQL.NewDeleteBuilder()
	db.DeleteFrom("t").Where(db.Equal("id", 1)).Returning("a$1")
	sql, args = db.Build()
	a.Equal(sql, "DELETE FROM t WHERE id = $1 RETURNING a$1")
	a.Equal(args, []interface{}{1})
}
