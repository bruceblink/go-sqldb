package wal

import (
 "errors"
 "io"
 "os"
 "path/filepath"
 "testing"
)

type faultFile struct {
 *os.File
 writes int
 failAt int
 syncFail bool
 short bool
}

var injected = errors.New("injected I/O failure")

func (f *faultFile) Write(p []byte) (int,error) {
 f.writes++
 if f.writes == f.failAt {
  n,err:=f.File.Write(p[:len(p)/2])
  if err!=nil{return n,err}
  if f.short{return n,nil}
  return n,injected
 }
 return f.File.Write(p)
}

func (f *faultFile) Sync() error {
 if f.syncFail{return injected}
 return f.File.Sync()
}

func TestWriterFailStop(t *testing.T) {
 for _,tc:=range []struct{name string; failAt int; syncFail,short bool}{
  {"mutation-body",1,false,false},
  {"mutation-crc",2,false,true},
  {"commit-body",3,false,false},
  {"commit-crc",4,false,true},
  {"sync",0,true,false},
 } {
  t.Run(tc.name,func(t *testing.T){
   p:=filepath.Join(t.TempDir(),"fault.wal")
   w,err:=Open(p);if err!=nil{t.Fatal(err)}
   f:=&faultFile{File:w.f.(*os.File),failAt:tc.failAt,syncFail:tc.syncFail,short:tc.short}
   w.f=f
   _,err=w.Append(1,[]byte("old"),[]byte("v"),false)
   if err==nil{err=w.Commit(1)}
   if err==nil{err=w.Sync()}
   want:=injected;if tc.short{want=io.ErrShortWrite}
   if !errors.Is(err,want){t.Fatalf("got %v want %v",err,want)}
   before:=f.writes
   if _,err=w.Append(2,[]byte("new"),nil,false);!errors.Is(err,ErrFailed){t.Fatal(err)}
   if err=w.Commit(1);!errors.Is(err,ErrFailed){t.Fatal(err)}
   if err=w.Sync();!errors.Is(err,ErrFailed){t.Fatal(err)}
   if f.writes!=before{t.Fatal("write after failure")}
   if err=w.Close();err!=nil{t.Fatal(err)}
   w,err=Open(p);if err!=nil{t.Fatal(err)}
   if _,err=w.Append(2,[]byte("new"),[]byte("v"),false);err!=nil{t.Fatal(err)}
   if err=w.Commit(2);err!=nil{t.Fatal(err)}
   if err=w.Sync();err!=nil{t.Fatal(err)}
   if err=w.Close();err!=nil{t.Fatal(err)}
   got:=map[string]bool{}
   if err=Replay(p,func(m Mutation)error{got[string(m.Key)]=true;return nil});err!=nil{t.Fatal(err)}
   if !got["new"] || got["old"]!=tc.syncFail{t.Fatalf("recovered %v",got)}
  })
 }
}
