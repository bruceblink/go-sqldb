package table

import (
 "errors"
 "path/filepath"
 "testing"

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
