package general

import (
	"context"

	"encoding/json"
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
	"github.com/xtls/xray-core/common/serial"
	xr "github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"
	_ "github.com/xtls/xray-core/proxy/http"
	_ "github.com/xtls/xray-core/proxy/hysteria"
	_ "github.com/xtls/xray-core/proxy/shadowsocks"
	_ "github.com/xtls/xray-core/proxy/socks"
	_ "github.com/xtls/xray-core/proxy/trojan"
	_ "github.com/xtls/xray-core/proxy/vless/outbound"
	_ "github.com/xtls/xray-core/proxy/vmess/outbound"
	_ "github.com/xtls/xray-core/proxy/wireguard"
	"github.com/xtls/xray-core/transport/internet"
	_ "github.com/xtls/xray-core/transport/internet/grpc"
	_ "github.com/xtls/xray-core/transport/internet/headers/http"
	_ "github.com/xtls/xray-core/transport/internet/headers/noop"
	_ "github.com/xtls/xray-core/transport/internet/httpupgrade"
	_ "github.com/xtls/xray-core/transport/internet/hysteria"
	_ "github.com/xtls/xray-core/transport/internet/kcp"
	_ "github.com/xtls/xray-core/transport/internet/reality"
	_ "github.com/xtls/xray-core/transport/internet/splithttp"
	_ "github.com/xtls/xray-core/transport/internet/tcp"
	_ "github.com/xtls/xray-core/transport/internet/tls"
	_ "github.com/xtls/xray-core/transport/internet/udp"
	_ "github.com/xtls/xray-core/transport/internet/websocket"
)

// Protect only the physical connection to the server, before connect().
type protectedDialer struct{}

func (protectedDialer) DestIpAddress() net.IP { return nil }
func (protectedDialer) Dial(ctx context.Context, _ xn.Address, d xn.Destination, _ *internet.SocketConfig) (net.Conn, error) {
	dial := netpath.Dialer()
	dial.Timeout = 10 * time.Second
	return dial.DialContext(ctx, d.Network.SystemString(), d.NetAddr())
}
func init() { internet.UseAlternativeSystemDialer(protectedDialer{}) }

var invalidKey = errors.New("Не удалось разобрать сервер Xray. Проверьте протокол и параметры подключения")

type obj = map[string]any

func field(m obj, k string) string { s, _ := m[k].(string); return s }
func sub(m obj, k string) obj      { o, _ := m[k].(obj); return o }
func first(m obj, k string) obj {
	a, _ := m[k].([]any)
	if len(a) == 0 {
		return nil
	}
	o, _ := a[0].(obj)
	return o
}

// Only client outbound settings can reach Xray. Reject file I/O, listeners,
// custom trust stores and nested proxy chains supplied by a subscription.
func safeObject(v any, depth int) bool {
	if depth > 20 {
		return false
	}
	switch t := v.(type) {
	case obj:
		for k, val := range t {
			switch strings.ToLower(k) {
			case "masterkeylog", "certificates", "certificatefile", "keyfile", "sockopt", "proxysettings", "sendthrough", "reverse", "inbounds", "target", "dest", "finalmask", "masquerade", "dialerproxy", "echconfiglist", "verifypeercertinnames":
				return false
			case "allowinsecure", "insecure":
				if val != false {
					return false
				}
			}
			if !safeObject(val, depth+1) {
				return false
			}
		}
	case []any:
		for _, val := range t {
			if !safeObject(val, depth+1) {
				return false
			}
		}
	}
	return true
}
func xConfig(key string) (cfg *xr.Config, name string, err error) {
	defer func() {
		if recover() != nil {
			cfg = nil
			name = ""
			err = invalidKey
		}
	}()
	out, e := decodeOutbound(key)
	if e != nil {
		return nil, "", invalidKey
	}
	proto := field(out, "protocol")
	switch proto {
	case "vless", "vmess", "shadowsocks", "trojan", "hysteria", "socks", "http", "wireguard":
	default:
		return nil, "", invalidKey
	}
	settings := sub(out, "settings")
	if settings == nil {
		return nil, "", invalidKey
	}
	if proto == "vless" {
		user := settings
		if next := first(settings, "vnext"); next != nil {
			user = first(next, "users")
		}
		if user == nil || field(user, "id") == "" {
			return nil, "", invalidKey
		}
		if field(user, "encryption") == "" {
			user["encryption"] = "none"
		}
	}
	if proto == "wireguard" {
		settings["noKernelTun"] = true
		settings["workers"] = 2
		if first(settings, "peers") == nil {
			return nil, "", invalidKey
		}
	}
	name = field(out, "remarks")
	if name == "" {
		name = field(out, "tag")
	}
	if name == "" {
		name = endpoint(settings)
	}
	clean := obj{"protocol": proto, "settings": settings, "streamSettings": out["streamSettings"]}
	if !safeObject(clean, 0) {
		return nil, "", invalidKey
	}
	data, e := json.Marshal(clean)
	if e != nil {
		return nil, "", invalidKey
	}
	var detour conf.OutboundDetourConfig
	if json.Unmarshal(data, &detour) != nil {
		return nil, "", invalidKey
	}
	handler, e := detour.Build()
	if e != nil {
		return nil, "", invalidKey
	}
	return &xr.Config{App: []*serial.TypedMessage{serial.ToTypedMessage(&dispatcher.Config{}), serial.ToTypedMessage(&proxyman.InboundConfig{}), serial.ToTypedMessage(&proxyman.OutboundConfig{})}, Outbound: []*xr.OutboundHandlerConfig{handler}}, name, nil
}

func decodeOutbound(key string) (obj, error) {
	if len(key) > 131072 {
		return nil, invalidKey
	}
	if strings.HasPrefix(key, "{") {
		var raw obj
		e := json.Unmarshal([]byte(key), &raw)
		return raw, e
	}
	u, e := url.Parse(key)
	if e != nil || u.Hostname() == "" {
		return nil, invalidKey
	}
	n, e := strconv.ParseUint(u.Port(), 10, 16)
	if e != nil || n == 0 {
		return nil, invalidKey
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return nil, invalidKey
	}
	user := u.User.Username()
	pass, hasPass := u.User.Password()
	protocol := strings.ToLower(u.Scheme)
	settings := obj{"address": u.Hostname(), "port": n}
	security, network := q.Get("security"), q.Get("type")
	if network == "" {
		network = "tcp"
	}
	stream := obj{"network": network}
	switch protocol {
	case "vless", "vmess":
		if user == "" || hasPass {
			return nil, invalidKey
		}
		settings["id"] = user
		if protocol == "vless" {
			enc := q.Get("encryption")
			if enc == "" {
				enc = "none"
			}
			settings["encryption"] = enc
			settings["flow"] = q.Get("flow")
		} else {
			settings["security"] = q.Get("scy")
		}
	case "trojan":
		if user == "" {
			return nil, invalidKey
		}
		if security == "" {
			security = "tls"
		}
		settings["password"] = user
	case "ss", "shadowsocks":
		if !hasPass {
			user, pass, hasPass = strings.Cut(decode64(user), ":")
		}
		if !hasPass || q.Get("plugin") != "" {
			return nil, invalidKey
		}
		protocol = "shadowsocks"
		settings["method"] = user
		settings["password"] = pass
	case "socks", "socks5", "http", "https":
		if protocol == "socks5" {
			protocol = "socks"
		}
		if protocol == "https" {
			protocol = "http"
			security = "tls"
		}
		settings["user"] = user
		settings["pass"] = pass
	case "hy2", "hysteria2", "hysteria":
		if hasPass {
			user += ":" + pass
		}
		if user == "" || q.Get("obfs") != "" {
			return nil, invalidKey
		}
		protocol = "hysteria"
		network = "hysteria"
		security = "tls"
		settings["version"] = 2
		stream["network"] = network
		stream["hysteriaSettings"] = obj{"version": 2, "auth": user}
	case "wireguard", "wg":
		protocol = "wireguard"
		settings = obj{"secretKey": user, "peers": []any{obj{"endpoint": u.Host, "publicKey": q.Get("publickey"), "preSharedKey": q.Get("presharedkey")}}}
		if a := q.Get("address"); a != "" {
			settings["address"] = strings.Split(a, ",")
		}
		if mtu, e := strconv.Atoi(q.Get("mtu")); e == nil {
			settings["mtu"] = mtu
		}
	default:
		return nil, invalidKey
	}
	stream["security"] = security
	sni := q.Get("sni")
	if sni == "" {
		sni = u.Hostname()
	}
	fp := q.Get("fp")
	switch security {
	case "tls":
		tls := obj{"serverName": sni, "fingerprint": fp}
		if a := q.Get("alpn"); a != "" {
			tls["alpn"] = strings.Split(a, ",")
		}
		stream["tlsSettings"] = tls
	case "reality":
		if fp == "" {
			fp = "chrome"
		}
		stream["realitySettings"] = obj{"serverName": sni, "fingerprint": fp, "publicKey": q.Get("pbk"), "shortId": q.Get("sid"), "spiderX": q.Get("spx"), "mldsa65Verify": q.Get("pqv")}
	case "none", "":
	default:
		return nil, invalidKey
	}
	path, host := q.Get("path"), q.Get("host")
	switch network {
	case "xhttp", "splithttp":
		opts := obj{}
		if extra := q.Get("extra"); extra != "" {
			if json.Unmarshal([]byte(extra), &opts) != nil || opts == nil {
				return nil, invalidKey
			}
		}
		if padding := q.Get("x_padding_bytes"); padding != "" {
			opts["xPaddingBytes"] = padding
		}
		opts["path"] = path
		opts["host"] = host
		if mode := q.Get("mode"); mode != "" {
			opts["mode"] = mode
		}
		stream["xhttpSettings"] = opts
	case "grpc":
		stream["grpcSettings"] = obj{"serviceName": q.Get("serviceName"), "authority": q.Get("authority"), "multiMode": q.Get("mode") == "multi"}
	case "ws", "websocket":
		stream["wsSettings"] = obj{"path": path, "host": host}
	case "httpupgrade":
		stream["httpupgradeSettings"] = obj{"path": path, "host": host}
	case "kcp", "mkcp":
		stream["kcpSettings"] = obj{"seed": q.Get("seed")}
	case "tcp", "raw":
		if q.Get("headerType") == "http" {
			stream["tcpSettings"] = obj{"header": obj{"type": "http", "request": obj{"path": []string{path}, "headers": obj{"Host": []string{host}}}}}
		}
	}
	return obj{"protocol": protocol, "settings": settings, "streamSettings": stream, "remarks": u.Fragment}, nil
}

func (x *xRouter) dialLocked(ctx context.Context, network, addr string) (net.Conn, error) {
	h, s, e := net.SplitHostPort(addr)
	if e != nil {
		return nil, e
	}
	n, e := strconv.ParseUint(s, 10, 16)
	if e != nil || n == 0 {
		return nil, invalidKey
	}
	if x.cfg.Paused {
		return nil, invalidKey
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if x.engine == nil {
		if len(x.cfg.Keys) == 0 {
			return nil, invalidKey
		}
		cfg, _, e := xConfig(x.cfg.Keys[x.cfg.Index])
		if e != nil {
			return nil, e
		}
		engine, e := xr.New(cfg)
		if e != nil {
			return nil, e
		}
		if e = engine.Start(); e != nil {
			engine.Close()
			return nil, e
		}
		x.engine = engine
	}
	dest := xn.TCPDestination(xn.ParseAddress(h), xn.Port(n))
	if network == "udp" {
		dest.Network = xn.Network_UDP
	}
	return xr.Dial(ctx, x.engine, dest)
}
