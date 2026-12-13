package desktop

import (
	"strings"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/manager"
)

type notice struct{ title, body string }

// noticeApp is a window app with a tray that is ready, and a recorder in place
// of the operating system's notification service.
func noticeApp(t *testing.T, mode string) (*App, *fakeWindow, chan notice) {
	t.Helper()
	app, host := newWindowApp(t, mode)
	ready := make(chan struct{})
	close(ready)
	tray := &trayService{ready: ready}
	tray.stopOnce.Do(func() {}) // the real systray is not running under test
	app.tray = tray

	notices := make(chan notice, 8)
	previous := showDesktopNotice
	showDesktopNotice = func(title string, body string) error {
		notices <- notice{title, body}
		return nil
	}
	t.Cleanup(func() { showDesktopNotice = previous })
	return app, host, notices
}

func expectNotice(t *testing.T, notices chan notice, context string) notice {
	t.Helper()
	select {
	case got := <-notices:
		return got
	case <-time.After(3 * time.Second):
		t.Fatalf("%s: no notice was shown", context)
		return notice{}
	}
}

func expectNoNotice(t *testing.T, notices chan notice, context string) {
	t.Helper()
	select {
	case got := <-notices:
		t.Fatalf("%s: unexpected notice %q", context, got.body)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestTrayNoticeSaysWhereTheIconIsAndHowToQuit(t *testing.T) {
	for goos, where := range map[string]string{"windows": "^", "darwin": "menu bar", "linux": "system tray", "freebsd": "system tray"} {
		body := trayNoticeBody(goos)
		if !strings.Contains(body, where) || !strings.Contains(body, "Exit TestDesk") || !strings.Contains(body, "background") {
			t.Errorf("%s: %q must say it is in the background, where its icon is (%q) and how to quit", goos, body, where)
		}
	}
	if !strings.Contains(trayNoticeTitle, "still running") {
		t.Errorf("the title should say TestDesk is still running: %q", trayNoticeTitle)
	}
}

func TestClosingToTheTrayTellsThePersonOnEveryClose(t *testing.T) {
	app, host, notices := noticeApp(t, "manager")
	for round := 1; round <= 2; round++ {
		app.windowMode = "manager"
		app.WindowClose()
		got := expectNotice(t, notices, "closing the window")
		if got.title != trayNoticeTitle || got.body != trayNoticeBody(currentOS) {
			t.Fatalf("round %d: wrong text %+v", round, got)
		}
		if !host.did("hide") || app.windowMode != "manager_hidden" {
			t.Fatalf("round %d: the window should be hidden:\n%s", round, host.log())
		}
	}

	// The native close button reaches the same path.
	app.windowMode = "manager"
	if !app.hasTray() {
		t.Fatal("the test tray should be available")
	}
	app.markLeftByPerson()
	_ = app.SetWindowMode("manager_hidden")
	expectNotice(t, notices, "the native close button")

	// Closing the controller sends TestDesk to the tray as well.
	app.windowMode = "compact"
	if err := app.CloseWidget(); err != nil {
		t.Fatal(err)
	}
	expectNotice(t, notices, "closing the controller")
}

func TestMinimisingTellsThePersonWhenTestDeskReachesTheTray(t *testing.T) {
	app, host, notices := noticeApp(t, "manager")
	host.minimised = true
	if mode, err := app.HandleNativeWindowState(false); err != nil || mode != "compact" {
		t.Fatalf("minimise should hand over to the controller: %q %v", mode, err)
	}
	// The controller is on screen, so TestDesk has not left yet.
	expectNoNotice(t, notices, "the controller is showing")

	// Nothing is running, so the controller hides itself and TestDesk is in the tray.
	host.minimised = false
	if err := app.ApplyWidgetVisibility(false); err != nil || app.windowMode != "manager_hidden" {
		t.Fatalf("the idle controller should hide: %v mode=%s\n%s", err, app.windowMode, host.log())
	}
	expectNotice(t, notices, "the controller hid")
	expectNoNotice(t, notices, "only one notice per departure")
}

func TestNoNoticeWhenNobodySentTestDeskAway(t *testing.T) {
	app, _, notices := noticeApp(t, "manager")

	// Starting hidden, or a finished run hiding the controller, is not a departure.
	_ = app.SetWindowMode("manager_hidden")
	expectNoNotice(t, notices, "starting minimised")

	// A person who brings the window back cancels the pending notice.
	app.windowMode = "manager"
	app.markLeftByPerson()
	_ = app.SetWindowMode("compact")
	_ = app.SetWindowMode("manager_hidden")
	expectNoNotice(t, notices, "after returning to a window")

	// A hide with no tray to find it in must not claim there is one.
	app.tray = nil
	app.windowMode = "manager"
	app.markLeftByPerson()
	_ = app.SetWindowMode("manager_hidden")
	expectNoNotice(t, notices, "no tray")
}

func TestClosingToTheControllerIsNotTheTray(t *testing.T) {
	app, _, notices := noticeApp(t, "manager")
	root := t.TempDir()
	if err := config.Save(root, config.Detect(root)); err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.NewFromProject(root)
	if err != nil {
		t.Fatal(err)
	}
	app.projectRoot = root
	app.managers = map[string]*manager.Manager{root: mgr}
	if _, err := app.SavePreferences("always", "off", 7, "medium", true, true); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	app.windowMode = "manager"
	app.mu.Unlock()
	app.WindowClose()
	if app.windowMode != "compact" {
		t.Fatalf("with the controller always on, closing shows it: mode=%s", app.windowMode)
	}
	expectNoNotice(t, notices, "the controller is on screen")
}

func TestNotificationArgumentsKeepHostileTextInsideTheirQuotes(t *testing.T) {
	if got := appleScriptQuote(`say "hi" \ done`); got != `"say \"hi\" \\ done"` {
		t.Errorf("AppleScript quoting: %s", got)
	}
	args := darwinNotifyArgs(`T"; do shell script "x`, `B\`)
	if len(args) != 2 || args[0] != "-e" || !strings.HasPrefix(args[1], `display notification "B\\" with title "T\"; do shell script \"x"`) {
		t.Errorf("AppleScript args: %q", args)
	}
	linux := linuxNotifyArgs("-title", "--body")
	if linux[len(linux)-3] != "--" || linux[len(linux)-2] != "-title" || linux[len(linux)-1] != "--body" {
		t.Errorf("text that looks like options must follow --: %q", linux)
	}
}
