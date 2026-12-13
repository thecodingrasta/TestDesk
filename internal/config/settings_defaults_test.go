package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func TestNormaliseDefaultsNewDesktopSettings(t *testing.T) {
	cfg := Normalise(t.TempDir(), domain.ProjectConfig{})
	if !cfg.UI.MinimiseToTrayEnabled() {
		t.Fatal("minimise to tray must default to enabled for existing configurations")
	}
	if !cfg.UI.ColourFormattedOutputEnabled() {
		t.Fatal("colour-formatted output must default to enabled")
	}
	if cfg.UI.LiveOutputHeight != domain.DefaultLiveOutputHeight {
		t.Fatalf("live output height default = %d", cfg.UI.LiveOutputHeight)
	}
	if domain.DefaultLiveOutputHeight != 220 {
		t.Fatalf("default live output height should be compact: %d", domain.DefaultLiveOutputHeight)
	}
}

func TestNewDesktopSettingsPersistExplicitFalse(t *testing.T) {
	root := t.TempDir()
	cfg := Normalise(root, domain.ProjectConfig{})
	cfg.UI.MinimiseToTray = domain.Bool(false)
	cfg.UI.ColourFormattedOutput = domain.Bool(false)
	cfg.UI.LiveOutputHeight = 321
	cfg.UI.LiveOutputCollapsed = true
	cfg.UI.ManagerX = -1200
	cfg.UI.ManagerY = 40
	cfg.UI.ManagerPositionSet = true
	if err := Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.UI.MinimiseToTrayEnabled() || loaded.UI.ColourFormattedOutputEnabled() {
		t.Fatalf("explicit false settings were not retained: %+v", loaded.UI)
	}
	if loaded.UI.LiveOutputHeight != 321 || !loaded.UI.LiveOutputCollapsed || !loaded.UI.ManagerPositionSet || loaded.UI.ManagerX != -1200 {
		t.Fatalf("live output or geometry settings were not retained: %+v", loaded.UI)
	}
}

func TestInspectDistinguishesConfigurationStates(t *testing.T) {
	root := t.TempDir()
	if got := Inspect(root); got.State != ConfigMissing {
		t.Fatalf("missing state = %q", got.State)
	}
	path := root + string(os.PathSeparator) + FileName
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Inspect(root); got.State != ConfigCorrupt {
		t.Fatalf("corrupt state = %q", got.State)
	}
	cfg := Detect(root)
	if err := Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	if got := Inspect(root); got.State != ConfigValid || got.Config.Name != cfg.Name {
		t.Fatalf("valid state = %+v", got)
	}
}

func TestLoadAcceptsUTF8ByteOrderMark(t *testing.T) {
	root := t.TempDir()
	cfg := Normalise(root, domain.ProjectConfig{Name: "BOM project"})
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	bom := append([]byte{0xEF, 0xBB, 0xBF}, data...)
	if err := os.WriteFile(filepath.Join(root, FileName), bom, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root)
	if err != nil {
		t.Fatalf("Windows PowerShell UTF-8 BOM must not make a valid config corrupt: %v", err)
	}
	if loaded.Name != "BOM project" {
		t.Fatalf("unexpected config loaded: %+v", loaded)
	}
}
