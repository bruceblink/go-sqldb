package pager

import ("errors"; "io"; "os"; "sync")

const PageSize = 4096
var (ErrClosed=errors.New("pager: closed"); ErrInvalidPage=errors.New("pager: invalid page id"); ErrCorrupt=errors.New("pager: file size is not page aligned"))
type PageID uint64
type Page struct{id PageID; data []byte; dirty bool}
func (p *Page) ID() PageID{return p.id}
func (p *Page) Bytes() []byte{return p.data}
type Pager struct{mu sync.Mutex; file *os.File; pages map[PageID]*Page; nextID PageID; closed bool}
func Open(path string)(*Pager,error){f,e:=os.OpenFile(path,os.O_RDWR|os.O_CREATE,0600);if e!=nil{return nil,e};i,e:=f.Stat();if e!=nil{_ = f.Close();return nil,e};if i.Size()%PageSize!=0{_ = f.Close();return nil,ErrCorrupt};return &Pager{file:f,pages:make(map[PageID]*Page),nextID:PageID(i.Size()/PageSize)},nil}
func(p *Pager)GetPage(id PageID)(*Page,error){p.mu.Lock();defer p.mu.Unlock();if p.closed{return nil,ErrClosed};if id>=p.nextID{return nil,ErrInvalidPage};if x,ok:=p.pages[id];ok{return x,nil};b:=make([]byte,PageSize);n,e:=p.file.ReadAt(b,int64(id)*PageSize);if n!=PageSize{if e==nil{e=io.ErrUnexpectedEOF};if e==nil{e=io.ErrUnexpectedEOF};return nil,e};if e!=nil{return nil,e};x:=&Page{id:id,data:b};p.pages[id]=x;return x,nil}
func(p *Pager)NewPage()(*Page,error){p.mu.Lock();defer p.mu.Unlock();if p.closed{return nil,ErrClosed};id:=p.nextID;p.nextID++;x:=&Page{id:id,data:make([]byte,PageSize),dirty:true};p.pages[id]=x;return x,nil}
func(p *Pager)Dirty(id PageID)error{p.mu.Lock();defer p.mu.Unlock();if p.closed{return ErrClosed};x,ok:=p.pages[id];if !ok{return ErrInvalidPage};x.dirty=true;return nil}
func(p *Pager)Flush()error{p.mu.Lock();defer p.mu.Unlock();if p.closed{return ErrClosed};return p.flushLocked()}
func(p *Pager)flushLocked()error{for id,x:=range p.pages{if !x.dirty{continue};if _,e:=p.file.WriteAt(x.data,int64(id)*PageSize);e!=nil{return e};x.dirty=false};return p.file.Sync()}
func(p *Pager)Close()error{p.mu.Lock();defer p.mu.Unlock();if p.closed{return nil};if e:=p.flushLocked();e!=nil{return e};p.closed=true;return p.file.Close()}
func(p *Pager)PageCount()(uint64,error){p.mu.Lock();defer p.mu.Unlock();if p.closed{return 0,ErrClosed};return uint64(p.nextID),nil}
