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

func TestRecentlyFailedAlternativesRotate(t *testing.T) {
 var a httpsAlternatives
 now:=time.Now()
 ip:=netip.MustParseAddr
 origin:=ip("142.251.150.4")
 ips:=[]netip.Addr{ip("142.251.151.4"),ip("142.251.152.4"),ip("142.251.153.4"),ip("142.251.154.4")}
 a.failed=map[string]time.Time{"example.org|142.251.151.4:443":now.Add(time.Minute),"example.org|142.251.152.4:443":now.Add(time.Minute)}
 got:=a.candidates("example.org","443",origin,ips,now)
 if len(got)!=2||got[0]!=ips[2]||got[1]!=ips[3] {t.Fatalf("expected untried addresses; got %v",got)}
 got=a.candidates("example.org","443",origin,ips,now.Add(2*time.Minute))
 if len(got)!=2||got[0]!=ips[0] {t.Fatalf("cooldown did not expire: %v",got)}
 got=a.candidates("other.example","443",origin,ips,now)
 if got[0]!=ips[0] {t.Fatal("cooldown leaked across hostnames")}
}

func TestFailedOriginalIsHistoryBeforeAnySuccessfulAlternate(t *testing.T) {
 var a httpsAlternatives
 host,addr:="youtubei.googleapis.com","172.217.119.4:443"
 a.invalidate(host,addr,addr)
 now:=time.Now()
 if !a.hasHistory(now)||!a.recentlyFailed(host,addr,now)||a.recentlyFailed("other.example",addr,now){t.Fatal("failed origin history missing or leaked")}
 a.confirm(host,addr,addr,now)
 if a.recentlyFailed(host,addr,now){t.Fatal("successful origin still marked failed")}
}

func TestYouTubeDNSBinding(t *testing.T) {
 var a httpsAlternatives
 now:=time.Now()
 host:="youtubei.googleapis.com"
 ip:=netip.MustParseAddr
 origin:=ip("172.217.112.4")
 answers:=[]netip.Addr{origin,ip("172.217.114.4"),ip("172.217.118.4")}
 if !dnsContainsOrigin(origin,answers)||dnsContainsOrigin(origin,answers[1:]) {t.Fatal("incorrect DNS binding")}
 a.invalidate(host,"172.217.112.4:443","172.217.114.4:443")
 got:=a.candidates(host,"443",origin,answers,now)
 if len(got)!=1||got[0]!=answers[2] {t.Fatalf("failed address still racing: %v",got)}
 a.next=map[string]time.Time{host+"|172.217.112.4:443":now}
 a.confirm(host,"172.217.112.4:443","172.217.118.4:443",now)
 if a.preferred(host,"172.217.112.4:443",now)==""||a.preferred(host,"172.217.113.4:443",now)!="" {t.Fatal("cache escaped validated origin")}
}

func TestSpareIsScopedAndSingleUse(t *testing.T) {
 var a httpsAlternatives
 now:=time.Now()
 host,original,winner:="i.ytimg.com","192.178.40.6:443","142.251.149.6:443"
 ips:=[]netip.Addr{netip.MustParseAddr("142.251.149.6"),netip.MustParseAddr("142.251.144.6")}
 a.saveSpare(host,original,winner,"443",ips,now)
 if a.preferred(host,original,now)!="" || a.takeSpare("t.me",original,winner,now)!="" || a.takeSpare(host,winner,original,now)!="" {t.Fatal("unconfirmed DNS answer escaped its scope")}
 if a.takeSpare(host,original,winner,now)!="142.251.144.6:443"||a.takeSpare(host,original,winner,now)!="" {t.Fatal("expected exactly one spare")}
 a.saveSpare(host,original,winner,"443",ips,now)
 if a.takeSpare(host,original,winner,now.Add(9*time.Second))!="" {t.Fatal("expired spare used")}
 a.saveSpare(host,original,winner,"443",ips,now)
 a.invalidate(host,original,"142.251.144.6:443")
 if a.takeSpare(host,original,winner,now)!="" {t.Fatal("failed spare selected")}
}
