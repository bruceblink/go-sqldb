package durablekv

import (
 "os"
 "path/filepath"
 "testing"
 "github.com/bruceblink/go-sqldb/stages/stage04/wal"
)

func TestRoundTripAndRepeatRecovery(t *testing.T){
 path:=filepath.Join(t.TempDir(),"db.wal")
 s,err:=Open(path);if err!=nil{t.Fatal(err)}
 if err:=s.Set([]byte("a"),[]byte("one"));err!=nil{t.Fatal(err)}
 if err:=s.Set([]byte("b"),[]byte("two"));err!=nil{t.Fatal(err)}
 if err:=s.Delete([]byte("a"));err!=nil{t.Fatal(err)}
 if err:=s.Close();err!=nil{t.Fatal(err)}
 for i:=0;i<2;i++{
  s,err=Open(path);if err!=nil{t.Fatal(err)}
  if _,ok:=s.Get([]byte("a"));ok{t.Fatal("deleted key recovered")}
  got,ok:=s.Get([]byte("b"));if !ok||string(got)!="two"{t.Fatalf("b=%q ok=%v",got,ok)}
  if err:=s.Close();err!=nil{t.Fatal(err)}
 }
}

func TestUncommittedTailIsIgnored(t *testing.T){
 path:=filepath.Join(t.TempDir(),"db.wal")
 s,err:=Open(path);if err!=nil{t.Fatal(err)}
 if err:=s.Set([]byte("a"),[]byte("one"));err!=nil{t.Fatal(err)}
 if err:=s.Close();err!=nil{t.Fatal(err)}
 f,err:=os.OpenFile(path,os.O_APPEND|os.O_WRONLY,0600);if err!=nil{t.Fatal(err)}
 if _,err:=f.Write([]byte{1,2,3});err!=nil{t.Fatal(err)};_ = f.Close()
 s,err=Open(path);if err!=nil{t.Fatal(err)}
 defer s.Close()
 if got,ok:=s.Get([]byte("a"));!ok||string(got)!="one"{t.Fatalf("a=%q ok=%v",got,ok)}
}

func TestReopenAfterAbandonedTransaction(t *testing.T) {
 path := filepath.Join(t.TempDir(), "db.wal")
 w, err := wal.Open(path)
 if err != nil { t.Fatal(err) }
 if _, err = w.Append(1, []byte("abandoned"), []byte("old"), false); err != nil { t.Fatal(err) }
 if err = w.Sync(); err != nil { t.Fatal(err) }
 if err = w.Close(); err != nil { t.Fatal(err) }
 s, err := Open(path)
 if err != nil { t.Fatal(err) }
 if err = s.Set([]byte("new"), []byte("value")); err != nil { t.Fatal(err) }
 if err = s.Close(); err != nil { t.Fatal(err) }
 s, err = Open(path)
 if err != nil { t.Fatal(err) }
 defer s.Close()
 if _, ok := s.Get([]byte("abandoned")); ok { t.Fatal("abandoned transaction recovered") }
 if got, ok := s.Get([]byte("new")); !ok || string(got) != "value" { t.Fatalf("new=%q ok=%v", got, ok) }
}
