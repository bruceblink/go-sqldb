package kv

import (
	"bytes"
	"testing"
)

func TestMemoryCRUDCopiesData(t *testing.T) {
	store := NewMemory()
	key := []byte("a")
	value := []byte("one")
	if err := store.Set(key, value); err != nil {
		t.Fatal(err)
	}
	key[0] = 'z'
	value[0] = 'x'

	got, ok := store.Get([]byte("a"))
	if !ok || !bytes.Equal(got, []byte("one")) {
		t.Fatalf("Get = %q, %v", got, ok)
	}
	got[0] = 'x'
	again, _ := store.Get([]byte("a"))
	if !bytes.Equal(again, []byte("one")) {
		t.Fatalf("Get returned an internal buffer: %q", again)
	}
	if err := store.Delete([]byte("a")); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Get([]byte("a")); ok {
		t.Fatal("deleted key is still present")
	}
}

func TestMemoryScanIsSortedAndBounded(t *testing.T) {
	store := NewMemory()
	for _, item := range []struct{ key, value string }{
		{"c", "3"}, {"a", "1"}, {"b", "2"}, {"d", "4"},
	} {
		if err := store.Set([]byte(item.key), []byte(item.value)); err != nil {
			t.Fatal(err)
		}
	}
	it := store.Scan([]byte("b"), []byte("d"))
	defer it.Close()
	var got []string
	for it.Next() {
		got = append(got, string(it.Key())+"="+string(it.Value()))
	}
	want := []string{"b=2", "c=3"}
	if len(got) != len(want) {
		t.Fatalf("scan = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("scan = %v, want %v", got, want)
		}
	}
}
