package desktop

import (
	"github.com/isamo09/tg-tunnel/internal/settings"
	"testing"
)

func TestWindowPreferences(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)
	// Darwin os.UserConfigDir uses HOME/Library/Application Support.
	t.Setenv("HOME", dir)
	a := &App{cfg: settings.Config{Channel: "stable", Secret: "30313233343536373839616263646566"}}
	if w, h := a.WindowSize(); w != 540 || h != 760 {
		t.Fatal("initial geometry")
	}
	if e := a.SaveWindowSize(980, 650); e != nil {
		t.Fatal(e)
	}
	if e := a.SetDebug(true); e != nil {
		t.Fatal(e)
	}
	if e := a.SaveWindowSize(0, 0); e != nil {
		t.Fatal(e)
	}
	cfg, e := settings.Load("desktop", "stable")
	if e != nil {
		t.Fatal(e)
	}
	b := &App{cfg: cfg}
	if w, h := b.WindowSize(); w != 980 || h != 650 || !b.State().Debug {
		t.Fatal("saved geometry/debug")
	}
}
