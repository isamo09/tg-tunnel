package general

import (
	"net/netip"
	"testing"
)

func TestAlternativeIPs(t *testing.T){
	ip:=netip.MustParseAddr
	result:=alternativeIPs(ip("194.221.250.50"),[]netip.Addr{
		ip("194.221.250.50"),ip("127.0.0.1"),ip("192.168.1.1"),ip("fe80::1"),ip("2001:db8::1"),ip("142.251.151.4"),ip("142.251.151.4"),ip("142.251.157.4"),ip("142.251.155.4"),
	})
	if len(result)!=2||result[0]!=ip("142.251.151.4")||result[1]!=ip("142.251.157.4"){t.Fatalf("unexpected alternatives %v",result)}
}
