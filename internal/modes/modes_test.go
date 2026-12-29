package modes

import (
	"github.com/isamo09/tg-tunnel/internal/core"
	"github.com/isamo09/tg-tunnel/internal/general"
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
	if p.Status().Running || !m.Status().General.Running {
		t.Fatal("both modes running or none")
	}
	r := general.Defaults()
	r.Custom = []string{"*.example.org"}
	if e = m.SetRules(r); e != nil {
		t.Fatal(e)
	}
	if e = m.Select("telegram"); e != nil {
		t.Fatal(e)
	}
	if m.Status().Link != tg || m.Status().General.Running {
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
