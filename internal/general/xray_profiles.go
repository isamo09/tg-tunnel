package general

import (
 "context"
 "errors"
 "net"
 "sync"
 "time"
)

// Sources are kept private. Empty source denotes an independent key.
func(c *xSettings)migrate()bool{
 if len(c.Sources)==0{
  c.Sources=make([]string,len(c.Keys))
  for i:=range c.Sources{c.Sources[i]=c.Subscription}
 }
 c.Subscription=""
 return len(c.Keys)==len(c.Sources)&&c.Index>=0&&c.Index<max(1,len(c.Keys))
}
func(c *xSettings)remove(index int){
 src:=c.Sources[index]
 var keys,sources []string
 active:=-1
 for i,key:=range c.Keys{
  if i==index||src!=""&&c.Sources[i]==src{continue}
  if i==c.Index{active=len(keys)}
  keys=append(keys,key);sources=append(sources,c.Sources[i])
 }
 c.Keys,c.Sources,c.Index=keys,sources,max(active,0)
 if active<0{c.Paused=true}
}
func(c *xSettings)install(src string,keys []string)error{
 if len(keys)==0{return invalidKey}
 next:=*c
 selected:=0
 keep:=false
 for i,s:=range c.Sources{
  if s!=src{continue}
  if src==""{
   if c.Keys[i]==keys[0]{c.Index=i;c.Paused=false;return nil}
   continue
  }
  keep=true
  if c.Sources[c.Index]==src{
   for j,key:=range keys{if key==c.Keys[c.Index]{selected=j;break}}
  }
  next.remove(i);break
 }
 if len(next.Keys)+len(keys)>1024{return errors.New("Слишком много серверов. Удалите ненужную подписку")}
 if !keep||c.Sources[c.Index]==src{
  next.Index=len(next.Keys)+selected
 }
 next.Paused=keep&&c.Paused
 next.Keys=append(append([]string{},next.Keys...),keys...)
 next.Sources=append([]string{},next.Sources...)
 for range keys{next.Sources=append(next.Sources,src)}
 *c=next
 return nil
}

// Fail over once per generation, for subsequent connections only.
// An already sent request must never be replayed on another server.
func(x *xRouter)failover(gen uint64,now time.Time)bool{
 x.update.Lock();defer x.update.Unlock()
 x.mu.Lock()
 cfg:=x.cfg
 if gen!=x.generation||cfg.Manual||cfg.Paused||len(cfg.Keys)<2||now.Sub(x.lastSwitch)<5*time.Second{
  x.mu.Unlock();return false
 }
 cfg.Index=(cfg.Index+1)%len(cfg.Keys)
 old:=x.engine
 x.engine=nil;x.generation++;x.traffic=nil;x.lastSwitch=now;x.cfg=cfg
 x.mu.Unlock()
 if old!=nil{old.Close()}
 _=x.save(cfg)
 return true
}

type watchedXray struct{
 net.Conn
 mu sync.Mutex
 timer *time.Timer
 finished bool
 failed func()
}
func(w *watchedXray)finish(failure bool){
 w.mu.Lock()
 if w.finished{w.mu.Unlock();return}
 w.finished=true
 sent:=w.timer!=nil
 if sent{w.timer.Stop()}
 w.mu.Unlock()
 if sent&&failure{w.failed()}
}
func(w *watchedXray)Write(b []byte)(int,error){
 w.mu.Lock()
 if len(b)>0&&!w.finished&&w.timer==nil{
  w.timer=time.AfterFunc(10*time.Second,func(){w.finish(true)})
 }
 w.mu.Unlock()
 n,e:=w.Conn.Write(b)
 if e!=nil{w.finish(true)}
 return n,e
}
func(w *watchedXray)Read(b []byte)(int,error){
 n,e:=w.Conn.Read(b)
 if n>0||e!=nil{w.finish(n==0)}
 return n,e
}
func(w *watchedXray)Close()error{w.finish(false);return w.Conn.Close()}
func(x *xRouter)dial(ctx context.Context,network,addr string)(net.Conn,error){
 x.mu.Lock()
 gen:=x.generation
 if x.traffic==nil{x.traffic=&xTraffic{}}
 traffic:=x.traffic
 watch:=network=="tcp"&&len(x.cfg.Keys)>1&&!x.cfg.Manual
 c,e:=x.dialLocked(ctx,network,addr)
 x.mu.Unlock()
 failed:=func(){
  // A single destination can fail while another stream is playing.
  // Never tear down a recently responding profile for that failure.
  if ctx.Err()==nil && time.Since(time.Unix(0,traffic.lastReply.Load()))>10*time.Second {
   x.failover(gen,time.Now())
  }
 }
 if e!=nil{
  if ctx.Err()==nil {traffic.failure();if watch{failed()}}
  return nil,e
 }
 tracked:=traffic.track(ctx,c)
 // Bound only HTTPS waiting for a first response. Other ports may be
 // server-first or legitimately silent for longer.
 _,port,_:=net.SplitHostPort(addr)
 https:=network=="tcp" && port=="443"
 if !watch && !https{return tracked,nil}
 return &watchedXray{Conn:tracked,failed:func(){
  if https{tracked.noReply();tracked.Close()}
  if watch{failed()}
 }},nil
}
