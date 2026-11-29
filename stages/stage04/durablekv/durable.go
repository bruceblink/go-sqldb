package durablekv

import (
 "errors"
 "os"
 "sync"

 "github.com/bruceblink/go-sqldb/stages/stage01/kv"
 "github.com/bruceblink/go-sqldb/stages/stage04/wal"
)

type mutationLog interface {
 Append(uint64, []byte, []byte, bool) (uint64, error)
 Commit(uint64) error
 Sync() error
 Close() error
}

type Store struct {
 mu sync.Mutex
 mem *kv.Memory
 log mutationLog
 failed bool
 txn uint64
}

func Open(path string) (*Store,error) {
 mem:=kv.NewMemory()
 err:=wal.Replay(path,func(m wal.Mutation) error {
  if m.Delete { return mem.Delete(m.Key) }
  return mem.Set(m.Key,m.Value)
 })
 if err!=nil && !errors.Is(err,os.ErrNotExist) { return nil,err }
 log,err:=wal.Open(path);if err!=nil{return nil,err}
 return &Store{mem:mem,log:log,txn:log.AvailableTxn()},nil
}

func (s *Store) Get(key []byte)([]byte,bool){return s.mem.Get(key)}

func (s *Store) Set(key,value []byte) error {
 s.mu.Lock();defer s.mu.Unlock()
 if s.failed { return wal.ErrFailed }
 if _,err:=s.log.Append(s.txn,key,value,false);err!=nil{s.failed=true;return err}
 if err:=s.log.Commit(s.txn);err!=nil{s.failed=true;return err}
 if err:=s.log.Sync();err!=nil{s.failed=true;return err}
 return s.mem.Set(key,value)
}

func (s *Store) Delete(key []byte) error {
 s.mu.Lock();defer s.mu.Unlock()
 if s.failed { return wal.ErrFailed }
 if _,err:=s.log.Append(s.txn,key,nil,true);err!=nil{s.failed=true;return err}
 if err:=s.log.Commit(s.txn);err!=nil{s.failed=true;return err}
 if err:=s.log.Sync();err!=nil{s.failed=true;return err}
 return s.mem.Delete(key)
}

func (s *Store) Close() error { s.mu.Lock();defer s.mu.Unlock();return s.log.Close() }
