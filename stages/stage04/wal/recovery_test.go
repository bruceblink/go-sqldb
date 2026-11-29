package wal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func mustOpen(t *testing.T, path string) *Writer {
	t.Helper()
	w, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func mustAppend(t *testing.T, w *Writer, txn uint64, key, value string, del bool, wantSeq uint64) {
	t.Helper()
	seq, err := w.Append(txn, []byte(key), []byte(value), del)
	if err != nil || seq != wantSeq {
		t.Fatalf("Append txn=%d: seq=%d err=%v, want seq=%d", txn, seq, err, wantSeq)
	}
}

func mustCommit(t *testing.T, w *Writer, txn uint64) {
	t.Helper()
	if err := w.Commit(txn); err != nil {
		t.Fatal(err)
	}
}

func syncClose(t *testing.T, w *Writer) {
	t.Helper()
	if err := w.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func readWAL(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeWAL(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func replayMutations(t *testing.T, path string) []Mutation {
	t.Helper()
	var got []Mutation
	if err := Replay(path, func(m Mutation) error { got = append(got, m); return nil }); err != nil {
		t.Fatal(err)
	}
	return got
}

func replayKeys(t *testing.T, path string) []string {
	t.Helper()
	var keys []string
	for _, m := range replayMutations(t, path) {
		keys = append(keys, string(m.Key))
	}
	return keys
}

func TestReopenSequenceAndReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.wal")
	w := mustOpen(t, path)
	mustAppend(t, w, 1, "a", "old", false, 1)
	mustCommit(t, w, 1) // seq 2
	syncClose(t, w)
	original := readWAL(t, path)
	w = mustOpen(t, path)
	if !bytes.Equal(readWAL(t, path), original) {
		t.Fatal("clean reopen changed WAL")
	}
	mustAppend(t, w, 2, "a", "new", false, 3)
	mustAppend(t, w, 2, "b", "", true, 4)
	mustCommit(t, w, 2) // seq 5
	syncClose(t, w)
	w = mustOpen(t, path)
	mustAppend(t, w, 3, "c", "value", false, 6)
	mustCommit(t, w, 3)
	syncClose(t, w)
	got := replayMutations(t, path)
	if len(got) != 4 || got[0].Seq != 1 || got[1].Seq != 3 || got[2].Seq != 4 || !got[2].Delete || got[3].Seq != 6 {
		t.Fatalf("unexpected replay: %+v", got)
	}
	if string(got[1].Value) != "new" || string(got[3].Value) != "value" {
		t.Fatalf("unexpected values: %+v", got)
	}
}

// Exercise every byte cut, including empty/complete WAL and each header,
// payload and CRC boundary. Record endpoints are measured from writer output,
// not computed by the recovery scanner under test.
func TestCrashEveryByteThenAppend(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source.wal")
	w := mustOpen(t, source)
	ends := []int{0}
	capture := func() { ends = append(ends, len(readWAL(t, source))) }
	mustAppend(t, w, 1, "a", "1", false, 1)
	capture()
	mustCommit(t, w, 1)
	capture()
	mustAppend(t, w, 2, "abandoned", "2", false, 3)
	capture()
	mustAppend(t, w, 3, "c", "3", false, 4)
	capture()
	mustCommit(t, w, 3)
	capture()
	syncClose(t, w)
	all := readWAL(t, source)
	for cut := 0; cut <= len(all); cut++ {
		t.Run(fmt.Sprintf("cut_%d", cut), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "crash.wal")
			writeWAL(t, path, all[:cut])
			var complete int
			for i, end := range ends {
				if end <= cut {
					complete = i
				}
			}
			var want []string
			if complete >= 2 {
				want = append(want, "a")
			}
			if complete >= 5 {
				want = append(want, "c")
			}
			if got := replayKeys(t, path); !reflect.DeepEqual(got, want) {
				t.Fatalf("before recovery: got %v, want %v", got, want)
			}
			if !bytes.Equal(readWAL(t, path), all[:cut]) {
				t.Fatal("Replay must not modify file")
			}
			writer := mustOpen(t, path)
			if got := readWAL(t, path); !bytes.Equal(got, all[:ends[complete]]) {
				t.Fatalf("physical tail not truncated correctly: size=%d want=%d", len(got), ends[complete])
			}
			// Recovery must also be idempotent without an intervening append.
			syncClose(t, writer)
			writer = mustOpen(t, path)
			if !bytes.Equal(readWAL(t, path), all[:ends[complete]]) {
				t.Fatal("second recovery changed valid prefix")
			}
			mustAppend(t, writer, 99, "new", "ok", false, uint64(complete)+1)
			mustCommit(t, writer, 99)
			syncClose(t, writer)
			want = append(want, "new")
			if got := replayKeys(t, path); !reflect.DeepEqual(got, want) {
				t.Fatalf("after recovery: got %v, want %v", got, want)
			}
			if got := replayKeys(t, path); !reflect.DeepEqual(got, want) {
				t.Fatalf("repeat replay: got %v, want %v", got, want)
			}
		})
	}
}

func TestAbandonedTransactionCannotBeResumed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.wal")
	w := mustOpen(t, path)
	mustAppend(t, w, 7, "old", "not committed", false, 1)
	mustAppend(t, w, 8, "committed", "yes", false, 2)
	mustCommit(t, w, 8) // A later committed transaction prevents trimming txn 7.
	syncClose(t, w)
	w = mustOpen(t, path)
	before := readWAL(t, path)
	if err := w.Commit(7); !errors.Is(err, ErrCommit) {
		t.Fatalf("abandoned Commit: %v", err)
	}
	if seq, err := w.Append(7, []byte("accidental"), nil, false); seq != 0 || !errors.Is(err, ErrCommit) {
		t.Fatalf("abandoned Append: seq=%d err=%v", seq, err)
	}
	if !bytes.Equal(readWAL(t, path), before) {
		t.Fatal("rejected transaction changed WAL")
	}
	// A previously committed transaction ID may be reused; it has no pending records.
	mustAppend(t, w, 8, "fresh", "yes", false, 4)
	mustCommit(t, w, 8)
	syncClose(t, w)
	w = mustOpen(t, path)
	if _, err := w.Append(7, []byte("again"), nil, false); !errors.Is(err, ErrCommit) {
		t.Fatalf("abandoned txn after second reopen: %v", err)
	}
	mustAppend(t, w, 9, "another", "yes", false, 6)
	mustCommit(t, w, 9)
	syncClose(t, w)
	if got, want := replayKeys(t, path), []string{"committed", "fresh", "another"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestOpenRejectsCompleteCorruptionWithoutTruncation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.wal")
	w := mustOpen(t, path)
	mustAppend(t, w, 1, "a", "one", false, 1)
	mutationEnd := len(readWAL(t, path))
	mustCommit(t, w, 1)
	syncClose(t, w)
	valid := readWAL(t, path)
	// Recompute CRC for semantic corruption so it cannot be mistaken for CRC corruption.
	fixCRC := func(record []byte) {
		binary.BigEndian.PutUint32(record[len(record)-4:], crc32.ChecksumIEEE(record[:len(record)-4]))
	}
	for _, tc := range []struct {
		name string
		edit func([]byte)
		want error
	}{
		{"payload_crc", func(b []byte) { b[headerSize] ^= 1 }, ErrCorrupt},
		{"commit_crc", func(b []byte) { b[len(b)-1] ^= 1 }, ErrCorrupt},
		{"version", func(b []byte) { b[5] ^= 1 }, ErrCorrupt},
		{"kind", func(b []byte) { b[6] = 99; fixCRC(b[:mutationEnd]) }, ErrCorrupt},
		{"duplicate_sequence", func(b []byte) { binary.BigEndian.PutUint64(b[mutationEnd+8:], 1); fixCRC(b[mutationEnd:]) }, ErrSequence},
		{"commit_count", func(b []byte) { binary.BigEndian.PutUint32(b[mutationEnd+headerSize:], 2); fixCRC(b[mutationEnd:]) }, ErrCommit},
	} {
		for _, tail := range []int{0, 3} {
			t.Run(fmt.Sprintf("%s/tail_%d", tc.name, tail), func(t *testing.T) {
				p := filepath.Join(t.TempDir(), "corrupt.wal")
				data := append([]byte(nil), valid...)
				tc.edit(data)
				// Complete corruption must fail at EOF and before an incomplete tail.
				data = append(data, valid[:tail]...)
				writeWAL(t, p, data)
				if err := Replay(p, func(Mutation) error { return nil }); !errors.Is(err, tc.want) {
					t.Fatalf("Replay: got %v want %v", err, tc.want)
				}
				opened, err := Open(p)
				if opened != nil {
					_ = opened.Close()
				}
				if !errors.Is(err, tc.want) || opened != nil {
					t.Fatalf("Open: got %v want %v", err, tc.want)
				}
				if !bytes.Equal(readWAL(t, p), data) {
					t.Fatal("corrupt WAL was modified")
				}
			})
		}
	}
}

func TestReplayIdempotentKVAndCallbackError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.wal")
	w := mustOpen(t, path)
	mustAppend(t, w, 1, "a", "one", false, 1)
	mustAppend(t, w, 1, "b", "two", false, 2)
	mustCommit(t, w, 1)
	mustAppend(t, w, 2, "a", "", true, 4)
	mustCommit(t, w, 2)
	mustAppend(t, w, 3, "b", "uncommitted", false, 6)
	syncClose(t, w)
	kv := map[string]string{}
	apply := func(m Mutation) error {
		if m.Delete {
			delete(kv, string(m.Key))
		} else {
			kv[string(m.Key)] = string(m.Value)
		}
		return nil
	}
	for i := 0; i < 2; i++ {
		if err := Replay(path, apply); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(kv, map[string]string{"b": "two"}) {
			t.Fatalf("replay %d: got %v", i, kv)
		}
	}
	want := errors.New("apply failed")
	if err := Replay(path, func(Mutation) error { return want }); !errors.Is(err, want) {
		t.Fatalf("callback error: got %v", err)
	}
}

func TestSequenceExhaustion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.wal")
	var buf bytes.Buffer
	max := ^uint64(0)
	if err := writeRecord(&buf, mutationKind, 0, max-1, 1, []byte("a"), []byte("one")); err != nil {
		t.Fatal(err)
	}
	writeWAL(t, path, buf.Bytes())
	w := mustOpen(t, path)
	mustAppend(t, w, 2, "b", "two", false, max)
	before := readWAL(t, path)
	if _, err := w.Append(3, []byte("c"), nil, false); !errors.Is(err, ErrSequence) {
		t.Fatalf("sequence overflow: %v", err)
	}
	if err := w.Commit(2); !errors.Is(err, ErrSequence) {
		t.Fatalf("commit overflow: %v", err)
	}
	syncClose(t, w)
	opened, err := Open(path)
	if opened != nil {
		_ = opened.Close()
	}
	if !errors.Is(err, ErrSequence) || opened != nil || !bytes.Equal(before, readWAL(t, path)) {
		t.Fatalf("reopening exhausted WAL: writer=%v err=%v", opened, err)
	}
}

// A separate test process exits without Writer.Close, after syncing one commit
// and one uncommitted mutation. The parent must recover from disk, not memory.
func TestRestartAfterProcessExit(t *testing.T) {
	const envKey = "GO_SQLDB_WAL_TEST_CHILD_PATH"
	if path := os.Getenv(envKey); path != "" {
		w := mustOpen(t, path)
		mustAppend(t, w, 1, "committed", "yes", false, 1)
		mustCommit(t, w, 1)
		mustAppend(t, w, 2, "abandoned", "no", false, 3)
		if err := w.Sync(); err != nil {
			t.Fatal(err)
		}
		os.Exit(0) // Deliberately bypass Close and cleanup.
	}
	path := filepath.Join(t.TempDir(), "child.wal")
	cmd := exec.Command(os.Args[0], "-test.run=^TestRestartAfterProcessExit$")
	cmd.Env = append(os.Environ(), envKey+"="+path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	w := mustOpen(t, path)
	mustAppend(t, w, 3, "after-restart", "yes", false, 4)
	mustCommit(t, w, 3)
	syncClose(t, w)
	if got, want := replayKeys(t, path), []string{"committed", "after-restart"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
