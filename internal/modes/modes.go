// Package modes owns the independent proxy lifecycles and profile.
package modes

import (
	"encoding/json"
	"fmt"
	"github.com/isamo09/tg-tunnel/internal/core"
	"github.com/isamo09/tg-tunnel/internal/general"
	"os"
	"path/filepath"
	"sync"
 "strings"
)

// Ports are loopback listener preferences; zero requests an automatic port.
type Ports struct {
	TG      int `json:"tg"`
	General int `json:"general"`
	App     int `json:"app"`
	Panel   int `json:"panel"`
}

func (p Ports) Validate() error {
	seen := map[int]bool{}
	for _, port := range []int{p.TG, p.General, p.App, p.Panel} {
		if port < 0 || port > 65535 {
			return fmt.Errorf("port must be 0–65535")
		}
		if port != 0 && seen[port] {
			return fmt.Errorf("ports must be distinct")
		}
		if port != 0 {
			seen[port] = true
		}
	}
	return nil
}

type Config struct {
	KeepGeneral    *bool         `json:"keepGeneral,omitempty"`
	Ports          *Ports        `json:"ports,omitempty"`
	KeepTelegram   *bool         `json:"keepTelegram,omitempty"`
	GeneralWanted  bool          `json:"generalWanted,omitempty"`
	TelegramWanted *bool         `json:"telegramWanted,omitempty"`
	PresetRevision int           `json:"presetRevision"`
	Mode           string        `json:"mode"`
	General        general.Rules `json:"general"`
	TGRoute        string        `json:"tgRoute,omitempty"`
	TGFallback     *bool         `json:"tgFallback,omitempty"`
}
type Status struct {
	KeepGeneral   bool  `json:"keepGeneral"`
	GeneralWanted bool  `json:"generalWanted"`
	Ports         Ports `json:"ports"`
	core.Stats
	Mode           string        `json:"mode"`
	Telegram       core.Stats    `json:"telegram"`
	KeepTelegram   bool          `json:"keepTelegram"`
	TelegramWanted bool          `json:"telegramWanted"`
	General        general.Stats `json:"general"`
}
type Manager struct {
	mu           sync.Mutex
	TG           *core.Proxy
	General      *general.Proxy
	cfg          Config
	path         string
	generalStart func() error
	generalStop  func()
}

func New(p *core.Proxy, path, initial string) (*Manager, error) {
	c := Config{General: general.Defaults(), PresetRevision: 2}
	migrate := false
	if path != "" {
		if b, e := os.ReadFile(path); e == nil {
			c.PresetRevision = 0
			if e = json.Unmarshal(b, &c); e != nil {
				return nil, e
			}
		} else if !os.IsNotExist(e) {
			return nil, e
		}
	}
	if c.PresetRevision < 1 {
		for _, name := range []string{"Wikipedia", "GitHub"} {
			found := false
			for _, old := range c.General.Groups {
				if old == name {
					found = true
				}
			}
			if !found {
				c.General.Groups = append(c.General.Groups, name)
			}
		}
		c.PresetRevision = 1
		migrate = true
	}
	if c.PresetRevision < 2 {
		found := false
		for _, old := range c.General.Groups {
			if old == "Speedtest" { found = true }
		}
		if !found { c.General.Groups = append(c.General.Groups, "Speedtest") }
		c.PresetRevision = 2
		migrate = true
	}
	if c.KeepGeneral == nil {
		v := true
		c.KeepGeneral = &v
		migrate = true
	}
	if c.KeepTelegram == nil {
		v := true
		c.KeepTelegram = &v
		migrate = true
	}
	if c.TelegramWanted == nil {
		// Old profiles do not record manual stops; only previously selected TG is restored.
		v := c.Mode == "telegram"
		c.TelegramWanted = &v
		migrate = true
	}
	if initial != "" {
		c.Mode = initial
	}
	if c.Mode != "" && c.Mode != "telegram" && c.Mode != "general" {
		return nil, fmt.Errorf("invalid mode")
	}
	if c.TGFallback != nil {
		p.SetTCPFallback(*c.TGFallback)
	}
	if c.TGRoute != "" {
		if e := p.SetRouteMode(c.TGRoute); e != nil {
			return nil, e
		}
	}
	g, e := general.New(8899, c.General)
	if e != nil {
		return nil, e
	}
	if c.Ports != nil {
		if e := c.Ports.Validate(); e != nil {
			return nil, e
		}
		if e := p.SetPreferredPort(c.Ports.TG); e != nil {
			return nil, e
		}
		if e := g.SetPreferredPorts(c.Ports.General, c.Ports.App); e != nil {
			return nil, e
		}
	}
 if err:=g.LoadXray(path);err!=nil{return nil,err}
 c.General,e=g.MergeXrayRules(c.General)
 if e!=nil{return nil,e}
 if e=g.SetRules(c.General);e!=nil{return nil,e}
	m := &Manager{TG: p, General: g, cfg: c, path: path}
	if migrate {
		if e := m.save(c); e != nil {
			return nil, e
		}
	}
	return m, nil
}
func (m *Manager) save(c Config) error {
	if m.path == "" {
		return nil
	}
	if e := os.MkdirAll(filepath.Dir(m.path), 0700); e != nil {
		return e
	}
	b, e := json.MarshalIndent(c, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(m.path), ".profile-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), m.path)
}
func Profile(name string) string {
	d, e := os.UserConfigDir()
	if e != nil {
		return ""
	}
	return filepath.Join(d, "tg-tunnel", name+"-modes.json")
}
func (m *Manager) statusLocked() Status {
	s := Status{KeepGeneral: *m.cfg.KeepGeneral, GeneralWanted: m.cfg.GeneralWanted, Ports: m.portsLocked(0), Stats: m.TG.Status(), Telegram: m.TG.Status(), Mode: m.cfg.Mode, General: m.General.Status(), KeepTelegram: *m.cfg.KeepTelegram, TelegramWanted: *m.cfg.TelegramWanted}
	if s.Mode == "general" {
		g := s.General
		s.Stats = core.Stats{Running: g.Running, Port: g.Port, Active: g.Active, Total: g.Total, Up: g.Up, Down: g.Down, Errors: g.Errors}
	} else if s.Mode == "" {
		s.Stats = core.Stats{}
	}
	return s
}
// ErrorJournal exports only the selected profile. Bound clipboard size for
// Android Binder, prioritizing the most recent entries.
func (m *Manager) ErrorJournal(profile string) string {
 var label,log string
 switch profile {
 case "general":label="VPN";log=m.General.ErrorJournal()
 case "telegram":label="MTProto";log=m.TG.ErrorJournal()
 default:return ""
 }
 const limit=128*1024
 if len(log)>limit {
  log=log[len(log)-limit:]
  if i:=strings.IndexByte(log,'\n');i>=0{log=log[i+1:]}
  log="Earlier entries omitted from clipboard export.\n"+log
 }
 return label+":\n"+log
}
func (m *Manager) Status() Status     { m.mu.Lock(); defer m.mu.Unlock(); return m.statusLocked() }
func (m *Manager) Start() error       { m.mu.Lock(); defer m.mu.Unlock(); return m.startLocked() }
func (m *Manager) startLocked() error { return m.startModeLocked(m.cfg.Mode) }

// StartMode controls an individual proxy without changing the displayed profile.
// ConfigureGeneralBackend installs a platform-specific transport while stopped.
// persist runs under the manager lock to serialize changes with Start/Stop.
func (m *Manager) ConfigureGeneralBackend(start func() error, stop func(), persist func() error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.General.Status().Running {
		return fmt.Errorf("stop the general mode first")
	}
	if persist != nil {
		if e := persist(); e != nil {
			return e
		}
	}
	m.generalStart = start
	m.generalStop = stop
	return nil
}
func (m *Manager) stopGeneralLocked() {
	if m.generalStop != nil {
		m.generalStop()
	}
	m.General.Stop()
}
func (m *Manager) StartMode(mode string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startModeLocked(mode)
}
func (m *Manager) startModeLocked(mode string) error {
	switch mode {
	case "telegram":
		if e := m.TG.Start(); e != nil {
			return e
		}
		c := m.cfg
		v := true
		c.TelegramWanted = &v
		if e := m.save(c); e != nil {
			m.TG.Stop()
			return e
		}
		m.cfg = c
		return nil
	case "general":
		if m.General.Status().Running {
			return nil
		}
		if e := m.General.Start(); e != nil {
			return e
		}
		if m.generalStart != nil {
			if e := m.generalStart(); e != nil {
				m.stopGeneralLocked()
				return e
			}
		}
		c := m.cfg
		c.GeneralWanted = true
		if e := m.save(c); e != nil {
			m.stopGeneralLocked()
			return e
		}
		m.cfg = c
		return nil
	default:
		return fmt.Errorf("select a proxy mode first")
	}
}
func (m *Manager) Stop() { m.mu.Lock(); defer m.mu.Unlock(); m.stopGeneralLocked(); m.TG.Stop() }
// StopAll is an explicit user exit: close both services even if persisting
// the disabled auto-restore flags fails. Ordinary process shutdown preserves them.
func (m *Manager) StopAll() error {
 m.mu.Lock()
 defer m.mu.Unlock()
 c := m.cfg
 v := false
 c.TelegramWanted = &v
 c.GeneralWanted = false
 err := m.save(c)
 m.cfg = c
 m.stopGeneralLocked()
 m.TG.Stop()
 return err
}
func (m *Manager) Select(mode string) error {
	if mode != "telegram" && mode != "general" {
		return fmt.Errorf("invalid mode")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.Mode == mode {
		return nil
	}
	next := m.cfg
	next.Mode = mode
	if mode != "general" && !*next.KeepGeneral {
		next.GeneralWanted = false
	}
	if e := m.save(next); e != nil {
		return e
	}
	if !*next.KeepTelegram && mode != "telegram" {
		m.TG.Stop()
	}
	if mode != "general" && !*next.KeepGeneral {
		m.stopGeneralLocked()
	}
	m.cfg = next
	return nil
}

// StopSelected is a manual stop. Shutdown must use Stop, which preserves intent.
func (m *Manager) StopSelected() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stopModeLocked(m.cfg.Mode)
}
func (m *Manager) StopMode(mode string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stopModeLocked(mode)
}
func (m *Manager) stopModeLocked(mode string) error {
	if mode == "general" {
		c := m.cfg
		c.GeneralWanted = false
		err := m.save(c)
		m.cfg = c
		m.stopGeneralLocked()
		return err
	}
	if mode != "telegram" {
		return fmt.Errorf("invalid mode")
	}
	c := m.cfg
	v := false
	c.TelegramWanted = &v
	if e := m.save(c); e != nil {
		return e
	}
	m.cfg = c
	m.TG.Stop()
	return nil
}
func (m *Manager) RestoreTelegram() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if *m.cfg.KeepTelegram && *m.cfg.TelegramWanted {
		return m.TG.Start()
	}
	return nil
}

// RestoreGeneralAfterCrash is only called by the Windows watchdog recovery path.
func (m *Manager) RestoreGeneralAfterCrash() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.Mode == "general" && m.cfg.GeneralWanted {
		return m.startModeLocked("general")
	}
	return nil
}
func (m *Manager) RestoreGeneral() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if *m.cfg.KeepGeneral && m.cfg.GeneralWanted {
		return m.startModeLocked("general")
	}
	return nil
}
func (m *Manager) SetKeepGeneral(enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.cfg
	c.KeepGeneral = &enabled
	if !enabled && c.Mode != "general" {
		c.GeneralWanted = false
	}
	if e := m.save(c); e != nil {
		return e
	}
	m.cfg = c
	if !enabled && c.Mode != "general" {
		m.stopGeneralLocked()
	}
	return nil
}
func (m *Manager) portsLocked(panel int) Ports {
	if m.cfg.Ports != nil {
		return *m.cfg.Ports
	}
	return Ports{TG: m.TG.Status().Port, General: 8899, App: 8900, Panel: panel}
}
func (m *Manager) Ports(panel int) Ports {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.portsLocked(panel)
}
func (m *Manager) SetPorts(p Ports) error {
	if e := p.Validate(); e != nil {
		return e
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.cfg
	c.Ports = &p
	if e := m.save(c); e != nil {
		return e
	}
	m.cfg = c
	return nil
}
func (m *Manager) SetKeepTelegram(enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.cfg
	c.KeepTelegram = &enabled
	if e := m.save(c); e != nil {
		return e
	}
	m.cfg = c
	if !enabled && c.Mode != "telegram" {
		m.TG.Stop()
	}
	return nil
}
func (m *Manager) SetRules(r general.Rules) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, e := m.General.MergeXrayRules(r)
	if e != nil {
		return e
	}
	c := m.cfg
	c.General = r
	if e = m.save(c); e != nil {
		return e
	}
	if e = m.General.SetRules(r); e != nil {
		return e
	}
	m.cfg = c
	return nil
}

// SetGeneralRoute updates only the technique, preserving all domain rules.
func (m *Manager) SetGeneralRoute(route string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.Mode != "general" {
		return fmt.Errorf("general mode required")
	}
	c := m.cfg
	c.General.Technique = route
	r, e := general.Normalize(c.General)
	if e != nil {
		return e
	}
	c.General = r
	if e = m.save(c); e != nil {
		return e
	}
	if e = m.General.SetRules(r); e != nil {
		return e
	}
	m.cfg = c
	return nil
}

// Save Telegram preferences independently from general-mode rules.
func (m *Manager) SetTGRoute(route string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.Mode != "telegram" {
		return fmt.Errorf("Telegram mode required")
	}
	old := m.TG.Status()
	if e := m.TG.SetRouteMode(route); e != nil {
		return e
	}
	return m.saveTG(old)
}
func (m *Manager) SetTGFallback(enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.Mode != "telegram" {
		return fmt.Errorf("Telegram mode required")
	}
	old := m.TG.Status()
	m.TG.SetTCPFallback(enabled)
	return m.saveTG(old)
}
func (m *Manager) saveTG(old core.Stats) error {
	s := m.TG.Status()
	c := m.cfg
	c.TGRoute = s.RouteMode
	v := s.Fallback
	c.TGFallback = &v
	if e := m.save(c); e != nil {
		m.TG.SetTCPFallback(old.Fallback)
		_ = m.TG.SetRouteMode(old.RouteMode)
		return e
	}
	m.cfg = c
	return nil
}
