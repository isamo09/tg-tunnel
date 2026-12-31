package general

import (
 "context"
 "encoding/base64"
 "encoding/hex"
 "errors"
 "net"
 "net/url"
 "strconv"
 "strings"
 "time"

 "github.com/isamo09/tg-tunnel/internal/netpath"
 "github.com/xtls/xray-core/app/dispatcher"
 "github.com/xtls/xray-core/app/proxyman"
 _ "github.com/xtls/xray-core/app/proxyman/inbound"
 _ "github.com/xtls/xray-core/app/proxyman/outbound"
 xn "github.com/xtls/xray-core/common/net"
 "github.com/xtls/xray-core/common/protocol"
 "github.com/xtls/xray-core/common/serial"
 xr "github.com/xtls/xray-core/core"
 "github.com/xtls/xray-core/proxy/vless"
 vo "github.com/xtls/xray-core/proxy/vless/outbound"
 "github.com/xtls/xray-core/transport/internet"
 "github.com/xtls/xray-core/transport/internet/reality"
 _ "github.com/xtls/xray-core/transport/internet/tcp"
 xt "github.com/xtls/xray-core/transport/internet/tls"
 "github.com/xtls/xray-core/transport/internet/websocket"
)

// Protect only the physical connection to the server, before connect().
type protectedDialer struct{}
func (protectedDialer) DestIpAddress() net.IP {return nil}
func (protectedDialer) Dial(ctx context.Context,_ xn.Address,d xn.Destination,_ *internet.SocketConfig)(net.Conn,error){
 dial:=netpath.Dialer()
 dial.Timeout=10*time.Second
 return dial.DialContext(ctx,d.Network.SystemString(),d.NetAddr())
}
func init(){internet.UseAlternativeSystemDialer(protectedDialer{})}

var invalidKey=errors.New("Нужен VLESS с UUID, TCP + TLS/REALITY или WebSocket + TLS")
func xConfig(key string)(*xr.Config,string,error){
 u,e:=url.Parse(key)
 if e!=nil||u.Scheme!="vless"||u.User==nil||u.Hostname()==""||len(key)>8192{return nil,"",invalidKey}
 host,id:=u.Hostname(),u.User.Username()
 port,e:=strconv.ParseUint(u.Port(),10,16)
 if e!=nil||port==0||len(id)!=36||id[8]!='-'||id[13]!='-'||id[18]!='-'||id[23]!='-' {return nil,"",invalidKey}
 if _,ok:=u.User.Password();ok{return nil,"",invalidKey}
 if raw,e:=hex.DecodeString(strings.ReplaceAll(id,"-",""));e!=nil||len(raw)!=16{return nil,"",invalidKey}
 q,e:=url.ParseQuery(u.RawQuery)
 flow,fp,sni:=q.Get("flow"),q.Get("fp"),q.Get("sni")
 if e!=nil||flow!=""&&flow!="xtls-rprx-vision"||q.Get("encryption")!=""&&q.Get("encryption")!="none"||q.Get("headerType")!=""&&q.Get("headerType")!="none" {return nil,"",invalidKey}
 if sni==""{sni=host}
 if fp!="" && xt.GetFingerprint(fp)==nil{return nil,"",invalidKey}
 stream:=&internet.StreamConfig{ProtocolName:"tcp"}
 switch q.Get("type"){
 case "","tcp","raw":
 case "ws":
  if flow!=""||q.Get("security")!="tls"{return nil,"",invalidKey}
  stream.ProtocolName="websocket"
  stream.TransportSettings=[]*internet.TransportConfig{{ProtocolName:"websocket",Settings:serial.ToTypedMessage(&websocket.Config{Path:q.Get("path"),Host:q.Get("host")})}}
 default:return nil,"",invalidKey
 }
 var security *serial.TypedMessage
 switch q.Get("security"){
 case "tls":
  cfg:=&xt.Config{ServerName:sni,Fingerprint:fp}
  if a:=q.Get("alpn");a!=""{cfg.NextProtocol=strings.Split(a,",")}
  security=serial.ToTypedMessage(cfg)
 case "reality":
  pub,e:=base64.RawURLEncoding.DecodeString(strings.TrimRight(q.Get("pbk"),"="))
  sid,err:=hex.DecodeString(q.Get("sid"))
  if e!=nil||len(pub)!=32||err!=nil||len(sid)>8||q.Get("sni")==""{return nil,"",invalidKey}
  short:=make([]byte,8);copy(short,sid)
  if fp==""{fp="chrome"}
  sp:=q.Get("spx");if sp==""{sp="/"}
  security=serial.ToTypedMessage(&reality.Config{ServerName:sni,Fingerprint:fp,PublicKey:pub,ShortId:short,SpiderX:sp,SpiderY:make([]int64,10)})
 default:return nil,"",invalidKey
 }
 stream.SecurityType=security.Type
 stream.SecuritySettings=[]*serial.TypedMessage{security}
 account:=serial.ToTypedMessage(&vless.Account{Id:id,Encryption:"none",Flow:flow})
 endpoint:=&protocol.ServerEndpoint{Address:xn.NewIPOrDomain(xn.ParseAddress(host)),Port:uint32(port),User:[]*protocol.User{{Account:account}}}
 name:=strings.TrimSpace(u.Fragment);if name==""{name=host}
 return &xr.Config{App:[]*serial.TypedMessage{serial.ToTypedMessage(&dispatcher.Config{}),serial.ToTypedMessage(&proxyman.InboundConfig{}),serial.ToTypedMessage(&proxyman.OutboundConfig{})},
 Outbound:[]*xr.OutboundHandlerConfig{{SenderSettings:serial.ToTypedMessage(&proxyman.SenderConfig{StreamSettings:stream}),ProxySettings:serial.ToTypedMessage(&vo.Config{Vnext:[]*protocol.ServerEndpoint{endpoint}})}}},name,nil
}

func (x *xRouter) dialLocked(ctx context.Context,network,addr string)(net.Conn,error){
 h,s,e:=net.SplitHostPort(addr);if e!=nil{return nil,e}
 n,e:=strconv.ParseUint(s,10,16);if e!=nil||n==0{return nil,invalidKey}
 if x.cfg.Paused{return nil,invalidKey}
 if ctx.Err()!=nil{return nil,ctx.Err()}
 if x.engine==nil{
  if len(x.cfg.Keys)==0{return nil,invalidKey}
  cfg,_,e:=xConfig(x.cfg.Keys[x.cfg.Index]);if e!=nil{return nil,e}
  engine,e:=xr.New(cfg);if e!=nil{return nil,e}
  if e=engine.Start();e!=nil{engine.Close();return nil,e}
  x.engine=engine
 }
 dest:=xn.TCPDestination(xn.ParseAddress(h),xn.Port(n))
 if network=="udp"{dest.Network=xn.Network_UDP}
 return xr.Dial(ctx,x.engine,dest)
}
