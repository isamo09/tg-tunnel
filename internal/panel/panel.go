package panel

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/isamo09/tg-tunnel/internal/core"
	"github.com/isamo09/tg-tunnel/internal/general"
	"github.com/isamo09/tg-tunnel/internal/loopback"
	"github.com/isamo09/tg-tunnel/internal/modes"
	"github.com/isamo09/tg-tunnel/internal/version"
)

//go:embed web/*
var assets embed.FS

// IconSVG returns the canonical application icon for native desktop windows.
func IconSVG() []byte { b, _ := assets.ReadFile("web/icon.svg"); return b }

type Panel struct {
	server *http.Server
	URL    string
}

// DesktopControls are available only in the authenticated embedded desktop panel.
type DesktopState struct {
 StartupTray bool `json:"startupTray"`
 StartupDock bool `json:"startupDock"`
 Autostart bool `json:"autostart"`
	Channel    string `json:"channel"`
	VPNEnabled bool   `json:"vpnEnabled"`
	VPNActive  bool   `json:"vpnActive"`
	VPNError   string `json:"vpnError,omitempty"`
	VPNPackets string `json:"vpnPackets"`
	Debug      bool   `json:"debug"`
	WebResize  bool   `json:"webResize"`
	Auto       bool   `json:"auto"`
	CanHide    bool   `json:"canHide"`
	Busy       bool   `json:"busy"`
	Message    string `json:"message"`
}
type DesktopControls struct {
 Autostart func(bool,bool) error
	State           func() DesktopState
	SystemVPN       func(bool) error
	Debug           func(bool) error
	Resize          func(int, int) error
	Preferences     func(string, bool) error
	Install         func(string) error
	Open            func(string) error
	NetworkSettings func() error
	Hide            func()
	Exit            func()
}

func New(p *core.Proxy, port int) (*Panel, error) { return NewDesktop(p, port, nil) }
func NewDesktop(p *core.Proxy, port int, desktop *DesktopControls) (*Panel, error) {
	m, e := modes.New(p, "", "telegram")
	if e != nil {
		return nil, e
	}
	return NewModes(m, port, desktop)
}
func NewModes(m *modes.Manager, port int, desktop *DesktopControls) (*Panel, error) {
	p := m.TG
	port = m.Ports(port).Panel
	if port < 0 || port > 65535 {
		return nil, fmt.Errorf("invalid panel port")
	}
	var b [24]byte
	if _, e := rand.Read(b[:]); e != nil {
		return nil, e
	}
	prefix := "/" + hex.EncodeToString(b[:]) + "/"
	ln, e := loopback.Listen(port)
	if e != nil {
		return nil, e
	}
	host := ln.Addr().String()
	origin := "http://" + host
	sub, _ := fs.Sub(assets, "web")
	files := http.FileServer(http.FS(sub))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if r.Host != host || !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != origin {
			http.Error(w, "Forbidden", 403)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "Forbidden", 403)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, prefix)
 if path=="api/xray"{
 if r.Method!="POST"||r.Header.Get("X-Tunnel-Control")!="1"{http.Error(w,"Forbidden",403);return}
 var req general.XRequest
 if json.NewDecoder(http.MaxBytesReader(w,r.Body,262144)).Decode(&req)!=nil{http.Error(w,"Invalid input",400);return}
 v,err:=m.General.ConfigureXray(r.Context(),req);if err!=nil{http.Error(w,err.Error(),400);return}
 w.Header().Set("Content-Type","application/json");json.NewEncoder(w).Encode(v);return
 }
 if path=="api/error-journal" {
 if r.Method!="POST" || r.Header.Get("X-Tunnel-Control")!="1" {http.Error(w,"Forbidden",403);return}
 if desktop!=nil && !desktop.State().Debug {http.Error(w,"Debug disabled",403);return}
 profile:=r.URL.Query().Get("profile")
 if profile!="telegram"&&profile!="general"{http.Error(w,"Invalid profile",400);return}
 w.Header().Set("Content-Type","application/json");json.NewEncoder(w).Encode(map[string]string{"journal":m.ErrorJournal(profile)});return
 }
		if path == "api/desktop" {
			if desktop == nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if r.Method == "GET" {
				json.NewEncoder(w).Encode(desktop.State())
				return
			}
			if r.Method != "POST" {
				w.WriteHeader(405)
				return
			}
			if r.Header.Get("X-Tunnel-Control") != "1" {
				w.WriteHeader(403)
				return
			}
			q := r.URL.Query()
			channel, e := version.NormalizeChannel(q.Get("channel"))
			if e != nil {
				http.Error(w, e.Error(), 400)
				return
			}
			switch q.Get("action") {
			case "system-vpn":
				enabled, err := strconv.ParseBool(q.Get("enabled"))
				if err != nil {
					e = err
				} else if desktop.SystemVPN == nil {
					e = fmt.Errorf("VPN not available")
				} else {
					e = desktop.SystemVPN(enabled)
				}
			case "autostart":
    enabled,err:=strconv.ParseBool(q.Get("enabled"))
    if err!=nil{e=err}else if desktop.Autostart==nil{e=fmt.Errorf("autostart unavailable")}else{e=desktop.Autostart(enabled,enabled && q.Get("tray")=="true")}
   case "preferences":
				auto, err := strconv.ParseBool(q.Get("auto"))
				if err != nil {
					e = err
				} else {
					e = desktop.Preferences(channel, auto)
				}
			case "debug":
				enabled, err := strconv.ParseBool(q.Get("enabled"))
				if err != nil {
					e = err
				} else if desktop.Debug != nil {
					e = desktop.Debug(enabled)
				}
			case "resize":
				width, err := strconv.Atoi(q.Get("width"))
				height, err2 := strconv.Atoi(q.Get("height"))
				if err != nil || err2 != nil {
					e = fmt.Errorf("invalid size")
				} else if desktop.Resize != nil && desktop.State().WebResize {
					e = desktop.Resize(width, height)
				}
			case "install":
				e = desktop.Install(channel)
			case "telegram":
				if link := p.Status().Link; link != "" {
					e = desktop.Open(link)
				} else {
					e = fmt.Errorf("proxy is stopped")
				}
			case "network-settings":
				if desktop.NetworkSettings == nil {
					e = fmt.Errorf("open network settings manually")
				} else {
					e = desktop.NetworkSettings()
				}
			case "release":
				var result version.Result
				result, e = version.CheckChannel(r.Context(), channel)
				if e == nil {
					e = desktop.Open(result.URL)
				}
			case "hide":
				if desktop.Hide != nil {
					desktop.Hide()
				} else {
					e = fmt.Errorf("hide not available")
				}
			case "exit":
				if desktop.Exit != nil {
					defer desktop.Exit()
				}
			default:
				e = fmt.Errorf("unknown action")
			}
			if e != nil {
				http.Error(w, e.Error(), 409)
				return
			}
			json.NewEncoder(w).Encode(desktop.State())
			return
		}
		if path == "api/version" || path == "api/update" {
			w.Header().Set("Content-Type", "application/json")
			if path == "api/version" && r.Method == "GET" {
				channel := version.DefaultChannel()
				if desktop != nil {
					channel = desktop.State().Channel
				}
				json.NewEncoder(w).Encode(struct {
					version.Result
					Desktop bool `json:"desktop"`
				}{version.Result{Current: version.Current, URL: version.ReleasesURL, Channel: channel}, desktop != nil})
				return
			}
			if path != "api/update" || r.Method != "POST" {
				w.WriteHeader(405)
				return
			}
			if r.Header.Get("X-Tunnel-Control") != "1" {
				w.WriteHeader(403)
				return
			}
			check := version.CheckChannel
			if r.URL.Query().Get("fresh") == "1" {
				check = version.CheckChannelFresh
			}
			result, e := check(r.Context(), r.URL.Query().Get("channel"))
			if e != nil {
				http.Error(w, e.Error(), 502)
				return
			}
			json.NewEncoder(w).Encode(result)
			return
		}
		if path == "api/mode" || path == "api/general" || path == "api/keep-telegram" || path == "api/keep-general" || path == "api/ports" {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == "GET" && path == "api/general" {
				json.NewEncoder(w).Encode(struct {
					Presets []general.Group `json:"presets"`
					Status  modes.Status    `json:"status"`
				}{general.Presets, m.Status()})
				return
			}
			if r.Method != "POST" {
				w.WriteHeader(405)
				return
			}
			if r.Header.Get("X-Tunnel-Control") != "1" {
				w.WriteHeader(403)
				return
			}
			var e error
			if path == "api/mode" {
				e = m.Select(r.URL.Query().Get("mode"))
			} else if path == "api/ports" {
				if desktop != nil && !desktop.State().Debug {
					http.Error(w, "Debug required", 403)
					return
				}
				var ports modes.Ports
				dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
				dec.DisallowUnknownFields()
				if e = dec.Decode(&ports); e == nil {
					e = m.SetPorts(ports)
				}
			} else if path == "api/keep-telegram" || path == "api/keep-general" {
				enabled, err := strconv.ParseBool(r.URL.Query().Get("enabled"))
				e = err
				if e == nil {
					if path == "api/keep-general" {
						e = m.SetKeepGeneral(enabled)
					} else {
						e = m.SetKeepTelegram(enabled)
					}
				}
			} else {
				var rules general.Rules
				dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
				dec.DisallowUnknownFields()
				if e = dec.Decode(&rules); e == nil {
					e = m.SetRules(rules)
				}
			}
			if e != nil {
				http.Error(w, e.Error(), 400)
				return
			}
			json.NewEncoder(w).Encode(m.Status())
			return
		}
		if path == "api/strategy" {
			if r.Method != "POST" {
				w.WriteHeader(405)
				return
			}
			if r.Header.Get("X-Tunnel-Control") != "1" {
				w.WriteHeader(403)
				return
			}
			mode := m.Status().Mode
			if requested := r.URL.Query().Get("profile"); requested != "" && requested != mode {
				http.Error(w, "Mode changed; reopen route menu", 409)
				return
			}
			if mode == "general" {
				switch r.URL.Query().Get("action") {
				case "select":
					if e := m.SetGeneralRoute(r.URL.Query().Get("mode")); e != nil {
						http.Error(w, e.Error(), 400)
						return
					}
				case "reset":
					m.General.ResetRoutes()
				default:
					http.Error(w, "Unsupported general route action", 400)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(m.Status())
				return
			}
			if mode != "telegram" {
				http.Error(w, "Select mode first", 409)
				return
			}
			switch r.URL.Query().Get("action") {
			case "reset":
				p.ResetStrategies()
			case "select":
				if e := m.SetTGRoute(r.URL.Query().Get("mode")); e != nil {
					http.Error(w, e.Error(), 400)
					return
				}
			case "reconnect":
				p.Reconnect()
			case "tcp":
				enabled, e := strconv.ParseBool(r.URL.Query().Get("enabled"))
				if e != nil {
					http.Error(w, "invalid flag", 400)
					return
				}
				if e = m.SetTGFallback(enabled); e != nil {
					http.Error(w, e.Error(), 400)
					return
				}
			default:
				http.Error(w, "invalid action", 400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(m.Status())
			return
		}
		if path == "api/status" || path == "api/start" || path == "api/stop" {
			if path == "api/status" {
				if r.Method != "GET" {
					w.WriteHeader(405)
					return
				}
			} else {
				if r.Method != "POST" {
					w.WriteHeader(405)
					return
				}
				if r.Header.Get("X-Tunnel-Control") != "1" {
					http.Error(w, "Forbidden", 403)
					return
				}
				if path == "api/start" {
					if e := m.Start(); e != nil {
						http.Error(w, e.Error(), 409)
						return
					}
				} else {
					if e := m.StopSelected(); e != nil {
						http.Error(w, e.Error(), 409)
						return
					}
				}
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(m.Status())
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(405)
			return
		}
		if path != "" && path != "style.css" && path != "app.js" && path != "icon.svg" {
			http.NotFound(w, r)
			return
		}
		http.StripPrefix(strings.TrimSuffix(prefix, "/"), files).ServeHTTP(w, r)
	})
	s := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	go s.Serve(ln)
	return &Panel{server: s, URL: origin + prefix}, nil
}
func (p *Panel) Close() error { return p.server.Close() }
