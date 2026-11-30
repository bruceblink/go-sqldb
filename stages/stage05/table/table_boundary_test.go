package table

import (
	"bytes"
	"math"
	"testing"

	"github.com/bruceblink/go-sqldb/stages/stage05/codec"
)

func TestSchemaColumnsAreOwned(t *testing.T) {
	s := users()
	tab := mustOpenTable(t, newMemoryKV(), s)
	s.Columns[0].Name = "external"
	snapshot := tab.Schema()
	if snapshot.Columns[0].Name != "id" {
		t.Fatalf("caller mutated table schema: %+v", snapshot)
	}
	snapshot.Columns[0].Type = codec.String
	if got := tab.Schema(); got.Columns[0].Type != codec.Int64 {
		t.Fatalf("returned schema aliases internal columns: %+v", got)
	}
	if err := tab.Insert(user(1, "one")); err != nil {
		t.Fatal(err)
	}
	mustGetRow(t, tab, user(1, "")["id"], "name", "one")
}

func TestRowKeyOrderBoundaries(t *testing.T) {
	cases := [][]codec.Value{
		{{Type: codec.Bool}, {Type: codec.Bool, Bool: true}},
		{{Type: codec.Int64, Int64: math.MinInt64}, {Type: codec.Int64, Int64: -1}, {Type: codec.Int64}, {Type: codec.Int64, Int64: 1}, {Type: codec.Int64, Int64: math.MaxInt64}},
		{{Type: codec.String}, {Type: codec.String, String: "\x00"}, {Type: codec.String, String: "\x00\x00"}, {Type: codec.String, String: "a"}, {Type: codec.String, String: "a\x00"}, {Type: codec.String, String: "aa"}, {Type: codec.String, String: "z"}, {Type: codec.String, String: "za"}, {Type: codec.String, String: "张"}},
		{{Type: codec.Bytes}, {Type: codec.Bytes, Bytes: []byte{0}}, {Type: codec.Bytes, Bytes: []byte{0, 0}}, {Type: codec.Bytes, Bytes: []byte{0, 255}}, {Type: codec.Bytes, Bytes: []byte{1}}, {Type: codec.Bytes, Bytes: []byte{255}}, {Type: codec.Bytes, Bytes: []byte{255, 0}}},
	}
	for _, keys := range cases {
		s := codec.Schema{Name: "order", Version: 1, PrimaryKey: "id", Columns: []codec.Column{{Name: "id", Type: keys[0].Type}}}
		tab := mustOpenTable(t, newMemoryKV(), s)
		var previous []byte
		for _, key := range keys {
			encoded, err := tab.primaryValue(key)
			if err != nil {
				t.Fatal(err)
			}
			current := tab.rowKey(encoded)
			if previous != nil && bytes.Compare(previous, current) >= 0 {
				t.Fatalf("key order: %q >= %q", previous, current)
			}
			previous = current
		}
	}
}

func TestInvalidTextDoesNotPersist(t *testing.T) {
	store := newMemoryKV()
	tab := mustOpenTable(t, store, users())
	requireErr(t, tab.Insert(user(1, "\xff")), codec.ErrInvalidValue)
	_, err := tab.Get(user(1, "")["id"])
	requireErr(t, err, ErrNotFound)
	if err := tab.Insert(user(1, "valid")); err != nil {
		t.Fatal(err)
	}
	requireErr(t, tab.Update(user(1, "")["id"], user(1, "\xc0\x80")), codec.ErrInvalidValue)
	mustGetRow(t, tab, user(1, "")["id"], "name", "valid")
}
