//go:build !windows

package desktop

import "testing"

// Without a native window API the app must fall back to Wails' own placement, so
// every native hook has to say "no opinion" rather than invent geometry.
func TestPlatformsWithoutNativeWindowHooksDeferToWails(t *testing.T) {
	if nativeWindowIsMinimised(nil) {
		t.Error("a window is never reported as minimised without a native query")
	}
	nativeSetCompactFrame(nil, true, 480, 106) // must not panic
	if x, y, ok := nativeCompactPosition(10, 20, 480, 106, true); ok || x != 0 || y != 0 {
		t.Errorf("no native compact position: %d,%d,%t", x, y, ok)
	}
	if _, _, _, _, ok := nativeManagerGeometry(1, 2, 900, 600, 800, 520, true); ok {
		t.Error("no native manager geometry")
	}
	host := wailsWindow{}
	if host.IsMinimised() {
		t.Error("the production host reports the native answer")
	}
	if x, y, ok := host.CompactPosition(1, 2, 3, 4, true); ok || x != 0 || y != 0 {
		t.Errorf("the production host passes the native compact position through: %d,%d,%t", x, y, ok)
	}
	if _, _, _, _, ok := host.ManagerGeometry(1, 2, 900, 600, 800, 520, true); ok {
		t.Error("the production host passes the native geometry through")
	}
	host.SetCompactFrame(true, 480, 106)
	nativeSetSplashFrame(nil, true) // must not panic
	host.SetSplashFrame(false, 800, 600)
	if nativeSplashStyle() != splashNone {
		t.Error("only Windows shows the startup card in a borderless window")
	}
}
