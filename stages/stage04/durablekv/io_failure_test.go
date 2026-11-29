package durablekv

import (
 "errors"
 "path/filepath"
 "testing"

 "github.com/bruceblink/go-sqldb/stages/stage04/wal"
)

var errInjected = errors.New("injected failure")

type failingLog struct {
 mutationLog
 stage string
}

func (f failingLog) Append(id uint64,k,v []byte,d bool)(uint64,error){
 if f.stage=="append"{return 0,errInjected}
 return f.mutationLog.Append(id,k,v,d)
}
func (f failingLog) Commit(id uint64)error{
 if f.stage=="commit"{return errInjected}
 return f.mutationLog.Commit(id)
}
func (f failingLog) Sync()error{
 if f.stage=="sync"{return errInjected}
 return f.mutationLog.Sync()
}

func TestPersistenceFailure(t *testing.T){
 for _,stage:=range []string{"append","commit","sync"}{
  for _,del:=range []bool{false,true}{
   name:=stage+"/set";if del{name=stage+"/delete"}
   t.Run(name,func(t *testing.T){
    p:=filepath.Join(t.TempDir(),"db.wal")
    s,err:=Open(p);if err!=nil{t.Fatal(err)}
    if err=s.Set([]byte("k"),[]byte("old"));err!=nil{t.Fatal(err)}
    s.log=failingLog{mutationLog:s.log,stage:stage}
    if del{err=s.Delete([]byte("k"))}else{err=s.Set([]byte("k"),[]byte("new"))}
    if !errors.Is(err,errInjected){t.Fatal(err)}
    if v,ok:=s.Get([]byte("k"));!ok||string(v)!="old"{t.Fatalf("memory changed: %q %v",v,ok)}
    if err=s.Set([]byte("other"),nil);!errors.Is(err,wal.ErrFailed){t.Fatal(err)}
    if err=s.Delete([]byte("k"));!errors.Is(err,wal.ErrFailed){t.Fatal(err)}
    if err=s.Close();err!=nil{t.Fatal(err)}
    s,err=Open(p);if err!=nil{t.Fatal(err)}
    defer s.Close()
    v,ok:=s.Get([]byte("k"))
    if stage=="sync" {
     if del && ok || !del && (!ok||string(v)!="new"){t.Fatalf("recovery: %q %v",v,ok)}
    }else if !ok||string(v)!="old"{t.Fatalf("recovery: %q %v",v,ok)}
    if err=s.Set([]byte("after"),[]byte("ok"));err!=nil{t.Fatal(err)}
   })
  }
 }
}
