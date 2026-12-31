package general

import (
 "context"
 "crypto/tls"
 "encoding/base64"
 "encoding/json"
 "io"
 "net"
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
 if _,e=q.ConfigureXray(ctx,XRequest{Action:"apply",Groups:[]string{"YouTube"}});e!=nil||!q.xray.matches("i.ytimg.com")||q.xray.matches("chatgpt.com"){t.Fatal("routes")}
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
