package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/prefs"
)

func corruptProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, config.FileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

// failingDiscoveryProject has a provider whose discovery tool does not exist.
func failingDiscoveryProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	provider := domain.Provider{
		ID: "broken", Name: "Broken", Kind: domain.ProviderCustom, Root: ".", Enabled: true,
		Discover: domain.DiscoverSpec{Command: domain.CommandSpec{Exe: "testdesk-no-such-discovery-tool"}, Parser: "lines"},
		Run:      domain.RunSpec{All: domain.CommandSpec{Exe: "unused"}},
	}
	if err := config.Save(root, domain.ProjectConfig{Version: 1, Name: "broken", Providers: []domain.Provider{provider}}); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestProjectActionsReportBrokenConfigurationsInsteadOfHalfLoadingThem(t *testing.T) {
	isolatedPreferences(t)
	healthy := helperProject(t, "healthy")
	app := &App{managers: map[string]*manager.Manager{}, suggestedProjectRoot: healthy}
	if _, err := app.SwitchProject(healthy, false); err != nil {
		t.Fatal(err)
	}
	corrupt := corruptProject(t)

	if _, err := app.SwitchProject(corrupt, false); err == nil {
		t.Fatal("switching to a corrupt configuration must fail")
	}
	if state := app.LoadingState(); state.Active || !strings.Contains(state.Title, "failed") {
		t.Fatalf("a failed switch ends the loading overlay: %+v", state)
	}
	if app.activeProjectRoot() != healthy {
		t.Fatalf("a failed switch must keep the previous project: %s", app.activeProjectRoot())
	}
	if _, err := app.RefreshProject(corrupt, false); err == nil {
		t.Fatal("refreshing a corrupt configuration must fail")
	}
	if state := app.LoadingState(); state.Active || !strings.Contains(state.Title, "failed") {
		t.Fatalf("a failed refresh ends the loading overlay: %+v", state)
	}

	// A discovery tool that cannot run is a warning on an otherwise usable project.
	broken := failingDiscoveryProject(t)
	refreshed, err := app.RefreshProject(broken, true)
	if err != nil || refreshed.Warning == "" {
		t.Fatalf("refresh with failing discovery: %q %v", refreshed.Warning, err)
	}
	if state := app.LoadingState(); state.Active || !strings.Contains(state.Title, "warnings") {
		t.Fatalf("the overlay says discovery had warnings: %+v", state)
	}
	setup, err := app.SetupProject(SetupRequest{ProjectRoot: broken, AutoDiscover: true})
	if err != nil || setup.DiscoverWarning == "" {
		t.Fatalf("setup with failing discovery: %q %v", setup.DiscoverWarning, err)
	}
	discovered, err := app.Discover(false)
	if err != nil || discovered.Warning == "" {
		t.Fatalf("discover with failing discovery: %q %v", discovered.Warning, err)
	}
}

func TestTheProjectListShowsWhyAProjectCannotBeOpened(t *testing.T) {
	isolatedPreferences(t)
	corrupt := corruptProject(t)
	missing := filepath.Join(t.TempDir(), "gone")
	for _, root := range []string{corrupt, missing} {
		if _, err := prefs.UpsertProject(root, ""); err != nil {
			t.Fatal(err)
		}
	}
	app := &App{managers: map[string]*manager.Manager{}}
	byRoot := map[string]ProjectEntry{}
	for _, entry := range app.ListProjects() {
		byRoot[entry.Root] = entry
	}
	if got := byRoot[corrupt]; got.Configured || got.ConfigurationState != string(config.ConfigCorrupt) || got.ConfigurationError == "" {
		t.Fatalf("a corrupt project explains itself: %+v", got)
	}
	if got := byRoot[missing]; got.Configured || got.Name != "gone" || got.ConfigurationState != string(config.ConfigInaccessible) {
		t.Fatalf("a missing folder is inaccessible, not simply unconfigured: %+v", got)
	}
}

func TestChoosingAFolderNeedsAWindow(t *testing.T) {
	app := &App{}
	if _, err := app.ChooseProject(); err == nil || !strings.Contains(err.Error(), "not ready") {
		t.Fatalf("no window yet: %v", err)
	}
}

// Stopping a run is routed to the one project that owns it. When several projects
// are running and the selected one is idle, guessing could stop the wrong queue.
func TestControlRefusesToGuessBetweenSeveralActiveProjects(t *testing.T) {
	isolatedPreferences(t)
	app := &App{managers: map[string]*manager.Manager{}}
	var running []*manager.Manager
	for _, name := range []string{"idle", "busy-one", "busy-two"} {
		root := t.TempDir()
		provider := config.DotNetProvider()
		provider.Run.All = domain.CommandSpec{Exe: "fixture"}
		provider.Results = domain.ResultSpec{Format: "none"}
		started := make(chan struct{}, 1)
		mgr, err := manager.New(root, domain.ProjectConfig{Version: 1, Name: name, Providers: []domain.Provider{provider}}, visibilityRunner{started: started})
		if err != nil {
			t.Fatal(err)
		}
		app.managers[root] = mgr
		if name == "idle" {
			app.projectRoot = root
			continue
		}
		if _, err = mgr.Run(context.Background(), manager.RunRequest{}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-started:
		case <-time.After(10 * time.Second):
			t.Fatal("run did not start")
		}
		running = append(running, mgr)
	}
	t.Cleanup(func() {
		for _, mgr := range running {
			_ = mgr.Control(manager.ControlStop)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = mgr.WaitForIdle(ctx)
			cancel()
		}
	})
	if err := app.Control("stop"); err == nil || !strings.Contains(err.Error(), "multiple projects") {
		t.Fatalf("two active runs and an idle selection: %v", err)
	}
}

// The window polls Overview and TestStatuses instead of fetching every test each second.
func TestOverviewAndTestStatusesServeThePollWithoutTheTestList(t *testing.T) {
	empty := &App{managers: map[string]*manager.Manager{}}
	if overview, err := empty.Overview(); err != nil || overview.ProjectName != "TestDesk" || len(overview.Tests) != 0 {
		t.Fatalf("with no project the poll still answers: %+v, %v", overview, err)
	}
	if got := empty.TestStatuses(); got.Statuses == nil || len(got.Statuses) != 0 {
		t.Fatalf("no project has no results, and says so with an empty list: %+v", got)
	}

	app, _ := newWindowApp(t, "manager")
	if _, err := app.SetupProject(SetupRequest{ProjectRoot: helperProject(t, "poll"), AutoDiscover: true}); err != nil {
		t.Fatal(err)
	}
	overview, err := app.Overview()
	if err != nil || overview.TestCount != 2 || len(overview.Tests) != 0 {
		t.Fatalf("the poll counts tests without carrying them: %+v, %v", overview, err)
	}
	if got := app.TestStatuses(); len(got.Statuses) != 0 || got.Revision != overview.CatalogRevision {
		t.Fatalf("nothing has run: %+v (overview revision %d)", got, overview.CatalogRevision)
	}

	full, err := app.Snapshot(domain.Filter{})
	if err != nil || len(full.Tests) != 2 {
		t.Fatalf("the full snapshot still carries the tests: %+v, %v", full, err)
	}
	if _, err := app.RunTests(manager.RunRequest{TestIDs: []string{full.Tests[0].ID}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := app.manager().WaitForIdle(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := app.Overview()
	if err != nil {
		t.Fatal(err)
	}
	got := app.TestStatuses()
	if len(got.Statuses) != 1 || got.Statuses[0].ID != full.Tests[0].ID || got.Statuses[0].LastRunID == "" {
		t.Fatalf("the recorded result did not reach the poll: %+v", got)
	}
	if got.Revision != after.CatalogRevision || after.CatalogRevision == overview.CatalogRevision {
		t.Fatalf("a recorded result must move the revision the window compares: %d then %d, statuses at %d", overview.CatalogRevision, after.CatalogRevision, got.Revision)
	}
}
