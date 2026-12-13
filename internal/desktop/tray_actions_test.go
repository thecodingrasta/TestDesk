package desktop

import "testing"

// The tray menu is native on every platform, but its choices all go through
// runTrayAction, so one test holds Windows, Linux and macOS to the same behaviour.
func TestEveryTrayChoiceDrivesTheAppTheSameWayOnEveryPlatform(t *testing.T) {
	tests := []struct {
		name     string
		action   trayAction
		wantMode string
		wantCall string
	}{
		{"open the manager", trayOpenManager, "manager", "show"},
		{"show the controller", trayShowController, "compact", "show-compact"},
		{"projects", trayShowProjects, "setup", "show"},
		{"exit", trayQuit, "manager_hidden", "quit"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app, host := newWindowApp(t, "manager_hidden")
			app.runTrayAction(tc.action)
			if !host.did(tc.wantCall) {
				t.Fatalf("expected %q:\n%s", tc.wantCall, host.log())
			}
			app.mu.RLock()
			mode := app.windowMode
			app.mu.RUnlock()
			if tc.action != trayQuit && mode != tc.wantMode {
				t.Fatalf("window mode %q, want %q", mode, tc.wantMode)
			}
		})
	}

	// Choices that act on the active project do nothing, and do not fail, when
	// there is no project yet.
	app, host := newWindowApp(t, "manager_hidden")
	for _, action := range []trayAction{trayRefresh, trayPause, trayResume, trayAction(0), trayAction(99)} {
		app.runTrayAction(action)
	}
	if host.did("quit") || host.did("show") {
		t.Fatalf("project actions must not change the window:\n%s", host.log())
	}
}
