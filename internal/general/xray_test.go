package general

import (
 "context"
 "crypto/tls"
 "encoding/base64"
 "encoding/json"
 "io"
 "net"
 "net/http"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "sync/atomic"
 "testing"
 "time"

 xr "github.com/xtls/xray-core/core"
)

const sampleX="vless://11111111-2222-4333-8444-555555555555@"
func TestXrayProfile(t *testing.T){
 key:=sampleX+"vpn.example.org:443?security=tls&type=ws&path=%2Fws#Test"
 second:=sampleX+"vpn.example.org:443?security=reality&sni=example.org&flow=xtls-rprx-vision&pbk="+base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x",32)))
 keys:=readKeys(base64.StdEncoding.EncodeToString([]byte(key+"\nss://ignored\n"+second)))
 if len(keys)!=2{t.Fatal("subscription")}
 for _,link:=range keys{
  cfg,_,e:=xConfig(link);if e!=nil{t.Fatal(e)}
  inst,e:=xr.New(cfg);if e!=nil{t.Fatal(e)}
  if e=inst.Start();e!=nil{t.Fatal(e)};inst.Close()
 }
 var p,q Proxy
 path:=filepath.Join(t.TempDir(),"vpn")
 if e:=p.LoadXray(path);e!=nil{t.Fatal(e)}
 if p.xray.matches("chatgpt.com"){t.Fatal("unconfigured profile")}
 ctx:=context.Background()
 v,e:=p.ConfigureXray(ctx,XRequest{Action:"key",Value:key});if e!=nil{t.Fatal(e)}
 data,_:=json.Marshal(v);if strings.Contains(string(data),"11111111"){t.Fatal("credential in status")}
 if e=q.LoadXray(path);e!=nil{t.Fatal(e)}
 for _,host:=range []string{"chatgpt.com","api.openai.com","CLAUDE.AI.","grok.com"}{if !q.xray.matches(host){t.Fatal(host)}}
 if q.xray.matches("notchatgpt.com")||q.xray.matches("grok.com.example.org"){t.Fatal("overmatch")}
 if _,e=q.ConfigureXray(ctx,XRequest{Action:"key",Value:"vless://bad"});e==nil||!q.xray.matches("grok.com"){t.Fatal("lost profile")}
 if len(v.Details)!=1||!strings.Contains(v.Details[0],"vpn.example.org:443"){t.Fatal("missing server details")}
 if e=q.SetRules(Rules{Technique:"auto",XrayGroups:[]string{"YouTube"}});e!=nil{t.Fatal(e)}
 if _,e=q.ConfigureXray(ctx,XRequest{Action:"apply"});e!=nil||!q.xray.matches("i.ytimg.com")||q.xray.matches("chatgpt.com"){t.Fatal("routes")}
}
func TestXrayTunnelNoDirectDial(t *testing.T){
 l,e:=net.Listen("tcp","127.0.0.1:0");if e!=nil{t.Fatal(e)};defer l.Close()
 p,e:=New(0,Defaults());if e!=nil{t.Fatal(e)}
 if e=p.LoadXray("");e!=nil{t.Fatal(e)}
 key:=sampleX+l.Addr().String()+"?security=tls&sni=server.example.org"
 if _,e=p.ConfigureXray(context.Background(),XRequest{Action:"key",Value:key});e!=nil{t.Fatal(e)}
 var direct atomic.Bool
 p.SetTunnelDialer(func(context.Context,string,string)(net.Conn,error){direct.Store(true);return nil,io.EOF})
 if e=p.Start();e!=nil{t.Fatal(e)};defer p.Stop()
 a,b:=net.Pipe();defer a.Close()
 go p.ForwardTCP(b,"192.0.2.1:443",false)
 deadline:=time.Now().Add(5*time.Second)
 a.SetDeadline(deadline)
 go tls.Client(a,&tls.Config{ServerName:"chatgpt.com"}).Handshake()
 l.(*net.TCPListener).SetDeadline(deadline)
 server,e:=l.Accept();if e!=nil{t.Fatal(e)};defer server.Close()
 server.SetDeadline(deadline)
 // Inspect the outer handshake independently of lanNet's single-record SNI parser.
 var outer string
 listener:=tls.Server(server,&tls.Config{GetConfigForClient:func(hello *tls.ClientHelloInfo)(*tls.Config,error){
  outer=hello.ServerName
  return nil,io.EOF
 }})
 err:=listener.Handshake()
 if outer!="server.example.org"||direct.Load(){t.Fatalf("outer SNI %q, direct %v, handshake: %v",outer,direct.Load(),err)}
}

func TestThreeWayMigration(t *testing.T){
 var p Proxy
 if e:=p.LoadXray("");e!=nil{t.Fatal(e)}
 old:=Defaults()
 old.Groups=append(old.Groups,"ChatGPT")
 r,e:=p.MergeXrayRules(old)
 if e!=nil||contains(r.Groups,"ChatGPT")||!contains(r.XrayGroups,"ChatGPT"){t.Fatal("ambiguous migration",e)}
 if e=p.SetRules(r);e!=nil{t.Fatal(e)}
 if p.AppRoute("com.openai.chatgpt")!=2||p.AppRoute("org.telegram.messenger")!=1||p.AppRoute("unknown")!=0{t.Fatal("app route")}
 r.XrayGroups=[]string{}
 r,e=p.MergeXrayRules(r)
 if e!=nil||r.XrayGroups==nil||len(r.XrayGroups)!=0{t.Fatal("cleared routes restored")}
 if e=p.SetRules(r);e!=nil||p.AppRoute("com.openai.chatgpt")!=0{t.Fatal("direct route")}
}

func TestServerSwitchPreservesRoutes(t *testing.T){
 var p Proxy
 p.xray.cfg=xSettings{Subscription:"https://example.org/private",Keys:[]string{sampleX+"one.example.org:443?security=tls#A",sampleX+"two.example.org:443?security=tls#B"},Groups:[]string{"Claude"}}
 v,e:=p.ConfigureXray(context.Background(),XRequest{Action:"apply",Index:1})
 if e!=nil||!v.Subscription||len(v.Names)!=2||v.Index!=1||!p.xray.matches("claude.ai"){t.Fatal("switch",e)}
 b,_:=json.Marshal(v)
 if strings.Contains(string(b),"private")||strings.Contains(string(b),"11111111"){t.Fatal("secret in profile view")}
}

func TestSubscriptionFormats(t *testing.T){
 a:=sampleX+"one.example.org:443?security=tls#First"
 b:=sampleX+"two.example.org:443?security=tls&type=ws#Second"
 for _,feed:=range []string{"\ufeff"+a+"\r\n"+b,base64.RawURLEncoding.EncodeToString([]byte(a+"\n"+b)),base64.StdEncoding.EncodeToString([]byte(a+"\n"+b)),`["`+a+`","`+b+`"]`}{
  keys,e:=parseFeed(feed);if e!=nil||len(keys)!=2{t.Fatal("feed",e)}
 }
 raw:=`[{"remarks":"Node 1","outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"one.example.org","port":443,"users":[{"id":"11111111-2222-4333-8444-555555555555"}]}]},"streamSettings":{"security":"tls","network":"tcp"}}]}]`
 if keys,e:=parseFeed(raw);e!=nil||len(keys)!=1{t.Fatal("JSON",e)}
 if _,e:=parseFeed("<html>login</html>");e==nil{t.Fatal("accepted HTML")}
 if subscriptionURL("hiddify://import/https://example.org/a")!="https://example.org/a"{t.Fatal("deep link")}
}

func TestProfileBookAndFailover(t *testing.T){
 a:=sampleX+"one.example.org:443?security=tls#One"
 b:=sampleX+"two.example.org:443?security=tls#Two"
 d:=sampleX+"three.example.org:443?security=tls#Three"
 var p,q Proxy
 path:=filepath.Join(t.TempDir(),"book")
 if e:=p.LoadXray(path);e!=nil{t.Fatal(e)}
 if e:=p.xray.cfg.install("https://example.org/private",[]string{a,b});e!=nil{t.Fatal(e)}
 ctx:=context.Background()
 v,e:=p.ConfigureXray(ctx,XRequest{Action:"import",Value:d})
 if e!=nil||len(v.Names)!=3||v.Index!=2{t.Fatal(v,e)}
 if e=q.LoadXray(path);e!=nil{t.Fatal(e)}
 if !q.xray.failover(0,time.Now())||q.xray.cfg.Index!=0||q.xray.failover(0,time.Now().Add(time.Minute)){t.Fatal("stale failover")}
 v,e=q.ConfigureXray(ctx,XRequest{Action:"clear"})
 if e!=nil||len(v.Names)!=3||!v.Paused||q.xray.configured(){t.Fatal("pause")}
 v,e=q.ConfigureXray(ctx,XRequest{Action:"apply",Index:2})
 if e!=nil||v.Paused||v.Index!=2{t.Fatal("resume")}
 v,e=q.ConfigureXray(ctx,XRequest{Action:"remove",Index:0})
 if e!=nil||len(v.Names)!=1||v.Index!=0||v.Paused||v.Names[0]!="Three"{t.Fatal("remove",v,e)}
}

func TestXrayFirstResponse(t *testing.T){
 for _,reply:=range []bool{false,true}{
  a,b:=net.Pipe()
  failed:=false
  conn:=&watchedXray{Conn:a,failed:func(){failed=true}}
  go func(){defer b.Close();buf:=make([]byte,1);b.Read(buf);if reply{b.Write(buf)}}()
  conn.Write([]byte{1})
  conn.Read(make([]byte,1))
  conn.Close()
  if failed==reply{t.Fatal("failure detector",reply)}
 }
}

func TestFetchSubscriptionTLS(t *testing.T){
 server:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.URL.Path=="/private"{http.Redirect(w,r,"/feed",302);return}
  io.WriteString(w,base64.StdEncoding.EncodeToString([]byte(sampleX+"one.example.org:443?security=tls\n"+sampleX+"two.example.org:443?security=tls")))
 }))
 defer server.Close()
 keys,e:=fetchWithTransport(context.Background(),server.URL+"/private",server.Client().Transport)
 if e!=nil||len(keys)!=2{t.Fatal("HTTPS subscription",e)}
}
