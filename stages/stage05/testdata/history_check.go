package main

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/bruceblink/go-sqldb/stages/stage04/durablekv"
	"github.com/bruceblink/go-sqldb/stages/stage05/codec"
	"github.com/bruceblink/go-sqldb/stages/stage05/table"
	"math"
	"os"
)

type fixture struct {
	name string
	typ  codec.Type
	keys []codec.Value
}

func fixtures() []fixture {
	return []fixture{
		{"ints", codec.Int64, []codec.Value{{Type: codec.Int64, Int64: math.MinInt64}, {Type: codec.Int64, Int64: -1}, {Type: codec.Int64, Int64: 0}, {Type: codec.Int64, Int64: 9}, {Type: codec.Int64, Int64: math.MaxInt64}}},
		{"bools", codec.Bool, []codec.Value{{Type: codec.Bool}, {Type: codec.Bool, Bool: true}}},
		{"strings", codec.String, []codec.Value{{Type: codec.String, String: ""}, {Type: codec.String, String: "a\x00b"}, {Type: codec.String, String: "aa"}, {Type: codec.String, String: "张三"}}},
		{"bytes", codec.Bytes, []codec.Value{{Type: codec.Bytes, Bytes: []byte{}}, {Type: codec.Bytes, Bytes: []byte{0, 255, 0}}, {Type: codec.Bytes, Bytes: []byte("aa")}, {Type: codec.Bytes, Bytes: []byte{255}}}},
	}
}
func must(e error) {
	if e != nil {
		panic(e)
	}
}
func require(e, want error) {
	if !errors.Is(e, want) {
		panic(fmt.Sprintf("got %v, want %v", e, want))
	}
}
func schema(f fixture) codec.Schema {
	return codec.Schema{Name: f.name, Version: 1, PrimaryKey: "id", Columns: []codec.Column{{Name: "id", Type: f.typ}, {Name: "payload", Type: codec.String}}}
}
func row(k codec.Value, p string) map[string]codec.Value {
	return map[string]codec.Value{"id": k, "payload": {Type: codec.String, String: p}}
}
func open(s *durablekv.Store, f fixture) *table.Table {
	t, e := table.Open(s, schema(f))
	must(e)
	return t
}
func equal(a, b codec.Value) bool {
	return a.Type == b.Type && !a.Null && !b.Null && a.Int64 == b.Int64 && a.Bool == b.Bool && a.String == b.String && bytes.Equal(a.Bytes, b.Bytes)
}
func get(t *table.Table, k codec.Value, p string) {
	r, e := t.Get(k)
	must(e)
	if !equal(k, r["id"]) || r["payload"].String != p {
		panic(fmt.Sprintf("got=%+v want key=%+v payload=%s", r, k, p))
	}
}
func main() {
	if len(os.Args) != 3 {
		panic("usage: generate|verify WAL")
	}
	mode, path := os.Args[1], os.Args[2]
	fs := fixtures()
	s, e := durablekv.Open(path)
	must(e)
	if mode == "generate" {
		count := 0
		for _, f := range fs {
			t := open(s, f)
			for i, k := range f.keys {
				must(t.Insert(row(k, fmt.Sprintf("old-%d", i))))
				count++
			}
		}
		must(s.Close())
		fmt.Printf("GENERATED %d rows using checked-out historical Table: %s\n", count, path)
		return
	}
	if mode != "verify" {
		panic("unknown mode")
	}
	count := 0
	for _, f := range fs {
		t := open(s, f)
		for i, k := range f.keys {
			get(t, k, fmt.Sprintf("old-%d", i))
			require(t.Insert(row(k, "duplicate")), table.ErrDuplicateKey)
			must(t.Update(k, row(k, fmt.Sprintf("updated-%d", i))))
			count++
		}
	}
	f := fs[0]
	t := open(s, f)
	alias := codec.Value{Type: codec.Int64, Int64: math.MinInt64 + 9}
	_, e = t.Get(alias)
	require(e, table.ErrNotFound)
	require(t.Update(alias, row(alias, "wrong")), table.ErrNotFound)
	require(t.Delete(alias), table.ErrNotFound)
	must(t.Insert(row(alias, "v2-alias")))
	get(t, f.keys[3], "updated-3")
	must(s.Close())
	s, e = durablekv.Open(path)
	must(e)
	for _, f := range fs {
		t := open(s, f)
		for i, k := range f.keys {
			get(t, k, fmt.Sprintf("updated-%d", i))
			if i%2 == 0 {
				must(t.Delete(k))
				require(t.Delete(k), table.ErrNotFound)
			}
		}
	}
	t = open(s, fs[0])
	get(t, alias, "v2-alias")
	must(s.Close())
	s, e = durablekv.Open(path)
	must(e)
	for _, f := range fs {
		t := open(s, f)
		for i, k := range f.keys {
			if i%2 == 0 {
				_, e = t.Get(k)
				require(e, table.ErrNotFound)
			} else {
				get(t, k, fmt.Sprintf("updated-%d", i))
			}
		}
	}
	t = open(s, fs[0])
	get(t, alias, "v2-alias")
	must(s.Close())
	fmt.Printf("VERIFIED %d historical rows: get/duplicate/update/reopen/delete/reopen; integer alias independent: PASS\n", count)
}
