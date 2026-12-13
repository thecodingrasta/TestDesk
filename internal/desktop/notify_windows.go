//go:build windows

package desktop

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"syscall"
	"unsafe"

	xwindows "golang.org/x/sys/windows"
)

// The tray icon belongs to getlantern/systray, which keeps its handle private.
// A balloon is raised by modifying that icon, so the icon is found the way the
// library registers it: a hidden window of class "SystrayClass" in this process,
// carrying icon ID 100. A test starts the real tray and fails if the library
// changes either value.
const (
	systrayWindowClass = "SystrayClass"
	systrayIconID      = 100

	nimModify     = 0x1
	nifInfo       = 0x10
	niifInfo      = 0x1
	niifUser      = 0x4
	niifLargeIcon = 0x20
)

var (
	shell32         = syscall.NewLazyDLL("shell32.dll")
	shellNotifyIcon = shell32.NewProc("Shell_NotifyIconW")
	extractIconW    = shell32.NewProc("ExtractIconW")
	appIconOnce     sync.Once
	appIconHandle   xwindows.Handle
)

// applicationIcon returns TestDesk's own icon, so the notice carries the brand
// rather than a generic information mark. It is loaded once and kept for the life
// of the process, because Windows draws the balloon after the call returns.
func applicationIcon() xwindows.Handle {
	appIconOnce.Do(func() {
		path, err := os.Executable()
		if err != nil {
			return
		}
		name, err := xwindows.UTF16PtrFromString(path)
		if err != nil {
			return
		}
		// A result of 0 or 1 means the file has no icon.
		if icon, _, _ := extractIconW.Call(0, uintptr(unsafe.Pointer(name)), 0); icon > 1 {
			appIconHandle = xwindows.Handle(icon)
		}
	})
	return appIconHandle
}

// notifyIconData is NOTIFYICONDATAW. getlantern/systray declares the same record
// with the timeout/version union as two fields, which shifts every field after it
// by four bytes; its icon calls never reach those fields, a balloon does.
type notifyIconData struct {
	Size                       uint32
	Wnd                        xwindows.Handle
	ID, Flags, CallbackMessage uint32
	Icon                       xwindows.Handle
	Tip                        [128]uint16
	State, StateMask           uint32
	Info                       [256]uint16
	TimeoutOrVersion           uint32
	InfoTitle                  [64]uint16
	InfoFlags                  uint32
	GuidItem                   xwindows.GUID
	BalloonIcon                xwindows.Handle
}

var (
	trayWindowMu     sync.Mutex
	trayWindowResult xwindows.HWND
	trayWindowPID    uint32
	trayWindowScan   = syscall.NewCallback(func(hwnd xwindows.HWND, _ uintptr) uintptr {
		var pid uint32
		if _, err := xwindows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid != trayWindowPID {
			return 1
		}
		class := make([]uint16, 64)
		length, err := xwindows.GetClassName(hwnd, &class[0], int32(len(class)))
		if err != nil || length == 0 {
			return 1
		}
		if xwindows.UTF16ToString(class[:length]) == systrayWindowClass {
			trayWindowResult = hwnd
			return 0
		}
		return 1
	})
)

// findTrayWindow returns this process's systray window, or an error if the tray
// is not running.
func findTrayWindow() (xwindows.HWND, error) {
	trayWindowMu.Lock()
	defer trayWindowMu.Unlock()
	trayWindowResult = 0
	trayWindowPID = uint32(os.Getpid())
	// EnumWindows reports an error when the callback stops the scan early, so
	// the result, not the error, says whether the window was found.
	_ = xwindows.EnumWindows(trayWindowScan, nil)
	if trayWindowResult == 0 {
		return 0, errors.New("the tray window is not running")
	}
	return trayWindowResult, nil
}

func copyUTF16(dst []uint16, text string) {
	encoded, err := xwindows.UTF16FromString(text)
	if err != nil {
		encoded = []uint16{0}
	}
	if len(encoded) > len(dst) {
		encoded = append(encoded[:len(dst)-1], 0)
	}
	copy(dst, encoded)
}

// sendNativeNotification raises a notification from TestDesk's own tray icon, so
// Windows attributes it to TestDesk and files it under its icon.
func sendNativeNotification(title string, body string) error {
	hwnd, err := findTrayWindow()
	if err != nil {
		return err
	}
	data := notifyIconData{Wnd: xwindows.Handle(hwnd), ID: systrayIconID, Flags: nifInfo, InfoFlags: niifInfo}
	if icon := applicationIcon(); icon != 0 {
		data.InfoFlags, data.BalloonIcon = niifUser|niifLargeIcon, icon
	}
	data.Size = uint32(unsafe.Sizeof(data))
	copyUTF16(data.InfoTitle[:], title)
	copyUTF16(data.Info[:], body)
	if result, _, callErr := shellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&data))); result == 0 {
		return fmt.Errorf("Shell_NotifyIcon refused the notification: %w", callErr)
	}
	return nil
}
