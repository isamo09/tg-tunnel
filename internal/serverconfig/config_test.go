package serverconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateAndRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "server.json")
	c, e := Load(p, Default("stable"))
	if e != nil || c.Mode != "telegram" {
		t.Fatal(c, e)
	}
	if _, e = os.Stat(p); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(p, []byte(`{"mode":"both","statsInterval":"10s","general":{"groups":["GitHub"],"custom":[],"technique":"direct"}}`), 0600); e != nil {
		t.Fatal(e)
	}
	c, e = Load(p, Default("stable"))
	if e != nil || c.Mode != "both" || !c.General.Matches("github.com") {
		t.Fatal(c, e)
	}
	if e = os.WriteFile(p, []byte(`{"mode":"bad"}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Load(p, Default("stable")); e == nil {
		t.Fatal("invalid mode accepted")
	}
}
