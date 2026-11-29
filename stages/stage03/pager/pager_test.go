package pager
import("errors";"os";"path/filepath";"testing")
func TestPagerRoundTrip(t *testing.T){path:=filepath.Join(t.TempDir(),"data.db");p,e:=Open(path);if e!=nil{t.Fatal(e)};x,e:=p.NewPage();if e!=nil{t.Fatal(e)};copy(x.Bytes(),"hello pager");if e=p.Flush();e!=nil{t.Fatal(e)};if e=p.Close();e!=nil{t.Fatal(e)};p,e=Open(path);if e!=nil{t.Fatal(e)};defer p.Close();x,e=p.GetPage(x.ID());if e!=nil{t.Fatal(e)};if string(x.Bytes()[:11])!="hello pager"{t.Fatalf("got %q",x.Bytes()[:11])}}
func TestPagerDirtyExistingPage(t *testing.T){path:=filepath.Join(t.TempDir(),"data.db");p,_:=Open(path);x,_:=p.NewPage();_ = p.Flush();copy(x.Bytes(),"updated");if e:=p.Dirty(x.ID());e!=nil{t.Fatal(e)};if e:=p.Close();e!=nil{t.Fatal(e)};p,e:=Open(path);if e!=nil{t.Fatal(e)};defer p.Close();x,e=p.GetPage(0);if e!=nil{t.Fatal(e)};if string(x.Bytes()[:7])!="updated"{t.Fatalf("got %q",x.Bytes()[:7])}}
func TestPagerRejectsInvalidPageAndCorruptFile(t *testing.T){path:=filepath.Join(t.TempDir(),"data.db");p,e:=Open(path);if e!=nil{t.Fatal(e)};if _,e=p.GetPage(0);!errors.Is(e,ErrInvalidPage){t.Fatalf("got %v",e)};_ = p.Close();if e=os.WriteFile(path,[]byte{1},0600);e!=nil{t.Fatal(e)};if _,e=Open(path);!errors.Is(e,ErrCorrupt){t.Fatalf("got %v",e)}}

func TestPagerRejectsShortRead(t *testing.T) {
 path:=filepath.Join(t.TempDir(),"data.db")
 p,e:=Open(path); if e!=nil { t.Fatal(e) }
 if _,e=p.NewPage(); e!=nil { t.Fatal(e) }
 if e=p.Flush(); e!=nil { t.Fatal(e) }
 if e=p.Close(); e!=nil { t.Fatal(e) }
 if e=os.Truncate(path, PageSize-1); e!=nil { t.Fatal(e) }
 p,e=Open(path); if e!=nil { t.Fatal(e) }
 defer p.Close()
 if _,e=p.GetPage(0); e==nil { t.Fatal("expected short-read error") }
}
