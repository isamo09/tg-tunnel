package general

import (
 "encoding/base64"
 "encoding/json"
 "errors"
 "fmt"
 "net"
 "net/url"
 "strings"
)

// Convert only VLESS endpoints. Never load a provider's routing, listeners,
// executable hooks or TLS verification overrides.
type feedConfig struct{
 Remarks string
 Outbounds []struct{
  Protocol,Tag string
  Settings struct{ Vnext []struct{
   Address string
   Port json.Number
   Users []struct{ID,Flow,Encryption string}
  }}
  StreamSettings struct{
   Network,Security string
   TLSSettings struct{ServerName,Fingerprint string; ALPN []string}
   RealitySettings struct{ServerName,Fingerprint,PublicKey,ShortID,SpiderX string}
   WSSettings struct{Path,Host string; Headers struct{Host string}}
  }
 }
}
func configLinks(data string)[]string{
 var feeds []feedConfig
 if strings.HasPrefix(data,"{"){data="["+data+"]"}
 if json.Unmarshal([]byte(data),&feeds)!=nil{return nil}
 var result []string
 for _,f:=range feeds{
  for _,o:=range f.Outbounds{
   if !strings.EqualFold(o.Protocol,"vless"){continue}
   st:=o.StreamSettings
   q:=url.Values{}
   q.Set("type",st.Network);q.Set("security",st.Security)
   if st.Security=="reality"{
    r:=st.RealitySettings
    q.Set("pbk",r.PublicKey);q.Set("sid",r.ShortID);q.Set("fp",r.Fingerprint);q.Set("sni",r.ServerName);q.Set("spx",r.SpiderX)
   }else{
    q.Set("sni",st.TLSSettings.ServerName);q.Set("fp",st.TLSSettings.Fingerprint)
    q.Set("alpn",strings.Join(st.TLSSettings.ALPN,","))
   }
   if st.Network=="ws"{
    w:=st.WSSettings
    if w.Host==""{w.Host=w.Headers.Host}
    q.Set("path",w.Path);q.Set("host",w.Host)
   }
   for _,ep:=range o.Settings.Vnext{
    for _,user:=range ep.Users{
     q.Set("flow",user.Flow);q.Set("encryption",user.Encryption)
     u:=url.URL{Scheme:"vless",Host:net.JoinHostPort(ep.Address,ep.Port.String()),User:url.User(user.ID),RawQuery:q.Encode(),Fragment:f.Remarks}
     result=append(result,u.String())
     if len(result)>=512{return result}
    }
   }
  }
 }
 return result
}
func cleanFeed(s string)string{return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s),"\ufeff"))}
func unpackFeed(s string)string{
 s=cleanFeed(s)
 for i:=0;i<2;i++{
  if strings.HasPrefix(s,"{")||strings.HasPrefix(s,"[")||strings.Contains(s,"://"){break}
  raw:=strings.TrimRight(strings.Join(strings.Fields(s),""),"=")
  b,e:=base64.RawStdEncoding.DecodeString(raw)
  if e!=nil{b,e=base64.RawURLEncoding.DecodeString(raw)}
  if e!=nil{break}
  s=cleanFeed(string(b))
 }
 return s
}
func normalizeLink(key string)string{
 key=cleanFeed(key)
 u,e:=url.Parse(key)
 if e!=nil||u.Scheme!="vless"||u.User==nil{return key}
 if _,password:=u.User.Password();password{return key}
 if id:=u.User.Username();len(id)==32&&!strings.Contains(id,"-"){
  u.User=url.User(id[:8]+"-"+id[8:12]+"-"+id[12:16]+"-"+id[16:20]+"-"+id[20:])
 }
 q,e:=url.ParseQuery(u.RawQuery);if e!=nil{return key}
 for _,param:=range []string{"type","security","encryption","fp"}{
  if value:=q.Get(param);value!=""{q.Set(param,strings.ToLower(value))}
 }
 if q.Get("type")=="websocket"{q.Set("type","ws")}
 for src,dst:=range map[string]string{"publicKey":"pbk","shortId":"sid","serverName":"sni","fingerprint":"fp"}{
  if q.Get(dst)==""&&q.Get(src)!=""{q.Set(dst,q.Get(src))}
 }
 if q.Get("fp")=="none"{q.Del("fp")}
 u.RawQuery=q.Encode()
 return u.String()
}
func parseFeed(data string)([]string,error){
 data=unpackFeed(data)
 if strings.HasPrefix(data,"<"){return nil,errors.New("Сервер вернул веб-страницу. Скопируйте ссылку для VPN-клиента")}
 lines:=strings.Split(strings.ReplaceAll(data,"\r","\n"),"\n")
 if strings.HasPrefix(data,"[")||strings.HasPrefix(data,"{"){
  var links []string
  if json.Unmarshal([]byte(data),&links)!=nil{links=configLinks(data)}
  lines=links
 }
 var keys []string
 seen:=map[string]bool{}
 rejected:=0
 for _,line:=range lines{
  if !strings.HasPrefix(strings.ToLower(cleanFeed(line)),"vless://"){continue}
  key:=normalizeLink(line)
  if _,_,e:=xConfig(key);e!=nil{rejected++;continue}
  if !seen[key]{keys=append(keys,key);seen[key]=true}
  if len(keys)==256{break}
 }
 if len(keys)>0{return keys,nil}
 if rejected>0{return nil,fmt.Errorf("Найдено VLESS: %d. Нужен TCP с TLS/REALITY или WS с TLS и корректный UUID",rejected)}
 return nil,errors.New("В подписке нет совместимых VLESS. Поддерживаются строки, Base64 и JSON Xray")
}
func readKeys(data string)[]string{keys,_:=parseFeed(data);return keys}

func subscriptionURL(input string)string{
 s:=cleanFeed(input)
 if strings.HasPrefix(strings.ToLower(s),"https%3a"){if raw,e:=url.PathUnescape(s);e==nil{s=raw}}
 if u,e:=url.Parse(s);e==nil&&u.Scheme!="https"&&u.Scheme!="vless"{
  if link:=u.Query().Get("url");strings.HasPrefix(strings.ToLower(link),"https://"){return link}
  if pos:=strings.Index(strings.ToLower(s),"https://");pos>0&&u.Scheme!=""{return s[pos:]}
 }
 return s
}
func sourceName(source string)string{
 if source==""{return "Ключ"}
 u,e:=url.Parse(source);if e!=nil{return "Подписка"}
 return u.Hostname()
}
