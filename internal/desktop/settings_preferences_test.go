package desktop

import (
	"testing"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
)

func TestMinimisePolicyHonoursPersistentSetting(t *testing.T) {
	enabled := domain.UIConfig{MinimiseToTray: domain.Bool(true), WidgetMode: domain.VisibilityWhenActive}
	if !shouldHandleMinimiseInApp(enabled) {
		t.Fatal("enabled minimise-to-tray must retain the application behaviour")
	}
	disabled := domain.UIConfig{MinimiseToTray: domain.Bool(false), WidgetMode: domain.VisibilityWhenActive}
	if shouldHandleMinimiseInApp(disabled) {
		t.Fatal("disabled minimise-to-tray must leave minimise to the OS")
	}
	widgetOff := domain.UIConfig{MinimiseToTray: domain.Bool(true), WidgetMode: domain.VisibilityOff}
	if shouldHandleMinimiseInApp(widgetOff) {
		t.Fatal("widget-off mode must preserve native minimise behaviour")
	}
	legacy := domain.UIConfig{}
	if !shouldHandleMinimiseInApp(legacy) {
		t.Fatal("an absent setting must default to enabled")
	}
}

func TestSavePreferencesAndLiveOutputLayoutPersist(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	if err := config.Save(root, config.Detect(root)); err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.NewFromProject(root)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{projectRoot: root, managers: map[string]*manager.Manager{root: mgr}}

	ui, err := app.SavePreferences("always", "when_active", 14, "large", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if ui.MinimiseToTrayEnabled() || ui.ColourFormattedOutputEnabled() || ui.WidgetSize != "large" || ui.LogRetentionDays != 14 {
		t.Fatalf("preferences were not applied: %+v", ui)
	}
	ui, err = app.SetLiveOutputLayout(100, true)
	if err != nil {
		t.Fatal(err)
	}
	if ui.LiveOutputHeight != domain.MinLiveOutputHeight || !ui.LiveOutputCollapsed {
		t.Fatalf("live output layout was not clamped and persisted: %+v", ui)
	}
	loaded, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.UI.MinimiseToTrayEnabled() || loaded.UI.ColourFormattedOutputEnabled() || !loaded.UI.LiveOutputCollapsed || loaded.UI.LiveOutputHeight != domain.MinLiveOutputHeight {
		t.Fatalf("settings did not survive reload: %+v", loaded.UI)
	}
}
