//go:build windows && !headless

package main

import (
	_ "embed"
	"errors"
	"log"
	"runtime"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

//go:embed resources/icon.png
var trayIcon []byte

// The notification-area registration, rather than the icon's position, tells
// us whether the window can be hidden safely. Icons can live in the overflow.
func installCloseToTray(window *mygo.Window, enabled func() bool, reopen func()) func() bool {
	var remove func()
	clearTray := func() {
		if remove != nil {
			remove()
			remove = nil
		}
	}
	var trayUnavailable bool
	window.OnShow(clearTray)
	window.OnClosed(clearTray)
	return func() bool {
		if trayUnavailable || !enabled() {
			return false
		}
		if remove != nil {
			return true
		}
		var err error
		remove, err = registerWindowTray(window, reopen)
		if err != nil {
			trayUnavailable = true
			log.Print(err)
			_ = trayUnavailableEvent.Emit(window, "无法收进系统托盘。再次关闭窗口可退出 VibeDeck。")
			return true // preserve the prior visible fallback on the first close
		}
		window.Hide()
		return true
	}
}

const (
	trayID              = 1
	trayCallbackMessage = 0x80d0 // WM_APP + 0xd0
	trayAdd             = 0
	trayDelete          = 2
	traySetVersion      = 4
	trayVersion4        = 4
	trayNotifyMessage   = 0x01
	trayNotifyIcon      = 0x02
	trayNotifyTip       = 0x04
	trayNotifyShowTip   = 0x80
	trayWindowDestroy   = 0x0082 // WM_NCDESTROY
	trayLeftButtonUp    = 0x0202
	trayRightButtonUp   = 0x0205
	trayContextMenu     = 0x007b
	traySelect          = 0x0400 // NIN_SELECT
	trayKeyboardSelect  = 0x0401 // NIN_KEYSELECT
)

// trayNotification matches the Unicode NOTIFYICONDATA structure.
type trayNotification struct {
	Size            uint32
	Window          uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUID            windows.GUID
	BalloonIcon     uintptr
}

var (
	trayNotify           = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	trayUser32           = windows.NewLazySystemDLL("user32.dll")
	trayCreateIcon       = trayUser32.NewProc("CreateIconFromResourceEx")
	trayDestroyIcon      = trayUser32.NewProc("DestroyIcon")
	trayRegisterMessage  = trayUser32.NewProc("RegisterWindowMessageW")
	trayComCtl           = windows.NewLazySystemDLL("comctl32.dll")
	traySetSubclass      = trayComCtl.NewProc("SetWindowSubclass")
	trayRemoveSubclass   = trayComCtl.NewProc("RemoveWindowSubclass")
	trayDefSubclass      = trayComCtl.NewProc("DefSubclassProc")
	traySubclassCallback uintptr // allocated once on the UI thread
	trayShellRestart     uintptr
	windowTrays          = map[uintptr]*windowTray{} // only accessed on MyGo's UI thread
)

type windowTray struct {
	data   trayNotification
	reopen func()
	menu   *mygo.Menu
	modern bool
}

func registerWindowTray(window *mygo.Window, reopen func()) (func(), error) {
	handle := window.NativeHandle()
	if handle == 0 {
		return nil, errors.New("系统托盘不可用：窗口未就绪")
	}
	icon, _, _ := trayCreateIcon.Call(uintptr(unsafe.Pointer(&trayIcon[0])), uintptr(len(trayIcon)), 1, 0x00030000, 32, 32, 0)
	runtime.KeepAlive(trayIcon)
	if icon == 0 {
		return nil, errors.New("系统托盘不可用：图标无法加载")
	}
	t := &windowTray{
		data: trayNotification{
			Window: handle, ID: trayID, Icon: icon, CallbackMessage: trayCallbackMessage,
			Flags: trayNotifyMessage | trayNotifyIcon | trayNotifyTip | trayNotifyShowTip,
		},
		reopen: reopen,
		menu: mygo.NewMenu([]*mygo.MenuItem{
			{Label: "打开 VibeDeck", Click: func(*mygo.MenuItem, *mygo.Window) { reopen() }},
			mygo.Separator(),
			{Label: "退出 VibeDeck", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
		}),
	}
	t.data.Size = uint32(unsafe.Sizeof(t.data))
	copy(t.data.Tip[:len(t.data.Tip)-1], windows.StringToUTF16(mygo.App.Name()))
	if traySubclassCallback == 0 {
		traySubclassCallback = windows.NewCallback(handleWindowTrayMessage)
		trayShellRestart, _, _ = trayRegisterMessage.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TaskbarCreated"))))
	}
	if ok, _, _ := traySetSubclass.Call(handle, traySubclassCallback, trayID, 0); ok == 0 {
		trayDestroyIcon.Call(icon)
		return nil, errors.New("系统托盘不可用：窗口无法接收托盘事件")
	}
	windowTrays[handle] = t
	if !t.add() {
		t.remove()
		return nil, errors.New("系统托盘不可用：Windows 拒绝注册图标")
	}
	return t.remove, nil
}

// Only the explicitly tagged desktop smoke build can replace this call.
var notifyTrayShell = notifyWindowsTrayShell

func notifyWindowsTrayShell(op uintptr, data *trayNotification) bool {
	ok, _, _ := trayNotify.Call(op, uintptr(unsafe.Pointer(data)))
	return ok != 0
}

func (t *windowTray) notify(op uintptr) bool { return notifyTrayShell(op, &t.data) }

func (t *windowTray) add() bool {
	if !t.notify(trayAdd) {
		return false
	}
	t.data.Version = trayVersion4
	t.modern = t.notify(traySetVersion)
	return true
}

func (t *windowTray) remove() {
	handle := t.data.Window
	if handle == 0 {
		return
	}
	delete(windowTrays, handle)
	trayRemoveSubclass.Call(handle, traySubclassCallback, trayID)
	t.notify(trayDelete)
	trayDestroyIcon.Call(t.data.Icon)
	t.data.Window = 0
}

func handleWindowTrayMessage(handle, message, wParam, lParam, _, _ uintptr) uintptr {
	if t := windowTrays[handle]; t != nil {
		switch message {
		case trayCallbackMessage:
			event := uint16(lParam)
			if t.modern && uint16(lParam>>16) == trayID {
				switch event {
				case trayLeftButtonUp, traySelect, trayKeyboardSelect:
					t.reopen()
				case trayContextMenu:
					t.menu.Popup(nil)
				}
			} else if !t.modern && wParam == trayID {
				switch event {
				case trayLeftButtonUp:
					t.reopen()
				case trayRightButtonUp:
					t.menu.Popup(nil)
				}
			}
			return 0
		case trayWindowDestroy:
			t.remove()
		default:
			if trayShellRestart != 0 && message == trayShellRestart && !t.add() {
				// Always give the user their window back if the shell can't restore its icon.
				t.reopen()
			}
		}
	}
	result, _, _ := trayDefSubclass.Call(handle, message, wParam, lParam)
	return result
}
