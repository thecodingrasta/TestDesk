package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func TestValidateNamesTheFirstProblemWithAConfiguration(t *testing.T) {
	enabled := domain.Provider{ID: "p", Kind: domain.ProviderCustom, Enabled: true, Run: domain.RunSpec{All: domain.CommandSpec{Exe: "x"}}}
	with := func(edit func(*domain.ProjectConfig)) domain.ProjectConfig {
		cfg := domain.ProjectConfig{Version: 1, UI: domain.UIConfig{WidgetMode: domain.VisibilityWhenActive, TopmostMode: domain.VisibilityOff}, Providers: []domain.Provider{enabled}}
		edit(&cfg)
		return cfg
	}
	tests := []struct {
		name string
		cfg  domain.ProjectConfig
		want string
	}{
		{"valid", with(func(*domain.ProjectConfig) {}), ""},
		{"version", with(func(c *domain.ProjectConfig) { c.Version = 2 }), "unsupported config version 2"},
		{"widget mode", with(func(c *domain.ProjectConfig) { c.UI.WidgetMode = "sometimes" }), "unsupported widget mode"},
		{"topmost mode", with(func(c *domain.ProjectConfig) { c.UI.TopmostMode = "sometimes" }), "unsupported topmost mode"},
		{"missing id", with(func(c *domain.ProjectConfig) { c.Providers[0].ID = " " }), "provider id is required"},
		{"duplicate id", with(func(c *domain.ProjectConfig) { c.Providers = append(c.Providers, c.Providers[0]) }), "duplicate provider id"},
		{"missing kind", with(func(c *domain.ProjectConfig) { c.Providers[0].Kind = "" }), "kind is required"},
		{"enabled without a command", with(func(c *domain.ProjectConfig) { c.Providers[0].Run = domain.RunSpec{} }), "no run.all command"},
	}
	for _, test := range tests {
		err := Validate(test.cfg)
		if test.want == "" {
			if err != nil {
				t.Errorf("%s: %v", test.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v, want %q", test.name, err, test.want)
		}
	}
	// A disabled provider needs no command: it can be configured before it is usable.
	disabled := with(func(c *domain.ProjectConfig) { c.Providers[0].Enabled = false; c.Providers[0].Run = domain.RunSpec{} })
	if err := Validate(disabled); err != nil {
		t.Errorf("disabled provider: %v", err)
	}
}

func TestInspectAndRegenerateReportEveryConfigurationState(t *testing.T) {
	if got := Inspect("  "); got.State != ConfigInaccessible || got.Err == nil {
		t.Fatalf("blank root: %+v", got)
	}
	if got := Inspect(filepath.Join(t.TempDir(), "absent")); got.State != ConfigInaccessible {
		t.Fatalf("absent root: %+v", got)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Inspect(file); got.State != ConfigInaccessible || !strings.Contains(got.Err.Error(), "not a directory") {
		t.Fatalf("a file as root: %+v", got)
	}
	if _, err := Regenerate(file, "", false); err == nil {
		t.Fatal("an inaccessible root cannot be regenerated")
	}

	root := t.TempDir()
	if got := Inspect(root); got.State != ConfigMissing {
		t.Fatalf("empty folder: %+v", got)
	}
	// Missing configuration is created, warning that nothing was detected.
	created, err := Regenerate(root, "Named", false)
	if err != nil || created.Outcome != RecoveryRegenerated || created.Config.Name != "Named" || len(created.Warnings) == 0 {
		t.Fatalf("regenerate missing: %+v %v", created, err)
	}
	// A valid one is never touched.
	if again, err := Regenerate(root, "Other", true); err != nil || again.Outcome != RecoveryUnchanged || again.Config.Name != "Named" {
		t.Fatalf("regenerate valid: %+v %v", again, err)
	}

	// A corrupt one needs permission, and is backed up before it is replaced.
	path := filepath.Join(root, FileName)
	if err = os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Inspect(root); got.State != ConfigCorrupt {
		t.Fatalf("corrupt: %+v", got)
	}
	if _, err = Regenerate(root, "", false); !errors.Is(err, ErrCorruptConfig) {
		t.Fatalf("without permission: %v", err)
	}
	previous := domain.ProjectConfig{Version: 1, Name: "Previous", Workspace: ".custom-workspace", UI: domain.UIConfig{LogRetentionDays: 30}}
	replaced, err := RegenerateWithPrevious(root, "", true, &previous)
	if err != nil || replaced.Outcome != RecoveryReplaced || replaced.BackupPath == "" {
		t.Fatalf("replace corrupt: %+v %v", replaced, err)
	}
	if replaced.Config.Name != "Previous" || replaced.Config.Workspace != ".custom-workspace" || replaced.Config.UI.LogRetentionDays != 30 {
		t.Fatalf("settings from the last good configuration must carry over: %+v", replaced.Config)
	}
	if body, readErr := os.ReadFile(replaced.BackupPath); readErr != nil || string(body) != "{broken" {
		t.Fatalf("the corrupt file must be preserved: %q %v", body, readErr)
	}
}
