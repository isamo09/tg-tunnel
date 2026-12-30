package mobile

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
)

func TestLifecycle(t *testing.T) {
	defer Stop()
	u, e := Start(0, 0, "", false)
	if e != nil {
		t.Fatal(e)
	}
	if PanelAddress() != u {
		t.Fatal("URL mismatch")
	}
	r, e := http.Get(u + "api/status")
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	Pause()
	if Running() || PanelAddress() != u {
		t.Fatal("pause removed the panel or kept proxy active")
	}
	u2, e := Start(0, 0, "", false)
	if e != nil || u2 != u || !Running() {
		t.Fatalf("resume failed: %s %v", u2, e)
	}
	Stop()
	if PanelAddress() != "" {
		t.Fatal("not stopped")
	}
}

func TestGeneralModeLifecycle(t *testing.T) {
	defer Stop()
	path := filepath.Join(t.TempDir(), "profile.json")
	u, e := StartMode(0, 0, "", false, "general", path)
	if e != nil {
		t.Fatal(e)
	}
	if u == "" || !Running() {
		t.Fatal("not running")
	}
	var s struct {
		Mode    string
		General struct {
			Port    int
			AppPort int
		}
	}
	if e = json.Unmarshal([]byte(Status()), &s); e != nil || s.Mode != "general" || s.General.Port == 0 || s.General.AppPort == 0 {
		t.Fatal(s, e)
	}
	Pause()
	if Running() {
		t.Fatal("general not paused")
	}
	if _, e = StartMode(0, 0, "", false, "general", path); e != nil || !Running() {
		t.Fatal(e)
	}
}

func TestExplicitExitStopsBothAndDisablesRestore(t *testing.T) {
 defer Stop()
 path:=filepath.Join(t.TempDir(),"profile.json")
 if _,e:=StartMode(0,0,"",false,"telegram",path);e!=nil{t.Fatal(e)}
 if e:=StartProxyMode("general");e!=nil{t.Fatal(e)}
 if !WantTelegram(path)||!WantGeneral(path){t.Fatal("restore intent not saved")}
 if e:=StopAll(path);e!=nil{t.Fatal(e)}
 if PanelAddress()!=""||Running()||WantTelegram(path)||WantGeneral(path){t.Fatal("exit left service or restore intent enabled")}
}
