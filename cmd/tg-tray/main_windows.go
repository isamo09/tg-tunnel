// Windows GUI: native Win32 tray and embedded WebView2 (no browser or console required).
package main

import (
	"github.com/isamo09/tg-tunnel/internal/desktop"
	"github.com/isamo09/tg-tunnel/internal/selfupdate"
	"github.com/isamo09/tg-tunnel/internal/version"
	"github.com/jchv/go-webview2/pkg/edge"
	"github.com/jchv/go-webview2/webviewloader"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

var user = syscall.NewLazyDLL("user32.dll")
var kernel = syscall.NewLazyDLL("kernel32.dll")
var shell = syscall.NewLazyDLL("shell32.dll")

func call(d *syscall.LazyDLL, n string, a ...uintptr) uintptr {
	r, _, _ := d.NewProc(n).Call(a...)
	return r
}
func str(s string) *uint16    { p, _ := syscall.UTF16PtrFromString(s); return p }
func ptr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }

const (
	wmTray     = 0x8001
	wmHide     = 0x8002
	wmExit     = 0x8003
	idShow     = 101
	idToggle   = 102
	idTelegram = 103
	idUpdate   = 104
	idExit     = 105
	idStable   = 106
	idPreview  = 107
	idAuto     = 108
)

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }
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
type window struct {
	a                *desktop.App
	view             *edge.Chromium
	hwnd, icon       uintptr
	tray             notify
	trayReady, ready bool
	taskbar          uint32
	maximized        bool
}

var win *window

func box(h uintptr, title, text string, flags uintptr) uintptr {
	t, b := str(title), str(text)
	r := call(user, "MessageBoxW", h, ptr(b), ptr(t), flags)
	runtime.KeepAlive(t)
	runtime.KeepAlive(b)
	return r
}
func (w *window) show() {
	call(user, "ShowWindow", w.hwnd, 9)
	call(user, "SetForegroundWindow", w.hwnd)
	if w.view != nil && w.ready {
		w.view.Focus()
	}
}
func (w *window) hide() {
	if w.trayReady {
		call(user, "ShowWindow", w.hwnd, 0)
	} else {
		call(user, "ShowWindow", w.hwnd, 6)
	}
}
func (w *window) addTray() {
	w.tray = notify{Wnd: w.hwnd, ID: 1, Flags: 7, Callback: wmTray, Icon: w.icon}
	w.tray.Size = uint32(unsafe.Sizeof(w.tray))
	copy(w.tray.Tip[:], syscall.StringToUTF16("lanNet — "+version.Current))
	w.trayReady = call(shell, "Shell_NotifyIconW", 0, ptr(&w.tray)) != 0
}
func menuItem(m, id uintptr, label string, checked bool) {
	flag := uintptr(0)
	if checked {
		flag = 8
	}
	p := str(label)
	call(user, "AppendMenuW", m, flag, id, ptr(p))
	runtime.KeepAlive(p)
}
func (w *window) menu() {
	m := call(user, "CreatePopupMenu")
	defer call(user, "DestroyMenu", m)
	s := w.a.State()
	menuItem(m, idShow, "Открыть lanNet", false)
	t := "Запустить прокси"
	if w.a.Modes.Status().Running {
		t = "Остановить прокси"
	}
	menuItem(m, idToggle, t, false)
	menuItem(m, idTelegram, "Подключить Telegram", false)
	call(user, "AppendMenuW", m, 0x800, 0, 0)
	menuItem(m, idUpdate, "Проверить обновления", false)
	menuItem(m, idStable, "Канал: релизы", s.Channel == "stable")
	menuItem(m, idPreview, "Канал: пререлизы", s.Channel == "prerelease")
	menuItem(m, idAuto, "Автоматически устанавливать обновления", s.Auto)
	call(user, "AppendMenuW", m, 0x800, 0, 0)
	menuItem(m, idExit, "Выйти", false)
	var p point
	call(user, "GetCursorPos", ptr(&p))
	call(user, "SetForegroundWindow", w.hwnd)
	id := call(user, "TrackPopupMenu", m, 0x102, uintptr(p.X), uintptr(p.Y), 0, w.hwnd, 0)
	if id != 0 {
		w.command(id)
	}
	call(user, "PostMessageW", w.hwnd, 0, 0, 0)
}
func (w *window) command(id uintptr) {
	switch id {
	case idShow:
		w.show()
	case idToggle:
		if w.a.Modes.Status().Running {
			if e := w.a.Modes.StopSelected(); e != nil {
				box(w.hwnd, "lanNet", e.Error(), 0x10)
			}
		} else if e := w.a.Modes.Start(); e != nil {
			box(w.hwnd, "lanNet", e.Error(), 0x10)
		}
	case idTelegram:
		if link := w.a.Modes.Status().Telegram.Link; link != "" {
			_ = desktop.Open(link)
		} else {
			box(w.hwnd, "lanNet", "Сначала запустите прокси", 0x40)
		}
	case idUpdate:
		w.show()
		if w.ready {
			w.view.Eval("window.openTGSettings('updates');document.getElementById('check-update').click()")
		}
	case idStable, idPreview, idAuto:
		s := w.a.State()
		ch, auto := s.Channel, s.Auto
		if id == idStable {
			ch = "stable"
		} else if id == idPreview {
			ch = "prerelease"
		} else {
			if !auto {
				w.show()
				if w.ready {
					w.view.Eval("window.openTGSettings('updates')")
				}
				return
			}
			auto = !auto
		}
		if e := w.a.Preferences(ch, auto); e != nil {
			box(w.hwnd, "lanNet", e.Error(), 0x10)
		}
		if w.ready {
			w.view.Navigate(w.a.Panel.URL)
		}
	case idExit:
		if w.ready {
			call(user, "DestroyWindow", w.hwnd)
		} else {
			w.hide()
		}
	}
}
func proc(h uintptr, m uint32, w, l uintptr) uintptr {
	a := win
	if a != nil {
		switch m {
		case 0x10:
			if a.trayReady || !a.ready {
				a.hide()
			} else {
				a.command(idExit)
			}
			return 0
		case 5:
			if w == 2 {
				a.maximized = true
			} else if w == 0 {
				a.maximized = false
			}
			if w == 1 && a.trayReady {
				a.hide()
			} else if a.view != nil && a.ready {
				a.view.Resize()
			}
			return 0
		case 0x232:
			if a.ready && !a.maximized {
				var r rect
				if call(user, "GetWindowRect", h, ptr(&r)) != 0 {
					_ = a.a.SaveWindowSize(int(r.Right-r.Left), int(r.Bottom-r.Top))
				}
			}
		case 3, 0x216:
			if a.view != nil && a.ready {
				_ = a.view.NotifyParentWindowPositionChanged()
			}
		case 2:
			call(shell, "Shell_NotifyIconW", 2, ptr(&a.tray))
			call(user, "PostQuitMessage", 0)
			return 0
		case wmHide:
			a.hide()
			return 0
		case wmExit:
			a.command(idExit)
			return 0
		case wmTray:
			if l&0xffff == 0x0205 || l&0xffff == 0x007b {
				a.menu()
			} else if l&0xffff == 0x0202 || l&0xffff == 0x0203 {
				a.show()
			}
			return 0
		}
		if m == a.taskbar && a.taskbar != 0 {
			a.addTray()
			return 0
		}
	}
	return call(user, "DefWindowProcW", h, uintptr(m), w, l)
}
func main() {
	if selfupdate.HandleHelper() {
		return
	}
	if supervise() {
		return
	}
	runtime.LockOSThread()
	if v, e := webviewloader.GetInstalledVersion(); e != nil || v == "" {
		if box(0, "lanNet", "Для встроенного окна требуется Microsoft Edge WebView2 Runtime. Открыть страницу установки?", 0x24) == 6 {
			_ = desktop.Open("https://developer.microsoft.com/microsoft-edge/webview2/")
		}
		return
	}
	w := &window{}
	win = w
	a, e := desktop.New(func() { call(user, "PostMessageW", w.hwnd, wmHide, 0, 0) }, func() { call(user, "PostMessageW", w.hwnd, wmExit, 0, 0) })
	if e != nil {
		box(0, "lanNet", e.Error(), 0x10)
		return
	}
	defer a.Close()
	w.a = a
	inst := call(kernel, "GetModuleHandleW", 0)
	w.icon = call(user, "LoadIconW", inst, 1)
	if w.icon == 0 {
		w.icon = call(user, "LoadIconW", 0, 32512)
	}
	class := str("TGTunnelWebViewWindow")
	wc := wndClass{Size: uint32(unsafe.Sizeof(wndClass{})), Proc: syscall.NewCallback(proc), Instance: inst, Icon: w.icon, SmallIcon: w.icon, Cursor: call(user, "LoadCursorW", 0, 32512), Background: 6, Class: class}
	if call(user, "RegisterClassExW", ptr(&wc)) == 0 {
		box(0, "lanNet", "Не удалось зарегистрировать окно", 0x10)
		return
	}
	title := str("lanNet — " + version.Current)
	width, height := a.WindowSize()
	// Keep the remembered dimensions on the current screen.
	sw, sh := int(call(user, "GetSystemMetrics", 0)), int(call(user, "GetSystemMetrics", 1))
	if sw > 0 && width > sw {
		width = sw
	}
	if sh > 0 && height > sh {
		height = sh
	}
	w.hwnd = call(user, "CreateWindowExW", 0, ptr(class), ptr(title), 0x02CF0000, 0x80000000, 0x80000000, uintptr(width), uintptr(height), 0, 0, inst, 0)
	runtime.KeepAlive(class)
	runtime.KeepAlive(title)
	if w.hwnd == 0 {
		box(0, "lanNet", "Не удалось создать окно", 0x10)
		return
	}
	w.taskbar = uint32(call(user, "RegisterWindowMessageW", ptr(str("TaskbarCreated"))))
	w.addTray()
	if desktop.StartMinimized(){w.hide()}else{call(user, "ShowWindow", w.hwnd, 5)}
	call(user, "UpdateWindow", w.hwnd)
	view := edge.NewChromium()
	w.view = view
	if dir, e := os.UserConfigDir(); e == nil {
		view.DataPath = filepath.Join(dir, "tg-tunnel", "webview2")
	}
	view.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	if !view.Embed(w.hwnd) {
		box(w.hwnd, "lanNet", "Не удалось открыть встроенную панель WebView2", 0x10)
		call(user, "DestroyWindow", w.hwnd)
		return
	}
	w.ready = true
	if s, e := view.GetSettings(); e == nil {
		_ = s.PutAreDefaultContextMenusEnabled(false)
		_ = s.PutAreDevToolsEnabled(false)
		_ = s.PutIsStatusBarEnabled(false)
		_ = s.PutAreBrowserAcceleratorKeysEnabled(false)
		_ = s.PutAreHostObjectsAllowed(false)
	}
	if c := view.GetController().GetICoreWebView2Controller2(); c != nil {
		_ = c.PutDefaultBackgroundColor(edge.COREWEBVIEW2_COLOR{A: 255, R: 16, G: 20, B: 28})
	}
	view.Resize()
	view.Navigate(a.Panel.URL)
	a.StartChecks()
 for _,arg:=range os.Args {if arg=="--start-vpn-elevated" {go func(){_ = a.Modes.StartMode("general")}();break}}
	var m msg
	for {
		r := call(user, "GetMessageW", ptr(&m), 0, 0, 0)
		if int32(r) == -1 {
			os.Exit(1)
		}
		if int32(r) == 0 {
			break
		}
		call(user, "TranslateMessage", ptr(&m))
		call(user, "DispatchMessageW", ptr(&m))
	}
}
