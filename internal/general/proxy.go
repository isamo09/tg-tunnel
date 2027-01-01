// Package general implements an explicit loopback HTTP/CONNECT forward proxy.
// It never terminates TLS and does not claim to be a VPN.
package general

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"github.com/isamo09/tg-tunnel/internal/netpath"
	"github.com/isamo09/tg-tunnel/internal/core"
 "github.com/isamo09/tg-tunnel/internal/errorjournal"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isamo09/tg-tunnel/internal/loopback"
)

type Group struct {
	Name    string   `json:"name"`
	Domains []string `json:"domains"`
	Packages []string `json:"packages,omitempty"`
}

var Presets = []Group{
	{"Telegram", []string{"telegram.org", "t.me", "telegram.me", "telegram.dog", "telegra.ph", "telesco.pe", "telegram-cdn.org"}, []string{"org.telegram.messenger", "org.telegram.messenger.web", "org.thunderdog.challegram", "org.telegram.plus", "nekox.messenger"}},
	{"Discord", []string{"discord.com", "discord.gg", "discordapp.com", "discordapp.net", "discord.media", "discordcdn.com", "discordstatus.com"}, []string{"com.discord"}},
	{"YouTube", []string{"youtube.com", "youtu.be", "youtube-nocookie.com", "googlevideo.com", "ytimg.com", "youtubei.googleapis.com", "youtube.googleapis.com", "youtubeembeddedplayer.googleapis.com", "youtubeeducation.googleapis.com", "ggpht.com", "youtube-ui.l.google.com"}, []string{"com.google.android.youtube", "com.google.android.apps.youtube.music", "com.google.android.apps.youtube.kids", "com.google.android.youtube.tv", "app.revanced.android.youtube", "app.revanced.android.apps.youtube.music"}},
	{"WhatsApp", []string{"whatsapp.com", "whatsapp.net", "wa.me"}, []string{"com.whatsapp", "com.whatsapp.w4b"}},
	{"Instagram / Facebook", []string{"instagram.com", "cdninstagram.com", "facebook.com", "fbcdn.net", "fb.com", "messenger.com"}, []string{"com.instagram.android", "com.instagram.lite", "com.facebook.katana", "com.facebook.lite", "com.facebook.orca", "com.facebook.mlite"}},
	{"X / Twitter", []string{"x.com", "twitter.com", "t.co", "twimg.com"}, []string{"com.twitter.android", "com.twitter.android.lite"}},
	{"Signal", []string{"signal.org", "whispersystems.org", "signal.art"}, []string{"org.thoughtcrime.securesms"}},
	{"Wikipedia", []string{"wikipedia.org", "wikimedia.org", "wikimediafoundation.org", "wikidata.org", "wikisource.org", "wiktionary.org", "wikiquote.org", "wikibooks.org", "wikinews.org", "wikiversity.org", "wikivoyage.org", "mediawiki.org"}, []string{"org.wikipedia", "org.wikipedia.beta"}},
	{"Speedtest", []string{"speedtest.net", "ookla.com", "speedtestcustom.com"}, []string{"org.zwanoo.android.speedtest"}},
	{"Google Search", []string{"google.com", "google.ru", "gstatic.com"}, []string{"com.google.android.googlequicksearchbox"}},
	{"GitHub", []string{"github.com", "githubusercontent.com", "githubassets.com", "github.io", "githubapp.com", "ghcr.io", "github.community", "github.dev"}, []string{"com.github.android"}},
	{"Медуза", []string{"meduza.io"}, []string{"io.meduza.meduza"}},
	{"RuTracker", []string{"rutracker.org", "rutracker.net"}, nil},
	{"Медиазона", []string{"zona.media"}, nil},
	{"Новая газета Европа", []string{"novayagazeta.eu"}, nil},
	{"BBC", []string{"bbc.com", "bbc.co.uk", "bbci.co.uk"}, nil},
	{"Радио Свобода", []string{"svoboda.org", "rferl.org"}, nil},
	{"Настоящее время", []string{"currenttime.tv"}, nil},
	{"Deutsche Welle", []string{"dw.com"}, nil},
	{"The Bell", []string{"thebell.io"}, nil},
	{"DOXA", []string{"doxa.team"}, nil},
	{"LinkedIn", []string{"linkedin.com", "licdn.com"}, []string{"com.linkedin.android"}},
	{"SoundCloud", []string{"soundcloud.com", "sndcdn.com"}, []string{"com.soundcloud.android"}},
	{"Twitch", []string{"twitch.tv", "ttvnw.net", "jtvnw.net"}, []string{"tv.twitch.android.app"}},
}

func init(){Presets=append(Presets,aiGroups...)}

type Rules struct {
 XrayGroups []string `json:"xrayGroups"`
	Groups    []string `json:"groups"`
	Custom    []string `json:"custom"`
	Technique string   `json:"technique"`
	PreferTCP bool `json:"preferTCP,omitempty"`
	AllTraffic bool `json:"allTraffic,omitempty"`
}

func Defaults() Rules {
	r := Rules{Technique: "auto", Custom: []string{}}
	for _, g := range Presets {
		if !contains([]string{"Telegram", "Discord", "YouTube", "WhatsApp", "Instagram / Facebook", "X / Twitter", "Signal", "Wikipedia", "Speedtest", "GitHub"}, g.Name) { continue } // new groups are opt-in
		r.Groups = append(r.Groups, g.Name)
	}
	return r
}
func Normalize(r Rules) (Rules, error) {
	if r.Technique != "records" && r.Technique != "split" && r.Technique != "direct" && r.Technique != "auto" && r.Technique != "records+split" {
		return r, fmt.Errorf("unknown technique")
	}
	if len(r.XrayGroups)>len(Presets)||len(r.Custom) > 256 || len(r.Groups) > len(Presets) {
		return r, fmt.Errorf("too many rules")
	}
	out := Rules{Technique: r.Technique, Groups: []string{}, Custom: []string{}, PreferTCP: r.PreferTCP, AllTraffic: r.AllTraffic}
	if r.XrayGroups!=nil {
  out.XrayGroups=[]string{}
  for _,name:=range r.XrayGroups{
   known:=false
   for _,g:=range Presets{if g.Name==name{known=true;break}}
   if !known{return r,fmt.Errorf("unknown VPN group: %s",name)}
   if !contains(out.XrayGroups,name){out.XrayGroups=append(out.XrayGroups,name)}
  }
 }
 for _, name := range r.Groups {
  if contains(out.XrayGroups,name){continue}
		found := false
		for _, g := range Presets {
			if g.Name == name {
				found = true
				break
			}
		}
		if !found {
			return r, fmt.Errorf("unknown group: %s", name)
		}
		if !contains(out.Groups, name) {
			out.Groups = append(out.Groups, name)
		}
	}
	for _, raw := range r.Custom {
		s := strings.ToLower(strings.TrimSpace(raw))
		if s == "" {
			continue
		}
		if _, e := netip.ParseAddr(s); e != nil {
			if _, e = netip.ParsePrefix(s); e != nil {
				h := strings.TrimPrefix(s, "*.")
				h = strings.TrimSuffix(h, ".")
				if !validDomain(h) {
					return r, fmt.Errorf("invalid domain, IP or CIDR: %s", raw)
				}
				if strings.HasPrefix(s, "*.") {
					s = "*." + h
				} else {
					s = h
				}
			}
		}
		if !contains(out.Custom, s) {
			out.Custom = append(out.Custom, s)
		}
	}
	return out, nil
}
func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
func validDomain(s string) bool {
	if len(s) > 253 || !strings.Contains(s, ".") {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}
func match(host, rule string) bool {
	if ip, e := netip.ParseAddr(host); e == nil {
		if p, e := netip.ParsePrefix(rule); e == nil {
			return p.Contains(ip)
		}
		if addr, e := netip.ParseAddr(rule); e == nil {
			return ip.Unmap() == addr.Unmap()
		}
		return false
	}
	if strings.HasPrefix(rule, "*.") {
		return strings.HasSuffix(host, rule[1:])
	}
	return host == rule || strings.HasSuffix(host, "."+rule)
}
// MatchesApp uses exact Android package IDs, never app labels or substrings.
func (r Rules) MatchesApp(pkg string) bool {
	for _, g := range Presets {
		if contains(r.Groups, g.Name) && contains(g.Packages, pkg) {
			return true
		}
	}
	return false
}

func (p *Proxy) AppRoute(pkg string)int{
 p.mu.Lock();defer p.mu.Unlock()
 if (Rules{Groups:p.rules.XrayGroups}).MatchesApp(pkg){return 2}
 if p.rules.MatchesApp(pkg){return 1}
 return 0
}

func (p *Proxy) MatchesApp(pkg string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rules.MatchesApp(pkg)
}

func (r Rules) Matches(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if r.AllTraffic && host != "" { return true }
	for _, g := range Presets {
		if contains(r.Groups, g.Name) {
			for _, d := range g.Domains {
				if match(host, d) {
					return true
				}
			}
		}
	}
	for _, d := range r.Custom {
		if match(host, d) {
			return true
		}
	}
	return false
}

type Stats struct {
 Xray XrayStatus `json:"xray"`
 DNSProvider string `json:"dnsProvider,omitempty"`
 DNSFallbacks int64 `json:"dnsFallbacks"`
	TelegramWSS int64 `json:"telegramWSS"`
	TelegramFailed int64 `json:"telegramFailed"`
	HTTPSRecovered int64 `json:"httpsRecovered"`
	Running   bool   `json:"running"`
	Port      int    `json:"port"`
	AppPort   int    `json:"appPort"`
	Active    int64  `json:"active"`
	Total     int64  `json:"total"`
	Direct    int64  `json:"direct"`
	Selected  int64  `json:"selected"`
	Modified  int64  `json:"modified"`
	UDP443    int64  `json:"udp443"`
	UDP443Replies int64 `json:"udp443Replies"`
	TCPFallbackPackets int64 `json:"tcpFallbackPackets"`
	DNSErrors int64 `json:"dnsErrors"`
	LastDNSError string `json:"lastDNSError,omitempty"`
	TCPDialTimeouts int64 `json:"tcpDialTimeouts"`
	TCPDialDeferred int64 `json:"tcpDialDeferred"`
	TLSRetries int64 `json:"tlsRetries"`
	TLSRecovered int64 `json:"tlsRecovered"`
	TLSRetrySuppressed int64 `json:"tlsRetrySuppressed"`
	TLSFirstFailures int64 `json:"tlsFirstFailures"`
	LastTCPTimeout string `json:"lastTCPTimeout,omitempty"`
	LastTLSFailure string `json:"lastTLSFailure,omitempty"`
	TLSNames  int64  `json:"tlsNames"`
	SelectedNoTLS int64 `json:"selectedNoTLS"`
	Up        int64  `json:"up"`
	Down      int64  `json:"down"`
	Errors    int64  `json:"errors"`
	LastError string `json:"lastError,omitempty"`
	Rules     Rules  `json:"rules"`
	Route RouteStats `json:"route"`
}
type dialFunc func(context.Context, string, string) (net.Conn, error)
type Proxy struct {
 xray xRouter
 journal errorjournal.Journal
	telegram *core.Proxy
	telegramFailed, httpsRecovered atomic.Int64
	routes                                                      autoRoutes
	mu                                                          sync.Mutex
	rules                                                       Rules
	port, appPort                                               int
	run                                                         *running
	dial, tunDial                                               dialFunc
	active, total, direct, selected, modified, up, down, errors atomic.Int64
	udp443, tlsNames, selectedNoTLS                              atomic.Int64
	udp443Replies, tcpFallbackPackets, dnsErrors                atomic.Int64
	tcpDialTimeouts, tcpDialDeferred, tlsRetries, tlsRecovered, tlsRetrySuppressed, tlsFirstFailures atomic.Int64
	lastTCPTimeout, lastTLSFailure atomic.Pointer[string]
	lastDNSError                                                atomic.Pointer[string]
	preferTCP                                                  atomic.Bool
	lastError                                                   atomic.Pointer[string]
	sem                                                         chan struct{}
	tunTCP, tunUDP                                              chan struct{}
}
type running struct {
 youtubeLocal, youtubeTCP, youtubeUDP, youtubeUDPReply atomic.Uint64
 dns *secureDNS
	httpsAlternative httpsAlternatives
	dialBackoff endpointBackoff
	servers []*http.Server
	ctx     context.Context
	cancel  context.CancelFunc
	conns   map[net.Conn]struct{}
	mu      sync.Mutex
	stopped bool
}

const telegramEdge = "149.154.167.220"

func New(port int, r Rules) (*Proxy, error) {
	r, e := Normalize(r)
	if e != nil {
		return nil, e
	}
	tg,e:=core.New(core.Config{DCIPs:map[int]string{2:telegramEdge,4:telegramEdge}})
	if e!=nil {return nil,e}
	p := &Proxy{telegram:tg,rules: r, port: port, appPort: 8900, sem: make(chan struct{}, 128), tunTCP: make(chan struct{}, 512), tunUDP: make(chan struct{}, 512)}
	p.preferTCP.Store(r.PreferTCP)
	p.xray.cfg.Groups=r.XrayGroups
 p.dial = safeDial
	p.tunDial = defaultTunnelDial
	return p, nil
}

func defaultTunnelDial(ctx context.Context, network, address string) (net.Conn, error) {
	return netpath.Dialer().DialContext(ctx, network, address)
}

// SetTunnelDialer allows a platform or a test to provide an outbound socket path.
func (p *Proxy) SetTunnelDialer(d func(context.Context, string, string) (net.Conn, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if d == nil { d = defaultTunnelDial }
	p.tunDial = d
}
func (p *Proxy) SetRules(r Rules) error {
	r, e := Normalize(r)
	if e != nil {
		return e
	}
	p.xray.update.Lock()
 defer p.xray.update.Unlock()
 p.mu.Lock()
 p.xray.mu.Lock()
 p.xray.cfg.Groups=r.XrayGroups
 p.xray.mu.Unlock()
 if p.rules.Technique != r.Technique {
		p.routes.reset()
	}
	p.rules = r
	p.preferTCP.Store(r.PreferTCP)
	p.mu.Unlock()
	return nil
}
func (p *Proxy) Status() Stats {
	p.mu.Lock()
	defer p.mu.Unlock()
	last := ""
	if v := p.lastError.Load(); v != nil {
		last = *v
	}
	lastDNS := ""
	if v := p.lastDNSError.Load(); v != nil { lastDNS = *v }
	lastTCP,lastTLS:="",""
	if v:=p.lastTCPTimeout.Load();v!=nil{lastTCP=*v}
	if v:=p.lastTLSFailure.Load();v!=nil{lastTLS=*v}
	tg:=p.telegram.Status()
	provider:=""
 var fallbacks int64
 if p.run!=nil && p.run.dns!=nil {
  if last:=p.run.dns.last.Load();last!=nil {provider=*last}
  fallbacks=p.run.dns.fallbacks.Load()
 }
 return Stats{Xray:p.xray.status(),DNSProvider:provider,DNSFallbacks:fallbacks,TelegramWSS:tg.WSS, TelegramFailed:p.telegramFailed.Load(),HTTPSRecovered:p.httpsRecovered.Load(),LastError: last, LastTCPTimeout:lastTCP, LastTLSFailure:lastTLS, TLSRetrySuppressed:p.tlsRetrySuppressed.Load(), TLSFirstFailures:p.tlsFirstFailures.Load(), TCPDialTimeouts: p.tcpDialTimeouts.Load(), TCPDialDeferred:p.tcpDialDeferred.Load(), TLSRetries:p.tlsRetries.Load(), TLSRecovered:p.tlsRecovered.Load(), Running: p.run != nil, Port: p.port, AppPort: p.appPort, Active: p.active.Load(), Total: p.total.Load(), Direct: p.direct.Load(), Selected: p.selected.Load(), Modified: p.modified.Load(), UDP443: p.udp443.Load(), UDP443Replies: p.udp443Replies.Load(), TCPFallbackPackets: p.tcpFallbackPackets.Load(), DNSErrors: p.dnsErrors.Load(), LastDNSError: lastDNS, TLSNames: p.tlsNames.Load(), SelectedNoTLS: p.selectedNoTLS.Load(), Up: p.up.Load()+tg.Up, Down: p.down.Load()+tg.Down, Errors: p.errors.Load(), Rules: p.rules, Route: p.routes.snapshot()}
}
// PreferTCP is an explicit opt-in for public UDP/443 in the packet TUN.
func (p *Proxy) PreferTCP() bool { return p.preferTCP.Load() }
func (p *Proxy) RecordTCPFallback() { p.tcpFallbackPackets.Add(1) }
func (p *Proxy) ErrorJournal() string {
 // Keep the VPN part first, even when the embedded MTProto relay is noisy.
 p.mu.Lock()
 r:=p.run
 rules:=p.rules
 p.mu.Unlock()
 summary:=""
 if r!=nil && r.dns!=nil {summary=r.dns.summary()+"\n"+r.httpsAlternative.web.summary()+"\n"+r.httpsAlternative.org.summary()+"\n"+r.httpsAlternative.summary()+"\n"}
 if r!=nil {
  xs:=p.xray.status()
  if xs.State!="off"{summary+=fmt.Sprintf("Xray · сервер №%d · потоков с ответом / открыто %d / %d · отправлено / получено %d / %d Б · ошибок %d\n",xs.Server,xs.Answered,xs.Active,xs.Up,xs.Down,xs.Failures)}
  route:="напрямую"
  if rules.Matches("www.youtube.com"){route="локально ("+rules.Technique+")"}
  if contains(rules.XrayGroups,"YouTube"){route="Xray"}
  profile:="профиль выключен или не задан"
  if p.XrayConfigured(){profile="профиль включён"}
  summary+=fmt.Sprintf("YouTube · правило сервиса %s · %s · приоритет у ручного правила приложения\n",route,profile)
  summary+=fmt.Sprintf("YouTube (распознано) · локальный TLS %d · Xray TCP %d · Xray UDP с ответом / всего %d / %d\n",r.youtubeLocal.Load(),r.youtubeTCP.Load(),r.youtubeUDPReply.Load(),r.youtubeUDP.Load())
 }
 return summary+recentLog(p.journal.Text(),96*1024)+"\nTelegram WSS (VPN):\n"+recentLog(p.telegram.ErrorJournal(),24*1024)
}
func recentLog(s string,limit int)string{
 if len(s)<=limit{return s}
 s=s[len(s)-limit:]
 if i:=strings.IndexByte(s,'\n');i>=0{s=s[i+1:]}
 return "Earlier entries omitted from clipboard export.\n"+s
}
func (p *Proxy) recordDNSError(e error) {
 p.journal.Add("VPN DNS",e.Error())
	p.errors.Add(1)
	p.dnsErrors.Add(1)
	msg := e.Error()
	p.lastDNSError.Store(&msg)
}
func (p *Proxy) ResetRoutes() { p.routes.reset(); p.telegram.ResetStrategies() }

func (p *Proxy) recordTLSFailure(e error) {
	p.tlsFirstFailures.Add(1)
	msg:=e.Error()
	p.lastTLSFailure.Store(&msg)
	p.recordError(e)
}
func (p *Proxy) recordError(e error) {
	p.errors.Add(1)
	if e != nil {
		msg := e.Error()
 p.journal.Add("VPN",msg)
		p.lastError.Store(&msg)
	}
}
func (p *Proxy) SetPreferredPorts(port, app int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if port < 0 || port > 65535 || app < 0 || app > 65535 || p.run != nil {
		return fmt.Errorf("invalid port or proxy running")
	}
	p.port = port
	p.appPort = app
	return nil
}
func (p *Proxy) Start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.run != nil {
		return nil
	}
	l, e := loopback.Listen(p.port)
	if e != nil {
		return e
	}
	a, e := loopback.Listen(p.appPort)
	if e != nil {
		l.Close()
		return e
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{ctx: ctx, cancel: cancel, conns: map[net.Conn]struct{}{}}
 // The desktop installs its interface binding after Start.
 r.dns=newSecureDNS(func(ctx context.Context,network,address string)(net.Conn,error){
  p.mu.Lock()
  dial:=p.tunDial
  active:=p.run==r
  p.mu.Unlock()
  if !active{return nil,context.Canceled}
  return dial(ctx,network,address)
 })
 r.httpsAlternative.web.edge=netip.MustParseAddr(telegramEdge)
 r.httpsAlternative.org.edge=r.httpsAlternative.web.edge
 r.httpsAlternative.web.noV6=r.httpsAlternative.missingV6
 r.httpsAlternative.org.noV6=r.httpsAlternative.missingV6
 r.httpsAlternative.org.host="telegram.org"
 r.httpsAlternative.lookup=r.dns.alternatives
	for i, ln := range []net.Listener{l, a} {
		force := i == 1
		s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { p.serve(r, w, q, force) }), ReadHeaderTimeout: 8 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32768, BaseContext: func(net.Listener) context.Context { return ctx }}
		r.servers = append(r.servers, s)
		go s.Serve(ln)
	}
	p.port = l.Addr().(*net.TCPAddr).Port
	p.appPort = a.Addr().(*net.TCPAddr).Port
	p.run = r
	p.lastError.Store(nil)
	return nil
}
func (p *Proxy) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.run
	if r == nil {
		return
	}
	p.run = nil
	r.cancel()
 r.dns.close()
 p.xray.close()
	r.mu.Lock()
	r.stopped = true
	conns := make([]net.Conn,0,len(r.conns))
	for c := range r.conns { conns=append(conns,c) }
	r.mu.Unlock()
	// Workers can unregister while their connections are closing.
	for _,c:=range conns { c.Close() }
	for _, s := range r.servers {
		s.Close()
	}
}
func (r *running) add(cs ...net.Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return false
	}
	for _, c := range cs {
		r.conns[c] = struct{}{}
	}
	return true
}
func (r *running) remove(cs ...net.Conn) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range cs {
		delete(r.conns, c)
	}
}
func safeDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, e := net.SplitHostPort(addr)
	if e != nil {
		return nil, e
	}
	n, e := strconv.Atoi(port)
	if e != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("invalid target port")
	}
	// Never reach local control servers or link-local metadata through an HTTP proxy.
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if e != nil {
		return nil, e
	}
	var last error
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsPrivate() {
			continue
		}
		d := netpath.Dialer()
		d.Timeout = 8 * time.Second
		c, e := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return c, nil
		}
		last = e
	}
	if last != nil {
		return nil, last
	}
	return nil, fmt.Errorf("local/private or unavailable destination")
}
func (p *Proxy) serve(r *running, w http.ResponseWriter, q *http.Request, force bool) {
	select {
	case p.sem <- struct{}{}:
		defer func() { <-p.sem }()
	default:
		http.Error(w, "too many connections", 503)
		return
	}
	var addr string
	if q.Method == http.MethodConnect {
		addr = q.Host
		if _, _, e := net.SplitHostPort(addr); e != nil {
			http.Error(w, "CONNECT requires host:port", 400)
			return
		}
	} else {
		if q.URL.Scheme != "http" || q.URL.Host == "" || q.URL.User != nil {
			http.Error(w, "explicit HTTP proxy; use absolute http URL or CONNECT", 400)
			return
		}
		addr = q.URL.Host
		if q.URL.Port() == "" {
			addr = net.JoinHostPort(q.URL.Hostname(), "80")
		}
	}
	host, _, e := net.SplitHostPort(addr)
	if e != nil {
		http.Error(w, "invalid destination", 400)
		return
	}
	p.mu.Lock()
	rules := p.rules
	p.mu.Unlock()
	viaX := p.xray.matches(host)
 outbound:=p.dial
 if viaX{outbound=p.xray.dial}
 selected := !viaX && (force || rules.Matches(host))
	p.active.Add(1)
	defer p.active.Add(-1)
	p.total.Add(1)
	if selected || viaX {
		p.selected.Add(1)
	} else {
		p.direct.Add(1)
	}
	if q.Method != http.MethodConnect {
		// Plain HTTP is forwarded normally; no TLS exists to fragment.
		tr := &http.Transport{DialContext: outbound, DisableKeepAlives: true, ResponseHeaderTimeout: 30 * time.Second}
		defer tr.CloseIdleConnections()
		req := q.Clone(q.Context())
		req.RequestURI = ""
		stripHop(req.Header)
		req.Host = req.URL.Host
		if req.Body != nil {
			req.Body = &countBody{req.Body, &p.up}
		}
		resp, e := tr.RoundTrip(req)
		if e != nil {
			p.errors.Add(1)
			http.Error(w, "upstream unavailable", 502)
			return
		}
		defer resp.Body.Close()
		stripHop(resp.Header)
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(resp.StatusCode)
		n, _ := io.Copy(w, resp.Body)
		p.down.Add(n)
		return
	}
	upstream, e := outbound(r.ctx, "tcp", addr)
	if e != nil {
		p.errors.Add(1)
		http.Error(w, "upstream unavailable", 502)
		return
	}
	defer upstream.Close()
	h, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijacking unavailable", 500)
		return
	}
	client, b, e := h.Hijack()
	if e != nil {
		return
	}
	defer client.Close()
	if !r.add(client, upstream) {
		return
	}
	defer r.remove(client, upstream)
	if _, e = b.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); e != nil {
		return
	}
	if e = b.Flush(); e != nil {
		return
	}
	done := make(chan struct{}, 2)
	firstHalf:=make(chan struct{},2)
	finished:=make(chan struct{})
	defer close(finished)
	activity:=newFlowActivity()
	closeBoth:=func(){client.Close();upstream.Close()}
	go watchDrain(r.ctx,firstHalf,finished,activity,60*time.Second,closeBoth)
	probe := &tlsProbe{source: upstream, routes: &p.routes}
	defer probe.finish()
	go func() {
		defer func() { firstHalf<-struct{}{};done <- struct{}{} }()
		n, err := copyStream(activityWriter{client,activity}, probe)
		p.down.Add(n)
		if err!=nil {closeBoth()} else if c, ok := client.(*net.TCPConn); ok {_=c.CloseWrite()} else {client.Close()}
	}()
	go func() {
		defer func() { firstHalf<-struct{}{};done <- struct{}{} }()
		var n int64
		if selected && rules.Technique == "direct" {
			p.routes.manual("direct")
		}
		if selected && rules.Technique != "direct" {
			client.SetReadDeadline(time.Now().Add(12 * time.Second))
			tech := rules.Technique
			if tech != "auto" {
				p.routes.manual(tech)
			}
			if tech == "auto" {
				if hdr, err := b.Reader.Peek(5); err == nil && hdr[0] == 22 && hdr[1] == 3 {
					size := int(binary.BigEndian.Uint16(hdr[3:5]))
					if size >= 8 && size <= 16384 {
						if hello, err := b.Reader.Peek(size + 5); err == nil && hello[5] == 1 {
							host, _, _ := net.SplitHostPort(addr)
							if name := serverName(hello); name != "" {
								host = name
							}
							tech = p.routes.pick(host)
							probe.begin(host, tech)
						}
					}
				}
				if tech == "auto" {
					tech = "direct"
				}
			}
			nn, changed, err := firstTLS(b.Reader, upstream, tech)
			client.SetReadDeadline(time.Time{})
			n += int64(nn)
			if nn>0{activity.touch()}
			if changed {
				p.modified.Add(1)
			}
			if err != nil {
				p.up.Add(n)
				upstream.Close()
				client.Close()
				return
			}
		}
		nn, err := copyStream(activityWriter{upstream,activity}, b.Reader)
		n += nn
		p.up.Add(n)
		if err!=nil {closeBoth()} else if c,ok:=upstream.(*net.TCPConn);ok{_=c.CloseWrite()}else{upstream.Close()}
	}()
	<-done
	<-done
	client.Close()
	upstream.Close()
}

type countBody struct {
	io.ReadCloser
	n *atomic.Int64
}

func (c *countBody) Read(b []byte) (int, error) {
	n, e := c.ReadCloser.Read(b)
	c.n.Add(int64(n))
	return n, e
}
func stripHop(h http.Header) {
	for _, s := range strings.Split(h.Get("Connection"), ",") {
		h.Del(strings.TrimSpace(s))
	}
	for _, s := range []string{"Connection", "Proxy-Connection", "Proxy-Authorization", "Proxy-Authenticate", "Keep-Alive", "TE", "Trailer", "Transfer-Encoding", "Upgrade"} {
		h.Del(s)
	}
}
func all(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, e := w.Write(b)
		if e != nil {
			return e
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}

// firstTLS forwards identical handshake bytes, optionally in two valid TLS records.
// Non-TLS traffic and unusual record types pass unchanged. No MITM or forged packets.
func firstTLS(r *bufio.Reader, w io.Writer, tech string) (int, bool, error) {
	h, e := r.Peek(5)
	if e != nil {
		// Preserve any buffered non-TLS data, including server-first protocols.
		return 0, false, nil
	}
	size := int(binary.BigEndian.Uint16(h[3:5]))
	if h[0] != 22 || h[1] != 3 || size < 8 || size > 16384 {
		return 0, false, nil
	}
	b := make([]byte, size+5)
	if _, e = io.ReadFull(r, b); e != nil {
		return 0, false, e
	}
	if b[5] != 1 || tech == "direct" {
		return len(b), false, all(w, b)
	}
	// Bound individual TLS record sizes on paths where large ClientHello
	// records repeatedly stall. Never rewrite a partial handshake.
	if tech == "small-records" && singleClientHello(b) {
		for payload := b[5:]; len(payload)>0; {
			n := min(512,len(payload))
			record := make([]byte,n+5)
			copy(record,b[:3])
			binary.BigEndian.PutUint16(record[3:5],uint16(n))
			copy(record[5:],payload[:n])
			if err:=all(w,record);err!=nil {return len(b),false,err}
			payload=payload[n:]
		}
		return len(b),size>512,nil
	}
	cut := size / 2
	// Modern ClientHello can carry large key shares after the SNI extension.
	// Split inside the actual hostname when it is present rather than assuming
	// the midpoint lies in it. Record payload bytes and their order are unchanged.
	if name,offset:=serverNameOffset(b);len(name)>1 {
		candidate:=offset-5+len(name)/2
		if candidate>0 && candidate<size {cut=candidate}
	}
	if tech == "split" {
		if e = all(w, b[:5+cut]); e == nil {
			// A brief pause gives separate writes a chance to leave the socket separately.
			time.Sleep(12 * time.Millisecond)
			e = all(w, b[5+cut:])
		}
		return len(b), e == nil, e
	}
	first := append([]byte(nil), b[:5]...)
	binary.BigEndian.PutUint16(first[3:], uint16(cut))
	first = append(first, b[5:5+cut]...)
	second := append([]byte(nil), b[:5]...)
	binary.BigEndian.PutUint16(second[3:], uint16(size-cut))
	second = append(second, b[5+cut:]...)
	if tech == "records+split" {
		for _, record := range [][]byte{first, second} {
			cut := 5 + (len(record)-5)/2
			if e = all(w, record[:cut]); e != nil {
				break
			}
			time.Sleep(12 * time.Millisecond)
			if e = all(w, record[cut:]); e != nil {
				break
			}
		}
	} else if e = all(w, first); e == nil {
		e = all(w, second)
	}
	return len(b), e == nil, e
}
