//go:build windows

package desktop

import "testing"

func TestCompactShowPolicyDoesNotActivateWindow(t *testing.T) {
	const noActivate = uintptr(0x0010)
	if showNoActivate != 4 {
		t.Fatalf("unexpected SW_SHOWNOACTIVATE value: %d", showNoActivate)
	}
	if noActivateFlags&noActivate == 0 {
		t.Fatalf("compact show flags must include SWP_NOACTIVATE: %#x", noActivateFlags)
	}
}

func TestWindowHandleCallbackTableStability(t *testing.T) {
	// Calling testDeskWindowHandle and nativeWindowIsMinimised thousands of times
	// must NOT exhaust the Go Windows runtime callback table (limit 2000).
	for i := 0; i < 5000; i++ {
		_ = testDeskWindowHandle()
		_ = nativeWindowIsMinimised(nil)
	}
}

func TestNativeManagerGeometryCentersAndClamps(t *testing.T) {
	x, y, width, height, ok := nativeManagerGeometry(0, 0, 1250, 825, 920, 560, false)
	if !ok {
		t.Fatal("expected manager geometry to resolve against a monitor")
	}
	if x < 0 || y < 0 || width <= 0 || height <= 0 {
		t.Fatalf("default manager geometry was not centred: x=%d y=%d %dx%d", x, y, width, height)
	}
	clampedX, clampedY, _, _, ok := nativeManagerGeometry(-100000, 100000, 1250, 825, 920, 560, true)
	if !ok {
		t.Fatal("expected stale geometry to resolve to the nearest monitor")
	}
	if clampedX == -100000 || clampedY == 100000 {
		t.Fatalf("stale off-screen geometry was not clamped: x=%d y=%d", clampedX, clampedY)
	}
}

func TestNativeCompactPosition(t *testing.T) {
	// First default placement (not persisted) must position at bottom-left, not top-left (0, 0)
	x, y, ok := nativeCompactPosition(0, 0, 480, 106, false)
	if !ok {
		t.Fatal("expected nativeCompactPosition to succeed")
	}
	if y <= 50 {
		t.Fatalf("expected compact widget to default to bottom of screen (y > 50), got x=%d, y=%d", x, y)
	}
	if x < 12 {
		t.Fatalf("expected compact widget margin x >= 12, got x=%d", x)
	}
}
