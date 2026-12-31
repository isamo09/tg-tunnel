// Package desktop shares the core and update preferences across native WebViews.
package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
 "strings"
	"sync"
	"time"

	"github.com/isamo09/tg-tunnel/internal/core"
	"github.com/isamo09/tg-tunnel/internal/modes"
	"github.com/isamo09/tg-tunnel/internal/panel"
	"github.com/isamo09/tg-tunnel/internal/procutil"
	"github.com/isamo09/tg-tunnel/internal/selfupdate"
	"github.com/isamo09/tg-tunnel/internal/settings"
	"github.com/isamo09/tg-tunnel/internal/systemvpn"
	"github.com/isamo09/tg-tunnel/internal/version"
)

type App struct {
	Proxy      *core.Proxy
	Modes      *modes.Manager
	Panel      *panel.Panel
	mu         sync.Mutex
	cfg        settings.Config
	busy       bool
	message    string
	hide, exit func()
	ctx        context.Context
	cancel     context.CancelFunc
	vpnMu      sync.Mutex
	vpn        *systemvpn.Session
	vpnStartError string
}

func New(hide, exit func()) (*App, error) {
	version.Flavor = "desktop"
	c, e := settings.Load("desktop", version.DefaultChannel())
	if e != nil {
		return nil, e
	}
	p, e := core.New(core.Config{Port: 1443, Secret: c.Secret, DCIPs: map[int]string{2: "149.154.167.220", 4: "149.154.167.220"}})
	if e != nil {
		return nil, e
	}
	m, e := modes.New(p, modes.Profile("desktop"), "")
	if e != nil {
		return nil, e
	}
	var restoreErr error
	recovery := os.Getenv("TG_TUNNEL_RECOVERY") == "1"
	os.Unsetenv("TG_TUNNEL_RECOVERY")
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{Proxy: p, Modes: m, cfg: c, hide: hide, exit: exit, ctx: ctx, cancel: cancel}
	if c.SystemVPN {
		if e := m.ConfigureGeneralBackend(a.startVPN, a.stopVPN, nil); e != nil {
			cancel()
			m.Stop()
			return nil, e
		}
	}
	// Restore only on explicit saved intent; do not recreate system routes after a crash.
	if !recovery || !c.SystemVPN {
		restoreErr = m.RestoreGeneral()
	}
	if e := m.RestoreTelegram(); e != nil {
		restoreErr = e
	}
	ui, e := panel.NewModes(m, 0, &panel.DesktopControls{State: a.State, Autostart: setStartup, SystemVPN: a.SetSystemVPN, Preferences: a.Preferences, Debug: a.SetDebug, Resize: a.SaveWindowSize, Install: a.Install, Open: Open, NetworkSettings: NetworkSettings, Hide: hide, Exit: exit})
	if e != nil {
		cancel()
		m.Stop()
		return nil, e
	}
	if restoreErr != nil {
		a.message = "Восстановление: " + restoreErr.Error()
	}
	a.Panel = ui
	return a, nil
}
func (a *App) Close() { a.cancel(); a.Panel.Close(); a.Modes.Stop() }
func (a *App) State() panel.DesktopState {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.vpnMu.Lock()
	s := a.vpn
	vpnError := a.vpnStartError
	a.vpnMu.Unlock()
	vpnActive := false
	var rx, tx int64
	if s != nil {
		vpnActive = s.Running()
		vpnError = s.Error()
		rx, tx = s.Packets()
	}
	tray:=startupMatches(true)
 return panel.DesktopState{Autostart: tray||startupMatches(false), StartupTray:tray, StartupDock:runtime.GOOS=="darwin", VPNEnabled: a.cfg.SystemVPN, VPNActive: vpnActive, VPNError: vpnError, VPNPackets: fmt.Sprintf("%d / %d", rx, tx), Channel: a.cfg.Channel, Auto: a.cfg.Auto, Debug: a.cfg.Debug, WebResize: runtime.GOOS != "windows", CanHide: a.hide != nil, Busy: a.busy, Message: a.message}
}
func (a *App) startVPN() error {
	s, e := systemvpn.Start(a.Modes.General)
	a.vpnMu.Lock()
	if e != nil {
		a.vpnStartError = e.Error()
		a.vpnMu.Unlock()
		return a.requestVPNPrivileges(e)
	}
	a.vpn = s
	a.vpnStartError = ""
	a.vpnMu.Unlock()
	// Existing outbound connections predate interface binding; reconnect once.
	a.Proxy.Reconnect()
	return nil
}
func (a *App) stopVPN() {
	a.vpnMu.Lock()
	s := a.vpn
	a.vpn = nil
	a.vpnMu.Unlock()
	if s != nil {
		s.Close()
	}
}
func (a *App) SetSystemVPN(enabled bool) error {
	var start func() error
	var stop func()
	if enabled {
		start, stop = a.startVPN, a.stopVPN
	}
	return a.Modes.ConfigureGeneralBackend(start, stop, func() error {
		a.mu.Lock()
		defer a.mu.Unlock()
		c := a.cfg
		c.SystemVPN = enabled
		if e := settings.Save("desktop", c); e != nil {
			return e
		}
		a.cfg = c
		if !enabled {
			a.vpnMu.Lock()
			a.vpnStartError = ""
			a.vpnMu.Unlock()
		}
		return nil
	})
}
func (a *App) SetDebug(enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg.Debug == enabled {
		return nil
	}
	c := a.cfg
	c.Debug = enabled
	if e := settings.Save("desktop", c); e != nil {
		return e
	}
	a.cfg = c
	return nil
}
func (a *App) WindowSize() (int, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	w, h := a.cfg.Width, a.cfg.Height
	if w < 350 || w > 3840 || h < 400 || h > 2400 {
		return 540, 760
	}
	return w, h
}
func (a *App) SaveWindowSize(w, h int) error {
	if w < 350 || w > 3840 || h < 400 || h > 2400 {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg.Width == w && a.cfg.Height == h {
		return nil
	}
	c := a.cfg
	c.Width = w
	c.Height = h
	if e := settings.Save("desktop", c); e != nil {
		return e
	}
	a.cfg = c
	return nil
}
func (a *App) Preferences(channel string, auto bool) error {
	channel, e := version.NormalizeChannel(channel)
	if e != nil {
		return e
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg.Channel == channel && a.cfg.Auto == auto {
		return nil
	}
	c := a.cfg
	if c.Channel != channel {
		c.ChannelExplicit = true
	}
	c.Channel = channel
	c.Auto = auto
	if e = settings.Save("desktop", c); e != nil {
		return e
	}
	a.cfg = c
	return nil
}
func (a *App) Install(channel string) error {
	channel, e := version.NormalizeChannel(channel)
	if e != nil {
		return e
	}
	a.mu.Lock()
	if a.busy {
		a.mu.Unlock()
		return fmt.Errorf("update already running")
	}
	if channel != a.cfg.Channel {
		a.mu.Unlock()
		return fmt.Errorf("select the channel first")
	}
	a.busy = true
	a.message = "Проверка и загрузка обновления…"
	a.mu.Unlock()
	go a.install(channel)
	return nil
}
func (a *App) install(channel string) {
	r, e := version.CheckChannel(a.ctx, channel)
	if e == nil && !r.Available {
		e = fmt.Errorf("новых версий нет")
	}
	var staged string
	if e == nil {
		staged, e = selfupdate.Prepare(a.ctx, r, func(n, total int64) { a.mu.Lock(); a.message = version.ProgressText(n, total); a.mu.Unlock() })
	}
	a.mu.Lock()
	if e == nil && (channel != a.cfg.Channel || a.ctx.Err() != nil) {
		e = fmt.Errorf("канал изменён или приложение закрыто")
	}
	if e == nil {
		a.message = "Установка обновления…"
	}
	a.mu.Unlock()
	if e == nil {
		e = selfupdate.Apply(staged, true)
	}
	if e != nil {
		os.Remove(staged)
		a.mu.Lock()
		a.busy = false
		a.message = "Обновление: " + e.Error()
		a.mu.Unlock()
		return
	}
	if a.exit != nil {
		a.exit()
	}
}

// StartChecks is called after the native window is ready. The panel independently
// checks on opening; auto prefetch is opt-in, installation always needs approval.
func (a *App) StartChecks() {
	go func() {
		t := time.NewTicker(30 * time.Minute)
		defer t.Stop()
  var prefetched string
		for {
			s := a.State()
			r, e := version.CheckChannel(a.ctx, s.Channel)
			if e == nil && s.Auto && r.Available && r.Asset != "" && prefetched!=r.Latest {
    a.mu.Lock()
    can:=!a.busy
    if can {a.busy=true;a.message="Подготовка обновления…"}
    a.mu.Unlock()
    if can {
     staged,err:=selfupdate.Prepare(a.ctx,r,func(n,total int64){a.mu.Lock();a.message=version.ProgressText(n,total);a.mu.Unlock()})
     if err==nil {os.Remove(staged);prefetched=r.Latest}
     a.mu.Lock();a.busy=false
     if err==nil {a.message="Обновление "+r.Latest+" скачано. Установите его по запросу."} else {a.message="Обновление: "+err.Error()}
     a.mu.Unlock()
    }
   }
			select {
			case <-a.ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
func Open(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
        if strings.HasPrefix(url, "tg://") { return openTelegramLinux(url) }
		cmd = exec.Command("xdg-open", url)
	}
	procutil.HideConsole(cmd)
	if e := cmd.Start(); e != nil {
		return e
	}
	go cmd.Wait()
	return nil
}

// NetworkSettings opens platform network controls without modifying existing proxy settings.
func NetworkSettings() error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", "ms-settings:network-proxy")
	case "darwin":
		cmd = exec.Command("open", "x-apple.systempreferences:com.apple.Network-Settings.extension")
	default:
		if path, e := exec.LookPath("gnome-control-center"); e == nil {
			cmd = exec.Command(path, "network")
		} else if path, e := exec.LookPath("systemsettings"); e == nil {
			cmd = exec.Command(path, "kcm_proxy")
		} else {
			return fmt.Errorf("open network settings manually")
		}
	}
	procutil.HideConsole(cmd)
	if e := cmd.Start(); e != nil {
		return e
	}
	go cmd.Wait()
	return nil
}

// The Telegram protocol must be handed to the native client, not the WebView.
func openTelegramLinux(url string) error {
 for _, opener := range [][]string{{"gio","open",url},{"xdg-open",url}} {
  if _, err := exec.LookPath(opener[0]); err != nil { continue }
  ctx,cancel:=context.WithTimeout(context.Background(),4*time.Second)
  err:=exec.CommandContext(ctx,opener[0],opener[1:]...).Run()
  cancel()
  if err==nil {return nil}
 }
 for _, launcher:=range []string{"telegram-desktop","Telegram"} {
  if path,err:=exec.LookPath(launcher);err==nil {
   cmd:=exec.Command(path,"--",url)
   if err=cmd.Start();err==nil {go cmd.Wait();return nil}
  }
 }
 if path,err:=exec.LookPath("flatpak");err==nil {
  ctx,cancel:=context.WithTimeout(context.Background(),2*time.Second)
  err=exec.CommandContext(ctx,path,"info","org.telegram.desktop").Run();cancel()
  if err==nil {
   cmd:=exec.Command(path,"run","org.telegram.desktop","--",url)
   if err=cmd.Start();err==nil {go cmd.Wait();return nil}
  }
 }
 return fmt.Errorf("Не удалось открыть Telegram. Установите Telegram Desktop или скопируйте ссылку в клиент.")
}
