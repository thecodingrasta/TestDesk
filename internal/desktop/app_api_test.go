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

// helperProject saves a project whose provider discovers two tests and runs by
// re-invoking the test binary, so the desktop API is exercised end to end
// without any external tool.
func helperProject(t *testing.T, name string) string {
	t.Helper()
	root := t.TempDir()
	command := domain.CommandSpec{
		Exe:  os.Args[0],
		Args: []string{"-test.run=TestDiscoveryHelperProcess", "--", "discover"},
		Env:  map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
	}
	provider := domain.Provider{
		ID: "fixture", Name: "Fixture", Kind: domain.ProviderCustom, Root: ".", Enabled: true,
		Discover: domain.DiscoverSpec{Command: command, Parser: "lines"},
		Run:      domain.RunSpec{All: command, Test: command},
		Results:  domain.ResultSpec{Format: "none"},
	}
	cfg := domain.ProjectConfig{Version: 1, Name: name, Providers: []domain.Provider{provider}}
	if err := config.Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestWithoutAProjectEveryActionExplainsWhatToDoFirst(t *testing.T) {
	isolatedPreferences(t)
	app := &App{managers: map[string]*manager.Manager{}, suggestedProjectRoot: t.TempDir()}

	failures := map[string]error{}
	_, failures["Discover"] = app.Discover(false)
	_, failures["RunTests"] = app.RunTests(manager.RunRequest{})
	_, failures["RerunFailed"] = app.RerunFailed("run")
	failures["Control"] = app.Control("pause")
	_, failures["Diagnostics"] = app.Diagnostics("run", 10)
	_, failures["SaveUI"] = app.SaveUI("always", "", 7, "small")
	_, failures["SavePreferences"] = app.SavePreferences("always", "", 7, "small", true, true)
	_, failures["SetLiveOutputLayout"] = app.SetLiveOutputLayout(200, true)
	_, failures["InstallMCP"] = app.InstallMCP("cline")
	for name, err := range failures {
		if err == nil || !strings.Contains(err.Error(), "set up") {
			t.Errorf("%s without a project: %v, want a 'set up a project' message", name, err)
		}
	}

	snapshot, err := app.Snapshot(domain.Filter{})
	if err != nil || snapshot.ProjectName != "TestDesk" || len(snapshot.Tests) != 0 {
		t.Fatalf("an empty app should still render: %+v %v", snapshot, err)
	}
	if projects := app.ActiveProjects(); len(projects) != 0 {
		t.Fatalf("no managers are loaded: %+v", projects)
	}
	if workspaces, err := app.MCPWorkspaces(); err != nil || len(workspaces) == 0 {
		t.Fatalf("agent targets should list even before a project is chosen: %v %v", workspaces, err)
	}
	if _, err := app.InstallSkills(); err != nil {
		t.Fatalf("skills install into the suggested folder: %v", err)
	}
}

func TestProjectsAreSetUpSwitchedRefreshedAndForgottenThroughTheAPI(t *testing.T) {
	isolatedPreferences(t)
	first := helperProject(t, "first")
	second := helperProject(t, "second")
	host := &fakeWindow{screens: []screenInfo{{Width: 1920, Height: 1080, IsPrimary: true}}}
	app := &App{ctx: context.Background(), window: host, managers: map[string]*manager.Manager{}, suggestedProjectRoot: first, windowMode: "manager"}

	// Bad input is refused with a reason rather than half-applied.
	notADirectory := filepath.Join(first, config.FileName)
	if _, err := app.PreviewProject(notADirectory); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("PreviewProject(file) = %v", err)
	}
	if _, err := app.SetupProject(SetupRequest{ProjectRoot: notADirectory}); err == nil {
		t.Fatal("SetupProject must refuse a file")
	}
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, config.FileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SetupProject(SetupRequest{ProjectRoot: broken}); err == nil {
		t.Fatal("SetupProject must not load a corrupt configuration")
	}
	if got := app.LoadingState(); got.Active || !strings.Contains(got.Title, "failed") {
		t.Fatalf("a failed setup must end the loading overlay: %+v", got)
	}

	preview, err := app.PreviewProject(first)
	if err != nil || app.suggestedProjectRoot != first {
		t.Fatalf("PreviewProject: %v suggested=%s (%+v)", err, app.suggestedProjectRoot, preview)
	}

	// Setup with discovery, an always-on-top choice and a widget mode.
	response, err := app.SetupProject(SetupRequest{AutoDiscover: true, AlwaysOnTop: true, WidgetMode: domain.VisibilityAlways})
	if err != nil {
		t.Fatal(err)
	}
	if response.Snapshot.TestCount != 2 || response.Config.UI.TopmostMode != domain.VisibilityAlways || !response.Config.UI.AlwaysOnTop {
		t.Fatalf("setup response: count=%d ui=%+v", response.Snapshot.TestCount, response.Config.UI)
	}
	if host.did("ontop true") {
		t.Fatalf("setting up a project from a page must not pin the window above others:\n%s", host.log())
	}
	if saved, _ := config.Load(first); saved.UI.WidgetMode != domain.VisibilityAlways {
		t.Fatalf("the widget choice was not saved: %+v", saved.UI)
	}

	// Forcing setup re-detects instead of reading the file.
	empty := t.TempDir()
	forced, err := app.SetupProject(SetupRequest{ProjectRoot: empty, Force: true, TopmostMode: domain.VisibilityWhenActive})
	if err != nil || forced.Config.UI.TopmostMode != domain.VisibilityWhenActive || !config.Exists(empty) {
		t.Fatalf("forced setup: %v %+v", err, forced.Config.UI)
	}

	// Refresh re-reads the file and rediscovers; it never silently ignores a bad root.
	if _, err := app.RefreshProject("  ", false); err == nil {
		t.Fatal("an empty root must be refused")
	}
	if _, err := app.RefreshProject(t.TempDir(), false); err == nil {
		t.Fatal("refreshing a folder with no configuration must fail loudly")
	}
	refreshed, err := app.RefreshProject(first, true)
	if err != nil || refreshed.Snapshot.TestCount != 2 || len(refreshed.Snapshot.Tests) != 2 {
		t.Fatalf("refresh: %v count=%d", err, refreshed.Snapshot.TestCount)
	}
	if lean, _ := app.RefreshProject(first, false); len(lean.Snapshot.Tests) != 0 || lean.Snapshot.TestCount != 2 {
		t.Fatalf("includeTests=false must keep the count but drop the rows: %+v", lean.Snapshot.TestCount)
	}

	// Switching.
	if _, err := app.SwitchProject("", false); err == nil {
		t.Fatal("an empty root must be refused")
	}
	if _, err := app.SwitchProject(t.TempDir(), false); err == nil || !strings.Contains(err.Error(), config.FileName) {
		t.Fatalf("switching to an unconfigured folder: %v", err)
	}
	if _, err := app.SetupProject(SetupRequest{ProjectRoot: second}); err != nil {
		t.Fatal(err)
	}
	switched, err := app.SwitchProject(first, false)
	if err != nil || switched.ProjectRoot != first || switched.Startup.ProjectName != "first" {
		t.Fatalf("switch: %v %+v", err, switched.Startup.ProjectName)
	}
	entries := app.ListProjects()
	if len(entries) < 2 {
		t.Fatalf("both projects should be listed: %+v", entries)
	}
	for _, entry := range entries {
		if entry.Root == first && (!entry.Active || !entry.Configured) {
			t.Errorf("the active project is not marked: %+v", entry)
		}
	}
	if active := app.ActiveProjects(); len(active) < 2 {
		t.Fatalf("both loaded projects should be reported: %+v", active)
	}

	// Preferences edits persist in testdesk.json and clamp to supported values.
	ui, err := app.SavePreferences("off", "always", 3, "large", false, false)
	if err != nil || ui.WidgetMode != domain.VisibilityOff || ui.CompactWidth != 580 || ui.MinimiseToTrayEnabled() || ui.LogRetentionDays != 3 {
		t.Fatalf("SavePreferences: %v %+v", err, ui)
	}
	ui, err = app.SaveUI("", "", -1, "small")
	if err != nil || ui.WidgetSize != "small" || ui.LogRetentionDays != 3 {
		t.Fatalf("SaveUI must keep the retention when given a negative value: %v %+v", err, ui)
	}
	ui, err = app.SetLiveOutputLayout(0, true)
	if err != nil || !ui.LiveOutputCollapsed {
		t.Fatalf("SetLiveOutputLayout: %v %+v", err, ui)
	}

	// Rename, regenerate and forget.
	if _, err := app.RenameProject("", "x"); err == nil {
		t.Fatal("rename needs a root")
	}
	if _, err := app.RenameProject(first, "  "); err == nil {
		t.Fatal("rename needs a name")
	}
	if state, err := app.RenameProject(first, "first renamed"); err != nil || state.ProjectName != "first renamed" {
		t.Fatalf("rename: %v %+v", err, state.ProjectName)
	}
	if _, err := app.RegenerateProjectConfig("", false); err == nil {
		t.Fatal("regenerate needs a root")
	}
	regenerated, err := app.RegenerateProjectConfig(first, false)
	if err != nil || regenerated.Outcome != config.RecoveryUnchanged || len(regenerated.Warnings) == 0 {
		t.Fatalf("regenerating a valid configuration must be a no-op: %v %+v", err, regenerated)
	}
	if _, err := app.ForgetProject(""); err == nil {
		t.Fatal("forget needs a root")
	}
	state, err := app.ForgetProject(first)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range state.Projects {
		if samePath(entry.Root, first) {
			t.Fatalf("a forgotten project must leave the registry: %+v", entry)
		}
	}
	if state.ProjectRoot == "" || samePath(state.ProjectRoot, first) {
		t.Fatalf("forgetting the active project must fall back to another configured one, got %q", state.ProjectRoot)
	}
}

func TestRunsAndAgentSetupWorkThroughTheAPI(t *testing.T) {
	isolatedPreferences(t)
	root := helperProject(t, "runner")
	app := &App{ctx: context.Background(), window: &fakeWindow{}, managers: map[string]*manager.Manager{}, suggestedProjectRoot: root, windowMode: "manager_hidden"}
	if _, err := app.SwitchProject(root, false); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Discover(false); err != nil {
		t.Fatal(err)
	}

	run, err := app.RunTests(manager.RunRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if app.windowMode != "compact" {
		t.Fatalf("starting a run must bring the controller up, mode=%s", app.windowMode)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := app.manager().WaitForIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Diagnostics(run.ID, 1024); err != nil {
		t.Fatalf("diagnostics for a finished run: %v", err)
	}
	if _, err := app.RerunFailed(run.ID); err == nil {
		t.Fatal("a run with no failures has nothing to rerun")
	}
	if _, err := app.RerunFailed("no-such-run"); err == nil {
		t.Fatal("an unknown run must be refused")
	}
	if err := app.Control("resume"); err != nil {
		t.Fatalf("controls on an idle project: %v", err)
	}

	workspace, err := app.InstallMCP("cline")
	if err != nil || !workspace.Installed {
		t.Fatalf("installing the MCP entry: %v %+v", err, workspace)
	}
	if _, err := os.Stat(filepath.Join(root, ".vscode", "mcp.json")); err != nil {
		t.Fatalf("the MCP file was not written inside the project: %v", err)
	}
	if _, err := app.InstallMCP("cli"); err == nil {
		t.Fatal("manual targets cannot be installed")
	}
	if _, err := app.InstallSkills(); err != nil {
		t.Fatal(err)
	}
	if workspaces, err := app.MCPWorkspaces(); err != nil || len(workspaces) == 0 {
		t.Fatalf("workspaces: %v %v", workspaces, err)
	}
}

func TestStartupResolvesTheProjectToOpen(t *testing.T) {
	isolatedPreferences(t)
	explicit := t.TempDir()
	if got, err := resolveInitialProject(explicit); err != nil || got != explicit {
		t.Fatalf("an explicit root is used as given: %q %v", got, err)
	}

	// Without one, the most recently used project that still has a configuration wins.
	gone := filepath.Join(t.TempDir(), "gone")
	remembered := helperProject(t, "remembered")
	if _, err := prefs.UpsertProject(gone, "gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := prefs.UpsertProject(remembered, "remembered"); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveInitialProject(""); err != nil || !samePath(got, remembered) {
		t.Fatalf("resolveInitialProject = %q %v, want %q", got, err, remembered)
	}

	// With nothing remembered it falls back to the working directory.
	isolatedPreferences(t)
	wd, _ := os.Getwd()
	if got, err := resolveInitialProject(""); err != nil || !samePath(got, wd) {
		t.Fatalf("fallback = %q %v, want %q", got, err, wd)
	}
}

func TestInitialiseLoadsTheConfiguredProjectOrReportsWhyNot(t *testing.T) {
	isolatedPreferences(t)
	root := helperProject(t, "boot")
	app := &App{initialRoot: root, initialConfigured: true, suggestedProjectRoot: root, managers: map[string]*manager.Manager{}, automaticStart: true}
	response, err := app.Initialise(true)
	if err != nil || response.Startup.ProjectName != "boot" || !response.Startup.UI.StartMinimized {
		t.Fatalf("Initialise: %v %+v", err, response.Startup)
	}

	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, config.FileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	failing := &App{initialRoot: bad, initialConfigured: true, suggestedProjectRoot: bad, managers: map[string]*manager.Manager{}}
	if _, err := failing.Initialise(true); err == nil {
		t.Fatal("a corrupt configuration must surface at startup")
	}
	if state := failing.currentStartupState(); state.SetupError == "" {
		t.Fatal("the startup state must carry the reason so the UI can offer recovery")
	}
	if _, err := failing.Initialise(true); err == nil {
		t.Fatal("the failure must be sticky across calls rather than retried silently")
	}
}

func TestWidgetSizePresetsSetConsistentDimensions(t *testing.T) {
	for size, want := range map[string][3]int{"small": {380, 96, 180}, "large": {580, 118, 230}, "bogus": {480, 106, 200}} {
		ui := domain.UIConfig{WidgetSize: "medium"}
		applyWidgetSize(&ui, size)
		if got := [3]int{ui.CompactWidth, ui.CompactHeight, ui.CompactExpandedHeight}; got != want {
			t.Errorf("%s = %v, want %v", size, got, want)
		}
	}
	ui := domain.UIConfig{WidgetSize: "small", CompactWidth: 1}
	applyWidgetSize(&ui, "small")
	applyWidgetSize(&ui, "")
	if ui.CompactWidth != 1 {
		t.Fatal("an unchanged size must leave the dimensions alone")
	}
}
