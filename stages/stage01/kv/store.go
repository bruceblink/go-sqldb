package kv

import (
	"bytes"
	"sort"
	"sync"
)

type Iterator interface {
	Next() bool
	Key() []byte
	Value() []byte
	Err() error
	Close() error
}

type Store interface {
	Get(key []byte) ([]byte, bool)
	Set(key, value []byte) error
	Delete(key []byte) error
	Scan(start, end []byte) Iterator
}

type Memory struct {
	mu      sync.RWMutex
	entries map[string][]byte
}

func NewMemory() *Memory {
	return &Memory{entries: make(map[string][]byte)}
}

func (m *Memory) Get(key []byte) ([]byte, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	value, ok := m.entries[string(key)]
	if !ok {
		return nil, false
	}
	return clone(value), true
}

func (m *Memory) Set(key, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[string(clone(key))] = clone(value)
	return nil
}

func (m *Memory) Delete(key []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, string(key))
	return nil
}

func (m *Memory) Scan(start, end []byte) Iterator {
	m.mu.RLock()
	defer m.mu.RUnlock()
	keys := make([][]byte, 0, len(m.entries))
	values := make([][]byte, 0, len(m.entries))
	for key, value := range m.entries {
		k := []byte(key)
		if len(start) > 0 && bytes.Compare(k, start) < 0 {
			continue
		}
		if len(end) > 0 && bytes.Compare(k, end) >= 0 {
			continue
		}
		keys = append(keys, clone(k))
		values = append(values, clone(value))
	}
	order := make([]int, len(keys))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		return bytes.Compare(keys[order[i]], keys[order[j]]) < 0
	})
	snapshot := make([]pair, len(order))
	for i, index := range order {
		snapshot[i] = pair{key: keys[index], value: values[index]}
	}
	return &memoryIterator{items: snapshot, index: -1}
}

type pair struct {
	key, value []byte
}

type memoryIterator struct {
	items []pair
	index int
}

func (it *memoryIterator) Next() bool {
	if it.index+1 >= len(it.items) {
		return false
	}
	it.index++
	return true
}

func (it *memoryIterator) Key() []byte {
	if it.index < 0 || it.index >= len(it.items) {
		return nil
	}
	return clone(it.items[it.index].key)
}

func (it *memoryIterator) Value() []byte {
	if it.index < 0 || it.index >= len(it.items) {
		return nil
	}
	return clone(it.items[it.index].value)
}

func (it *memoryIterator) Err() error { return nil }
func (it *memoryIterator) Close() error { return nil }

func clone(value []byte) []byte {
	return append([]byte(nil), value...)
}
