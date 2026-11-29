package wal

import ("encoding/binary";"errors";"hash/crc32";"io";"os";"sync")
const pageMagic uint32=0x57414c31
const version uint16=1
const mutationKind byte=1
const commitKind byte=2
const headerSize=32
var(ErrCorrupt=errors.New("wal: corrupt record");ErrSequence=errors.New("wal: invalid sequence");ErrCommit=errors.New("wal: invalid commit"))
type Mutation struct{Seq uint64;Txn uint64;Key []byte;Value []byte;Delete bool}
type Writer struct{mu sync.Mutex;f *os.File;next uint64;pending map[uint64]uint32}
func Open(path string)(*Writer,error){
 last,e:=highestSequence(path);if e!=nil{return nil,e}
 f,e:=os.OpenFile(path,os.O_CREATE|os.O_RDWR|os.O_APPEND,0600);if e!=nil{return nil,e}
 return &Writer{f:f,next:last+1,pending:make(map[uint64]uint32)},nil
}
func highestSequence(path string)(uint64,error){
 data,e:=os.ReadFile(path);if os.IsNotExist(e){return 0,nil};if e!=nil{return 0,e}
 var off,last uint64
 for off<uint64(len(data)){
  rem:=uint64(len(data))-off;if rem<uint64(headerSize){break}
  h:=data[off:off+headerSize]
  if binary.BigEndian.Uint32(h[0:4])!=pageMagic||binary.BigEndian.Uint16(h[4:6])!=version{return 0,ErrCorrupt}
  seq:=binary.BigEndian.Uint64(h[8:16]);kl:=uint64(binary.BigEndian.Uint32(h[24:28]));vl:=uint64(binary.BigEndian.Uint32(h[28:32]))
  total:=uint64(headerSize)+kl+vl+4;if total>rem{break}
  body:=data[off:off+total-4]
  if crc32.ChecksumIEEE(body)!=binary.BigEndian.Uint32(data[off+total-4:off+total]){return 0,ErrCorrupt}
  if seq<=last{return 0,ErrSequence}
  last=seq;off+=total
 }
 return last,nil
}
func(w *Writer)Append(txn uint64,key,value []byte,del bool)(uint64,error){w.mu.Lock();defer w.mu.Unlock();if w.f==nil{return 0,os.ErrClosed};seq:=w.next;w.next++;flags:=byte(0);if del{flags=1};if e:=writeRecord(w.f,mutationKind,flags,seq,txn,key,value);e!=nil{return 0,e};w.pending[txn]++;return seq,nil}
func(w *Writer)Commit(txn uint64)error{w.mu.Lock();defer w.mu.Unlock();if w.f==nil{return os.ErrClosed};n:=w.pending[txn];if n==0{return ErrCommit};if e:=writeRecord(w.f,commitKind,0,w.next,txn,u32(n),nil);e!=nil{return e};w.next++;delete(w.pending,txn);return nil}
func(w *Writer)Sync()error{w.mu.Lock();defer w.mu.Unlock();if w.f==nil{return os.ErrClosed};return w.f.Sync()}
func(w *Writer)Close()error{w.mu.Lock();defer w.mu.Unlock();if w.f==nil{return nil};e:=w.f.Close();w.f=nil;return e}
func u32(n uint32)[]byte{b:=make([]byte,4);binary.BigEndian.PutUint32(b,n);return b}
func writeRecord(w io.Writer,kind,flags byte,seq,txn uint64,key,val []byte)error{h:=make([]byte,headerSize);binary.BigEndian.PutUint32(h[0:4],pageMagic);binary.BigEndian.PutUint16(h[4:6],version);h[6]=kind;h[7]=flags;binary.BigEndian.PutUint64(h[8:16],seq);binary.BigEndian.PutUint64(h[16:24],txn);binary.BigEndian.PutUint32(h[24:28],uint32(len(key)));binary.BigEndian.PutUint32(h[28:32],uint32(len(val)));body:=append(append(h,key...),val...);tail:=make([]byte,4);binary.BigEndian.PutUint32(tail,crc32.ChecksumIEEE(body));if _,e:=w.Write(body);e!=nil{return e};_,e:=w.Write(tail);return e}
func Replay(path string,apply func(Mutation)error)error{data,e:=os.ReadFile(path);if e!=nil{return e};pending:=make(map[uint64][]Mutation);var off,last uint64;for off<uint64(len(data)){rem:=uint64(len(data))-off;if rem<uint64(headerSize){break};h:=data[off:off+headerSize];if binary.BigEndian.Uint32(h[0:4])!=pageMagic||binary.BigEndian.Uint16(h[4:6])!=version{return ErrCorrupt};kind:=h[6];seq:=binary.BigEndian.Uint64(h[8:16]);txn:=binary.BigEndian.Uint64(h[16:24]);kl:=uint64(binary.BigEndian.Uint32(h[24:28]));vl:=uint64(binary.BigEndian.Uint32(h[28:32]));total:=uint64(headerSize)+kl+vl+4;if total>rem{break};body:=data[off:off+total-4];if crc32.ChecksumIEEE(body)!=binary.BigEndian.Uint32(data[off+total-4:off+total]){return ErrCorrupt};if seq<=last{return ErrSequence};last=seq;payload:=data[off+headerSize:off+headerSize+kl+vl];switch kind{case mutationKind:pending[txn]=append(pending[txn],Mutation{Seq:seq,Txn:txn,Key:append([]byte(nil),payload[:kl]...),Value:append([]byte(nil),payload[kl:]...),Delete:h[7]&1!=0});case commitKind:if kl!=4||vl!=0||len(pending[txn])!=int(binary.BigEndian.Uint32(payload)){return ErrCommit};for _,m:=range pending[txn]{if e:=apply(m);e!=nil{return e}};delete(pending,txn);default:return ErrCorrupt};off+=total};return nil}
