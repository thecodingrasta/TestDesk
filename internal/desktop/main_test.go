package desktop

import (
	"os"
	"testing"
)

// TestMain keeps every test away from the real user's preferences. Window
// geometry is written to user preferences, so a test that forgot to isolate them
// would otherwise move a developer's actual TestDesk window.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "testdesk-desktop-tests-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("TESTDESK_CONFIG_HOME", home)
	// No test may raise a real desktop notification on the developer's machine.
	showDesktopNotice = func(string, string) error { return nil }
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
