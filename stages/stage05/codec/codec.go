package codec

import (
 "bytes"
 "encoding/binary"
 "errors"
 "fmt"
)

type Type byte
const (
 Bool Type = iota+1
 Int64
 String
 Bytes
)

type Column struct { Name string; Type Type; Nullable bool }
type Schema struct { Name string; Version uint16; PrimaryKey string; Columns []Column }
type Value struct { Type Type; Null bool; Bool bool; Int64 int64; String string; Bytes []byte }

var (
 ErrDecode=errors.New("codec: invalid encoding")
 ErrSchemaMismatch=errors.New("codec: schema mismatch")
 ErrInvalidValue=errors.New("codec: invalid value")
)

const magic uint32=0x54424c31
const version byte=1

func (s Schema) Validate() error {
 if s.Name==""||s.Version==0||len(s.Columns)==0{return ErrSchemaMismatch}
 seen:=make(map[string]struct{},len(s.Columns));found:=false
 for _,c:=range s.Columns {
  if c.Name=="" {return ErrSchemaMismatch}
  if _,ok:=seen[c.Name];ok{return ErrSchemaMismatch};seen[c.Name]=struct{}{}
  if c.Type<Bool||c.Type>Bytes{return ErrSchemaMismatch}
  if c.Name==s.PrimaryKey {found=true}
 }
 if s.PrimaryKey==""||!found{return ErrSchemaMismatch}
 return nil
}

func Encode(s Schema,row map[string]Value)([]byte,error) {
 if err:=s.Validate();err!=nil{return nil,err}
 if len(row)!=len(s.Columns){return nil,ErrInvalidValue}
 nulls:=make([]byte,(len(s.Columns)+7)/8)
 var body bytes.Buffer
 for i,c:=range s.Columns {
  v,ok:=row[c.Name];if !ok{return nil,ErrInvalidValue}
  if v.Null {if !c.Nullable{return nil,ErrInvalidValue};nulls[i/8]|=1<<uint(i%8);continue}
  if v.Type!=c.Type{return nil,ErrInvalidValue}
  switch c.Type {
  case Bool: if v.Bool {body.WriteByte(1)} else {body.WriteByte(0)}
  case Int64: var b [8]byte;binary.BigEndian.PutUint64(b[:],uint64(v.Int64));body.Write(b[:])
  case String: if err:=writeBytes(&body,[]byte(v.String));err!=nil{return nil,err}
  case Bytes: if err:=writeBytes(&body,v.Bytes);err!=nil{return nil,err}
  }
 }
 var out bytes.Buffer
 var h [9]byte;binary.BigEndian.PutUint32(h[0:4],magic);h[4]=version;binary.BigEndian.PutUint16(h[5:7],s.Version);binary.BigEndian.PutUint16(h[7:9],uint16(len(s.Columns)));out.Write(h[:]);out.Write(nulls);out.Write(body.Bytes())
 return out.Bytes(),nil
}

func Decode(s Schema,data []byte)(map[string]Value,error) {
 if err:=s.Validate();err!=nil{return nil,err}
 if len(data)<9{return nil,ErrDecode}
 if binary.BigEndian.Uint32(data[:4])!=magic||data[4]!=version{return nil,ErrDecode}
 if binary.BigEndian.Uint16(data[5:7])!=s.Version{return nil,ErrSchemaMismatch}
 count:=int(binary.BigEndian.Uint16(data[7:9]));if count!=len(s.Columns){return nil,ErrSchemaMismatch}
 nbytes:=(count+7)/8;if len(data)<9+nbytes{return nil,ErrDecode}
 nulls:=data[9:9+nbytes];off:=9+nbytes;row:=make(map[string]Value,count)
 for i,c:=range s.Columns {
  if nulls[i/8]&(1<<uint(i%8))!=0 {if !c.Nullable{return nil,ErrDecode};row[c.Name]=Value{Type:c.Type,Null:true};continue}
  v:=Value{Type:c.Type}
  switch c.Type {
  case Bool: if off>=len(data)||data[off]>1{return nil,ErrDecode};v.Bool=data[off]==1;off++
  case Int64: if len(data)-off<8{return nil,ErrDecode};v.Int64=int64(binary.BigEndian.Uint64(data[off:off+8]));off+=8
  case String,Bytes:
   raw,n,err:=readBytes(data[off:]);if err!=nil{return nil,err};off+=n
   if c.Type==String {if !utf8Valid(raw){return nil,ErrDecode};v.String=string(raw)} else {v.Bytes=append([]byte(nil),raw...)}
  default:return nil,ErrDecode
  }
  row[c.Name]=v
 }
 if off!=len(data){return nil,ErrDecode}
 return row,nil
}

func writeBytes(b *bytes.Buffer,p []byte) error {if uint64(len(p))>uint64(^uint32(0)){return ErrInvalidValue};var h [4]byte;binary.BigEndian.PutUint32(h[:],uint32(len(p)));b.Write(h[:]);b.Write(p);return nil}
func readBytes(data []byte)([]byte,int,error){if len(data)<4{return nil,0,ErrDecode};n:=int(binary.BigEndian.Uint32(data[:4]));if n>len(data)-4{return nil,0,ErrDecode};return data[4:4+n],4+n,nil}
func utf8Valid(p []byte) bool {for len(p)>0 {r,size:=decodeRune(p);if r=='\uFFFD'&&size==1{return false};p=p[size:]};return true}
func decodeRune(p []byte)(rune,int){if len(p)==0{return 0,0};if p[0]<0x80{return rune(p[0]),1};if len(p)<2{return '\uFFFD',1};if p[0]&0xe0==0xc0&&p[1]&0xc0==0x80{return rune(p[0]&0x1f)<<6|rune(p[1]&0x3f),2};if len(p)<3{return '\uFFFD',1};if p[0]&0xf0==0xe0&&p[1]&0xc0==0x80&&p[2]&0xc0==0x80{return rune(p[0]&0x0f)<<12|rune(p[1]&0x3f)<<6|rune(p[2]&0x3f),3};if len(p)<4{return '\uFFFD',1};if p[0]&0xf8==0xf0&&p[1]&0xc0==0x80&&p[2]&0xc0==0x80&&p[3]&0xc0==0x80{return rune(p[0]&7)<<18|rune(p[1]&0x3f)<<12|rune(p[2]&0x3f)<<6|rune(p[3]&0x3f),4};return '\uFFFD',1}
