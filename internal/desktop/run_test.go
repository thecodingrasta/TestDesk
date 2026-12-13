package desktop

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"

	"github.com/thecodingrasta/testdesk/internal/lifecycle"
	"github.com/thecodingrasta/testdesk/internal/prefs"
)

// runWithoutAWindow runs Run with the Wails call and the tray replaced, and
// hands the options Wails would have received to inspect. The optional
// during function runs where Wails would be running the window, while Run
// still holds the desktop lease.
func runWithoutAWindow(t *testing.T, projectRoot string, during func(*options.App, *App), automatic ...bool) (*options.App, *App) {
	t.Helper()
	var captured *options.App
	previousRun, previousTray, previousSplash := runWails, launchTray, splashStyleForPlatform
	// Most tests are about the normal window. A test that wants the startup card
	// sets splashStyleForPlatform before calling this helper and it is kept.
	if !splashStyleChosenByTest {
		splashStyleForPlatform = func() string { return splashNone }
	}
	runWails = func(opts *options.App) error {
		captured = opts
		if during != nil {
			during(opts, opts.Bind[0].(*App))
		}
		return nil
	}
	launchTray = func(*App) (*trayService, error) { return nil, errors.New("no tray under test") }
	t.Cleanup(func() { runWails, launchTray, splashStyleForPlatform = previousRun, previousTray, previousSplash })
	if err := Run(projectRoot, automatic...); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if captured == nil {
		t.Fatal("Run never started the window")
	}
	app, ok := captured.Bind[0].(*App)
	if !ok {
		t.Fatalf("the app is not bound to the window: %T", captured.Bind[0])
	}
	return captured, app
}

func TestRunConfiguresTheWindowForFirstLaunchAndForAConfiguredProject(t *testing.T) {
	isolatedPreferences(t)

	// A folder with no testdesk.json opens the setup page, which is smaller than the manager.
	opts, app := runWithoutAWindow(t, t.TempDir(), nil)
	if opts.MinWidth != pageMinWidth || opts.MinHeight != pageMinHeight || opts.StartHidden || opts.Frameless {
		t.Fatalf("first launch window: %+v", opts)
	}
	if app.windowMode != "manager" || app.initialConfigured {
		t.Fatalf("first launch state: mode=%s configured=%t", app.windowMode, app.initialConfigured)
	}
	if !app.LoadingState().Active || app.LoadingState().Operation != "startup" {
		t.Fatalf("the window must open on the loading screen: %+v", app.LoadingState())
	}

	// A configured project opens the manager at the remembered size and honours --background.
	root := helperProject(t, "configured")
	app.rememberManager(prefs.WindowGeometry{X: 10, Y: 10, Width: 1500, Height: 900, PositionSet: true})
	opts, app = runWithoutAWindow(t, root, nil, true)
	if opts.Width != 1500 || opts.Height != 900 || !opts.StartHidden {
		t.Fatalf("configured window: %dx%d hidden=%t", opts.Width, opts.Height, opts.StartHidden)
	}
	if app.windowMode != "manager_hidden" || !app.automaticStart || !app.initialConfigured {
		t.Fatalf("background start state: mode=%s auto=%t configured=%t", app.windowMode, app.automaticStart, app.initialConfigured)
	}
}

// splashStyleChosenByTest tells runWithoutAWindow to keep the splash style a test set.
var splashStyleChosenByTest bool

func TestStartupCardOpensAsASmallBorderlessWindowAndHandsOver(t *testing.T) {
	isolatedPreferences(t)
	for _, style := range []string{splashFloating, splashPlain} {
		t.Run(style, func(t *testing.T) {
			splashStyleChosenByTest = true
			t.Cleanup(func() { splashStyleChosenByTest = false })
			previous := splashStyleForPlatform
			splashStyleForPlatform = func() string { return style }
			t.Cleanup(func() { splashStyleForPlatform = previous })

			root := helperProject(t, "card-"+style)
			opts, app := runWithoutAWindow(t, root, func(opts *options.App, app *App) {
				host := &fakeWindow{screens: []screenInfo{{Width: 1920, Height: 1080, IsPrimary: true}}}
				app.window = host
				opts.OnStartup(context.Background())
				width, height := splashWindowSize(style)
				if !host.did(fmt.Sprintf("splash-frame on=true %dx%d", width, height)) {
					t.Errorf("the window never became the card:\n%s", host.log())
				}
				if app.SplashStyle() != style {
					t.Errorf("the page is told %q, want %q", app.SplashStyle(), style)
				}
				app.closeSplashWatchdog()
			})
			width, height := splashWindowSize(style)
			if opts.Width != width || opts.Height != height || opts.MinWidth != width || opts.MinHeight != height {
				t.Fatalf("the window must open at the card size %dx%d: %dx%d min %dx%d", width, height, opts.Width, opts.Height, opts.MinWidth, opts.MinHeight)
			}
			if opts.StartHidden || opts.AlwaysOnTop || opts.Frameless {
				t.Fatalf("the card is an ordinary window until it is made borderless: %+v", opts)
			}
			transparent := opts.Windows != nil && opts.Windows.WebviewIsTransparent && opts.Windows.WindowIsTranslucent
			if transparent != (style == splashFloating) {
				t.Fatalf("see-through window = %t for the %s style", transparent, style)
			}
			if app.windowMode != "splash" {
				t.Fatalf("the app starts in the card mode, got %q", app.windowMode)
			}
		})
	}

	// A background start and a platform with no card never show it.
	splashStyleChosenByTest = true
	t.Cleanup(func() { splashStyleChosenByTest = false })
	previous := splashStyleForPlatform
	t.Cleanup(func() { splashStyleForPlatform = previous })
	splashStyleForPlatform = func() string { return splashFloating }
	_, app := runWithoutAWindow(t, helperProject(t, "card-background"), nil, true)
	if app.windowMode != "manager_hidden" || app.SplashStyle() != splashNone {
		t.Fatalf("a background start must not show the card: mode=%s style=%q", app.windowMode, app.SplashStyle())
	}
	splashStyleForPlatform = func() string { return splashNone }
	_, app = runWithoutAWindow(t, helperProject(t, "card-none"), nil)
	if app.windowMode != "manager" || app.SplashStyle() != splashNone {
		t.Fatalf("without a card the window opens normally: mode=%s", app.windowMode)
	}
}

func TestStartupCardThatNeverHandsOverFallsBackToANormalWindow(t *testing.T) {
	app, host := newWindowApp(t, "splash")
	app.splash = splashFloating
	app.initialConfigured = false
	if err := app.SetWindowMode(app.splashFallbackMode()); err != nil {
		t.Fatal(err)
	}
	if app.windowMode != "setup" || !host.did("splash-frame on=false") {
		t.Fatalf("a stuck card must give way to a framed window: mode=%s\n%s", app.windowMode, host.log())
	}
	if app.SplashStyle() != splashNone {
		t.Fatal("the page must stop drawing the card once the window has handed over")
	}
	app.initialConfigured = true
	if app.splashFallbackMode() != "manager" {
		t.Fatal("a configured project falls back to the manager")
	}
}

// A borderless card has no close button, so a page that never takes over must not trap the person.
func TestStartupCardWatchdogOpensANormalWindowOnlyWhileTheCardIsStillUp(t *testing.T) {
	previous := splashStuckAfter
	splashStuckAfter = 30 * time.Millisecond
	t.Cleanup(func() { splashStuckAfter = previous })

	app, host := newWindowApp(t, "splash")
	app.splash = splashFloating
	app.openSplash()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		app.mu.RLock()
		mode := app.windowMode
		app.mu.RUnlock()
		if mode != "splash" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if app.windowMode != "setup" || !host.did("splash-frame on=false") {
		t.Fatalf("a stuck card must give way to a normal window: mode=%s\n%s", app.windowMode, host.log())
	}

	// Once the page has taken over, the watchdog must leave the window alone.
	app, host = newWindowApp(t, "splash")
	app.splash = splashPlain
	app.initialConfigured = true
	app.openSplash()
	if err := app.SetWindowMode("manager"); err != nil {
		t.Fatal(err)
	}
	host.calls = nil
	time.Sleep(150 * time.Millisecond)
	if app.windowMode != "manager" || host.did("splash-frame on=false") {
		t.Fatalf("the watchdog fired after the card handed over: mode=%s\n%s", app.windowMode, host.log())
	}

	// Without a card, opening one does nothing.
	app, host = newWindowApp(t, "manager")
	app.openSplash()
	if host.log() != "" || app.splashTimer != nil {
		t.Fatalf("no card, no window change: %s", host.log())
	}
}
func TestWindowLifecycleCallbacksWireUpTheTrayWindowMonitorAndMCPOwner(t *testing.T) {
	isolatedPreferences(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runWithoutAWindow(t, t.TempDir(), func(opts *options.App, app *App) {
		host := &fakeWindow{width: 1000, height: 700, screens: []screenInfo{{Width: 1920, Height: 1080, IsPrimary: true}}}
		app.window = host

		opts.OnStartup(ctx)
		if app.ctx != ctx {
			t.Error("OnStartup must give the app its window context")
		}
		if opts.OnBeforeClose(ctx) {
			t.Error("without a tray, closing the window must be allowed to quit")
		}

		// DOM ready starts the tray (none here), the window monitor and the loading event.
		opts.OnDomReady(ctx)
		if !host.did("emit testdesk:loading") {
			t.Errorf("the current loading state must be pushed to the page:\n%s", host.log())
		}

		// Once the tray question is settled the MCP handler is installed, and a client
		// can open a session and talk to the app.
		var reader *bufio.Reader
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			opened, openErr := lifecycle.OpenMCP(ctx)
			if openErr == nil {
				defer opened.Close()
				fmt.Fprintln(opened, `{"jsonrpc":"2.0","id":1,"method":"initialize"}`)
				reader = bufio.NewReader(opened)
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if reader == nil {
			t.Error("the MCP session handler was never installed")
			return
		}
		if line, err := reader.ReadString('\n'); err != nil || !strings.Contains(line, `"serverInfo"`) {
			t.Errorf("initialize over the desktop owner: %q %v", line, err)
		}

		// With a working tray, closing the window hides it to the tray instead of quitting.
		ready := make(chan struct{})
		close(ready)
		tray := &trayService{ready: ready}
		tray.stopOnce.Do(func() {})
		app.mu.Lock()
		app.tray = tray
		app.mu.Unlock()
		if !opts.OnBeforeClose(ctx) || app.windowMode != "manager_hidden" {
			t.Errorf("close with a tray must hide: mode=%s", app.windowMode)
		}
	})
}
func TestTrayMenuChoicesDriveTheApp(t *testing.T) {
	app, host := newWindowApp(t, "manager_hidden")

	app.runTrayAction(trayOpenManager)
	if app.windowMode != "manager" || !host.did("show") {
		t.Fatalf("Open Test Manager: mode=%s\n%s", app.windowMode, host.log())
	}
	app.runTrayAction(trayShowController)
	if app.windowMode != "compact" || !host.did("show-compact activate=true") {
		t.Fatalf("Show Controller: mode=%s\n%s", app.windowMode, host.log())
	}
	app.runTrayAction(trayShowProjects)
	if app.windowMode != "setup" {
		t.Fatalf("Projects: mode=%s", app.windowMode)
	}
	// Without a project these report an error to nobody; the menu must still not panic.
	for _, action := range []trayAction{trayRefresh, trayPause, trayResume, trayAction(99)} {
		app.runTrayAction(action)
	}
	app.runTrayAction(trayQuit)
	if !host.did("quit") {
		t.Fatal("Exit TestDesk must quit")
	}
}
