package general

import (
	"net/netip"
	"testing"
 "time"
)

func TestAlternativeIPs(t *testing.T){
	ip:=netip.MustParseAddr
	result:=alternativeIPs(ip("194.221.250.50"),[]netip.Addr{
		ip("194.221.250.50"),ip("127.0.0.1"),ip("192.168.1.1"),ip("fe80::1"),ip("2001:db8::1"),ip("142.251.151.4"),ip("142.251.151.4"),ip("142.251.157.4"),ip("142.251.155.4"),
	})
	if len(result)!=2||result[0]!=ip("142.251.151.4")||result[1]!=ip("142.251.157.4"){t.Fatalf("unexpected alternatives %v",result)}
}

func TestAlternativeRequiresTLSResponse(t *testing.T) {
 var a httpsAlternatives
 now:=time.Now()
 key:="example.org|192.0.2.1:443"
 a.next=map[string]time.Time{key:now}
 a.good=make(map[string]cachedAlternative)
 if _,ok:=a.good[key];ok {t.Fatal("TCP-only candidate cached")}
 a.confirm("example.org","192.0.2.1:443","192.0.2.2:443",now)
 if a.preferred("example.org","192.0.2.1:443",now)!="192.0.2.2:443" {t.Fatal("confirmed candidate missing")}
 if a.preferred("example.org","192.0.2.1:443",now.Add(31*time.Second))!="" {t.Fatal("expired candidate used")}
 a.invalidate("example.org","192.0.2.1:443","192.0.2.2:443")
 if _,ok:=a.good[key];ok {t.Fatal("failed TLS candidate retained")}
}

func TestConfirmedAlternateSharedOnlyWithSameHostAndFamily(t *testing.T) {
 var a httpsAlternatives
 now:=time.Now()
 host:="example.org";original:="192.0.2.1:443";target:="192.0.2.2:443"
 a.next=map[string]time.Time{host+"|"+original:now}
 a.confirm(host,original,target,now)
 if a.preferred(host,"192.0.2.3:443",now)!=target {t.Fatal("confirmed host alternative missing")}
 if a.preferred("other.example","192.0.2.3:443",now)!=""||a.preferred(host,"[2001:db8::1]:443",now)!=""||a.preferred(host,"192.0.2.3:80",now)!="" {t.Fatal("alternative crossed host/family/port")}
 a.invalidate(host,"192.0.2.3:443",target)
 if a.preferred(host,"192.0.2.4:443",now)!="" {t.Fatal("failed host alternative retained")}
}
