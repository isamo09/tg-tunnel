package modes

import (
	"github.com/isamo09/tg-tunnel/internal/core"
	"github.com/isamo09/tg-tunnel/internal/general"
	"os"
	"path/filepath"
	"testing"
)

func TestSwitchAndPersist(t *testing.T) {
	p, e := core.New(core.Config{})
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "modes.json")
	m, e := New(p, path, "")
	if e != nil {
		t.Fatal(e)
	}
	defer m.Stop()
	if e = m.SetKeepGeneral(false); e != nil {
		t.Fatal(e)
	}
	if m.Status().Mode != "" || m.Status().Running {
		t.Fatal("started before consent")
	}
	if e = m.Select("telegram"); e != nil {
		t.Fatal(e)
	}
	if m.Status().Running {
		t.Fatal("selection started proxy")
	}
	if e = m.Start(); e != nil {
		t.Fatal(e)
	}
	if e = m.SetTGRoute("IPv4"); e != nil {
		t.Fatal(e)
	}
	tg := m.Status().Link
	if tg == "" {
		t.Fatal("telegram not started")
	}
	if e = m.Select("general"); e != nil {
		t.Fatal(e)
	}
	if !p.Status().Running || m.Status().General.Running {
		t.Fatal("TG should remain running; general must not start")
	}
	if e = m.Start(); e != nil {
		t.Fatal(e)
	}
	r := general.Defaults()
	r.Custom = []string{"*.example.org"}
	if e = m.SetRules(r); e != nil {
		t.Fatal(e)
	}
	if e = m.Select("telegram"); e != nil {
		t.Fatal(e)
	}
	if !m.Status().Running || m.Status().General.Running {
		t.Fatal("TG background state lost or general still running")
	}
	if e = m.Start(); e != nil {
		t.Fatal(e)
	}
	if m.Status().Link != tg {
		t.Fatal("TG settings lost")
	}
	m.Stop()
	n, e := New(p, path, "")
	if e != nil {
		t.Fatal(e)
	}
	defer n.Stop()
	if n.Status().Mode != "telegram" || n.Status().RouteMode != "IPv4" || len(n.Status().General.Rules.Custom) != 1 {
		t.Fatal("profile not persisted")
	}
}

func TestPresetMigrationOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "modes.json")
	if e := os.WriteFile(path, []byte(`{"mode":"general","general":{"groups":["YouTube"],"custom":[],"technique":"direct"}}`), 0600); e != nil {
		t.Fatal(e)
	}
	p, e := core.New(core.Config{})
	if e != nil {
		t.Fatal(e)
	}
	m, e := New(p, path, "")
	if e != nil {
		t.Fatal(e)
	}
	r := m.Status().General.Rules
	if !r.Matches("github.com") || !r.Matches("en.wikipedia.org") || !r.Matches("www.speedtest.net") || r.Matches("discord.com") {
		t.Fatal("incorrect migration")
	}
	r.Groups = []string{"YouTube"}
	if e = m.SetRules(r); e != nil {
		t.Fatal(e)
	}
	m, e = New(p, path, "")
	if e != nil {
		t.Fatal(e)
	}
	if m.Status().General.Rules.Matches("github.com") || m.Status().General.Rules.Matches("speedtest.net") {
		t.Fatal("disabled group re-enabled")
	}
}

func TestTGRestoreAndManualStop(t *testing.T) {
	path := filepath.Join(t.TempDir(), "modes.json")
	newManager := func() *Manager {
		p, e := core.New(core.Config{})
		if e != nil {
			t.Fatal(e)
		}
		m, e := New(p, path, "")
		if e != nil {
			t.Fatal(e)
		}
		return m
	}
	m := newManager()
	if !m.Status().KeepTelegram {
		t.Fatal("not enabled by default")
	}
	if e := m.Select("telegram"); e != nil {
		t.Fatal(e)
	}
	if e := m.Start(); e != nil {
		t.Fatal(e)
	}
	if e := m.Select("general"); e != nil {
		t.Fatal(e)
	}
	if e := m.Start(); e != nil {
		t.Fatal(e)
	}
	if !m.Status().Telegram.Running || !m.Status().General.Running {
		t.Fatal("both should run")
	}
	if e := m.StopSelected(); e != nil {
		t.Fatal(e)
	}
	if !m.Status().Telegram.Running || m.Status().General.Running {
		t.Fatal("general stop affected Telegram")
	}
	m.Stop()
	m = newManager()
	if e := m.RestoreTelegram(); e != nil {
		t.Fatal(e)
	}
	if !m.Status().Telegram.Running || m.Status().Running {
		t.Fatal("restore did not preserve selected mode")
	}
	if e := m.Select("telegram"); e != nil {
		t.Fatal(e)
	}
	if e := m.StopSelected(); e != nil {
		t.Fatal(e)
	}
	m.Stop()
	m = newManager()
	defer m.Stop()
	if e := m.RestoreTelegram(); e != nil {
		t.Fatal(e)
	}
	if m.Status().Telegram.Running || m.Status().TelegramWanted {
		t.Fatal("manual stop forgotten")
	}
	if e := m.Start(); e != nil {
		t.Fatal(e)
	}
	if e := m.SetKeepTelegram(false); e != nil {
		t.Fatal(e)
	}
	if e := m.Select("general"); e != nil {
		t.Fatal(e)
	}
	if m.Status().Telegram.Running {
		t.Fatal("disabled preference ignored")
	}
}

func TestIndependentModeControls(t *testing.T) {
	p, e := core.New(core.Config{})
	if e != nil {
		t.Fatal(e)
	}
	m, e := New(p, filepath.Join(t.TempDir(), "modes.json"), "telegram")
	if e != nil {
		t.Fatal(e)
	}
	defer m.Stop()
	if e = m.StartMode("general"); e != nil {
		t.Fatal(e)
	}
	if s := m.Status(); s.Mode != "telegram" || s.Running || !s.General.Running {
		t.Fatal("general start changed selected profile", s)
	}
	if e = m.StartMode("telegram"); e != nil {
		t.Fatal(e)
	}
	if e = m.Select("general"); e != nil {
		t.Fatal(e)
	}
	if s := m.Status(); !s.Telegram.Running || !s.General.Running {
		t.Fatal("selection interrupted active target")
	}
	if e = m.StopMode("telegram"); e != nil {
		t.Fatal(e)
	}
	if s := m.Status(); s.Telegram.Running || !s.General.Running || s.TelegramWanted {
		t.Fatal("TG stop affected VPN")
	}
	if e = m.StopMode("general"); e != nil {
		t.Fatal(e)
	}
	if m.Status().Running {
		t.Fatal("general did not stop")
	}
}

func TestKeepGeneralAndPorts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	p, _ := core.New(core.Config{Port: 1443})
	m, e := New(p, path, "general")
	if e != nil {
		t.Fatal(e)
	}
	if !m.Status().KeepGeneral {
		t.Fatal("default keep general disabled")
	}
	if e = m.Start(); e != nil {
		t.Fatal(e)
	}
	if e = m.Select("telegram"); e != nil || !m.Status().General.Running {
		t.Fatal("general stopped on selection", e)
	}
	m.Stop()
	p, _ = core.New(core.Config{Port: 1443})
	m, e = New(p, path, "")
	if e != nil {
		t.Fatal(e)
	}
	if e = m.RestoreGeneral(); e != nil || !m.Status().General.Running {
		t.Fatal("general intent not restored", e)
	}
	if e = m.StopMode("general"); e != nil {
		t.Fatal(e)
	}
	if e = m.RestoreGeneral(); e != nil || m.Status().General.Running {
		t.Fatal("manual stop not respected", e)
	}
	if e = m.SetPorts(Ports{TG: 12345, General: 12345}); e == nil {
		t.Fatal("duplicate port allowed")
	}
	if e = m.SetPorts(Ports{TG: 23456, General: 23457, App: 23458, Panel: 23459}); e != nil {
		t.Fatal(e)
	}
	p, _ = core.New(core.Config{Port: 1443})
	m, e = New(p, path, "")
	if e != nil {
		t.Fatal(e)
	}
	if got := m.Ports(0); got.Panel != 23459 || m.TG.Status().Port != 23456 || m.General.Status().Port != 23457 || m.General.Status().AppPort != 23458 {
		t.Fatalf("ports not restored: %+v", got)
	}
	m.Stop()
}
