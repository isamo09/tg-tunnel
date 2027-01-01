package general

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func decode64(s string) string {
	raw := strings.TrimRight(strings.Join(strings.Fields(s), ""), "=")
	b, e := base64.RawStdEncoding.DecodeString(raw)
	if e != nil {
		b, e = base64.RawURLEncoding.DecodeString(raw)
	}
	if e != nil {
		return ""
	}
	return string(b)
}

func endpoint(s obj) string {
	if p := first(s, "peers"); p != nil {
		return field(p, "endpoint")
	}
	for _, key := range []string{"vnext", "servers"} {
		if first(s, key) != nil {
			s = first(s, key)
			break
		}
	}
	return net.JoinHostPort(field(s, "address"), fmt.Sprint(s["port"]))
}
func describe(key string) (string, string) {
	o, e := decodeOutbound(key)
	if e != nil {
		return "—", ""
	}
	host := endpoint(sub(o, "settings"))
	stream := sub(o, "streamSettings")
	proto := strings.ToUpper(field(o, "protocol"))
	transport := field(stream, "network")
	if transport == "" || transport == "raw" {
		transport = "tcp"
	}
	security := field(stream, "security")
	title := field(o, "remarks")
	if title == "" {
		title = field(o, "tag")
	}
	if title == "" {
		title = host
	}
	detail := proto + " · " + strings.ToUpper(transport)
	if security != "" {
		detail += " · " + strings.ToUpper(security)
	}
	detail += "\n" + host
	if name := field(sub(stream, security+"Settings"), "serverName"); name != "" {
		detail += "\nSNI · " + name
	}
	if mode := field(sub(stream, "xhttpSettings"), "mode"); mode != "" {
		detail += "\nXHTTP · " + mode
	}
	if flow := field(sub(o, "settings"), "flow"); flow != "" {
		detail += "\nFlow · " + flow
	}
	return title, detail
}

// Only individual outbound clients are retained, never global provider settings.
func configLinks(data string) []string {
	var feeds []obj
	if strings.HasPrefix(data, "{") {
		data = "[" + data + "]"
	}
	if json.Unmarshal([]byte(data), &feeds) != nil {
		return nil
	}
	var result []string
	for _, f := range feeds {
		items, ok := f["outbounds"].([]any)
		if !ok {
			items = []any{f}
		}
		for _, item := range items {
			o, ok := item.(obj)
			if !ok {
				continue
			}
			if label := field(f, "remarks"); label != "" {
				o["remarks"] = label
			}
			raw, e := json.Marshal(o)
			if e == nil {
				result = append(result, string(raw))
			}
		}
	}
	return result
}
func vmessLink(raw string) string {
	var m obj
	if json.Unmarshal([]byte(decode64(raw)), &m) != nil {
		return ""
	}
	if m["aid"] != nil && fmt.Sprint(m["aid"]) != "0" && fmt.Sprint(m["aid"]) != "" {
		return ""
	}
	u := url.URL{Scheme: "vmess", User: url.User(field(m, "id")), Host: net.JoinHostPort(field(m, "add"), fmt.Sprint(m["port"])), Fragment: field(m, "ps")}
	q := url.Values{}
	for k, name := range map[string]string{"net": "type", "tls": "security", "host": "host", "path": "path", "sni": "sni", "fp": "fp", "scy": "scy", "alpn": "alpn"} {
		q.Set(name, field(m, k))
	}
	if q.Get("type") == "grpc" {
		q.Set("serviceName", field(m, "path"))
	}
	u.RawQuery = q.Encode()
	return u.String()
}
func standardWG(s string) string {
	section := ""
	settings := obj{}
	peer := obj{}
	peers := []any{}
	for _, line := range strings.Split(s, "\n") {
		line = cleanFeed(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == "[Interface]" || line == "[Peer]" {
			section = line
			if line == "[Peer]" {
				peer = obj{}
				peers = append(peers, peer)
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return ""
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "PrivateKey":
			settings["secretKey"] = v
		case "Address":
			settings["address"] = strings.Split(strings.ReplaceAll(v, " ", ""), ",")
		case "MTU":
			settings["mtu"], _ = strconv.Atoi(v)
		case "PublicKey":
			peer["publicKey"] = v
		case "PresharedKey":
			peer["preSharedKey"] = v
		case "Endpoint":
			peer["endpoint"] = v
		case "AllowedIPs":
			peer["allowedIPs"] = strings.Split(strings.ReplaceAll(v, " ", ""), ",")
		case "PersistentKeepalive":
			peer["keepAlive"], _ = strconv.Atoi(v)
		case "DNS": // local DNS rules remain in force
		default:
			return ""
		}
	}
	if section != "[Peer]" {
		return ""
	}
	settings["peers"] = peers
	raw, _ := json.Marshal(obj{"protocol": "wireguard", "settings": settings})
	return string(raw)
}
func cleanFeed(s string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "\ufeff"))
}
func unpackFeed(s string) string {
	s = cleanFeed(s)
	for i := 0; i < 2; i++ {
		if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") || strings.Contains(s, "://") {
			break
		}
		raw := strings.TrimRight(strings.Join(strings.Fields(s), ""), "=")
		b, e := base64.RawStdEncoding.DecodeString(raw)
		if e != nil {
			b, e = base64.RawURLEncoding.DecodeString(raw)
		}
		if e != nil {
			break
		}
		s = cleanFeed(string(b))
	}
	return s
}
func normalizeLink(key string) string {
	key = cleanFeed(key)
	scheme, rest, _ := strings.Cut(key, "://")
	switch strings.ToLower(scheme) {
	case "vpn":
		return standardWG(decode64(rest))
	case "vmess":
		if !strings.Contains(rest, "@") {
			return vmessLink(rest)
		}
	case "ss":
		if !strings.Contains(rest, "@") {
			raw, tag, _ := strings.Cut(rest, "#")
			decoded := decode64(raw)
			if !strings.Contains(decoded, "@") {
				return ""
			}
			return "ss://" + decoded + "#" + tag
		}
	}
	u, e := url.Parse(key)
	if e != nil || u.Scheme != "vless" || u.User == nil {
		return key
	}
	if _, password := u.User.Password(); password {
		return key
	}
	if id := u.User.Username(); len(id) == 32 && !strings.Contains(id, "-") {
		u.User = url.User(id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:])
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return key
	}
	for _, param := range []string{"type", "security", "fp"} {
		if value := q.Get(param); value != "" {
			q.Set(param, strings.ToLower(value))
		}
	}
	if q.Get("type") == "websocket" {
		q.Set("type", "ws")
	}
	for src, dst := range map[string]string{"publicKey": "pbk", "shortId": "sid", "serverName": "sni", "fingerprint": "fp"} {
		if q.Get(dst) == "" && q.Get(src) != "" {
			q.Set(dst, q.Get(src))
		}
	}
	if q.Get("fp") == "none" {
		q.Del("fp")
	}
	u.RawQuery = q.Encode()
	return u.String()
}
func parseFeed(data string) ([]string, error) {
	data = unpackFeed(data)
	if strings.HasPrefix(data, "<") {
		return nil, errors.New("Сервер вернул веб-страницу. Скопируйте ссылку для VPN-клиента")
	}
	lines := strings.Split(strings.ReplaceAll(data, "\r", "\n"), "\n")
	if strings.HasPrefix(data, "[Interface]") {
		lines = []string{standardWG(data)}
	} else if strings.HasPrefix(data, "[") || strings.HasPrefix(data, "{") {
		var links []string
		if json.Unmarshal([]byte(data), &links) != nil {
			links = configLinks(data)
		}
		lines = links
	}
	var keys []string
	seen := map[string]bool{}
	rejected := 0
	for _, line := range lines {
		if cleanFeed(line) == "" {
			continue
		}
		key := normalizeLink(line)
		if _, _, e := xConfig(key); e != nil {
			rejected++
			continue
		}
		if !seen[key] {
			keys = append(keys, key)
			seen[key] = true
		}
		if len(keys) == 256 {
			break
		}
	}
	if len(keys) > 0 {
		return keys, nil
	}
	if rejected > 0 {
		return nil, fmt.Errorf("Не удалось импортировать записей: %d. Проверьте формат и параметры Xray", rejected)
	}
	return nil, errors.New("Нет совместимых серверов Xray. Поддерживаются ссылки, Base64 и JSON")
}
func readKeys(data string) []string { keys, _ := parseFeed(data); return keys }

func subscriptionURL(input string) string {
	s := cleanFeed(input)
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, ")") {
		if _, target, ok := strings.Cut(s, "]("); ok && strings.HasPrefix(target, "https://") {
			s = strings.TrimSuffix(target, ")")
		}
	}
	if strings.HasPrefix(strings.ToLower(s), "https%3a") {
		if raw, e := url.PathUnescape(s); e == nil {
			s = raw
		}
	}
	if u, e := url.Parse(s); e == nil && (u.Scheme == "hiddify" || u.Scheme == "v2rayng" || u.Scheme == "clash" || u.Scheme == "happ") {
		if link := u.Query().Get("url"); strings.HasPrefix(strings.ToLower(link), "https://") {
			return link
		}
		if pos := strings.Index(strings.ToLower(s), "https://"); pos > 0 && u.Scheme != "" {
			return s[pos:]
		}
	}
	return s
}
func sourceName(source string) string {
	if source == "" {
		return "Ключ"
	}
	u, e := url.Parse(source)
	if e != nil {
		return "Подписка"
	}
	return u.Hostname()
}
