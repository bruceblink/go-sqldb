package table

import (
 "bytes"
 "encoding/binary"
 "encoding/hex"
 "errors"
 "fmt"
 "reflect"
 "sync"

 "github.com/bruceblink/go-sqldb/stages/stage05/codec"
)

type KV interface { Get([]byte)([]byte,bool); Set([]byte,[]byte) error; Delete([]byte) error }
type Table struct { mu *sync.Mutex; store KV; schema codec.Schema; prefix string }

var (
 ErrDuplicateKey=errors.New("table: duplicate primary key")
 ErrNotFound=errors.New("table: row not found")
 ErrSchemaMismatch=errors.New("table: schema mismatch")
 ErrPrimaryKey=errors.New("table: invalid primary key")
)

var locks sync.Map

func Open(store KV,s codec.Schema)(*Table,error) {
 if store==nil{return nil,ErrSchemaMismatch}
 if err:=s.Validate();err!=nil{return nil,err}
 key:=lockIdentity(store,s.Name)
 lock,_:=locks.LoadOrStore(key,&sync.Mutex{})
 t:=&Table{mu:lock.(*sync.Mutex),store:store,schema:s,prefix:"table/"+s.Name}
 meta:=[]byte(t.prefix+"/schema");want:=schemaBytes(s)
 if got,ok:=store.Get(meta);ok {if !bytes.Equal(got,want){return nil,ErrSchemaMismatch}} else if err:=store.Set(meta,want);err!=nil{return nil,err}
 return t,nil
}

func lockIdentity(store KV,name string)string {
 v:=reflect.ValueOf(store)
 if v.Kind()==reflect.Pointer {return fmt.Sprintf("%T:%x:%s",store,v.Pointer(),name)}
 return fmt.Sprintf("%T:%s",store,name)
}
func(t *Table) Schema() codec.Schema{return t.schema}

func(t *Table) Insert(row map[string]codec.Value) error {
 t.mu.Lock();defer t.mu.Unlock()
 key,err:=t.primary(row);if err!=nil{return err}
 legacy,err:=t.legacyOrderedValue(row[t.schema.PrimaryKey]);if err!=nil{return err}
 legacyLength,err:=t.legacyValue(row[t.schema.PrimaryKey]);if err!=nil{return err}
 current:=t.rowKey(key)
 if _,ok:=t.store.Get(current);ok{return ErrDuplicateKey}
 if _,ok:=t.store.Get(legacy);ok{return ErrDuplicateKey}
 if _,ok:=t.store.Get(legacyLength);ok{return ErrDuplicateKey}
 value,err:=codec.Encode(t.schema,row);if err!=nil{return err}
 return t.store.Set(current,value)
}
func(t *Table) Get(key codec.Value)(map[string]codec.Value,error) {
 t.mu.Lock();defer t.mu.Unlock()
 encoded,err:=t.primaryValue(key);if err!=nil{return nil,err}
 value,ok:=t.store.Get(t.rowKey(encoded));if !ok {legacy,err:=t.legacyOrderedValue(key);if err!=nil{return nil,err};value,ok=t.store.Get(legacy)}
 if !ok {legacy,err:=t.legacyValue(key);if err!=nil{return nil,err};value,ok=t.store.Get(legacy)}
 if !ok{return nil,ErrNotFound};return codec.Decode(t.schema,value)
}
func(t *Table) Update(key codec.Value,row map[string]codec.Value) error {
 t.mu.Lock();defer t.mu.Unlock()
 old,err:=t.primaryValue(key);if err!=nil{return err}
 current:=t.rowKey(old);if _,ok:=t.store.Get(current);!ok {current,err=t.legacyOrderedValue(key);if err!=nil{return err};if _,ok:=t.store.Get(current);!ok {current,err=t.legacyValue(key);if err!=nil{return err}}}
 raw,ok:=t.store.Get(current);if !ok{return ErrNotFound}
 if _,err:=codec.Decode(t.schema,raw);err!=nil{return err}
 supplied,err:=t.primary(row);if err!=nil{return err};if !bytes.Equal(old,supplied){return ErrPrimaryKey}
 value,err:=codec.Encode(t.schema,row);if err!=nil{return err};return t.store.Set(current,value)
}
func(t *Table) Delete(key codec.Value) error {
 t.mu.Lock();defer t.mu.Unlock()
 encoded,err:=t.primaryValue(key);if err!=nil{return err}
 current:=t.rowKey(encoded);if _,ok:=t.store.Get(current);!ok {current,err=t.legacyOrderedValue(key);if err!=nil{return err};if _,ok:=t.store.Get(current);!ok {current,err=t.legacyValue(key);if err!=nil{return err}}}
 if _,ok:=t.store.Get(current);!ok{return ErrNotFound};return t.store.Delete(current)
}
func(t *Table) primary(row map[string]codec.Value)([]byte,error){v,ok:=row[t.schema.PrimaryKey];if !ok||v.Null{return nil,ErrPrimaryKey};return t.primaryValue(v)}
func(t *Table) primaryValue(v codec.Value)([]byte,error){
 col:=codec.Column{};for _,c:=range t.schema.Columns{if c.Name==t.schema.PrimaryKey{col=c;break}}
 if v.Null||v.Type!=col.Type{return nil,ErrPrimaryKey};out:=[]byte{byte(v.Type)}
 switch v.Type {case codec.Bool:if v.Bool{out=append(out,1)}else{out=append(out,0)}
 case codec.Int64:var b [8]byte;binary.BigEndian.PutUint64(b[:],uint64(v.Int64)^(uint64(1)<<63));out=append(out,b[:]...)
 case codec.String:out=append(out,orderedBytes([]byte(v.String))...)
 case codec.Bytes:out=append(out,orderedBytes(v.Bytes)...)
 default:return nil,ErrPrimaryKey};return out,nil
}
func(t *Table) legacyOrderedValue(v codec.Value)([]byte,error) {
 if v.Null{return nil,ErrPrimaryKey}
 out:=[]byte{byte(v.Type)}
 switch v.Type {
 case codec.Bool:if v.Bool{out=append(out,1)}else{out=append(out,0)}
 case codec.Int64:var b [8]byte;binary.BigEndian.PutUint64(b[:],uint64(v.Int64)^(uint64(1)<<63));out=append(out,b[:]...)
 case codec.String:out=append(out,orderedBytes([]byte(v.String))...)
 case codec.Bytes:out=append(out,orderedBytes(v.Bytes)...)
 default:return nil,ErrPrimaryKey
 }
 return []byte(fmt.Sprintf("%s/row/%s",t.prefix,hex.EncodeToString(out))),nil
}
func(t *Table) legacyValue(v codec.Value)([]byte,error) {
 if v.Null{return nil,ErrPrimaryKey}
 out:=[]byte{byte(v.Type)}
 switch v.Type {
 case codec.Bool:if v.Bool{out=append(out,1)}else{out=append(out,0)}
 case codec.Int64:var b [8]byte;binary.BigEndian.PutUint64(b[:],uint64(v.Int64));out=append(out,b[:]...)
 case codec.String:out=appendLen(out,[]byte(v.String))
 case codec.Bytes:out=appendLen(out,v.Bytes)
 default:return nil,ErrPrimaryKey
 }
 return []byte(fmt.Sprintf("%s/row/%s",t.prefix,hex.EncodeToString(out))),nil
}
func(t *Table) rowKey(pk []byte)[]byte{return []byte(fmt.Sprintf("%s/row/v2/%s",t.prefix,hex.EncodeToString(pk)))}
func orderedBytes(p []byte)[]byte{out:=make([]byte,0,len(p)+2);for _,b:=range p{if b==0{out=append(out,0,255)}else{out=append(out,b)}};return append(out,0,0)}
func appendLen(dst,p []byte)[]byte{var b [4]byte;binary.BigEndian.PutUint32(b[:],uint32(len(p)));return append(append(dst,b[:]...),p...)}
func schemaBytes(s codec.Schema)[]byte{var out []byte;out=appendLen(out,[]byte(s.Name));var b [2]byte;binary.BigEndian.PutUint16(b[:],s.Version);out=append(out,b[:]...);out=appendLen(out,[]byte(s.PrimaryKey));for _,c:=range s.Columns{out=appendLen(out,[]byte(c.Name));out=append(out,byte(c.Type));if c.Nullable{out=append(out,1)}else{out=append(out,0)}};return out}
