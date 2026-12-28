// Windows GUI: native Win32 window and notification-area icon, no console or cgo.
package main

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/isamo09/tg-tunnel/internal/core"
	"github.com/isamo09/tg-tunnel/internal/panel"
	"github.com/isamo09/tg-tunnel/internal/selfupdate"
	"github.com/isamo09/tg-tunnel/internal/settings"
	"github.com/isamo09/tg-tunnel/internal/version"
)

var user = syscall.NewLazyDLL("user32.dll")
var kernel = syscall.NewLazyDLL("kernel32.dll")
var shell = syscall.NewLazyDLL("shell32.dll")
var gdi = syscall.NewLazyDLL("gdi32.dll")

func call(d *syscall.LazyDLL, n string, a ...uintptr) uintptr {
	r, _, _ := d.NewProc(n).Call(a...)
	return r
}
func str(s string) *uint16    { p, _ := syscall.UTF16PtrFromString(s); return p }
func ptr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }

const (
	wmTray     = 0x8001
	wmUpdate   = 0x8002
	wmStage    = 0x8003
	idOpen     = 101
	idToggle   = 102
	idTelegram = 103
	idUpdate   = 104
	idHide     = 105
	idExit     = 106
	idStable   = 107
	idPreview  = 108
	idAuto     = 109
	idSettings = 110
	idRestore  = 111
)

type point struct{ X, Y int32 }
type msg struct {
	HWND           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Pt             point
	Private        uint32
}
type wndClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Class                        *uint16
	SmallIcon                          uintptr
}
type notify struct {
	Size                uint32
	Wnd                 uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	GUID                [16]byte
	BalloonIcon         uintptr
}
type application struct {
	trayReady                    bool
	stageChannel                 string
	p                            *core.Proxy
	panel                        *panel.Panel
	cfg                          settings.Config
	hwnd, status, toggle, update uintptr
	icon                         uintptr
	tray                         notify
	taskbar                      uint32
	updates                      atomic.Bool
	mu                           sync.Mutex
	result                       version.Result
	err                          error
	manual                       bool
	staged                       string
	lastCheck                    time.Time
	closing                      bool
	notice                       string
}

var app *application

func box(h uintptr, title, text string, flags uintptr) uintptr {
	return call(user, "MessageBoxW", h, ptr(str(text)), ptr(str(title)), flags)
}
func openURL(url string) {
	if url != "" {
		r := call(shell, "ShellExecuteW", app.hwnd, ptr(str("open")), ptr(str(url)), 0, 0, 1)
		if r <= 32 {
			box(app.hwnd, "TG Tunnel", "Не удалось открыть ссылку", 0x10)
		}
	}
}
func windowText(h uintptr, s string) { call(user, "SetWindowTextW", h, ptr(str(s))) }
func show() {
	call(user, "ShowWindow", app.hwnd, 9)
	call(user, "SetForegroundWindow", app.hwnd)
	app.refresh()
}
func hide() {
	if app.trayReady {
		call(user, "ShowWindow", app.hwnd, 0)
	} else {
		call(user, "ShowWindow", app.hwnd, 6)
	}
}
func (a *application) refresh() {
	s := a.p.Status()
	state := "Остановлен"
	toggle := "Запустить прокси"
	if s.Running {
		state = fmt.Sprintf("Запущен · 127.0.0.1:%d", s.Port)
		toggle = "Остановить прокси"
	}
	channel := "Релизы"
	if a.cfg.Channel == "prerelease" {
		channel = "Пререлизы"
	}
	auto := "выкл."
	if a.cfg.Auto {
		auto = "вкл."
	}
	windowText(a.toggle, toggle)
	windowText(a.status, fmt.Sprintf("%s\r\nСоединений: %d  ·  WSS: %d\r\n%s  |  Автообновление: %s\r\n%s", state, s.Active, s.WSS, channel, auto, a.notice))
}
func (a *application) addTray() {
	a.tray = notify{Wnd: a.hwnd, ID: 1, Flags: 7, Callback: wmTray, Icon: a.icon}
	a.tray.Size = uint32(unsafe.Sizeof(a.tray))
	copy(a.tray.Tip[:], syscall.StringToUTF16("TG Tunnel — "+version.Current))
	a.trayReady = call(shell, "Shell_NotifyIconW", 0, ptr(&a.tray)) != 0
}
func menuItem(m, id uintptr, label string, checked bool) {
	flag := uintptr(0)
	if checked {
		flag = 8
	}
	call(user, "AppendMenuW", m, flag, id, ptr(str(label)))
}
func (a *application) menu() {
	m := call(user, "CreatePopupMenu")
	defer call(user, "DestroyMenu", m)
	menuItem(m, idRestore, "Открыть приложение", false)
	menuItem(m, idOpen, "Открыть веб-панель", false)
	menuItem(m, idTelegram, "Подключить Telegram", false)
	t := "Запустить прокси"
	if a.p.Status().Running {
		t = "Остановить прокси"
	}
	menuItem(m, idToggle, t, false)
	call(user, "AppendMenuW", m, 0x800, 0, 0)
	menuItem(m, idUpdate, "Проверить обновления", false)
	menuItem(m, idStable, "Канал: релизы", a.cfg.Channel == "stable")
	menuItem(m, idPreview, "Канал: пререлизы", a.cfg.Channel == "prerelease")
	menuItem(m, idAuto, "Автоматически устанавливать обновления", a.cfg.Auto)
	call(user, "AppendMenuW", m, 0x800, 0, 0)
	menuItem(m, idExit, "Выйти", false)
	var p point
	call(user, "GetCursorPos", ptr(&p))
	call(user, "SetForegroundWindow", a.hwnd)
	id := call(user, "TrackPopupMenu", m, 0x0102, uintptr(p.X), uintptr(p.Y), 0, a.hwnd, 0)
	if id != 0 {
		a.command(id)
	}
	call(user, "PostMessageW", a.hwnd, 0, 0, 0)
}
func (a *application) save() {
	if e := settings.Save("desktop", a.cfg); e != nil {
		box(a.hwnd, "TG Tunnel", e.Error(), 0x10)
	}
	a.refresh()
}
func (a *application) command(id uintptr) {
	switch id {
	case idRestore:
		show()
	case idOpen:
		openURL(a.panel.URL)
	case idTelegram:
		if s := a.p.Status(); s.Running {
			openURL(s.Link)
		} else {
			box(a.hwnd, "TG Tunnel", "Сначала запустите прокси", 0x40)
		}
	case idToggle:
		if a.p.Status().Running {
			a.p.Stop()
		} else if e := a.p.Start(); e != nil {
			box(a.hwnd, "TG Tunnel", e.Error(), 0x10)
		}
		a.refresh()
	case idHide:
		hide()
	case idExit:
		a.closing = true
		call(user, "DestroyWindow", a.hwnd)
	case idUpdate:
		a.check(true)
	case idSettings:
		a.menu()
	case idStable:
		a.cfg.Channel = "stable"
		a.save()
		a.check(true)
	case idPreview:
		a.cfg.Channel = "prerelease"
		a.save()
		a.check(true)
	case idAuto:
		if !a.cfg.Auto && box(a.hwnd, "Автообновление", "Разрешить автоматически скачивать проверенные сборки и перезапускать TG Tunnel?", 0x24) != 6 {
			return
		}
		a.cfg.Auto = !a.cfg.Auto
		a.save()
		if a.cfg.Auto {
			a.check(false)
		}
	}
}
func (a *application) check(manual bool) {
	if !a.updates.CompareAndSwap(false, true) {
		return
	}
	a.lastCheck = time.Now()
	a.notice = "Проверка обновлений…"
	a.refresh()
	channel := a.cfg.Channel
	go func() {
		r, e := version.CheckChannel(context.Background(), channel)
		a.mu.Lock()
		a.result = r
		a.err = e
		a.manual = manual
		a.mu.Unlock()
		call(user, "PostMessageW", a.hwnd, wmUpdate, 0, 0)
	}()
}
func (a *application) onChecked() {
	a.mu.Lock()
	r, e, manual := a.result, a.err, a.manual
	a.mu.Unlock()
	a.updates.Store(false)
	if r.Channel != "" && r.Channel != a.cfg.Channel {
		a.check(manual)
		return
	}
	if e != nil {
		a.notice = "Не удалось проверить обновления"
		if manual {
			box(a.hwnd, "Обновления", e.Error(), 0x10)
		}
	} else if !r.Available {
		a.notice = "Новых версий нет"
		if r.Latest == "" {
			a.notice = "В этом канале нет публикаций"
		}
		if manual {
			box(a.hwnd, "Обновления", a.notice+"\nВерсия: "+version.Current+"\nПоследняя: "+r.Latest, 0x40)
		}
	} else {
		a.notice = "Доступна " + r.Latest
		if r.Asset == "" {
			if manual && box(a.hwnd, "Обновления", a.notice+". Файл отсутствует. Открыть релиз?", 0x24) == 6 {
				openURL(r.URL)
			}
		} else if (manual && box(a.hwnd, "Обновления", a.notice+". Скачать, проверить и установить сейчас?", 0x24) == 6) || (!manual && a.cfg.Auto) {
			a.stage(r)
		}
	}
	a.refresh()
}
func (a *application) stage(r version.Result) {
	if !a.updates.CompareAndSwap(false, true) {
		return
	}
	a.stageChannel = r.Channel
	a.notice = "Загрузка и проверка SHA-256…"
	a.refresh()
	go func() {
		p, e := selfupdate.Prepare(context.Background(), r)
		a.mu.Lock()
		a.staged = p
		a.err = e
		a.mu.Unlock()
		call(user, "PostMessageW", a.hwnd, wmStage, 0, 0)
	}()
}
func (a *application) onStage() {
	a.mu.Lock()
	p, e := a.staged, a.err
	a.mu.Unlock()
	a.updates.Store(false)
	if a.stageChannel != a.cfg.Channel {
		os.Remove(p)
		a.notice = "Канал изменён; загрузка отменена"
		a.refresh()
		return
	}
	if e == nil {
		e = selfupdate.Apply(p, true)
	}
	if e != nil {
		os.Remove(p)
		a.notice = "Ошибка обновления"
		box(a.hwnd, "Обновления", e.Error(), 0x10)
		a.refresh()
		return
	}
	a.command(idExit)
}
func proc(h uintptr, m uint32, w, l uintptr) uintptr {
	a := app
	if a != nil {
		switch m {
		case 0x0010:
			if a.trayReady {
				hide()
			} else {
				a.command(idExit)
			}
			return 0
		case 0x0005:
			if w == 1 && a.trayReady {
				hide()
			}
			return 0
		case 0x0002:
			call(shell, "Shell_NotifyIconW", 2, ptr(&a.tray))
			call(user, "PostQuitMessage", 0)
			return 0
		case 0x0111:
			a.command(w & 0xffff)
			return 0
		case 0x0113:
			a.refresh()
			if time.Since(a.lastCheck) > 30*time.Minute {
				a.check(false)
			}
			return 0
		case wmTray:
			switch l & 0xffff {
			case 0x0203:
				show()
			case 0x0205, 0x007b:
				a.menu()
			case 0x0202:
				show()
			}
			return 0
		case wmUpdate:
			a.onChecked()
			return 0
		case wmStage:
			a.onStage()
			return 0
		}
		if m == a.taskbar && a.taskbar != 0 {
			a.addTray()
			return 0
		}
	}
	return call(user, "DefWindowProcW", h, uintptr(m), w, l)
}
func control(class, text string, x, y, w, h int, id uintptr, style uintptr) uintptr {
	v := call(user, "CreateWindowExW", 0, ptr(str(class)), ptr(str(text)), 0x50000000|style, uintptr(x), uintptr(y), uintptr(w), uintptr(h), app.hwnd, id, 0, 0)
	font := call(gdi, "GetStockObject", 17)
	call(user, "SendMessageW", v, 0x30, font, 1)
	return v
}
func main() {
	if selfupdate.HandleHelper() {
		return
	}
	runtime.LockOSThread()
	version.Flavor = "desktop"
	cfg, e := settings.Load("desktop", version.DefaultChannel())
	if e != nil {
		box(0, "TG Tunnel", e.Error(), 0x10)
		return
	}
	p, e := core.New(core.Config{Port: 1443, Secret: cfg.Secret, DCIPs: map[int]string{2: "149.154.167.220", 4: "149.154.167.220"}})
	if e != nil {
		box(0, "TG Tunnel", e.Error(), 0x10)
		return
	}
	if e = p.Start(); e != nil {
		box(0, "TG Tunnel", e.Error(), 0x10)
		return
	}
	defer p.Stop()
	ui, e := panel.New(p, 0)
	if e != nil {
		box(0, "TG Tunnel", e.Error(), 0x10)
		return
	}
	defer ui.Close()
	app = &application{p: p, panel: ui, cfg: cfg, notice: version.Current}
	a := app
	inst := call(kernel, "GetModuleHandleW", 0)
	a.icon = call(user, "LoadIconW", inst, 1)
	if a.icon == 0 {
		a.icon = call(user, "LoadIconW", 0, 32512)
	}
	class := str("TGTunnelWindow")
	wc := wndClass{Size: uint32(unsafe.Sizeof(wndClass{})), Proc: syscall.NewCallback(proc), Instance: inst, Icon: a.icon, SmallIcon: a.icon, Cursor: call(user, "LoadCursorW", 0, 32512), Background: 6, Class: class}
	if call(user, "RegisterClassExW", ptr(&wc)) == 0 {
		box(0, "TG Tunnel", "Не удалось зарегистрировать окно", 0x10)
		return
	}
	a.hwnd = call(user, "CreateWindowExW", 0, ptr(class), ptr(str("TG Tunnel — "+version.Current)), 0x00CA0000, 0x80000000, 0x80000000, 440, 360, 0, 0, inst, 0)
	if a.hwnd == 0 {
		box(0, "TG Tunnel", "Не удалось создать окно", 0x10)
		return
	}
	call(user, "SendMessageW", a.hwnd, 0x80, 0, a.icon)
	call(user, "SendMessageW", a.hwnd, 0x80, 1, a.icon)
	control("STATIC", "TG Tunnel · локальный MTProto / WSS", 20, 16, 390, 25, 0, 0)
	a.status = control("STATIC", "", 20, 49, 390, 96, 0, 0)
	a.toggle = control("BUTTON", "Остановить прокси", 20, 151, 185, 36, idToggle, 0x10000)
	control("BUTTON", "Открыть веб-панель", 218, 151, 185, 36, idOpen, 0x10000)
	control("BUTTON", "Подключить Telegram", 20, 197, 185, 36, idTelegram, 0x10000)
	a.update = control("BUTTON", "Обновления", 218, 197, 185, 36, idSettings, 0x10000)
	control("BUTTON", "Свернуть в трей", 20, 243, 185, 36, idHide, 0x10000)
	control("BUTTON", "Выйти", 218, 243, 185, 36, idExit, 0x10000)
	a.taskbar = uint32(call(user, "RegisterWindowMessageW", ptr(str("TaskbarCreated"))))
	a.addTray()
	a.refresh()
	call(user, "ShowWindow", a.hwnd, 5)
	call(user, "UpdateWindow", a.hwnd)
	call(user, "SetTimer", a.hwnd, 1, 1000, 0)
	a.check(false)
	var m msg
	for {
		r := call(user, "GetMessageW", ptr(&m), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		call(user, "TranslateMessage", ptr(&m))
		call(user, "DispatchMessageW", ptr(&m))
	}
}
