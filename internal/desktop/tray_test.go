//go:build !darwin

package desktop

import (
	"testing"
	"time"
)

// Clicks on a tray menu entry become app actions, and the forwarder ends when
// the menu is torn down and its channel closes.
func TestTrayClicksAreForwardedUntilTheMenuCloses(t *testing.T) {
	app, host := newWindowApp(t, "manager_hidden")
	tray := &trayService{app: app}
	clicks := make(chan struct{})
	tray.forward(clicks, trayOpenManager)
	clicks <- struct{}{}
	close(clicks)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !host.did("show") {
		time.Sleep(10 * time.Millisecond)
	}
	if !host.did("show") {
		t.Fatalf("a click never reached the app:\n%s", host.log())
	}
}

func TestTrayRefusesToStartWithoutAnApp(t *testing.T) {
	if _, err := startNativeTray(nil); err == nil {
		t.Fatal("a tray with no app has nothing to control")
	}
}

func TestATrayThatNeverReportedReadyIsNotAvailable(t *testing.T) {
	tray := &trayService{ready: make(chan struct{})}
	if tray.available() {
		t.Fatal("the tray is only available once its menu is ready")
	}
}
