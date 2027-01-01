// Copyright 2018 Huan Du. All rights reserved.
// Licensed under the MIT license that can be found in the LICENSE file.

package sqlbuilder

import (
	"database/sql/driver"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/huandu/go-assert"
)

func TestEscape(t *testing.T) {
	a := assert.New(t)
	cases := map[string]string{
		"foo":  "foo",
		"$foo": "$$foo",
		"$$$":  "$$$$$$",
	}
	var inputs, expects []string

	for s, expected := range cases {
		inputs = append(inputs, s)
		expects = append(expects, expected)
		actual := Escape(s)

		a.Equal(actual, expected)
	}

	actuals := EscapeAll(inputs...)
	a.Equal(actuals, expects)
}

func TestFlatten(t *testing.T) {
	a := assert.New(t)
	cases := [][2]interface{}{
		{
			"foo",
			[]interface{}{"foo"},
		},
		{
			[]int{1, 2, 3},
			[]interface{}{1, 2, 3},
		},
		{
			[]interface{}{"abc", []int{1, 2, 3}, [3]string{"def", "ghi"}},
			[]interface{}{"abc", 1, 2, 3, "def", "ghi", ""},
		},
	}

	for _, c := range cases {
		input, expected := c[0], c[1]
		actual := Flatten(input)

		a.Equal(actual, expected)
	}
}

// arrayValuer is an array with a Value method, like uuid.UUID.
type arrayValuer [16]byte

func (v arrayValuer) Value() (driver.Value, error) {
	return hex.EncodeToString(v[:]), nil
}

// sliceValuer is a slice with a Value method, like pq.StringArray.
type sliceValuer []string

func (v sliceValuer) Value() (driver.Value, error) {
	return fmt.Sprint([]string(v)), nil
}

func TestFlattenKeepsSingleValues(t *testing.T) {
	a := assert.New(t)
	id1, id2 := arrayValuer{1}, arrayValuer{2}
	key1, key2 := []byte("key1"), []byte("key2")
	cases := [][2]interface{}{
		{id1, []interface{}{id1}},
		{[]arrayValuer{id1, id2}, []interface{}{id1, id2}},
		{[]interface{}{"foo", id1, []arrayValuer{id2}}, []interface{}{"foo", id1, id2}},
		{[][]byte{key1, nil, key2}, []interface{}{key1, []byte(nil), key2}},

		// These are still lists.
		{[]uint8{1, 2}, []interface{}{uint8(1), uint8(2)}},
		{[][2]int{{1, 2}, {3, 4}}, []interface{}{1, 2, 3, 4}},
		{[]interface{}{sliceValuer{"foo", "bar"}}, []interface{}{"foo", "bar"}},
	}

	for _, c := range cases {
		input, expected := c[0], c[1]
		actual := Flatten(input)

		a.Equal(actual, expected)
	}

	sb := Select("name").From("user")
	sb.Where(
		sb.In("id", Flatten([]arrayValuer{id1, id2})...),
		sb.In("key", List([][]byte{key1, key2})),
	)
	sql, args := sb.Build()
	a.Equal(sql, "SELECT name FROM user WHERE id IN (?, ?) AND key IN (?, ?)")
	a.Equal(args, []interface{}{id1, id2, key1, key2})
}

func TestTuple(t *testing.T) {
	a := assert.New(t)
	cases := []struct {
		values   []interface{}
		expected string
	}{
		{
			nil,
			"()",
		},
		{
			[]interface{}{1, "bar", nil, Tuple("foo", Tuple(2, "baz"))},
			"(1, 'bar', NULL, ('foo', (2, 'baz')))",
		},
	}

	for _, c := range cases {
		sql, args := Build("$?", Tuple(c.values...)).Build()
		actual, err := DefaultFlavor.Interpolate(sql, args)
		a.NilError(err)
		a.Equal(actual, c.expected)
	}
}

func TestTupleCopiesValues(t *testing.T) {
	row := []interface{}{1, "one"}
	first := Tuple(row...)
	row[0], row[1] = 2, "two"

	sql, args := Build("VALUES $?, $?", first, Tuple(row...)).Build()
	a := assert.New(t)
	a.Equal(sql, "VALUES (?, ?), (?, ?)")
	a.Equal(args, []interface{}{1, "one", 2, "two"})
}

func ExampleTuple() {
	sb := Select("id", "name").From("user")
	sb.Where(
		sb.In(
			TupleNames("type", "status"),
			Tuple("web", 1),
			Tuple("app", 1),
			Tuple("app", 2),
		),
	)
	sql, args := sb.Build()

	fmt.Println(sql)
	fmt.Println(args)

	// Output:
	// SELECT id, name FROM user WHERE (type, status) IN ((?, ?), (?, ?), (?, ?))
	// [web 1 app 1 app 2]
}
