package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/prefs"
)

// fakeWindow is a windowHost that records what the app asked of the window and
// answers geometry questions from fields a test can set.
type fakeWindow struct {
	mu         sync.Mutex
	calls      []string
	width      int
	height     int
	x          int
	y          int
	maximised  bool
	minimised  bool
	screens    []screenInfo
	screensErr error

	// nativeManager and nativeCompact stand in for the Windows monitor work
	// areas. nil means the platform offers none, as on Linux and macOS.
	nativeManager *[4]int
	nativeCompact *[2]int
}

func (f *fakeWindow) record(format string, args ...interface{}) {
	f.mu.Lock()
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
	f.mu.Unlock()
}

func (f *fakeWindow) log() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, "\n")
}

func (f *fakeWindow) did(call string) bool {
	for _, line := range strings.Split(f.log(), "\n") {
		if line == call || strings.HasPrefix(line, call+" ") {
			return true
		}
	}
	return false
}

func (f *fakeWindow) Show()           { f.record("show") }
func (f *fakeWindow) Hide()           { f.record("hide") }
func (f *fakeWindow) Center()         { f.record("center") }
func (f *fakeWindow) Minimise()       { f.record("minimise") }
func (f *fakeWindow) Unminimise()     { f.record("unminimise") }
func (f *fakeWindow) Maximise()       { f.record("maximise") }
func (f *fakeWindow) Unmaximise()     { f.record("unmaximise") }
func (f *fakeWindow) ToggleMaximise() { f.record("toggle-maximise") }
func (f *fakeWindow) IsMaximised() bool {
	return f.maximised
}
func (f *fakeWindow) SetSize(w, h int) {
	f.record("size %dx%d", w, h)
	f.width, f.height = w, h
}
func (f *fakeWindow) Size() (int, int)    { return f.width, f.height }
func (f *fakeWindow) SetMinSize(w, h int) { f.record("min %dx%d", w, h) }
func (f *fakeWindow) SetMaxSize(w, h int) { f.record("max %dx%d", w, h) }
func (f *fakeWindow) SetPosition(x, y int) {
	f.record("pos %d,%d", x, y)
	f.x, f.y = x, y
}
func (f *fakeWindow) Position() (int, int)           { return f.x, f.y }
func (f *fakeWindow) SetAlwaysOnTop(on bool)         { f.record("ontop %t", on) }
func (f *fakeWindow) Screens() ([]screenInfo, error) { return f.screens, f.screensErr }
func (f *fakeWindow) Emit(event string, data ...interface{}) {
	f.record("emit %s %v", event, data)
}
func (f *fakeWindow) Quit()             { f.record("quit") }
func (f *fakeWindow) IsMinimised() bool { return f.minimised }
func (f *fakeWindow) SetCompactFrame(compact bool, w, h int) {
	f.record("frame compact=%t %dx%d", compact, w, h)
}
func (f *fakeWindow) SetSplashFrame(on bool, w, h int) {
	f.record("splash-frame on=%t %dx%d", on, w, h)
}
func (f *fakeWindow) ShowCompact(activate bool) { f.record("show-compact activate=%t", activate) }
func (f *fakeWindow) ShowManagerInBackground()  { f.record("show-background") }
func (f *fakeWindow) CompactPosition(int, int, int, int, bool) (int, int, bool) {
	if f.nativeCompact == nil {
		return 0, 0, false
	}
	return f.nativeCompact[0], f.nativeCompact[1], true
}
func (f *fakeWindow) ManagerGeometry(int, int, int, int, int, int, bool) (int, int, int, int, bool) {
	if f.nativeManager == nil {
		return 0, 0, 0, 0, false
	}
	g := f.nativeManager
	return g[0], g[1], g[2], g[3], true
}

// newWindowApp returns an App whose window is a recording fake on a 1920x1080
// primary screen, with its own empty preferences.
func newWindowApp(t *testing.T, mode string) (*App, *fakeWindow) {
	t.Helper()
	isolatedPreferences(t)
	host := &fakeWindow{
		width: 1000, height: 700, x: 40, y: 50,
		screens: []screenInfo{{Width: 1920, Height: 1080, IsPrimary: true}},
	}
	app := &App{ctx: context.Background(), window: host, windowMode: mode, suggestedProjectRoot: t.TempDir()}
	return app, host
}

func TestWindowModesDriveTheWindowAsDocumented(t *testing.T) {
	tests := []struct {
		name       string
		from       string
		request    string
		wantMode   string
		manual     bool
		wantCalls  []string
		wantAbsent []string
	}{
		{
			name: "compact shows the controller and takes focus", from: "manager", request: "compact",
			wantMode: "compact", manual: true,
			wantCalls:  []string{"unmaximise", "frame compact=true 480x106", "max 480x200", "min 480x106", "size 480x106", "show-compact activate=true", "emit testdesk:window-mode [compact]"},
			wantAbsent: []string{"hide"},
		},
		{
			name: "an automatic compact is shown without taking focus", from: "manager_hidden", request: "compact_auto",
			wantMode: "compact", wantCalls: []string{"show-compact activate=false"},
		},
		{
			name: "manager returns from the controller and restores the frame", from: "compact", request: "manager",
			wantMode: "manager", wantCalls: []string{"frame compact=false", "unminimise", "show", "emit testdesk:window-mode [manager]"},
		},
		{
			name: "a background return never activates the window", from: "compact", request: "manager_background",
			wantMode: "manager", wantCalls: []string{"show-background"}, wantAbsent: []string{"show", "unminimise"},
		},
		{
			name: "hidden manager is hidden but remembered as such", from: "manager", request: "manager_hidden",
			wantMode: "manager_hidden", wantCalls: []string{"hide"}, wantAbsent: []string{"show"},
		},
		{
			name: "settings from the manager is a change of view, not a raise", from: "manager", request: "settings",
			wantMode: "settings", wantCalls: []string{"min 640x480", "max 0x0", "ontop false"},
			wantAbsent: []string{"show", "size", "center"},
		},
		{
			name: "setup from the controller leaves the compact frame", from: "compact", request: "setup",
			wantMode: "setup", wantCalls: []string{"frame compact=false", "max 0x0", "show"},
		},
		{
			name: "manager from a page changes the view without raising the window", from: "settings", request: "manager",
			wantMode: "manager", wantCalls: []string{"frame compact=false"}, wantAbsent: []string{"show", "unminimise", "show-background"},
		},
		{
			name: "manager after the startup card restores the frame and never asks for focus", from: "splash", request: "manager",
			wantMode: "manager", wantCalls: []string{"splash-frame on=false", "show-background"}, wantAbsent: []string{"show", "unminimise", "frame compact=false"},
		},
		{
			name: "setup after the startup card restores the frame and stays where it is", from: "splash", request: "setup",
			wantMode: "setup", wantCalls: []string{"splash-frame on=false"}, wantAbsent: []string{"show", "frame compact=false"},
		},
		{
			name: "hide hides", from: "manager", request: "hide", wantMode: "hide", wantCalls: []string{"hide"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app, host := newWindowApp(t, test.from)
			if err := app.SetWindowMode(test.request); err != nil {
				t.Fatal(err)
			}
			if app.windowMode != test.wantMode {
				t.Fatalf("window mode = %q, want %q", app.windowMode, test.wantMode)
			}
			if app.compactManual != test.manual {
				t.Fatalf("compactManual = %t, want %t", app.compactManual, test.manual)
			}
			for _, want := range test.wantCalls {
				if !host.did(want) {
					t.Errorf("window never received %q:\n%s", want, host.log())
				}
			}
			for _, absent := range test.wantAbsent {
				if host.did(absent) {
					t.Errorf("window received %q, which this transition must not do:\n%s", absent, host.log())
				}
			}
		})
	}
}

func TestWindowModeRejectsUnknownModesAndIgnoresAMissingWindow(t *testing.T) {
	app, host := newWindowApp(t, "manager")
	if err := app.SetWindowMode("sideways"); err == nil || !strings.Contains(err.Error(), "sideways") {
		t.Fatalf("unknown mode error = %v", err)
	}

	app.ctx = nil
	host.calls = nil
	for name, call := range map[string]func() error{
		"SetWindowMode":      func() error { return app.SetWindowMode("compact") },
		"ApplyWidgetVisible": func() error { return app.ApplyWidgetVisibility(true) },
		"SetCompactExpanded": func() error { return app.SetCompactExpanded(true) },
		"ResizeWindow":       func() error { return app.ResizeWindow(1200, 800) },
		"CloseWidget":        func() error { return app.CloseWidget() },
	} {
		if err := call(); err != nil {
			t.Errorf("%s without a window: %v", name, err)
		}
	}
	app.WindowMinimise()
	app.WindowToggleMaximise()
	app.WindowClose()
	if size := app.WindowSize(); size["width"] != 0 || size["height"] != 0 {
		t.Errorf("WindowSize without a window = %v", size)
	}
	if got := host.log(); got != "" {
		t.Fatalf("a missing window must not be driven:\n%s", got)
	}
}

func TestManagerRestoresWhereTheUserLeftIt(t *testing.T) {
	tests := []struct {
		name    string
		saved   prefs.WindowGeometry
		native  *[4]int
		screens []screenInfo
		want    []string
		absent  []string
	}{
		{name: "native work area wins", saved: prefs.WindowGeometry{X: 300, Y: 200, Width: 1300, Height: 800, PositionSet: true, Maximised: true},
			native: &[4]int{310, 210, 1290, 790}, want: []string{"size 1290x790", "pos 310,210", "maximise"}, absent: []string{"center"}},
		{name: "a saved place that fits the screen is reused", saved: prefs.WindowGeometry{X: 100, Y: 100, Width: 1300, Height: 800, PositionSet: true},
			want: []string{"size 1300x800", "pos 100,100"}, absent: []string{"center", "maximise"}},
		{name: "a saved place beyond the screen is centred", saved: prefs.WindowGeometry{X: 1500, Y: 900, Width: 1300, Height: 800, PositionSet: true},
			want: []string{"center"}, absent: []string{"pos 1500,900"}},
		{name: "no saved place is centred", saved: prefs.WindowGeometry{Width: 1300, Height: 800}, want: []string{"center"}},
		{name: "no screen information is centred", saved: prefs.WindowGeometry{X: 10, Y: 10, Width: 1300, Height: 800, PositionSet: true},
			screens: []screenInfo{}, want: []string{"center"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app, host := newWindowApp(t, "compact")
			host.nativeManager = test.native
			if test.screens != nil {
				host.screens = test.screens
			}
			app.rememberManager(test.saved)
			if err := app.SetWindowMode("manager"); err != nil {
				t.Fatal(err)
			}
			for _, want := range test.want {
				if !host.did(want) {
					t.Errorf("missing %q:\n%s", want, host.log())
				}
			}
			for _, absent := range test.absent {
				if host.did(absent) {
					t.Errorf("unexpected %q:\n%s", absent, host.log())
				}
			}
		})
	}
}

func TestScreenChoiceForGeometryPrefersTheCurrentThenPrimaryScreen(t *testing.T) {
	app, host := newWindowApp(t, "manager")
	host.screens = []screenInfo{{Width: 800, Height: 600}, {Width: 1920, Height: 1080, IsPrimary: true}, {Width: 1280, Height: 720, IsCurrent: true}}
	if !app.managerGeometryVisibleOnScreen(10, 10, 1200, 700) {
		t.Fatal("1200x700 fits the current 1280x720 screen")
	}
	if !app.managerGeometryVisibleOnScreen(0, 0, 1500, 900) {
		t.Fatal("a window larger than the screen is measured at screen size")
	}
	if app.managerGeometryVisibleOnScreen(200, 100, 1200, 700) {
		t.Fatal("a window starting at 200,100 cannot fit in 1280x720 at 1200x700")
	}
	if app.managerGeometryVisibleOnScreen(-1, 0, 100, 100) {
		t.Fatal("negative origins are never trusted")
	}
	host.screens = []screenInfo{{Width: 800, Height: 600}, {Width: 1920, Height: 1080, IsPrimary: true}}
	if !app.managerGeometryVisibleOnScreen(10, 10, 1800, 1000) {
		t.Fatal("without a current screen the primary one is used")
	}
	host.screensErr = errors.New("no displays")
	if app.managerGeometryVisibleOnScreen(10, 10, 100, 100) {
		t.Fatal("a screen error means the geometry cannot be trusted")
	}
}

func TestCompactControllerPlacement(t *testing.T) {
	t.Run("native work area position", func(t *testing.T) {
		app, host := newWindowApp(t, "compact")
		host.nativeCompact = &[2]int{12, 900}
		app.positionCompact(safeUI(domain.UIConfig{}), 0)
		if !host.did("pos 12,900") {
			t.Fatalf("native position not used:\n%s", host.log())
		}
	})
	t.Run("the remembered spot is reused without a native work area", func(t *testing.T) {
		app, host := newWindowApp(t, "compact")
		app.positionCompact(safeUI(domain.UIConfig{CompactX: 300, CompactY: 400, CompactPositionSet: true}), 106)
		if !host.did("pos 300,400") {
			t.Fatalf("remembered position not used:\n%s", host.log())
		}
	})
	t.Run("the default sits at the bottom left of the current screen", func(t *testing.T) {
		app, host := newWindowApp(t, "compact")
		app.positionCompact(safeUI(domain.UIConfig{}), 106)
		if !host.did("pos 16,918") { // 1080 - 106 - 56
			t.Fatalf("default position wrong:\n%s", host.log())
		}
	})
	t.Run("a tiny screen never pushes it off the top", func(t *testing.T) {
		app, host := newWindowApp(t, "compact")
		host.screens = []screenInfo{{Width: 800, Height: 120, IsCurrent: true}, {Width: 800, Height: 120, IsPrimary: true}}
		app.positionCompact(safeUI(domain.UIConfig{}), 106)
		if !host.did("pos 16,16") {
			t.Fatalf("tiny screen position wrong:\n%s", host.log())
		}
	})
	t.Run("no screens falls back to the corner", func(t *testing.T) {
		app, host := newWindowApp(t, "compact")
		host.screensErr = errors.New("none")
		app.positionCompact(safeUI(domain.UIConfig{}), 106)
		if !host.did("pos 16,16") {
			t.Fatalf("fallback position wrong:\n%s", host.log())
		}
	})
	t.Run("positioning happens once until the position is reset", func(t *testing.T) {
		app, host := newWindowApp(t, "compact")
		ui := safeUI(domain.UIConfig{})
		app.positionCompactOnce(ui, 106)
		app.positionCompactOnce(ui, 106)
		if n := strings.Count(host.log(), "pos "); n != 1 {
			t.Fatalf("positioned %d times, want 1:\n%s", n, host.log())
		}
		app.rememberCompact(77, 88, true)
		if err := app.ResetWidgetPosition(); err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(host.log(), "pos "); n != 2 {
			t.Fatalf("reset must position again, got %d moves:\n%s", n, host.log())
		}
	})
}

func TestWidgetVisibilityFollowsRunsAndTheUsersChoice(t *testing.T) {
	app, host := newWindowApp(t, "manager_hidden")
	app.suggestedProjectRoot = t.TempDir()

	// The default policy shows the widget only while a run is active, so an idle
	// hidden manager stays hidden and leaves the window alone.
	if err := app.ApplyWidgetVisibility(false); err != nil {
		t.Fatal(err)
	}
	if app.windowMode != "manager_hidden" || host.did("show-compact") {
		t.Fatalf("idle app should stay hidden: mode=%s\n%s", app.windowMode, host.log())
	}

	// An open compact controller is repositioned and re-asserted, not re-created.
	app.windowMode = "compact"
	app.compactManual = true
	if err := app.ApplyWidgetVisibility(false); err != nil {
		t.Fatal(err)
	}
	if !host.did("show-compact activate=false") || !host.did("pos") {
		t.Fatalf("an open controller must be kept in place:\n%s", host.log())
	}

	// A manager that is open has nothing to refresh.
	app.windowMode = "manager"
	host.calls = nil
	if err := app.ApplyWidgetVisibility(false); err != nil {
		t.Fatal(err)
	}
	if got := host.log(); got != "" {
		t.Fatalf("manager mode must not be touched:\n%s", got)
	}
}

func TestWindowChromeActionsReachTheWindow(t *testing.T) {
	app, host := newWindowApp(t, "manager")
	app.WindowMinimise()
	app.WindowToggleMaximise()
	if !host.did("minimise") || !host.did("toggle-maximise") {
		t.Fatalf("chrome actions were not forwarded:\n%s", host.log())
	}
	if size := app.WindowSize(); size["width"] != 1000 || size["height"] != 700 {
		t.Fatalf("WindowSize = %v", size)
	}

	for _, test := range []struct {
		mode          string
		width, height int
		wantW, wantH  int
	}{
		{"manager", 10, 10, domain.MinManagerWidth, domain.MinManagerHeight},
		{"manager", 9000, 9000, 2200, 1400},
		{"settings", 10, 10, pageMinWidth, pageMinHeight},
		{"manager", 1234, 777, 1234, 777},
	} {
		app.windowMode = test.mode
		host.calls = nil
		if err := app.ResizeWindow(test.width, test.height); err != nil {
			t.Fatal(err)
		}
		if want := fmt.Sprintf("size %dx%d", test.wantW, test.wantH); !host.did(want) {
			t.Errorf("%s resize %dx%d: want %q:\n%s", test.mode, test.width, test.height, want, host.log())
		}
	}
}

func TestCompactControllerExpandsOnlyWhileCompact(t *testing.T) {
	app, host := newWindowApp(t, "manager")
	if err := app.SetCompactExpanded(true); err != nil || host.did("size 480x200") {
		t.Fatalf("expanding outside compact mode must do nothing (err=%v):\n%s", err, host.log())
	}
	app.windowMode = "compact"
	if err := app.SetCompactExpanded(true); err != nil || !host.did("size 480x200") {
		t.Fatalf("expanded height missing (err=%v):\n%s", err, host.log())
	}
	if err := app.SetCompactExpanded(false); err != nil || !host.did("size 480x106") {
		t.Fatalf("collapsed height missing (err=%v):\n%s", err, host.log())
	}
}

func TestNativeMinimiseHandsOverToTheController(t *testing.T) {
	app, host := newWindowApp(t, "manager")
	if mode, err := app.HandleNativeWindowState(false); err != nil || mode != "" {
		t.Fatalf("a window that is not minimised needs nothing: %q %v", mode, err)
	}
	host.minimised = true
	app.windowMode = "compact"
	if mode, _ := app.HandleNativeWindowState(false); mode != "" {
		t.Fatalf("the controller itself is never converted: %q", mode)
	}
	app.windowMode = "manager"
	mode, err := app.HandleNativeWindowState(true)
	if err != nil {
		t.Fatal(err)
	}
	if mode != "compact" || app.windowMode != "compact" || !host.did("unminimise") {
		t.Fatalf("minimising the manager should open the controller: mode=%q state=%s\n%s", mode, app.windowMode, host.log())
	}
}

func TestClosingTheWindowFollowsTrayAndWidgetPolicy(t *testing.T) {
	app, host := newWindowApp(t, "manager")
	// With no tray the close button ends the program rather than hiding it.
	app.WindowClose()
	if !host.did("quit") {
		t.Fatalf("without a tray, closing must quit:\n%s", host.log())
	}

	ready := make(chan struct{})
	close(ready)
	tray := &trayService{ready: ready}
	tray.stopOnce.Do(func() {}) // the real systray is not running under test
	app.tray = tray
	host.calls = nil
	app.WindowClose()
	if app.windowMode != "manager_hidden" || host.did("quit") {
		t.Fatalf("with a tray, closing hides to the tray: mode=%s\n%s", app.windowMode, host.log())
	}

	app.windowMode = "manager"
	if err := app.CloseWidget(); err != nil || app.windowMode != "manager_hidden" {
		t.Fatalf("CloseWidget: err=%v mode=%s", err, app.windowMode)
	}
	app.WindowQuit()
	if !host.did("quit") {
		t.Fatal("WindowQuit must quit")
	}
}

func TestQuitRemembersWhereTheManagerWasLeft(t *testing.T) {
	app, host := newWindowApp(t, "manager")
	host.x, host.y, host.width, host.height = 120, 90, 1280, 820
	app.Quit()
	if !host.did("quit") {
		t.Fatalf("Quit never reached the window:\n%s", host.log())
	}
	restored := (&App{}).withWindowState(domain.UIConfig{})
	if restored.ManagerWidth != 1280 || restored.ManagerHeight != 820 {
		t.Fatalf("quit did not record the window: %+v", restored)
	}
}

func TestLiveManagerGeometryOnlyReportsTrustworthyReadings(t *testing.T) {
	app, host := newWindowApp(t, "manager")
	host.width, host.height, host.x, host.y = 1300, 800, 100, 60

	geometry, ok := app.liveManagerGeometry()
	if !ok || !geometry.PositionSet || geometry.Width != 1300 || geometry.X != 100 {
		t.Fatalf("a window on screen should be recorded as placed: %+v ok=%t", geometry, ok)
	}

	host.x, host.y = 1500, 900
	if geometry, _ = app.liveManagerGeometry(); geometry.PositionSet {
		t.Fatal("a window partly off the screen must not be recorded as placed")
	}

	host.nativeManager = &[4]int{20, 30, 1250, 790}
	if geometry, _ = app.liveManagerGeometry(); geometry.X != 20 || geometry.Width != 1250 || !geometry.PositionSet {
		t.Fatalf("the native work area should correct the reading: %+v", geometry)
	}

	app.rememberManager(prefs.WindowGeometry{X: 5, Y: 5, Width: 1111, Height: 777, PositionSet: true})
	host.maximised = true
	if geometry, _ = app.liveManagerGeometry(); geometry.Width != 1111 || !geometry.Maximised {
		t.Fatalf("a maximised window keeps its normal size: %+v", geometry)
	}

	host.maximised = false
	host.width = domain.MinManagerWidth - 1
	if _, ok = app.liveManagerGeometry(); ok {
		t.Fatal("a window smaller than the layout supports is not a reading to keep")
	}
	host.width = 1300
	host.minimised = true
	if _, ok = app.liveManagerGeometry(); ok {
		t.Fatal("a minimised window reports meaningless geometry")
	}
}

func TestManagerGeometryIsSavedOnlyOnceItHasSettled(t *testing.T) {
	app, host := newWindowApp(t, "compact")
	app.trackManagerGeometry() // not the manager: ignored
	if app.windows.lastSeen != nil {
		t.Fatal("geometry is only tracked in manager mode")
	}

	app.windowMode = "manager"
	host.width, host.height, host.x, host.y = 1300, 800, 100, 60
	app.trackManagerGeometry()
	if state := app.windows.snapshot(); state.Manager != nil {
		t.Fatalf("a window seen once may still be moving: %+v", state.Manager)
	}
	app.trackManagerGeometry()
	if state := app.windows.snapshot(); state.Manager == nil || state.Manager.Width != 1300 {
		t.Fatalf("a window seen twice has settled: %+v", state.Manager)
	}

	host.minimised = true
	app.trackManagerGeometry() // an unreadable window leaves the last reading alone
	if state := app.windows.snapshot(); state.Manager.Width != 1300 {
		t.Fatal("a minimised window must not overwrite the remembered geometry")
	}
}

func TestLeavingAWindowModeRecordsItsPosition(t *testing.T) {
	app, host := newWindowApp(t, "compact")
	host.x, host.y = 321, 654
	if err := app.SetWindowMode("manager"); err != nil {
		t.Fatal(err)
	}
	if state := app.windows.snapshot(); state.Compact == nil || state.Compact.X != 321 || state.Compact.Y != 654 {
		t.Fatalf("the controller position was not recorded: %+v", state.Compact)
	}

	host.minimised = true
	app.windowMode = "manager"
	host.x, host.y = 1, 2
	app.captureWindowGeometry("compact")
	if state := app.windows.snapshot(); state.Compact.X != 321 {
		t.Fatal("a minimised window must not be recorded")
	}
	app.captureWindowGeometry("setup") // modes without remembered geometry are ignored
}

func TestPagesKeepTheWindowTheyAreOpenedFrom(t *testing.T) {
	app, host := newWindowApp(t, "manager")
	host.width, host.height = 1600, 1000
	for _, page := range []string{"settings", "setup", "manager"} {
		if err := app.SetWindowMode(page); err != nil {
			t.Fatal(err)
		}
	}
	if host.width != 1600 || host.height != 1000 {
		t.Fatalf("moving between pages resized the window to %dx%d:\n%s", host.width, host.height, host.log())
	}
	if strings.Contains(host.log(), "max 1") || host.did("center") {
		t.Fatalf("a page must neither cap nor re-centre the window:\n%s", host.log())
	}

	app, host = newWindowApp(t, "manager")
	host.width, host.height = 800, 600
	if err := app.SetWindowMode("setup"); err != nil {
		t.Fatal(err)
	}
	if host.did("size 800x600") || strings.Contains(host.log(), "center") {
		t.Fatalf("a window already within the limits is left alone:\n%s", host.log())
	}
}

// Saving a preference must never pin the manager, Projects or Settings above
// every other application. Only the compact controller is ever stay-on-top.
func TestOnlyTheCompactControllerIsEverPinnedOnTop(t *testing.T) {
	root := helperProject(t, "pinned")
	for _, mode := range []string{"manager", "settings", "setup", "splash", "manager_hidden"} {
		t.Run(mode, func(t *testing.T) {
			app, host := newWindowApp(t, mode)
			app.managers = map[string]*manager.Manager{}
			if _, err := app.SetupProject(SetupRequest{ProjectRoot: root, AlwaysOnTop: true, TopmostMode: domain.VisibilityAlways}); err != nil {
				t.Fatal(err)
			}
			app.windowMode = mode
			host.calls = nil
			for name, save := range map[string]func() error{
				"live output layout": func() error { _, err := app.SetLiveOutputLayout(300, false); return err },
				"preferences":        func() error { _, err := app.SavePreferences("always", "always", 7, "medium", true, true); return err },
				"ui":                 func() error { _, err := app.SaveUI("always", "always", 7, "medium"); return err },
			} {
				if err := save(); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
			}
			if host.did("ontop true") {
				t.Fatalf("a %s window was pinned above other applications:\n%s", mode, host.log())
			}
		})
	}

	app, host := newWindowApp(t, "compact")
	if _, err := app.SetupProject(SetupRequest{ProjectRoot: root, AlwaysOnTop: true, TopmostMode: domain.VisibilityAlways}); err != nil {
		t.Fatal(err)
	}
	app.windowMode = "compact"
	host.calls = nil
	if _, err := app.SaveUI("always", "always", 7, "medium"); err != nil {
		t.Fatal(err)
	}
	if !host.did("ontop true") {
		t.Fatalf("the compact controller keeps its stay-on-top choice:\n%s", host.log())
	}
}

func TestNativeWindowMonitorPollsUntilTheWindowCloses(t *testing.T) {
	app, host := newWindowApp(t, "manager")
	ctx, cancel := context.WithCancel(context.Background())
	app.ctx = ctx
	host.width, host.height = 1300, 800
	app.startNativeWindowMonitor()
	app.startNativeWindowMonitor() // a second start must not add a second poller

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if state := app.windows.snapshot(); state.Manager != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	// The monitor may be mid-save when it is cancelled. Wait for it to stop, so the
	// preferences directory is not removed under a write.
	select {
	case <-app.monitorDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the monitor did not stop after its context was cancelled")
	}
	if state := app.windows.snapshot(); state.Manager == nil || state.Manager.Width != 1300 {
		t.Fatalf("the monitor never saved the settled window: %+v", state.Manager)
	}
}
