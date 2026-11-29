package codec

import (
 "bytes"
 "errors"
 "testing"
)

func schema() Schema {return Schema{Name:"users",Version:1,PrimaryKey:"id",Columns:[]Column{{Name:"id",Type:Int64},{Name:"name",Type:String},{Name:"active",Type:Bool},{Name:"note",Type:Bytes,Nullable:true}}}}

func TestRoundTripDeterministic(t *testing.T){
 s:=schema();row:=map[string]Value{"id":{Type:Int64,Int64:42},"name":{Type:String,String:"张三"},"active":{Type:Bool,Bool:true},"note":{Type:Bytes,Bytes:[]byte{1,2,3}}}
 a,err:=Encode(s,row);if err!=nil{t.Fatal(err)};b,err:=Encode(s,row);if err!=nil{t.Fatal(err)}
 if !bytes.Equal(a,b){t.Fatal("encoding is not deterministic")}
 got,err:=Decode(s,a);if err!=nil{t.Fatal(err)}
 if got["id"].Int64!=42||got["name"].String!="张三"||!got["active"].Bool||!bytes.Equal(got["note"].Bytes,[]byte{1,2,3}){t.Fatalf("got=%+v",got)}
 got["note"].Bytes[0]=9;if row["note"].Bytes[0]!=1{t.Fatal("decoder leaked input buffer")}
}

func TestNullableAndErrors(t *testing.T){
 s:=schema();row:=map[string]Value{"id":{Type:Int64,Int64:1},"name":{Type:String,String:"x"},"active":{Type:Bool,Bool:false},"note":{Type:Bytes,Null:true,Type:Bytes}}
 if _,err:=Encode(s,row);err!=nil{t.Fatal(err)}
 if _,err:=Encode(s,map[string]Value{"id":{Type:Int64,Int64:1},"name":{Type:String,String:"x"},"active":{Type:Bool,Bool:false}});!errors.Is(err,ErrInvalidValue){t.Fatal(err)}
 data,_:=Encode(s,row);if _,err:=Decode(Schema{Name:"users",Version:2,PrimaryKey:"id",Columns:s.Columns},data);!errors.Is(err,ErrSchemaMismatch){t.Fatal(err)}
 if _,err:=Decode(s,append(data,1));!errors.Is(err,ErrDecode){t.Fatal(err)}
}
