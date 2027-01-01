// Package mobile is the minimal gomobile API. Only primitive types are exported.
package mobile

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/isamo09/tg-tunnel/internal/core"
	"github.com/isamo09/tg-tunnel/internal/general"
	"github.com/isamo09/tg-tunnel/internal/modes"
	"github.com/isamo09/tg-tunnel/internal/netpath"
	"github.com/isamo09/tg-tunnel/internal/panel"
	"github.com/isamo09/tg-tunnel/internal/version"
)

var mu sync.Mutex
var lifecycle sync.Mutex
var proxy *modes.Manager
var web *panel.Panel

// Start starts the process-local proxy and panel. Returns the secret panel URL.
// Call from a worker thread in a foreground service. Secret is 32 hexadecimal characters.
func Start(port int, webPort int, secret string, tcpFallback bool) (string, error) {
	return StartMode(port, webPort, secret, tcpFallback, "telegram", "")
}

// StartMode starts the selected mode and stores its rules in the app-private profile.
func StartMode(port int, webPort int, secret string, tcpFallback bool, mode, profile string) (string, error) {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	m, url, e := prepare(port, webPort, secret, tcpFallback, mode, profile)
	if e != nil {
		return "", e
	}
	if e = m.Start(); e != nil {
		return "", e
	}
	return url, nil
}

// PrepareMode creates the local panel without starting either proxy.
func PrepareMode(port int, webPort int, secret string, tcpFallback bool, mode, profile string) (string, error) {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	_, url, e := prepare(port, webPort, secret, tcpFallback, mode, profile)
	return url, e
}
func prepare(port, webPort int, secret string, tcpFallback bool, mode, profile string) (*modes.Manager, string, error) {
	mu.Lock()
	existing, existingWeb := proxy, web
	mu.Unlock()
	if existing != nil {
		if e := existing.Select(mode); e != nil {
			return nil, "", e
		}
		return existing, existingWeb.URL, nil
	}
	p, e := core.New(core.Config{Port: port, Secret: secret, TCPFallback: tcpFallback, DCIPs: map[int]string{2: "149.154.167.220", 4: "149.154.167.220"}})
	if e != nil {
		return nil, "", e
	}
	m, e := modes.New(p, profile, mode)
	if e != nil {
		return nil, "", e
	}
	if m.Status().Mode == "" {
		return nil, "", fmt.Errorf("select a proxy mode first")
	}
	w, e := panel.NewModes(m, webPort, nil)
	if e != nil {
		return nil, "", e
	}
	mu.Lock()
	proxy, web = m, w
	mu.Unlock()
	return m, w.URL, nil
}

// StartProxyMode and StopProxyMode do not change the selected panel mode.
func StartProxyMode(mode string) error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	mu.Lock()
	m := proxy
	mu.Unlock()
	if m == nil {
		return fmt.Errorf("panel not prepared")
	}
	return m.StartMode(mode)
}
func StopProxyMode(mode string) error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	mu.Lock()
	m := proxy
	mu.Unlock()
	if m == nil {
		return nil
	}
	return m.StopMode(mode)
}
func RestoreTelegram() error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	mu.Lock()
	p := proxy
	mu.Unlock()
	if p == nil {
		return fmt.Errorf("panel not prepared")
	}
	return p.RestoreTelegram()
}
func WantTelegram(profile string) bool {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	m, e := rulesManager(profile)
	if e != nil {
		return false
	}
	s := m.Status()
	return s.KeepTelegram && s.TelegramWanted
}
func KeepTelegram(profile string) bool {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	m, e := rulesManager(profile)
	return e == nil && m.Status().KeepTelegram
}
func SetKeepTelegram(profile string, enabled bool) error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	m, e := rulesManager(profile)
	if e != nil {
		return e
	}
	return m.SetKeepTelegram(enabled)
}

func WantGeneral(profile string) bool {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	m, e := rulesManager(profile)
	if e != nil {
		return false
	}
	s := m.Status()
	return s.KeepGeneral && s.GeneralWanted
}
func KeepGeneral(profile string) bool {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	m, e := rulesManager(profile)
	return e == nil && m.Status().KeepGeneral
}
func SetKeepGeneral(profile string, enabled bool) error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	m, e := rulesManager(profile)
	if e != nil {
		return e
	}
	return m.SetKeepGeneral(enabled)
}
func PortSettings(profile string) (string, error) {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	m, e := rulesManager(profile)
	if e != nil {
		return "", e
	}
	b, e := json.Marshal(m.Ports(0))
	return string(b), e
}
func SavePorts(profile, raw string) error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	m, e := rulesManager(profile)
	if e != nil {
		return e
	}
	var p modes.Ports
	if e = json.Unmarshal([]byte(raw), &p); e != nil {
		return e
	}
	return m.SetPorts(p)
}

// Pause stops the proxy while retaining the panel for notification controls.
func Pause() {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	mu.Lock()
	p := proxy
	mu.Unlock()
	if p != nil {
		_ = p.StopSelected()
	}
}
func Running() bool { mu.Lock(); p := proxy; mu.Unlock(); return p != nil && p.Status().Running }

func Stop() {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	mu.Lock()
	p, w := proxy, web
	proxy, web = nil, nil
	mu.Unlock()
	if p != nil {
		w.Close()
		p.Stop()
	}
}

// StopAll is the user's explicit exit, unlike Stop during process teardown.
func StopAll(profile string) error {
 lifecycle.Lock()
 defer lifecycle.Unlock()
 mu.Lock()
 p, w := proxy, web
 proxy, web = nil, nil
 mu.Unlock()
 if w != nil { _ = w.Close() }
 if p == nil && profile != "" {
  var e error
  p,e=rulesManager(profile)
  if e!=nil{return e}
 }
 if p != nil { return p.StopAll() }
 return nil
}

// PanelAddress returns the running panel address (empty if the service has not started).
func PanelAddress() string {
	mu.Lock()
	defer mu.Unlock()
	if web == nil {
		return ""
	}
	return web.URL
}
func ErrorJournal(profile string) string { mu.Lock();p:=proxy;mu.Unlock();if p==nil{return ""};return p.ErrorJournal(profile) }
func Status() string {
	mu.Lock()
	p := proxy
	mu.Unlock()
	if p == nil {
		return "{}"
	}
	b, _ := json.Marshal(p.Status())
	return string(b)
}

// CheckUpdates returns a JSON release result; call from a worker thread.
func CheckUpdates() (string, error) {
	r, e := version.Check(context.Background())
	if e != nil {
		return "", e
	}
	b, e := json.Marshal(r)
	return string(b), e
}

// CheckChannel returns release metadata for a chosen update channel.
func CheckChannel(channel string) (string, error) {
	r, e := version.CheckChannel(context.Background(), channel)
	if e != nil {
		return "", e
	}
	b, e := json.Marshal(r)
	return string(b), e
}
func CheckChannelFresh(channel string) (string, error) {
	r, e := version.CheckChannelFresh(context.Background(), channel)
	if e != nil {
		return "", e
	}
	b, e := json.Marshal(r)
	return string(b), e
}
func DefaultChannel() string { return version.DefaultChannel() }
func CurrentVersion() string { return version.Current }

// DownloadUpdate stages and verifies the APK; Android must perform user-approved installation.
func DownloadUpdate(channel, directory string, pathVersion string) (string, error) {
	progress.Store("")
	defer progress.Store("")
	r, e := version.CheckChannel(context.Background(), channel)
	if e != nil {
		return "", e
	}
	if r.Latest != pathVersion {
		return "", fmt.Errorf("release changed; check again")
	}
	return version.Download(context.Background(), r, directory, updateProgress)
}

// DownloadCandidate is only used on a user-confirmed Android channel selection.
// The Android app checks certificate, package name and increasing versionCode.
func DownloadCandidate(channel, directory, pathVersion string) (string, error) {
	progress.Store("")
	defer progress.Store("")
	r, e := version.CheckChannel(context.Background(), channel)
	if e != nil {
		return "", e
	}
	if r.Latest != pathVersion || r.Latest == r.Current || !version.IsAndroidAsset(r.Asset) {
		return "", fmt.Errorf("release changed or incompatible asset; check again")
	}
	return version.DownloadCandidate(context.Background(), r, directory, updateProgress)
}

func PresetAppRoute(pkg string)int{
 mu.Lock();m:=proxy;mu.Unlock()
 if m==nil{return 0}
 return m.General.AppRoute(pkg)
}

// MatchesPresetApp uses the currently active rules, including edits while VPN runs.
func MatchesPresetApp(pkg string) bool {
	mu.Lock()
	m := proxy
	mu.Unlock()
	return m != nil && m.General.MatchesApp(pkg)
}

// Offline rules access; the same profile is shared by the foreground service.
func GeneralRules(profile string) (string, error) {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	m, err := rulesManager(profile)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(struct {
		Rules   general.Rules   `json:"rules"`
		Presets []general.Group `json:"presets"`
	 XrayConfigured bool `json:"xrayConfigured"`
    }{m.Status().General.Rules, general.Presets,m.General.XrayConfigured()})
	return string(b), err
}
func SaveGeneralRules(profile, raw string) error {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	var r general.Rules
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return err
	}
	m, err := rulesManager(profile)
	if err != nil {
		return err
	}
	return m.SetRules(r)
}
func rulesManager(profile string) (*modes.Manager, error) {
	mu.Lock()
	m := proxy
	mu.Unlock()
	if m != nil {
		return m, nil
	}
	p, e := core.New(core.Config{Port: 1443})
	if e != nil {
		return nil, e
	}
	return modes.New(p, profile, "")
}

var progress atomic.Value

func updateProgress(n, total int64) { progress.Store(version.ProgressText(n, total)) }
func UpdateProgress() string {
	v := progress.Load()
	if v == nil {
		return ""
	}
	return v.(string)
}

// SocketProtector is implemented by Android VpnService. The hook is invoked
// before connect on each new outbound socket, not on local listeners.
type SocketProtector interface{ ProtectSocket(fd int) bool }

func SetSocketProtector(p SocketProtector) {
	if p == nil {
		netpath.SetProtector(nil)
		return
	}
	netpath.SetProtector(p.ProtectSocket)
}

// CheckVPNPaths runs only on explicit request from the diagnostics UI.
func CheckVPNPaths() string {
 mu.Lock()
 m:=proxy
 mu.Unlock()
 if m==nil {return "VPN остановлен"}
 return m.General.CheckPaths()
}
