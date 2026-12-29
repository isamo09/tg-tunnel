// Package mobile is the minimal gomobile API. Only primitive types are exported.
package mobile

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/isamo09/tg-tunnel/internal/core"
	"github.com/isamo09/tg-tunnel/internal/modes"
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
	mu.Lock()
	existing, existingWeb := proxy, web
	mu.Unlock()
	if existing != nil {
		if e := existing.Start(); e != nil {
			return "", e
		}
		return existingWeb.URL, nil
	}
	p, e := core.New(core.Config{Port: port, Secret: secret, TCPFallback: tcpFallback, DCIPs: map[int]string{2: "149.154.167.220", 4: "149.154.167.220"}})
	if e != nil {
		return "", e
	}
	m, e := modes.New(p, profile, mode)
	if e != nil {
		return "", e
	}
	if m.Status().Mode == "" {
		return "", fmt.Errorf("select a proxy mode first")
	}
	if e = m.Start(); e != nil {
		return "", e
	}
	w, e := panel.NewModes(m, webPort, nil)
	if e != nil {
		m.Stop()
		return "", e
	}
	mu.Lock()
	proxy, web = m, w
	mu.Unlock()
	return w.URL, nil
}

// Pause stops the proxy while retaining the panel for notification controls.
func Pause() {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	mu.Lock()
	p := proxy
	mu.Unlock()
	if p != nil {
		p.Stop()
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

// PanelAddress returns the running panel address (empty if the service has not started).
func PanelAddress() string {
	mu.Lock()
	defer mu.Unlock()
	if web == nil {
		return ""
	}
	return web.URL
}
func Status() string {
	mu.Lock()
	defer mu.Unlock()
	if proxy == nil {
		return "{}"
	}
	b, _ := json.Marshal(proxy.Status())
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
func DefaultChannel() string { return version.DefaultChannel() }
func CurrentVersion() string { return version.Current }

// DownloadUpdate stages and verifies the APK; Android must perform user-approved installation.
func DownloadUpdate(channel, directory string, pathVersion string) (string, error) {
	r, e := version.CheckChannel(context.Background(), channel)
	if e != nil {
		return "", e
	}
	if r.Latest != pathVersion {
		return "", fmt.Errorf("release changed; check again")
	}
	return version.Download(context.Background(), r, directory)
}

// DownloadCandidate is only used on a user-confirmed Android channel selection.
// The Android app checks certificate, package name and increasing versionCode.
func DownloadCandidate(channel, directory, pathVersion string) (string, error) {
	r, e := version.CheckChannel(context.Background(), channel)
	if e != nil {
		return "", e
	}
	if r.Latest != pathVersion || r.Latest == r.Current || r.Asset != "tg-tunnel-debug.apk" {
		return "", fmt.Errorf("release changed or incompatible asset; check again")
	}
	return version.DownloadCandidate(context.Background(), r, directory)
}
