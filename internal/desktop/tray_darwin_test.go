//go:build darwin

package desktop

import (
	"testing"
	"time"
)

// The status item reports a chosen entry as an integer from Objective-C. These
// tests cover the Go side of that hand-off, which AppKit cannot be asked to
// exercise on a runner without a menu bar session.

func TestStatusItemChoicesReachTheApp(t *testing.T) {
	app, host := newWindowApp(t, "manager_hidden")
	tray := &trayService{app: app, ready: make(chan struct{}), failed: make(chan struct{})}
	tray.handleCommand(int(trayOpenManager))
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !host.did("show") {
		time.Sleep(10 * time.Millisecond)
	}
	if !host.did("show") {
		t.Fatalf("a status item choice never reached the app:\n%s", host.log())
	}
}

func TestAStoppedStatusItemIgnoresChoices(t *testing.T) {
	app, host := newWindowApp(t, "manager_hidden")
	tray := &trayService{app: app}
	tray.stopped.Store(true)
	tray.handleCommand(int(trayQuit))
	if host.did("quit") {
		t.Fatal("a status item that was stopped must not act")
	}
	if tray.available() {
		t.Fatal("a stopped status item is not available")
	}
}

func TestStatusItemRefusesToStartWithoutAnApp(t *testing.T) {
	if _, err := startNativeTray(nil); err == nil {
		t.Fatal("a status item with no app has nothing to control")
	}
}

func TestAStatusItemThatNeverReportedReadyIsNotAvailable(t *testing.T) {
	tray := &trayService{ready: make(chan struct{})}
	if tray.available() {
		t.Fatal("the status item is only available once the menu is ready")
	}
}
