"""Regression test for the exact route table used by Android VpnService.Builder."""
import ipaddress
import re
from pathlib import Path

root = Path(__file__).resolve().parents[1]
src = (root / "android/app/src/main/java/com/example/tgtunnel/TunnelService.java").read_text()
table = re.search(r"VPN_ROUTES\s*=\s*\{([^}]+)\}", src).group(1)
routes = [ipaddress.ip_network(cidr, strict=True) for cidr in re.findall(r'"([^"]+)"', table)]
loopback = ipaddress.ip_network("127.0.0.0/8")
v4 = [r for r in routes if r.version == 4]
v6 = [r for r in routes if r.version == 6]
assert all(not r.overlaps(loopback) for r in v4), "IPv4 loopback must remain local"
assert all(not r.network_address.is_loopback for r in routes), "Android rejects loopback route destinations"
assert list(ipaddress.collapse_addresses(v4)) == sorted(ipaddress.ip_network("0.0.0.0/0").address_exclude(loopback))
assert v6 == [ipaddress.ip_network("::/0")], "Preserve IPv6 routing"
assert "builder.excludeRoute(" not in src, "Android rejects explicit loopback exclusions"
assert "for(String block:VPN_ROUTES)" in src and "builder.addRoute(part[0],Integer.parseInt(part[1]))" in src
assert 'if(ipv6)builder.addAddress("fd82:7467:7475::2",64)' in src
assert "if(!ipv6&&block.indexOf(':')>=0)continue" in src
assert re.findall(r'builder.addDnsServer\("([^"]+)"\)', src) == ["8.8.8.8", "1.1.1.1"]
assert "properties.getDnsServers()" not in src
assert "builder.allowFamily(" not in src
assert "return address&&route" in src
print("VPN routes: complete non-loopback IPv4 coverage, conditional IPv6 address/route, managed DNS, no forbidden destinations")
