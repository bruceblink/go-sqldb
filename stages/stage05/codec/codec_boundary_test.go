package codec

import (
	"encoding/binary"
	"errors"
	"testing"
)

func TestUTF8StringBoundary(t *testing.T) {
	s := Schema{Name: "text", Version: 1, PrimaryKey: "id", Columns: []Column{{Name: "id", Type: String}}}
	for _, raw := range [][]byte{{0xff}, {0xc0, 0x80}, {0xed, 0xa0, 0x80}, {0xf4, 0x90, 0x80, 0x80}, {0xe4, 0xb8}} {
		if _, err := Encode(s, map[string]Value{"id": {Type: String, String: string(raw)}}); !errors.Is(err, ErrInvalidValue) {
			t.Errorf("Encode accepted malformed UTF-8 %x: %v", raw, err)
		}
		data := []byte{0x54, 0x42, 0x4c, 0x31, 1, 0, 1, 0, 1, 0, 0, 0, 0, 0}
		binary.BigEndian.PutUint32(data[10:14], uint32(len(raw)))
		data = append(data, raw...)
		if _, err := Decode(s, data); !errors.Is(err, ErrDecode) {
			t.Errorf("Decode accepted malformed UTF-8 %x: %v", raw, err)
		}
	}
	for _, v := range []string{"", "张三\x00\uFFFD😀"} {
		data, err := Encode(s, map[string]Value{"id": {Type: String, String: v}})
		if err != nil {
			t.Fatal(err)
		}
		got, err := Decode(s, data)
		if err != nil || got["id"].String != v {
			t.Fatalf("roundtrip %q: %v %v", v, got, err)
		}
	}
}

func TestSchemaColumnCountFitsHeader(t *testing.T) {
	s := Schema{Name: "wide", Version: 1, PrimaryKey: "id", Columns: make([]Column, 1<<16)}
	for i := range s.Columns {
		s.Columns[i] = Column{Name: string(rune(i + 0x10000)), Type: Bool}
	}
	s.Columns[0].Name = "id"
	if err := s.Validate(); !errors.Is(err, ErrSchemaMismatch) {
		t.Fatalf("oversized schema: %v", err)
	}
}

func TestMalformedLengthAndUnusedNullBits(t *testing.T) {
	s := Schema{Name: "text", Version: 1, PrimaryKey: "id", Columns: []Column{{Name: "id", Type: String}}}
	oversized := []byte{0x54, 0x42, 0x4c, 0x31, 1, 0, 1, 0, 1, 0, 0xff, 0xff, 0xff, 0xff}
	if _, err := Decode(s, oversized); !errors.Is(err, ErrDecode) {
		t.Fatalf("oversized field length: %v", err)
	}
	data, err := Encode(s, map[string]Value{"id": {Type: String, String: "ok"}})
	if err != nil {
		t.Fatal(err)
	}
	data[9] |= 0x80
	if _, err := Decode(s, data); !errors.Is(err, ErrDecode) {
		t.Fatalf("unused null bit: %v", err)
	}
}
