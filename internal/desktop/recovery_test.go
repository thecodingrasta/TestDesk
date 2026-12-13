package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/prefs"
)

func TestRegenerateProjectConfigMissingIsValidAndIdempotent(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := prefs.UpsertProject(root, "Recovered display name"); err != nil {
		t.Fatal(err)
	}
	app := &App{managers: map[string]*manager.Manager{}}

	first, err := app.RegenerateProjectConfig(root, false)
	if err != nil {
		t.Fatalf("regenerate missing config: %v", err)
	}
	if first.Outcome != config.RecoveryRegenerated || first.State != config.ConfigMissing {
		t.Fatalf("unexpected first recovery result: %+v", first)
	}
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatalf("regenerated config is not loadable: %v", err)
	}
	if cfg.Name != "Recovered display name" {
		t.Fatalf("registered display name was not preserved: %q", cfg.Name)
	}
	if len(cfg.Providers) == 0 {
		t.Fatal("existing detection was not reused")
	}

	before, err := os.ReadFile(filepath.Join(root, config.FileName))
	if err != nil {
		t.Fatal(err)
	}
	second, err := app.RegenerateProjectConfig(root, false)
	if err != nil {
		t.Fatalf("repeat regeneration: %v", err)
	}
	if second.Outcome != config.RecoveryUnchanged {
		t.Fatalf("valid configuration must not be overwritten: %+v", second)
	}
	after, err := os.ReadFile(filepath.Join(root, config.FileName))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("idempotent recovery changed a valid configuration")
	}
}

func TestRegenerateProjectConfigCorruptRequiresExplicitReplacement(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	path := filepath.Join(root, config.FileName)
	corrupt := []byte("{ definitely not json")
	if err := os.WriteFile(path, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	app := &App{managers: map[string]*manager.Manager{}}

	refused, err := app.RegenerateProjectConfig(root, false)
	if err == nil || refused.State != config.ConfigCorrupt {
		t.Fatalf("corrupt config must require explicit replacement: %+v, %v", refused, err)
	}
	unchanged, _ := os.ReadFile(path)
	if string(unchanged) != string(corrupt) {
		t.Fatal("corrupt config was modified without permission")
	}

	replaced, err := app.RegenerateProjectConfig(root, true)
	if err != nil {
		t.Fatalf("replace corrupt config: %v", err)
	}
	if replaced.Outcome != config.RecoveryReplaced || replaced.BackupPath == "" {
		t.Fatalf("corrupt recovery did not report a backup: %+v", replaced)
	}
	if _, err := os.Stat(replaced.BackupPath); err != nil {
		t.Fatalf("backup was not preserved: %v", err)
	}
	if _, err := config.Load(root); err != nil {
		t.Fatalf("replacement config is invalid: %v", err)
	}
}

func TestRegenerateProjectConfigDistinguishesInaccessibleRoots(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	rootFile := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(rootFile, []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := &App{managers: map[string]*manager.Manager{}}
	response, err := app.RegenerateProjectConfig(rootFile, false)
	if err == nil || response.State != config.ConfigInaccessible {
		t.Fatalf("expected inaccessible state, got %+v, %v", response, err)
	}
	if !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("error must explain the inaccessible directory: %v", err)
	}
}

func TestRegenerateMissingConfigPreservesLoadedPreferencesAndCustomProviders(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	custom := domain.Provider{
		ID: "custom", Name: "Custom runner", Kind: domain.ProviderCustom, Root: ".", Enabled: true,
		Discover: domain.DiscoverSpec{Parser: "none"},
		Run:      domain.RunSpec{All: domain.CommandSpec{Exe: "custom"}},
	}
	cfg := config.Normalise(root, domain.ProjectConfig{Version: 1, Name: "recovered", Providers: []domain.Provider{custom}})
	cfg.UI.MinimiseToTray = domain.Bool(false)
	cfg.UI.ColourFormattedOutput = domain.Bool(false)
	cfg.UI.LiveOutputHeight = 444
	cfg.UI.LogRetentionDays = 21
	if err := config.Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.NewFromProject(root)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{projectRoot: root, managers: map[string]*manager.Manager{root: mgr}}
	if err := os.Remove(filepath.Join(root, config.FileName)); err != nil {
		t.Fatal(err)
	}

	response, err := app.RegenerateProjectConfig(root, false)
	if err != nil {
		t.Fatalf("regenerate missing config with loaded state: %v", err)
	}
	if response.Startup.UI.MinimiseToTrayEnabled() || response.Startup.UI.ColourFormattedOutputEnabled() {
		t.Fatalf("recoverable preferences were lost: %+v", response.Startup.UI)
	}
	if response.Startup.UI.LiveOutputHeight != 444 || response.Startup.UI.LogRetentionDays != 21 {
		t.Fatalf("window and retention preferences were lost: %+v", response.Startup.UI)
	}
	loaded, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	foundCustom := false
	for _, provider := range loaded.Providers {
		if provider.ID == "custom" && provider.Kind == domain.ProviderCustom {
			foundCustom = true
		}
	}
	if !foundCustom {
		t.Fatalf("custom provider was not preserved from loaded configuration: %+v", loaded.Providers)
	}
}
