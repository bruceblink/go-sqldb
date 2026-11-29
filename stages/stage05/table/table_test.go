package table

import (
 "bytes"
 "errors"
 "path/filepath"
 "testing"
 "sync"

 "github.com/bruceblink/go-sqldb/stages/stage04/durablekv"
 "github.com/bruceblink/go-sqldb/stages/stage05/codec"
)

func users() codec.Schema{return codec.Schema{Name:"users",Version:1,PrimaryKey:"id",Columns:[]codec.Column{{Name:"id",Type:codec.Int64},{Name:"name",Type:codec.String},{Name:"note",Type:codec.String,Nullable:true}}}}
func user(id int64,name string)map[string]codec.Value{return map[string]codec.Value{"id":{Type:codec.Int64,Int64:id},"name":{Type:codec.String,String:name},"note":{Type:codec.String,Null:true}}}

func TestCRUDAndRestart(t *testing.T){
 p:=filepath.Join(t.TempDir(),"db.wal");s,err:=durablekv.Open(p);if err!=nil{t.Fatal(err)}
 tab,err:=Open(s,users());if err!=nil{t.Fatal(err)}
 if err=tab.Insert(user(1,"one"));err!=nil{t.Fatal(err)}
 if err=tab.Insert(user(1,"duplicate"));!errors.Is(err,ErrDuplicateKey){t.Fatal(err)}
 got,err:=tab.Get(codec.Value{Type:codec.Int64,Int64:1});if err!=nil||got["name"].String!="one"{t.Fatalf("got=%+v err=%v",got,err)}
 updated:=user(1,"updated");if err=tab.Update(codec.Value{Type:codec.Int64,Int64:1},updated);err!=nil{t.Fatal(err)}
 if err=tab.Delete(codec.Value{Type:codec.Int64,Int64:1});err!=nil{t.Fatal(err)}
 if err=tab.Delete(codec.Value{Type:codec.Int64,Int64:1});!errors.Is(err,ErrNotFound){t.Fatal(err)}
 if err=s.Close();err!=nil{t.Fatal(err)}
 s,err=durablekv.Open(p);if err!=nil{t.Fatal(err)}
 tab,err=Open(s,users());if err!=nil{t.Fatal(err)}
 if _,err=tab.Get(codec.Value{Type:codec.Int64,Int64:1});!errors.Is(err,ErrNotFound){t.Fatal(err)}
 if err=s.Close();err!=nil{t.Fatal(err)}
}

func TestSchemaMismatch(t *testing.T){
 p:=filepath.Join(t.TempDir(),"db.wal");s,err:=durablekv.Open(p);if err!=nil{t.Fatal(err)}
 if _,err=Open(s,users());err!=nil{t.Fatal(err)};_ = s.Close()
 s,err=durablekv.Open(p);if err!=nil{t.Fatal(err)}
 bad:=users();bad.Version=2
 if _,err=Open(s,bad);!errors.Is(err,ErrSchemaMismatch){t.Fatal(err)}
 _=s.Close()
}

func TestConcurrentInsertSingleWinner(t *testing.T) {
 s:=users(); fake:=newMemoryKV(); tab,err:=Open(fake,s);if err!=nil{t.Fatal(err)}
 const n=32; results:=make(chan error,n);start:=make(chan struct{})
 for i:=0;i<n;i++{go func(){<-start;results<-tab.Insert(user(7,"same"))}()}
 close(start);wins:=0;duplicates:=0
 for i:=0;i<n;i++{err:=<-results;switch err{case nil:wins++;case ErrDuplicateKey:duplicates++;default:t.Fatal(err)}}
 if wins!=1||duplicates!=n-1{t.Fatalf("wins=%d duplicates=%d",wins,duplicates)}
}
func TestPrimaryKeyOrder(t *testing.T) {
 tab:=&Table{schema:users()}
 ints:=[][]byte{}
 for _,v:=range []int64{-1,0,1}{k,err:=tab.primaryValue(codec.Value{Type:codec.Int64,Int64:v});if err!=nil{t.Fatal(err)};ints=append(ints,k)}
 if !(bytes.Compare(ints[0],ints[1])<0&&bytes.Compare(ints[1],ints[2])<0){t.Fatalf("integer keys not ordered: %x",ints)}
 tab.schema.PrimaryKey="name";tab.schema.Columns=[]codec.Column{{Name:"name",Type:codec.String}}
 strings:=[][]byte{}
 for _,v:=range []string{"aa","z","za"}{k,err:=tab.primaryValue(codec.Value{Type:codec.String,String:v});if err!=nil{t.Fatal(err)};strings=append(strings,k)}
 if !(bytes.Compare(strings[0],strings[1])<0&&bytes.Compare(strings[1],strings[2])<0){t.Fatalf("string keys not ordered: %x",strings)}
}
type memoryKV struct{mu sync.Mutex; data map[string][]byte}
func newMemoryKV()*memoryKV{return &memoryKV{data:map[string][]byte{}}}
func(m *memoryKV)Get(k []byte)([]byte,bool){m.mu.Lock();defer m.mu.Unlock();v,ok:=m.data[string(k)];return append([]byte(nil),v...),ok}
func(m *memoryKV)Set(k,v []byte)error{m.mu.Lock();defer m.mu.Unlock();m.data[string(k)]=append([]byte(nil),v...);return nil}
func(m *memoryKV)Delete(k []byte)error{m.mu.Lock();defer m.mu.Unlock();delete(m.data,string(k));return nil}
