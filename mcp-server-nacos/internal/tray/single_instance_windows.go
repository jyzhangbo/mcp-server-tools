//go:build windows

package tray

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32SI             = windows.NewLazySystemDLL("user32.dll")
	procFindWindowW      = user32SI.NewProc("FindWindowW")
	procShowWindow       = user32SI.NewProc("ShowWindow")
	procSetForegroundWin = user32SI.NewProc("SetForegroundWindow")
)

const swRestore = 9

// AcquireSingleInstance creates a named Windows mutex.
// If another instance already holds it, it attempts to bring windowTitle to the foreground.
func AcquireSingleInstance(mutexName, windowTitle string) (release func(), alreadyRunning bool) {
	namePtr, err := syscall.UTF16PtrFromString(mutexName)
	if err != nil {
		return func() {}, false
	}
	handle, err := windows.CreateMutex(nil, false, namePtr)
	if err != nil {
		if err == windows.ERROR_ALREADY_EXISTS {
			if handle != 0 {
				_ = windows.CloseHandle(handle)
			}
			focusWindowByTitle(windowTitle)
			return func() {}, true
		}
		return func() {}, false
	}
	return func() {
		_ = windows.CloseHandle(handle)
	}, false
}

func focusWindowByTitle(title string) {
	tPtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(tPtr)))
	if hwnd != 0 {
		procShowWindow.Call(hwnd, swRestore)
		procSetForegroundWin.Call(hwnd)
	}
}
