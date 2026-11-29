package table

import (
 "errors"
 "path/filepath"
 "testing"

 "github.com/bruceblink/go-sqldb/stages/stage04/durablekv"
 "github.com/bruceblink/go-sqldb/stages/stage05/codec"
)

func TestPreviousOrderedStringAndBytesRows(t *testing.T){
 cases:=[]struct{name string; typ codec.Type}{
  {"string",codec.String},{"bytes",codec.Bytes},
 }
 for _,tc:=range cases{t.Run(tc.name,func(t *testing.T){
  p:=filepath.Join(t.TempDir(),"db.wal");s,err:=durablekv.Open(p);if err!=nil{t.Fatal(err)}
  schema:=codec.Schema{Name:"items_"+tc.name,Version:1,PrimaryKey:"id",Columns:[]codec.Column{{Name:"id",Type:tc.typ},{Name:"value",Type:codec.String}}}
  tab,err:=Open(s,schema);if err!=nil{t.Fatal(err)}
  var key codec.Value;var row map[string]codec.Value
  if tc.typ==codec.String {key=codec.Value{Type:codec.String,String:"aa"};row=map[string]codec.Value{"id":key,"value":{Type:codec.String,String:"old"}}} else {key=codec.Value{Type:codec.Bytes,Bytes:[]byte("aa")};row=map[string]codec.Value{"id":key,"value":{Type:codec.String,String:"old"}}}
  ordered,err:=tab.legacyOrderedValue(key);if err!=nil{t.Fatal(err)}
  encoded,err:=codec.Encode(schema,row);if err!=nil{t.Fatal(err)}
  if err=s.Set(ordered,encoded);err!=nil{t.Fatal(err)}
  if got,err:=tab.Get(key);err!=nil||got["value"].String!="old"{t.Fatalf("get=%+v err=%v",got,err)}
  updated:=map[string]codec.Value{"id":key,"value":{Type:codec.String,String:"new"}}
  if err=tab.Update(key,updated);err!=nil{t.Fatal(err)}
  if got,err:=tab.Get(key);err!=nil||got["value"].String!="new"{t.Fatalf("update=%+v err=%v",got,err)}
  if err=tab.Insert(updated);!errors.Is(err,ErrDuplicateKey){t.Fatal(err)}
  if err=tab.Delete(key);err!=nil{t.Fatal(err)}
  if err=tab.Delete(key);!errors.Is(err,ErrNotFound){t.Fatal(err)}
  _=s.Close()
 })}
}
