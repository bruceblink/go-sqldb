package wal

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"sync"
)

const pageMagic uint32 = 0x57414c31
const version uint16 = 1
const mutationKind byte = 1
const commitKind byte = 2
const headerSize = 32

var (
	ErrCorrupt  = errors.New("wal: corrupt record")
	ErrSequence = errors.New("wal: invalid sequence")
	ErrFailed = errors.New("wal: writer failed; reopen required")
	ErrCommit   = errors.New("wal: invalid commit")
)

type Mutation struct {
	Seq    uint64
	Txn    uint64
	Key    []byte
	Value  []byte
	Delete bool
}

type walFile interface {
	io.Writer
	Sync() error
	Close() error
}

type Writer struct {
	mu        sync.Mutex
	f         walFile
	failed bool
	next      uint64
	pending   map[uint64]uint32
	abandoned map[uint64]struct{}
}

// Open recovers a WAL before allowing append. The caller must provide exclusive
// access to the file: concurrent writers or external modifications are unsupported.
func Open(path string) (_ *Writer, err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = f.Close()
		}
	}()

	// Scan the same file descriptor used for append. A complete corrupt record
	// must fail recovery; only an incomplete suffix is eligible for truncation.
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	state, err := scan(data, nil)
	if err != nil {
		return nil, err
	}
	if state.last == ^uint64(0) {
		return nil, ErrSequence
	}
	if state.end < uint64(len(data)) {
		if err := f.Truncate(int64(state.end)); err != nil {
			return nil, err
		}
		if err := f.Sync(); err != nil {
			return nil, err
		}
	}

	// Complete uncommitted records remain in the log: they can be interleaved
	// with committed transactions. Do not revive them or let a new transaction
	// reuse their IDs; otherwise a later commit could mix old and new mutations.
	abandoned := make(map[uint64]struct{}, len(state.pending))
	for txn := range state.pending {
		abandoned[txn] = struct{}{}
	}
	return &Writer{
		f:         f,
		next:      state.last + 1,
		pending:   make(map[uint64]uint32),
		abandoned: abandoned,
	}, nil
}

// AvailableTxn returns an ID not abandoned by recovery for a single-transaction caller.
func (w *Writer) AvailableTxn() uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	for id := uint64(1); ; id++ {
		if _, abandoned := w.abandoned[id]; !abandoned && w.pending[id] == 0 {
			return id
		}
	}
}

func (w *Writer) Append(txn uint64, key, value []byte, del bool) (uint64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.failed { return 0, ErrFailed }
	if _, abandoned := w.abandoned[txn]; abandoned {
		return 0, ErrCommit
	}
	if w.next == 0 {
		return 0, ErrSequence
	}
	seq := w.next
	w.next++
	flags := byte(0)
	if del {
		flags = 1
	}
	if e := writeRecord(w.f, mutationKind, flags, seq, txn, key, value); e != nil {
		w.failed = true
		return 0, e
	}
	w.pending[txn]++
	return seq, nil
}

func (w *Writer) Commit(txn uint64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return os.ErrClosed
	}
	if w.failed { return ErrFailed }
	if w.next == 0 {
		return ErrSequence
	}
	n := w.pending[txn]
	if n == 0 {
		return ErrCommit
	}
	if e := writeRecord(w.f, commitKind, 0, w.next, txn, u32(n), nil); e != nil {
		w.failed = true
		return e
	}
	w.next++
	delete(w.pending, txn)
	return nil
}

func (w *Writer) Sync() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return os.ErrClosed
	}
	if w.failed { return ErrFailed }
	if err := w.f.Sync(); err != nil { w.failed = true; return err }
	return nil
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	e := w.f.Close()
	w.f = nil
	return e
}

func u32(n uint32) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, n)
	return b
}

func writeRecord(w io.Writer, kind, flags byte, seq, txn uint64, key, val []byte) error {
	h := make([]byte, headerSize)
	binary.BigEndian.PutUint32(h[0:4], pageMagic)
	binary.BigEndian.PutUint16(h[4:6], version)
	h[6] = kind
	h[7] = flags
	binary.BigEndian.PutUint64(h[8:16], seq)
	binary.BigEndian.PutUint64(h[16:24], txn)
	binary.BigEndian.PutUint32(h[24:28], uint32(len(key)))
	binary.BigEndian.PutUint32(h[28:32], uint32(len(val)))
	body := append(append(h, key...), val...)
	tail := make([]byte, 4)
	binary.BigEndian.PutUint32(tail, crc32.ChecksumIEEE(body))
	if n, e := w.Write(body); e != nil {
		return e
	} else if n != len(body) { return io.ErrShortWrite }
	if n, e := w.Write(tail); e != nil { return e } else if n != len(tail) { return io.ErrShortWrite }
	return nil
}

type pendingTxn struct {
	count     uint64
	mutations []Mutation
}

type scanResult struct {
	end     uint64 // byte offset after the last fully validated record
	last    uint64 // sequence of that record, including uncommitted mutations
	pending map[uint64]pendingTxn
}

// scan shares the record and transaction validation used by Open and Replay.
// A nil apply validates without allocating mutation payload copies.
// On success, end identifies the only safe append boundary.
func scan(data []byte, apply func(Mutation) error) (scanResult, error) {
	state := scanResult{pending: make(map[uint64]pendingTxn)}
	for state.end < uint64(len(data)) {
		off := state.end
		rem := uint64(len(data)) - off
		if rem < uint64(headerSize) {
			break
		}
		h := data[off : off+headerSize]
		if binary.BigEndian.Uint32(h[0:4]) != pageMagic || binary.BigEndian.Uint16(h[4:6]) != version {
			return scanResult{}, ErrCorrupt
		}
		kind := h[6]
		seq := binary.BigEndian.Uint64(h[8:16])
		txn := binary.BigEndian.Uint64(h[16:24])
		kl := uint64(binary.BigEndian.Uint32(h[24:28]))
		vl := uint64(binary.BigEndian.Uint32(h[28:32]))
		total := uint64(headerSize) + kl + vl + 4
		if total > rem {
			break
		}
		body := data[off : off+total-4]
		if crc32.ChecksumIEEE(body) != binary.BigEndian.Uint32(data[off+total-4:off+total]) {
			return scanResult{}, ErrCorrupt
		}
		if seq <= state.last {
			return scanResult{}, ErrSequence
		}
		payload := data[off+headerSize : off+headerSize+kl+vl]
		switch kind {
		case mutationKind:
			p := state.pending[txn]
			p.count++
			if apply != nil {
				p.mutations = append(p.mutations, Mutation{
					Seq: seq, Txn: txn,
					Key:    append([]byte(nil), payload[:kl]...),
					Value:  append([]byte(nil), payload[kl:]...),
					Delete: h[7]&1 != 0,
				})
			}
			state.pending[txn] = p
		case commitKind:
			p := state.pending[txn]
			if kl != 4 || vl != 0 || p.count != uint64(binary.BigEndian.Uint32(payload)) {
				return scanResult{}, ErrCommit
			}
			for _, m := range p.mutations {
				if e := apply(m); e != nil {
					return scanResult{}, e
				}
			}
			delete(state.pending, txn)
		default:
			return scanResult{}, ErrCorrupt
		}
		// Advance only after the entire record and its semantics are validated.
		state.last = seq
		state.end += total
	}
	return state, nil
}

// Replay is read-only and applies only transactions with complete commit records.
// If it returns an error, the caller must discard any partially reconstructed view.
func Replay(path string, apply func(Mutation) error) error {
	data, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	_, e = scan(data, apply)
	return e
}
