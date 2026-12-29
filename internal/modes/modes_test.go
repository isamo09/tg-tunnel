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
	if p.Status().Running || m.Status().General.Running {
		t.Fatal("selection did not stop old proxy")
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
	if m.Status().Running || m.Status().General.Running {
		t.Fatal("switch unexpectedly started proxy")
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
	if !r.Matches("github.com") || !r.Matches("en.wikipedia.org") || r.Matches("discord.com") {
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
	if m.Status().General.Rules.Matches("github.com") {
		t.Fatal("disabled group re-enabled")
	}
}
