//go:build windows

package tray

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type Callbacks struct {
	OnShow      func()
	OnQuit      func()
	StatusLabel func() string
}

const (
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmUser        = 0x0400
	wmTrayIcon    = wmUser + 1
	wmLButtonUp   = 0x0202
	wmLButtonDbl  = 0x0203
	wmRButtonUp   = 0x0205
	nifMessage    = 0x00000001
	nifIcon       = 0x00000002
	nifTip        = 0x00000004
	nimAdd        = 0x00000000
	nimDelete     = 0x00000002
	imageIcon     = 1
	lrLoadFromFil = 0x0010
	lrDefaultSize = 0x0040
	mfString      = 0x00000000
	mfGrayed      = 0x00000001
	mfSeparator   = 0x00000800
	tpmBottomAlig = 0x0020
	tpmLeftAlign  = 0x0000
	tpmRightBtn   = 0x0002

	menuIDShow = 1001
	menuIDQuit = 1002
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procPostMessageW     = user32.NewProc("PostMessageW")
	procLoadImageW       = user32.NewProc("LoadImageW")
	procDestroyIcon      = user32.NewProc("DestroyIcon")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenuW      = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type point struct{ x, y int32 }

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uTimeout         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

var (
	trayMu sync.Mutex
	active *trayInstance
)

type trayInstance struct {
	hwnd      uintptr
	hIcon     uintptr
	callbacks Callbacks
	iconFile  string
	done      chan struct{}
}

func Start(iconBytes []byte, tooltip string, cb Callbacks) (func(), error) {
	ready := make(chan error, 1)
	done := make(chan struct{})

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)

		tmpIcon := filepath.Join(os.TempDir(), "mcp-server-nacos-tray.ico")
		_ = os.WriteFile(tmpIcon, iconBytes, 0o600)
		defer os.Remove(tmpIcon)

		hInstance, _, _ := procGetModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString("McpServerNacosTrayClass")
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   syscall.NewCallback(trayWndProc),
			hInstance:     hInstance,
			lpszClassName: className,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

		hwnd, _, err := procCreateWindowExW.Call(
			0,
			uintptr(unsafe.Pointer(className)),
			uintptr(unsafe.Pointer(className)),
			0, 0, 0, 0, 0, 0, 0, hInstance, 0,
		)
		if hwnd == 0 {
			ready <- err
			return
		}

		iconPathPtr, _ := syscall.UTF16PtrFromString(tmpIcon)
		hIcon, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(iconPathPtr)), imageIcon, 0, 0, lrLoadFromFil|lrDefaultSize)

		var nid notifyIconDataW
		nid.cbSize = uint32(unsafe.Sizeof(nid))
		nid.hWnd = hwnd
		nid.uID = 1
		nid.uFlags = nifMessage | nifIcon | nifTip
		nid.uCallbackMessage = wmTrayIcon
		nid.hIcon = hIcon
		tipUTF16, _ := syscall.UTF16FromString(tooltip)
		copy(nid.szTip[:], tipUTF16)

		procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))

		inst := &trayInstance{
			hwnd:      hwnd,
			hIcon:     hIcon,
			callbacks: cb,
			iconFile:  tmpIcon,
			done:      done,
		}
		trayMu.Lock()
		active = inst
		trayMu.Unlock()

		ready <- nil

		var m msg
		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}

		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		if hIcon != 0 {
			procDestroyIcon.Call(hIcon)
		}
		trayMu.Lock()
		if active == inst {
			active = nil
		}
		trayMu.Unlock()
	}()

	if err := <-ready; err != nil {
		return func() {}, err
	}

	stop := func() {
		trayMu.Lock()
		inst := active
		trayMu.Unlock()
		if inst != nil && inst.hwnd != 0 {
			procPostMessageW.Call(inst.hwnd, wmDestroy, 0, 0)
			<-inst.done
		}
	}
	return stop, nil
}

func trayWndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case wmTrayIcon:
		switch uint32(lParam) {
		case wmLButtonDbl, wmLButtonUp:
			trayMu.Lock()
			inst := active
			trayMu.Unlock()
			if inst != nil && inst.callbacks.OnShow != nil {
				go inst.callbacks.OnShow()
			}
		case wmRButtonUp:
			showContextMenu(hwnd)
		}
		return 0
	case wmCommand:
		id := uint32(wParam & 0xffff)
		trayMu.Lock()
		inst := active
		trayMu.Unlock()
		if inst != nil {
			switch id {
			case menuIDShow:
				if inst.callbacks.OnShow != nil {
					go inst.callbacks.OnShow()
				}
			case menuIDQuit:
				if inst.callbacks.OnQuit != nil {
					go inst.callbacks.OnQuit()
				}
			}
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return ret
}

func showContextMenu(hwnd uintptr) {
	trayMu.Lock()
	inst := active
	trayMu.Unlock()

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	statusText := "MCP 服务运行中"
	if inst != nil && inst.callbacks.StatusLabel != nil {
		statusText = inst.callbacks.StatusLabel()
	}
	appendMenuItem(hMenu, mfString|mfGrayed, 0, statusText)
	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString, menuIDShow, "打开主界面")
	appendMenuItem(hMenu, mfString, menuIDQuit, "退出程序")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWin.Call(hwnd)
	procTrackPopupMenu.Call(hMenu, tpmBottomAlig|tpmLeftAlign|tpmRightBtn, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
}

func appendMenuItem(hMenu uintptr, flags uint32, id uintptr, text string) {
	var ptr uintptr
	if text != "" {
		u16, _ := syscall.UTF16PtrFromString(text)
		ptr = uintptr(unsafe.Pointer(u16))
	}
	procAppendMenuW.Call(hMenu, uintptr(flags), id, ptr)
}
