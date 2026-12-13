package desktop

import (
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/prefs"
)

func TestForgetActiveProjectSelectsAnotherWithoutDeadlock(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	first := t.TempDir()
	second := t.TempDir()
	for root, name := range map[string]string{first: "first", second: "second"} {
		cfg := config.Normalise(root, domain.ProjectConfig{Version: 1, Name: name})
		if err := config.Save(root, cfg); err != nil {
			t.Fatal(err)
		}
		if _, err := prefs.UpsertProject(root, name); err != nil {
			t.Fatal(err)
		}
	}
	firstMgr, err := manager.NewFromProject(first)
	if err != nil {
		t.Fatal(err)
	}
	secondMgr, err := manager.NewFromProject(second)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{
		projectRoot: first,
		managers:    map[string]*manager.Manager{first: firstMgr, second: secondMgr},
	}
	done := make(chan struct{})
	var state StartupState
	go func() {
		state, _ = app.ForgetProject(first)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("ForgetProject deadlocked while selecting another project")
	}
	if app.activeProjectRoot() != second {
		t.Fatalf("active project after forget = %q, want %q", app.activeProjectRoot(), second)
	}
	if state.ProjectRoot != second {
		t.Fatalf("returned state project = %q, want %q", state.ProjectRoot, second)
	}
	if _, exists := app.managers[first]; exists {
		t.Fatal("forgotten manager remains in the manager map")
	}
}
