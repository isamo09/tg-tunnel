package general

import (
	"context"

	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/isamo09/tg-tunnel/internal/netpath"
	xr "github.com/xtls/xray-core/core"
	"golang.org/x/net/dns/dnsmessage"
)

var aiGroups = []Group{
	{"ChatGPT", []string{"chatgpt.com", "openai.com", "oaistatic.com", "oaiusercontent.com"}, []string{"com.openai.chatgpt"}},
	{"Claude", []string{"claude.ai", "claude.com", "anthropic.com", "claudeusercontent.com"}, []string{"com.anthropic.claude"}},
	{"Grok", []string{"grok.com", "x.ai"}, []string{"ai.x.grok"}},
	{"Gemini", []string{"gemini.google.com", "aistudio.google.com", "generativelanguage.googleapis.com"}, []string{"com.google.android.apps.bard"}},
	{"Perplexity", []string{"perplexity.ai"}, []string{"ai.perplexity.app.android"}},
	{"DeepSeek", []string{"deepseek.com"}, []string{"com.deepseek.chat"}},
}

type xSettings struct {
	Pending        []string
	Keys           []string
	Index          int
	Subscription   string
	Sources        []string
	Paused, Manual bool
	Groups         []string
}
type XRequest struct {
	Action, Value string
	Index         int
	Manual        bool
}
type XView struct {
	Pending                      []string
	Warning                      string
	Names, Details, Sources      []string
	Index                        int
	Subscription, Paused, Manual bool
	Feeds                        []bool
}
type xRouter struct {
	traffic    *xTraffic
	update, mu sync.Mutex
	cfg        xSettings
	file       string
	engine     *xr.Instance
	generation uint64
	lastSwitch time.Time
}

func (p *Proxy) LoadXray(path string) error {
	x := &p.xray
	if p.rules.XrayGroups == nil {
		x.cfg.Groups = nil
		for _, g := range aiGroups {
			x.cfg.Groups = append(x.cfg.Groups, g.Name)
		}
	}
	if path == "" {
		return nil
	}
	x.file = path + ".xray"
	data, e := os.ReadFile(x.file)
	if os.IsNotExist(e) {
		return nil
	}
	var cfg xSettings
	if e != nil || json.Unmarshal(data, &cfg) != nil || cfg.Index < 0 || cfg.Index >= max(1, len(cfg.Keys)) {
		return errors.New("Ошибка чтения настроек Xray")
	}
	for _, key := range cfg.Keys {
		if _, _, err := xConfig(key); err != nil {
			return invalidKey
		}
	}
	if !cfg.migrate() {
		return errors.New("Ошибка списка профилей Xray")
	}
	// An explicit rule list (including an empty list) supersedes legacy profile routes.
	if p.rules.XrayGroups != nil {
		cfg.Groups = p.rules.XrayGroups
	}
	x.cfg = cfg
	return nil
}
func (x *xRouter) close() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.generation++
	x.traffic = nil
	if x.engine != nil {
		x.engine.Close()
		x.engine = nil
	}
}
func (x *xRouter) save(c xSettings) error {
	if x.file == "" {
		return nil
	}
	dir := filepath.Dir(x.file)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".xray-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(c)
	err := f.Close()
	if e != nil {
		return e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), x.file)
}
func fetchKeys(ctx context.Context, link string) ([]string, error) {
	return fetchWithTransport(ctx, link, &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: netpath.Dialer().DialContext, DisableKeepAlives: true})
}
func fetchWithTransport(ctx context.Context, link string, tr http.RoundTripper) ([]string, error) {
	bad := errors.New("Не удалось загрузить HTTPS-подписку")
	u, e := url.Parse(link)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil, bad
	}
	req, e := http.NewRequestWithContext(ctx, "GET", link, nil)
	if e != nil {
		return nil, bad
	}
	req.Header.Set("User-Agent", "lanNet/1.2 (Xray)")
	req.Header.Set("Accept", "text/plain, application/json, */*")
	client := http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 4 {
			return bad
		}
		return nil
	}}
	res, e := client.Do(req)
	if e != nil {
		return nil, bad
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("Сервер подписки вернул HTTP %d", res.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, 4194305))
	if e != nil {
		return nil, bad
	}
	if len(data) > 4194304 {
		return nil, errors.New("Подписка больше 4 МБ")
	}
	return parseFeed(string(data))
}
func (p *Proxy) ConfigureXray(ctx context.Context, r XRequest) (XView, error) {
	x := &p.xray
	x.update.Lock()
	defer x.update.Unlock()
	x.mu.Lock()
	cfg := x.cfg
	x.mu.Unlock()
	v := XView{}

	if !cfg.migrate() {
		return v, invalidKey
	}
	if r.Action == "import" {
		r.Value = subscriptionURL(r.Value)
		if strings.HasPrefix(strings.ToLower(r.Value), "https://") {
			r.Action = "subscribe"
		} else {
			r.Action = "key"
		}
	}
	switch r.Action {
	case "get":
	case "clear":
		cfg.Paused = true
	case "auto":
		cfg.Manual = r.Manual
	case "key":
		keys, e := parseFeed(r.Value)
		if e != nil {
			return v, e
		}
		for _, key := range keys {
			if e := cfg.install("", []string{key}); e != nil {
				return v, e
			}
		}
	case "forget":
		if r.Index < 0 || r.Index >= len(cfg.Pending) {
			return v, invalidKey
		}
		cfg.Pending = slices.Delete(slices.Clone(cfg.Pending), r.Index, r.Index+1)
	case "subscribe", "refresh", "retry":
		if r.Action == "retry" {
			if r.Index < 0 || r.Index >= len(cfg.Pending) {
				return v, invalidKey
			}
			r.Value = cfg.Pending[r.Index]
		}
		link := subscriptionURL(r.Value)
		if r.Action == "refresh" {
			if r.Index < 0 || r.Index >= len(cfg.Keys) || cfg.Sources[r.Index] == "" {
				return v, invalidKey
			}
			link = cfg.Sources[r.Index]
		}
		u, err := url.Parse(link)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(link) > 8192 {
			return v, errors.New("Проверьте HTTPS-ссылку на подписку")
		}
		keys, e := fetchKeys(ctx, link)
		if e != nil {
			if slices.Contains(cfg.Sources, link) {
				return v, e
			}
			if !slices.Contains(cfg.Pending, link) {
				if len(cfg.Pending) >= 32 {
					return v, errors.New("Удалите неиспользуемые ссылки")
				}
				cfg.Pending = append(slices.Clone(cfg.Pending), link)
			}
			v.Warning = "Ссылка сохранена. " + e.Error()
			r.Action = "pending"
			break
		}
		if i := slices.Index(cfg.Pending, link); i >= 0 {
			cfg.Pending = slices.Delete(slices.Clone(cfg.Pending), i, i+1)
		}
		if e = cfg.install(link, keys); e != nil {
			return v, e
		}
	case "remove":
		if r.Index < 0 || r.Index >= len(cfg.Keys) {
			return v, invalidKey
		}
		cfg.remove(r.Index)
	case "apply":
		if r.Index < 0 || r.Index >= len(cfg.Keys) {
			return v, invalidKey
		}
		cfg.Index = r.Index
		cfg.Paused = false
	default:
		return v, errors.New("Неизвестная команда")
	}
	if r.Action != "get" {
		if e := x.save(cfg); e != nil {
			return v, errors.New("Не удалось сохранить Xray")
		}
		x.mu.Lock()
		var old *xr.Instance
		if r.Action != "auto" && r.Action != "pending" && r.Action != "forget" {
			old = x.engine
			x.engine = nil
			x.generation++
			x.traffic = nil
			x.lastSwitch = time.Time{}
		}
		x.cfg = cfg
		x.mu.Unlock()
		if old != nil {
			old.Close()
		}
	}
	for i, key := range cfg.Keys {
		v.Sources = append(v.Sources, sourceName(cfg.Sources[i]))
		v.Feeds = append(v.Feeds, cfg.Sources[i] != "")
		name, detail := describe(key)
		v.Names = append(v.Names, name)
		v.Details = append(v.Details, detail)
	}
	for _, link := range cfg.Pending {
		v.Pending = append(v.Pending, sourceName(link))
	}
	v.Index = cfg.Index
	v.Paused = cfg.Paused
	v.Manual = cfg.Manual
	v.Subscription = len(cfg.Keys) > 0 && cfg.Sources[cfg.Index] != ""
	return v, nil
}

// Migrate the old separate Xray selection once. An explicit empty list stays empty.
func (p *Proxy) MergeXrayRules(r Rules) (Rules, error) {
	if r.XrayGroups == nil {
		p.xray.mu.Lock()
		r.XrayGroups = append([]string{}, p.xray.cfg.Groups...)
		p.xray.mu.Unlock()
	}
	return Normalize(r)
}

func (x *xRouter) configured() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return !x.cfg.Paused && len(x.cfg.Keys) > 0
}
func (x *xRouter) enabled() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return !x.cfg.Paused && len(x.cfg.Keys) > 0 && len(x.cfg.Groups) > 0
}
func (x *xRouter) matches(host string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.cfg.Paused || len(x.cfg.Keys) == 0 {
		return false
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, g := range Presets {
		if !contains(x.cfg.Groups, g.Name) {
			continue
		}
		for _, domain := range g.Domains {
			if match(host, domain) {
				return true
			}
		}
	}
	return false
}

type xEntry struct {
	name  string
	until time.Time
}
type xCache struct {
	mu    sync.Mutex
	names map[string]xEntry
}

func (c *xCache) remember(reply []byte, x *xRouter) {
	if !x.enabled() {
		return
	}
	var msg dnsmessage.Message
	if msg.Unpack(reply) != nil || len(msg.Questions) != 1 {
		return
	}
	name := strings.TrimSuffix(msg.Questions[0].Name.String(), ".")
	if !x.matches(name) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.names == nil {
		c.names = map[string]xEntry{}
	}
	for _, a := range msg.Answers {
		var ip net.IP
		switch v := a.Body.(type) {
		case *dnsmessage.AResource:
			ip = v.A[:]
		case *dnsmessage.AAAAResource:
			ip = v.AAAA[:]
		default:
			continue
		}
		if len(c.names) >= 4096 {
			for k := range c.names {
				delete(c.names, k)
				break
			}
		}
		c.names[ip.String()] = xEntry{name, time.Now().Add(time.Duration(min(a.Header.TTL, 300)) * time.Second)}
	}
}
func (c *xCache) lookup(ip string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.names[ip]; time.Now().Before(e.until) {
		return e.name
	}
	return ""
}

// XrayConfigured reports profile selection, not server reachability.
func (p *Proxy) XrayConfigured() bool { return p.xray.configured() }
