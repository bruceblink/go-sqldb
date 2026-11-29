package btree

import (
	"bytes"
	"fmt"
	"math/rand"
	"testing"
)

func TestTreeCRUDAndAliasing(t *testing.T) {
	tree := New()
	key, value := []byte("key"), []byte("value")
	if err := tree.Set(key, value); err != nil { t.Fatal(err) }
	key[0], value[0] = 'x', 'x'
	got, ok := tree.Get([]byte("key"))
	if !ok || string(got) != "value" { t.Fatalf("Get() = %q, %v", got, ok) }
	got[0] = 'x'
	got, _ = tree.Get([]byte("key"))
	if string(got) != "value" { t.Fatalf("returned value aliases storage: %q", got) }
	if err := tree.Delete([]byte("key")); err != nil { t.Fatal(err) }
	if _, ok := tree.Get([]byte("key")); ok { t.Fatal("deleted key still exists") }
}

func TestTreeSplitsAndRangeScan(t *testing.T) {
	tree := NewWithOrder(3)
	for i := 99; i >= 0; i-- { if err := tree.Set(key(i), []byte(fmt.Sprint(i))); err != nil { t.Fatal(err) } }
	assertScan(t, tree.Scan(key(20), key(30)), 20, 30)
	assertScan(t, tree.Scan(nil, nil), 0, 100)
}

func TestTreeDeleteAcrossLeaves(t *testing.T) {
	tree := NewWithOrder(3)
	for i := 0; i < 80; i++ { _ = tree.Set(key(i), key(i)) }
	for i := 0; i < 80; i += 2 { _ = tree.Delete(key(i)) }
	it := tree.Scan(nil, nil)
	count := 0
	for it.Next() {
		n := 0
		fmt.Sscanf(string(it.Key()), "%d", &n)
		if n%2 == 0 { t.Fatalf("deleted even key returned: %d", n) }
		count++
	}
	if count != 40 { t.Fatalf("scan count %d, want 40", count) }
	for i := 1; i < 80; i += 2 { if _, ok := tree.Get(key(i)); !ok { t.Fatalf("missing %d", i) } }
}

func TestTreeMatchesMapModel(t *testing.T) {
	tree, model := NewWithOrder(3), map[string][]byte{}
	rng := rand.New(rand.NewSource(7))
	for step := 0; step < 1000; step++ {
		i := rng.Intn(120); k := key(i)
		if rng.Intn(3) == 0 { _ = tree.Delete(k); delete(model, string(k)) } else { v := []byte(fmt.Sprintf("v-%d-%d", step, i)); _ = tree.Set(k, v); model[string(k)] = append([]byte(nil), v...) }
		assertModel(t, tree, model)
	}
}

func assertModel(t *testing.T, tree *Tree, model map[string][]byte) {
	t.Helper(); it := tree.Scan(nil, nil); got := map[string]string{}
	for it.Next() { got[string(it.Key())] = string(it.Value()) }
	if err := it.Err(); err != nil { t.Fatal(err) }
	if len(got) != len(model) { t.Fatalf("got %d keys, want %d", len(got), len(model)) }
	for k, v := range model { if got[k] != string(v) { t.Fatalf("key %q = %q, want %q", k, got[k], v) } }
}

func assertScan(t *testing.T, it Iterator, start, end int) {
	t.Helper(); last := []byte(nil); count := 0
	for it.Next() { k := it.Key(); n := 0; fmt.Sscanf(string(k), "%d", &n); if n < start || n >= end { t.Fatalf("out-of-range key %d", n) }; if last != nil && bytes.Compare(last, k) >= 0 { t.Fatalf("not sorted: %q then %q", last, k) }; last = k; count++ }
	if count != end-start { t.Fatalf("scan count %d, want %d", count, end-start) }
}

func key(i int) []byte { return []byte(fmt.Sprintf("%03d", i)) }

var _ Store = (*Tree)(nil)
