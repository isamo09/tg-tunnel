package general

import (
 "context"
 "encoding/base64"
 "encoding/json"
 "errors"
 "io"
 "net"
 "net/http"
 "net/url"
 "fmt"
 "os"
 "path/filepath"
 "strings"
 "sync"
 "time"

 "github.com/isamo09/tg-tunnel/internal/netpath"
 xr "github.com/xtls/xray-core/core"
 "golang.org/x/net/dns/dnsmessage"
)

var aiGroups=[]Group{
 {"ChatGPT",[]string{"chatgpt.com","openai.com","oaistatic.com","oaiusercontent.com"},[]string{"com.openai.chatgpt"}},
 {"Claude",[]string{"claude.ai","claude.com","anthropic.com","claudeusercontent.com"},[]string{"com.anthropic.claude"}},
 {"Grok",[]string{"grok.com","x.ai"},[]string{"ai.x.grok"}},
 {"Gemini",[]string{"gemini.google.com","aistudio.google.com","generativelanguage.googleapis.com"},[]string{"com.google.android.apps.bard"}},
 {"Perplexity",[]string{"perplexity.ai"},[]string{"ai.perplexity.app.android"}},
 {"DeepSeek",[]string{"deepseek.com"},[]string{"com.deepseek.chat"}},
}
type xSettings struct{
 Keys []string
 Index int
 Subscription string
 Groups []string
}
type XRequest struct{Action,Value string; Index int}
type XView struct{Names,Details []string; Index int; Subscription bool}
type xRouter struct{
 update,mu sync.Mutex
 cfg xSettings
 file string
 engine *xr.Instance
}
func (p *Proxy) LoadXray(path string)error{
 x:=&p.xray
 for _,g:=range aiGroups{x.cfg.Groups=append(x.cfg.Groups,g.Name)}
 if path==""{return nil}
 x.file=path+".xray"
 data,e:=os.ReadFile(x.file)
 if os.IsNotExist(e){return nil}
 var cfg xSettings
 if e!=nil||json.Unmarshal(data,&cfg)!=nil||cfg.Index<0||cfg.Index>=max(1,len(cfg.Keys)){return errors.New("Ошибка чтения настроек Xray")}
 for _,key:=range cfg.Keys{if _,_,err:=xConfig(key);err!=nil{return invalidKey}}
 x.cfg=cfg
 return nil
}
func (x *xRouter) close(){
 x.mu.Lock();defer x.mu.Unlock()
 if x.engine!=nil{x.engine.Close();x.engine=nil}
}
func (x *xRouter) save(c xSettings)error{
 if x.file==""{return nil}
 dir:=filepath.Dir(x.file)
 if e:=os.MkdirAll(dir,0700);e!=nil{return e}
 f,e:=os.CreateTemp(dir,".xray-*");if e!=nil{return e}
 defer os.Remove(f.Name())
 e=json.NewEncoder(f).Encode(c)
 err:=f.Close();if e!=nil{return e};if err!=nil{return err}
 return os.Rename(f.Name(),x.file)
}
func readKeys(data string)[]string{
 data=strings.TrimSpace(data)
 if !strings.Contains(data,"://"){
  raw:=strings.TrimRight(strings.Join(strings.Fields(data),""),"=")
  b,e:=base64.RawStdEncoding.DecodeString(raw);if e!=nil{b,_=base64.RawURLEncoding.DecodeString(raw)}
  data=string(b)
 }
 var keys []string
 for _,line:=range strings.Split(data,"\n"){
  key:=strings.TrimSpace(line)
  if _,_,e:=xConfig(key);e==nil{keys=append(keys,key);if len(keys)==256{break}}
 }
 return keys
}
func fetchKeys(ctx context.Context,link string)([]string,error){
 bad:=errors.New("Не удалось загрузить HTTPS-подписку")
 u,e:=url.Parse(link);if e!=nil||u.Scheme!="https"||u.Hostname()==""||u.User!=nil{return nil,bad}
 req,e:=http.NewRequestWithContext(ctx,"GET",link,nil);if e!=nil{return nil,bad}
 tr:=&http.Transport{DialContext:netpath.Dialer().DialContext,DisableKeepAlives:true}
 client:=http.Client{Transport:tr,Timeout:12*time.Second,CheckRedirect:func(r *http.Request,via []*http.Request)error{
 if r.URL.Scheme!="https"||len(via)>4{return bad};return nil}}
 res,e:=client.Do(req);if e!=nil{return nil,bad};defer res.Body.Close()
 data,e:=io.ReadAll(io.LimitReader(res.Body,1048577));if e!=nil||res.StatusCode!=200||len(data)>1048576{return nil,bad}
 keys:=readKeys(string(data));if len(keys)==0{return nil,invalidKey}
 return keys,nil
}
func (p *Proxy) ConfigureXray(ctx context.Context,r XRequest)(XView,error){
 x:=&p.xray
 x.update.Lock();defer x.update.Unlock()
 x.mu.Lock();cfg:=x.cfg;x.mu.Unlock()
 v:=XView{}

 switch r.Action{
 case "get":
 case "clear":cfg=xSettings{Groups:cfg.Groups}
 case "key":
  key:=strings.TrimSpace(r.Value)
  if _,_,e:=xConfig(key);e!=nil{return v,e}
  cfg.Keys=[]string{key};cfg.Index=0;cfg.Subscription=""
 case "subscribe","refresh":
  link:=strings.TrimSpace(r.Value);if r.Action=="refresh"{link=cfg.Subscription}
  keys,e:=fetchKeys(ctx,link);if e!=nil{return v,e}
  idx:=0
  if r.Action=="refresh" {
   idx=-1
   for i,key:=range keys{if key==cfg.Keys[cfg.Index]{idx=i;break}}
   if idx<0{return v,errors.New("Выбранный сервер изменился. Подключите подписку заново")}
  }
  cfg.Keys=keys;cfg.Subscription=link;cfg.Index=idx
 case "apply":
  if r.Index<0||r.Index>=max(1,len(cfg.Keys)){return v,invalidKey}
  cfg.Index=r.Index
 default:return v,errors.New("Неизвестная команда")
 }
 if r.Action!="get"{
  if e:=x.save(cfg);e!=nil{return v,errors.New("Не удалось сохранить Xray")}
  x.mu.Lock();old:=x.engine;x.engine=nil;x.cfg=cfg;x.mu.Unlock()
  if old!=nil{old.Close()}
 }
 for _,key:=range cfg.Keys{
  _,name,_:=xConfig(key);v.Names=append(v.Names,name)
  u,_:=url.Parse(key);params:=u.Query()
  transport:=params.Get("type");if transport==""||transport=="raw"{transport="tcp"}
  sni:=params.Get("sni");if sni==""{sni=u.Hostname()}
  detail:=fmt.Sprintf("VLESS · %s · %s\n%s\nSNI · %s",strings.ToUpper(transport),strings.ToUpper(params.Get("security")),u.Host,sni)
  if flow:=params.Get("flow");flow!=""{detail+="\nFlow · "+flow}
  v.Details=append(v.Details,detail)
 }
 v.Index=cfg.Index;v.Subscription=cfg.Subscription!=""
 return v,nil
}
// Migrate the old separate Xray selection once. An explicit empty list stays empty.
func(p *Proxy) MergeXrayRules(r Rules)(Rules,error){
 if r.XrayGroups==nil{
  p.xray.mu.Lock();r.XrayGroups=append([]string{},p.xray.cfg.Groups...);p.xray.mu.Unlock()
 }
 return Normalize(r)
}

func (x *xRouter) configured()bool{x.mu.Lock();defer x.mu.Unlock();return len(x.cfg.Keys)>0}
func (x *xRouter) enabled()bool{x.mu.Lock();defer x.mu.Unlock();return len(x.cfg.Keys)>0&&len(x.cfg.Groups)>0}
func (x *xRouter) matches(host string)bool{
 x.mu.Lock();defer x.mu.Unlock()
 if len(x.cfg.Keys)==0{return false}
 host=strings.ToLower(strings.TrimSuffix(host,"."))
 for _,g:=range Presets{
   if !contains(x.cfg.Groups,g.Name){continue}
   for _,domain:=range g.Domains{if match(host,domain){return true}}
 }
 return false
}
type xEntry struct{name string;until time.Time}
type xCache struct{mu sync.Mutex;names map[string]xEntry}
func (c *xCache) remember(reply []byte,x *xRouter){
 if !x.enabled(){return}
 var msg dnsmessage.Message
 if msg.Unpack(reply)!=nil||len(msg.Questions)!=1{return}
 name:=strings.TrimSuffix(msg.Questions[0].Name.String(),".")
 if !x.matches(name){return}
 c.mu.Lock();defer c.mu.Unlock()
 if c.names==nil{c.names=map[string]xEntry{}}
 for _,a:=range msg.Answers{
  var ip net.IP
  switch v:=a.Body.(type){case *dnsmessage.AResource:ip=v.A[:];case *dnsmessage.AAAAResource:ip=v.AAAA[:];default:continue}
  if len(c.names)>=4096{for k:=range c.names{delete(c.names,k);break}}
  c.names[ip.String()]=xEntry{name,time.Now().Add(time.Duration(min(a.Header.TTL,300))*time.Second)}
 }
}
func(c *xCache) lookup(ip string)string{
 c.mu.Lock();defer c.mu.Unlock()
 if e:=c.names[ip];time.Now().Before(e.until){return e.name}
 return ""
}
