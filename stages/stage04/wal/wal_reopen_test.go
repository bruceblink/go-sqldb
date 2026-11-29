package wal

import (
 "path/filepath"
 "testing"
)

func TestReopenContinuesSequence(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"db.wal")
 w,err:=Open(path);if err!=nil{t.Fatal(err)}
 if seq,err:=w.Append(1,[]byte("a"),[]byte("one"),false);err!=nil||seq!=1{t.Fatalf("first append: seq=%d err=%v",seq,err)}
 if err:=w.Commit(1);err!=nil{t.Fatal(err)}
 if err:=w.Close();err!=nil{t.Fatal(err)}
 w,err=Open(path);if err!=nil{t.Fatal(err)}
 if seq,err:=w.Append(2,[]byte("b"),[]byte("two"),false);err!=nil||seq!=3{t.Fatalf("reopen append: seq=%d err=%v",seq,err)}
 if err:=w.Commit(2);err!=nil{t.Fatal(err)}
 if err:=w.Close();err!=nil{t.Fatal(err)}
 var got []Mutation
 if err:=Replay(path,func(m Mutation)error{got=append(got,m);return nil});err!=nil{t.Fatal(err)}
 if len(got)!=2||got[0].Seq!=1||got[1].Seq!=3{t.Fatalf("replayed mutations=%+v",got)}
}
