// Package btree implements the second tutorial stage: an in-memory B+Tree.
//
// The implementation deliberately uses a small configurable order so splits,
// root growth, leaf links, and deletion are easy to observe in tests.
package btree

import (
	"bytes"
	"sort"
	"sync"
)

const defaultMaxKeys = 4

type node struct {
	leaf     bool
	keys     [][]byte
	values   [][]byte
	children []*node
	next     *node
}

// Tree is an ordered, in-memory B+Tree. Internal keys are separators: key i
// is the first key stored in child i+1. Values live only in leaves.
type Tree struct {
	mu      sync.RWMutex
	root    *node
	maxKeys int
}

// New returns a B+Tree whose nodes split after four keys.
func New() *Tree { return NewWithOrder(defaultMaxKeys) }

// NewWithOrder returns a tree with the requested maximum number of keys per
// node. Orders below three are rejected by falling back to the default.
func NewWithOrder(maxKeys int) *Tree {
	if maxKeys < 3 {
		maxKeys = defaultMaxKeys
	}
	return &Tree{maxKeys: maxKeys}
}

func (t *Tree) Get(key []byte) ([]byte, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	leaf := t.findLeaf(key)
	if leaf == nil {
		return nil, false
	}
	i := searchKey(leaf.keys, key)
	if i == len(leaf.keys) || !bytes.Equal(leaf.keys[i], key) {
		return nil, false
	}
	return clone(leaf.values[i]), true
}

func (t *Tree) Set(key, value []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	key, value = clone(key), clone(value)
	if t.root == nil {
		t.root = &node{leaf: true, keys: [][]byte{key}, values: [][]byte{value}}
		return nil
	}
	promoted, right, replaced := t.insert(t.root, key, value)
	if replaced {
		return nil
	}
	if right != nil {
		t.root = &node{keys: [][]byte{promoted}, children: []*node{t.root, right}}
	}
	return nil
}

func (t *Tree) Delete(key []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.root == nil {
		return nil
	}
	t.delete(t.root, key)
	for t.root != nil && !t.root.leaf && len(t.root.children) == 1 {
		t.root = t.root.children[0]
	}
	if t.root != nil && ((t.root.leaf && len(t.root.keys) == 0) || (!t.root.leaf && len(t.root.children) == 0)) {
		t.root = nil
	}
	return nil
}

// Scan returns a snapshot iterator over [start,end). Empty bounds are open.
func (t *Tree) Scan(start, end []byte) Iterator {
	t.mu.RLock()
	defer t.mu.RUnlock()
	items := make([]pair, 0)
	leaf := t.findLeaf(start)
	if start == nil || len(start) == 0 {
		leaf = t.leftmostLeaf()
	}
	for leaf != nil {
		for i, key := range leaf.keys {
			if len(start) > 0 && bytes.Compare(key, start) < 0 {
				continue
			}
			if len(end) > 0 && bytes.Compare(key, end) >= 0 {
				return &iterator{items: items, index: -1}
			}
			items = append(items, pair{key: clone(key), value: clone(leaf.values[i])})
		}
		leaf = leaf.next
	}
	return &iterator{items: items, index: -1}
}

// insert returns a separator and right sibling when the node splits.
func (t *Tree) insert(n *node, key, value []byte) ([]byte, *node, bool) {
	if n.leaf {
		i := searchKey(n.keys, key)
		if i < len(n.keys) && bytes.Equal(n.keys[i], key) {
			n.values[i] = value
			return nil, nil, true
		}
		n.keys = insertBytes(n.keys, i, key)
		n.values = insertBytes(n.values, i, value)
		if len(n.keys) <= t.maxKeys {
			return nil, nil, false
		}
		mid := (len(n.keys) + 1) / 2
		right := &node{leaf: true, keys: append([][]byte(nil), n.keys[mid:]...), values: append([][]byte(nil), n.values[mid:]...), next: n.next}
		n.keys, n.values, n.next = n.keys[:mid], n.values[:mid], right
		return clone(right.keys[0]), right, false
	}

	i := sort.Search(len(n.keys), func(i int) bool { return bytes.Compare(key, n.keys[i]) < 0 })
	promoted, right, replaced := t.insert(n.children[i], key, value)
	if replaced || right == nil {
		return nil, nil, replaced
	}
	n.keys = insertBytes(n.keys, i, promoted)
	n.children = insertNodes(n.children, i+1, right)
	if len(n.keys) <= t.maxKeys {
		return nil, nil, false
	}
	mid := len(n.keys) / 2
	up := clone(n.keys[mid])
	rightNode := &node{keys: append([][]byte(nil), n.keys[mid+1:]...), children: append([]*node(nil), n.children[mid+1:]...)}
	n.keys, n.children = n.keys[:mid], n.children[:mid+1]
	return up, rightNode, false
}

func (t *Tree) delete(n *node, key []byte) bool {
	if n.leaf {
		i := searchKey(n.keys, key)
		if i == len(n.keys) || !bytes.Equal(n.keys[i], key) {
			return false
		}
		n.keys = append(n.keys[:i], n.keys[i+1:]...)
		n.values = append(n.values[:i], n.values[i+1:]...)
		return true
	}
	i := sort.Search(len(n.keys), func(i int) bool { return bytes.Compare(key, n.keys[i]) < 0 })
	if !t.delete(n.children[i], key) {
		return false
	}
	if emptyNode(n.children[i]) {
		n.children = append(n.children[:i], n.children[i+1:]...)
	}
	n.keys = separators(n.children)
	return true
}

func (t *Tree) findLeaf(key []byte) *node {
	n := t.root
	for n != nil && !n.leaf {
		i := sort.Search(len(n.keys), func(i int) bool { return bytes.Compare(key, n.keys[i]) < 0 })
		n = n.children[i]
	}
	return n
}

func (t *Tree) leftmostLeaf() *node {
	n := t.root
	for n != nil && !n.leaf {
		n = n.children[0]
	}
	return n
}

func searchKey(keys [][]byte, key []byte) int {
	return sort.Search(len(keys), func(i int) bool { return bytes.Compare(keys[i], key) >= 0 })
}

func separators(children []*node) [][]byte {
	if len(children) < 2 {
		return nil
	}
	keys := make([][]byte, len(children)-1)
	for i := 1; i < len(children); i++ {
		keys[i-1] = clone(firstKey(children[i]))
	}
	return keys
}

func firstKey(n *node) []byte {
	for n != nil && !n.leaf {
		if len(n.children) == 0 {
			return nil
		}
		n = n.children[0]
	}
	if n == nil || len(n.keys) == 0 {
		return nil
	}
	return n.keys[0]
}

func emptyNode(n *node) bool { return n.leaf && len(n.keys) == 0 || !n.leaf && len(n.children) == 0 }
func clone(b []byte) []byte { return append([]byte(nil), b...) }

func insertBytes(items [][]byte, i int, value []byte) [][]byte {
	items = append(items, nil)
	copy(items[i+1:], items[i:])
	items[i] = value
	return items
}
func insertNodes(items []*node, i int, value *node) []*node {
	items = append(items, nil)
	copy(items[i+1:], items[i:])
	items[i] = value
	return items
}

type pair struct{ key, value []byte }
type iterator struct { items []pair; index int }
func (it *iterator) Next() bool { if it.index+1 >= len(it.items) { return false }; it.index++; return true }
func (it *iterator) Key() []byte { if it.index < 0 || it.index >= len(it.items) { return nil }; return clone(it.items[it.index].key) }
func (it *iterator) Value() []byte { if it.index < 0 || it.index >= len(it.items) { return nil }; return clone(it.items[it.index].value) }
func (it *iterator) Err() error { return nil }
func (it *iterator) Close() error { return nil }

// Iterator and Store mirror the Stage 01 contract so the implementation can
// replace the memory map without changing callers.
type Iterator interface { Next() bool; Key() []byte; Value() []byte; Err() error; Close() error }
type Store interface { Get([]byte) ([]byte, bool); Set([]byte, []byte) error; Delete([]byte) error; Scan([]byte, []byte) Iterator }
