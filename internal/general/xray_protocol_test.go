package general

import (
	"encoding/base64"
	"net/url"
	"testing"

	xr "github.com/xtls/xray-core/core"
)

func TestClientProfiles(t *testing.T) {
	extra := url.QueryEscape(`{"xPaddingBytes":"100-1000","xPaddingMethod":"tokenish","xPaddingObfsMode":true,"xPaddingPlacement":"queryInHeader","xmux":{"maxConcurrency":"16-32","maxConnections":0}}`)
	wire := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	fixtures := map[string]string{
		"xhttp":       sampleX + "vpn.example.org:443?security=tls&type=xhttp&mode=packet-up&path=%2Ftest&extra=" + extra,
		"reality":     sampleX + "vpn.example.org:443?security=reality&type=xhttp&mode=stream-one&fp=firefox&sni=example.org&sid=ab&pbk=" + base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")),
		"vmess":       "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"add":"vpn.example.org","port":"443","id":"11111111-2222-4333-8444-555555555555","tls":"tls","net":"ws","path":"/ws","scy":"auto"}`)),
		"trojan":      "trojan://demo@vpn.example.org:443?type=grpc&serviceName=test",
		"shadowsocks": "ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:example")) + "@vpn.example.org:443",
		"http":        "http://demo:test@vpn.example.org:8080",
		"socks":       "socks5://vpn.example.org:1080",
		"hysteria":    "hy2://demo@vpn.example.org:443?sni=example.org",
		"wireguard":   "wireguard://" + url.User(wire).String() + "@vpn.example.org:51820?publickey=" + url.QueryEscape(wire) + "&address=10.0.0.2",
		"httpupgrade": sampleX + "vpn.example.org:443?security=tls&type=httpupgrade&path=%2Ftest",
	}
	for proto, raw := range fixtures {
		t.Run(proto, func(t *testing.T) {
			keys, e := parseFeed(raw)
			if e != nil || len(keys) != 1 {
				t.Fatal(e)
			}
			cfg, _, e := xConfig(keys[0])
			if e != nil {
				t.Fatal(e)
			}
			inst, e := xr.New(cfg)
			if e != nil {
				t.Fatal(e)
			}
			defer inst.Close()
			if e = inst.Start(); e != nil {
				t.Fatal(e)
			}
		})
	}
}
func TestSubscriptionIgnoresUnsafeAndUnsupported(t *testing.T) {
	keys, e := parseFeed("vpn://" + base64.StdEncoding.EncodeToString([]byte("[Interface]\nJc = 1\n[Peer]")) + "\n" + sampleX + "vpn.example.org:443?security=tls&type=xhttp")
	if e != nil || len(keys) != 1 {
		t.Fatal(e)
	}
	for _, raw := range []string{
		`{"protocol":"freedom","settings":{}}`,
		`{"protocol":"http","settings":{"address":"example.org","port":443},"streamSettings":{"security":"tls","tlsSettings":{"masterKeyLog":"file"}}}`,
	} {
		if _, e := parseFeed(raw); e == nil {
			t.Fatal("untrusted settings accepted")
		}
	}
}
