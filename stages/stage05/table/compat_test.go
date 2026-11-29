package table

import (
 "errors"
 "path/filepath"
 "sync"
 "testing"

 "github.com/bruceblink/go-sqldb/stages/stage04/durablekv"
 "github.com/bruceblink/go-sqldb/stages/stage05/codec"
)

func TestLegacyRowRemainsReadableAndUnique(t *testing.T){
 p:=filepath.Join(t.TempDir(),"db.wal");s,err:=durablekv.Open(p);if err!=nil{t.Fatal(err)}
 tab,err:=Open(s,users());if err!=nil{t.Fatal(err)}
 row:=user(9,"legacy");legacy,err:=tab.legacyValue(row["id"]);if err!=nil{t.Fatal(err)}
 encoded,err:=codec.Encode(users(),row);if err!=nil{t.Fatal(err)}
 if err=s.Set(legacy,encoded);err!=nil{t.Fatal(err)}
 got,err:=tab.Get(codec.Value{Type:codec.Int64,Int64:9});if err!=nil||got["name"].String!="legacy"{t.Fatalf("got=%+v err=%v",got,err)}
 if err=tab.Insert(user(9,"duplicate"));!errors.Is(err,ErrDuplicateKey){t.Fatal(err)}
 _=s.Close()
}

func TestSharedStoreHandlesHaveAtomicInsert(t *testing.T){
 store:=newMemoryKV();a,err:=Open(store,users());if err!=nil{t.Fatal(err)}
 b,err:=Open(store,users());if err!=nil{t.Fatal(err)}
 results:=make(chan error,32);start:=make(chan struct{});var wg sync.WaitGroup
 for i:=0;i<16;i++{wg.Add(2);go func(){defer wg.Done();<-start;results<-a.Insert(user(11,"a"))}();go func(){defer wg.Done();<-start;results<-b.Insert(user(11,"b"))}()}
 close(start);wg.Wait();wins,dups:=0,0
 for i:=0;i<32;i++{err:=<-results;switch err{case nil:wins++;case ErrDuplicateKey:dups++;default:t.Fatal(err)}}
 if wins!=1||dups!=31{t.Fatalf("wins=%d dups=%d",wins,dups)}
}
