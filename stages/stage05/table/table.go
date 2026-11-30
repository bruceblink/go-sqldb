package table

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"sync"

	"github.com/bruceblink/go-sqldb/stages/stage05/codec"
)

type KV interface {
	Get([]byte) ([]byte, bool)
	Set([]byte, []byte) error
	Delete([]byte) error
}
type Table struct {
	mu     *sync.Mutex
	store  KV
	schema codec.Schema
	prefix string
}

var (
	ErrDuplicateKey   = errors.New("table: duplicate primary key")
	ErrNotFound       = errors.New("table: row not found")
	ErrSchemaMismatch = errors.New("table: schema mismatch")
	ErrPrimaryKey     = errors.New("table: invalid primary key")
	// ErrRowConflict means the stored row identity is inconsistent or has multiple physical copies.
	ErrRowConflict = errors.New("table: conflicting physical row keys")
)

var locks sync.Map

func Open(store KV, s codec.Schema) (*Table, error) {
	if store == nil {
		return nil, ErrSchemaMismatch
	}
	s = cloneSchema(s)
	if err := s.Validate(); err != nil {
		return nil, err
	}
	key := lockIdentity(store, s.Name)
	lock, _ := locks.LoadOrStore(key, &sync.Mutex{})
	t := &Table{mu: lock.(*sync.Mutex), store: store, schema: s, prefix: "table/" + s.Name}
	t.mu.Lock()
	defer t.mu.Unlock()
	meta := []byte(t.prefix + "/schema")
	want := schemaBytes(s)
	if got, ok := store.Get(meta); ok {
		if !bytes.Equal(got, want) {
			return nil, ErrSchemaMismatch
		}
	} else if err := store.Set(meta, want); err != nil {
		return nil, err
	}
	return t, nil
}

func lockIdentity(store KV, name string) string {
	v := reflect.ValueOf(store)
	if v.Kind() == reflect.Pointer {
		return fmt.Sprintf("%T:%x:%s", store, v.Pointer(), name)
	}
	return fmt.Sprintf("%T:%s", store, name)
}
func cloneSchema(s codec.Schema) codec.Schema {
	s.Columns = append([]codec.Column(nil), s.Columns...)
	return s
}

func (t *Table) Schema() codec.Schema { return cloneSchema(t.schema) }

// resolveRow must run under t.mu. Unversioned row keys alone cannot identify
// an Int64 row: both historical encodings share the same namespace. Decode
// each distinct candidate and verify the primary key stored in its value.
// A valid foreign legacy row is not a match; corrupt, misplaced, or duplicate
// physical copies fail closed rather than being overwritten or deleted.
func (t *Table) resolveRow(key codec.Value, encoded []byte) ([]byte, map[string]codec.Value, error) {
	current := t.rowKey(encoded)
	ordered, err := t.legacyOrderedValue(key)
	if err != nil {
		return nil, nil, err
	}
	length, err := t.legacyValue(key)
	if err != nil {
		return nil, nil, err
	}
	var found []byte
	var result map[string]codec.Value
	for i, candidate := range [][]byte{current, ordered, length} {
		// Bool has the same physical key in both legacy encodings.
		if i == 2 && bytes.Equal(candidate, ordered) {
			continue
		}
		raw, ok := t.store.Get(candidate)
		if !ok {
			continue
		}
		row, err := codec.Decode(t.schema, raw)
		if err != nil {
			return nil, nil, fmt.Errorf("table: decode row %q: %w", candidate, err)
		}
		actual, err := t.primary(row)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: invalid stored primary key at %q", ErrRowConflict, candidate)
		}
		if !bytes.Equal(encoded, actual) {
			if i == 0 {
				return nil, nil, fmt.Errorf("%w: v2 row primary key mismatch at %q", ErrRowConflict, candidate)
			}
			// Only ignore a different primary key if this is actually one of its
			// valid historical physical keys. Otherwise the record is misplaced.
			foreignOrdered, err := t.legacyOrderedValue(row[t.schema.PrimaryKey])
			if err != nil {
				return nil, nil, err
			}
			foreignLength, err := t.legacyValue(row[t.schema.PrimaryKey])
			if err != nil {
				return nil, nil, err
			}
			if !bytes.Equal(candidate, foreignOrdered) && !bytes.Equal(candidate, foreignLength) {
				return nil, nil, fmt.Errorf("%w: misplaced legacy row at %q", ErrRowConflict, candidate)
			}
			continue
		}
		if found != nil {
			return nil, nil, fmt.Errorf("%w: matching rows at %q and %q", ErrRowConflict, found, candidate)
		}
		found, result = candidate, row
	}
	return found, result, nil
}

func (t *Table) Insert(row map[string]codec.Value) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	encoded, err := t.primary(row)
	if err != nil {
		return err
	}
	found, _, err := t.resolveRow(row[t.schema.PrimaryKey], encoded)
	if err != nil {
		return err
	}
	if found != nil {
		return ErrDuplicateKey
	}
	value, err := codec.Encode(t.schema, row)
	if err != nil {
		return err
	}
	return t.store.Set(t.rowKey(encoded), value)
}

func (t *Table) Get(key codec.Value) (map[string]codec.Value, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	encoded, err := t.primaryValue(key)
	if err != nil {
		return nil, err
	}
	found, row, err := t.resolveRow(key, encoded)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, ErrNotFound
	}
	return row, nil
}

func (t *Table) Update(key codec.Value, row map[string]codec.Value) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	encoded, err := t.primaryValue(key)
	if err != nil {
		return err
	}
	found, _, err := t.resolveRow(key, encoded)
	if err != nil {
		return err
	}
	if found == nil {
		return ErrNotFound
	}
	supplied, err := t.primary(row)
	if err != nil {
		return err
	}
	if !bytes.Equal(encoded, supplied) {
		return ErrPrimaryKey
	}
	value, err := codec.Encode(t.schema, row)
	if err != nil {
		return err
	}
	return t.store.Set(found, value)
}

func (t *Table) Delete(key codec.Value) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	encoded, err := t.primaryValue(key)
	if err != nil {
		return err
	}
	found, _, err := t.resolveRow(key, encoded)
	if err != nil {
		return err
	}
	if found == nil {
		return ErrNotFound
	}
	return t.store.Delete(found)
}

func (t *Table) primary(row map[string]codec.Value) ([]byte, error) {
	v, ok := row[t.schema.PrimaryKey]
	if !ok || v.Null {
		return nil, ErrPrimaryKey
	}
	return t.primaryValue(v)
}
func (t *Table) primaryValue(v codec.Value) ([]byte, error) {
	col := codec.Column{}
	for _, c := range t.schema.Columns {
		if c.Name == t.schema.PrimaryKey {
			col = c
			break
		}
	}
	if v.Null || v.Type != col.Type {
		return nil, ErrPrimaryKey
	}
	out := []byte{byte(v.Type)}
	switch v.Type {
	case codec.Bool:
		if v.Bool {
			out = append(out, 1)
		} else {
			out = append(out, 0)
		}
	case codec.Int64:
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(v.Int64)^(uint64(1)<<63))
		out = append(out, b[:]...)
	case codec.String:
		out = append(out, orderedBytes([]byte(v.String))...)
	case codec.Bytes:
		out = append(out, orderedBytes(v.Bytes)...)
	default:
		return nil, ErrPrimaryKey
	}
	return out, nil
}
func (t *Table) legacyOrderedValue(v codec.Value) ([]byte, error) {
	if v.Null {
		return nil, ErrPrimaryKey
	}
	out := []byte{byte(v.Type)}
	switch v.Type {
	case codec.Bool:
		if v.Bool {
			out = append(out, 1)
		} else {
			out = append(out, 0)
		}
	case codec.Int64:
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(v.Int64)^(uint64(1)<<63))
		out = append(out, b[:]...)
	case codec.String:
		out = append(out, orderedBytes([]byte(v.String))...)
	case codec.Bytes:
		out = append(out, orderedBytes(v.Bytes)...)
	default:
		return nil, ErrPrimaryKey
	}
	return []byte(fmt.Sprintf("%s/row/%s", t.prefix, hex.EncodeToString(out))), nil
}
func (t *Table) legacyValue(v codec.Value) ([]byte, error) {
	if v.Null {
		return nil, ErrPrimaryKey
	}
	out := []byte{byte(v.Type)}
	switch v.Type {
	case codec.Bool:
		if v.Bool {
			out = append(out, 1)
		} else {
			out = append(out, 0)
		}
	case codec.Int64:
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(v.Int64))
		out = append(out, b[:]...)
	case codec.String:
		out = appendLen(out, []byte(v.String))
	case codec.Bytes:
		out = appendLen(out, v.Bytes)
	default:
		return nil, ErrPrimaryKey
	}
	return []byte(fmt.Sprintf("%s/row/%s", t.prefix, hex.EncodeToString(out))), nil
}
func (t *Table) rowKey(pk []byte) []byte {
	return []byte(fmt.Sprintf("%s/row/v2/%s", t.prefix, hex.EncodeToString(pk)))
}
func orderedBytes(p []byte) []byte {
	out := make([]byte, 0, len(p)+2)
	for _, b := range p {
		if b == 0 {
			out = append(out, 0, 255)
		} else {
			out = append(out, b)
		}
	}
	return append(out, 0, 0)
}
func appendLen(dst, p []byte) []byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(len(p)))
	return append(append(dst, b[:]...), p...)
}
func schemaBytes(s codec.Schema) []byte {
	var out []byte
	out = appendLen(out, []byte(s.Name))
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], s.Version)
	out = append(out, b[:]...)
	out = appendLen(out, []byte(s.PrimaryKey))
	for _, c := range s.Columns {
		out = appendLen(out, []byte(c.Name))
		out = append(out, byte(c.Type))
		if c.Nullable {
			out = append(out, 1)
		} else {
			out = append(out, 0)
		}
	}
	return out
}
