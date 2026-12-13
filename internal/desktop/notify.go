package desktop

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// trayNoticeTitle and trayNoticeBody are shown when TestDesk leaves the screen
// for the tray. A person who closes or minimises the window may not know the
// program is still running, or where to find it to quit.
const trayNoticeTitle = "TestDesk is still running"

func trayNoticeBody(goos string) string {
	switch goos {
	case "windows":
		return "TestDesk is in the background. Find its icon under the ^ hidden icons in the taskbar. To quit, right-click that icon and choose Exit TestDesk."
	case "darwin":
		return "TestDesk is in the background. Find its icon in the menu bar. To quit, click that icon and choose Exit TestDesk."
	default:
		return "TestDesk is in the background. Find its icon in the system tray. To quit, open that icon's menu and choose Exit TestDesk."
	}
}

// showDesktopNotice is the seam between the app and the operating system's
// notification service. Delivery is best effort: a machine with notifications
// switched off, or without a notification service, simply shows nothing.
var showDesktopNotice = sendNativeNotification

// currentOS is the platform whose wording the notice uses.
var currentOS = runtime.GOOS

// markLeftByPerson records that a person has just sent TestDesk away from the
// screen (closing the window, minimising it, closing the controller). The tray
// notice is shown when TestDesk actually reaches the tray, which may be a moment
// later: minimising first hands over to the controller, and the controller can
// hide itself once nothing is running.
func (a *App) markLeftByPerson() {
	a.mu.Lock()
	a.trayNoticePending = true
	a.mu.Unlock()
}

// clearTrayNotice forgets a pending notice because the window is back.
func (a *App) clearTrayNotice() {
	a.mu.Lock()
	a.trayNoticePending = false
	a.mu.Unlock()
}

// announceTray shows the notice if a person caused the window to hide and the
// tray is there to find it in. It never blocks the window change.
func (a *App) announceTray() {
	a.mu.Lock()
	pending := a.trayNoticePending
	a.trayNoticePending = false
	a.mu.Unlock()
	if !pending || !a.hasTray() {
		return
	}
	body := trayNoticeBody(currentOS)
	go func() { _ = showDesktopNotice(trayNoticeTitle, body) }()
}

// Argument builders for the notification programs used off Windows. They are
// plain functions so that quoting is tested on every platform.

func appleScriptQuote(text string) string {
	text = strings.ReplaceAll(text, `\`, `\\`)
	text = strings.ReplaceAll(text, `"`, `\"`)
	return `"` + text + `"`
}

func darwinNotifyArgs(title string, body string) []string {
	return []string{"-e", fmt.Sprintf("display notification %s with title %s", appleScriptQuote(body), appleScriptQuote(title))}
}

func linuxNotifyArgs(title string, body string) []string {
	return []string{"--app-name=TestDesk", "--urgency=low", "--expire-time=10000", "--", title, body}
}

func runNotifier(program string, args ...string) error {
	path, err := exec.LookPath(program)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, path, args...).Run()
}
