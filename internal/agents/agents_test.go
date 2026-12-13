package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallProjectJSONTargets(t *testing.T) {
	project := t.TempDir()
	t.Setenv("HOME", project)
	t.Setenv("USERPROFILE", project)
	installer, err := NewInstaller(project, filepath.Join(project, "testdesk.exe"))
	if err != nil {
		t.Fatal(err)
	}

	for _, target := range []TargetID{TargetClaude, TargetOpenCode, TargetCursorGemini, TargetCline} {
		workspace, err := installer.Install(target)
		if err != nil {
			t.Fatalf("install %s: %v", target, err)
		}
		if !workspace.Installed {
			t.Fatalf("expected %s to report installed", target)
		}
	}
	vscodeData, err := os.ReadFile(filepath.Join(project, ".vscode", "mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(vscodeData), `"servers"`) || !strings.Contains(string(vscodeData), `"type": "stdio"`) {
		t.Fatalf("expected VS Code servers stdio schema in .vscode/mcp.json: %s", vscodeData)
	}
}

func TestGlobalMCPTargetsOmitProjectArg(t *testing.T) {
	installer, err := NewInstaller("", filepath.Join("C:", "TestDesk.exe"))
	if err != nil {
		t.Fatal(err)
	}
	manual := installer.Manual(TargetAntigravity)
	if !strings.Contains(manual, `"args": [`) || !strings.Contains(manual, `"mcp"`) {
		t.Fatalf("unexpected Antigravity config: %s", manual)
	}
	if strings.Contains(manual, "--project") {
		t.Fatalf("expected no --project arg in Antigravity manual config: %s", manual)
	}
	if strings.Contains(manual, `"cwd"`) || strings.Contains(manual, `"env"`) {
		t.Fatalf("expected empty cwd and env to be omitted from Antigravity manual config: %s", manual)
	}

	codex := installer.Manual(TargetCodex)
	if !strings.Contains(codex, `args = ["mcp"]`) {
		t.Fatalf("unexpected Codex config: %s", codex)
	}
	if strings.Contains(codex, "--project") || strings.Contains(codex, "cwd =") {
		t.Fatalf("expected no --project or cwd in Codex manual config: %s", codex)
	}
}

func TestRemoveTomlTable(t *testing.T) {
	input := `model = "gpt-5"

[mcp_servers.testdesk]
command = "old"
args = []

[mcp_servers.other]
command = "keep"
`
	output := removeTomlTable(input, "mcp_servers.testdesk")
	if strings.Contains(output, "command = \"old\"") {
		t.Fatal("old TestDesk table was not removed")
	}
	if !strings.Contains(output, "[mcp_servers.other]") {
		t.Fatal("other MCP server table was removed")
	}
}

func TestInstallBacksUpExistingConfig(t *testing.T) {
	project := t.TempDir()
	path := filepath.Join(project, ".mcp.json")
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"other":{"command":"keep"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	installer, err := NewInstaller(project, filepath.Join(project, "testdesk.exe"))
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := installer.Install(TargetClaudeCode)
	if err != nil {
		t.Fatal(err)
	}
	if workspace.BackupPath == "" {
		t.Fatal("installer did not report the backup path")
	}

	backups, err := filepath.Glob(path + ".testdesk-backup-*")
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 {
		t.Fatalf("expected one backup, got %v", backups)
	}
	data, err := os.ReadFile(backups[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"other"`) {
		t.Fatalf("backup did not preserve prior configuration: %s", data)
	}
}

func TestInstallReportsInstructionFailureAfterMCPConfig(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, ".agents"), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	installer, err := NewInstaller(project, filepath.Join(project, "testdesk.exe"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = installer.Install(TargetClaudeCode)
	if err == nil || !strings.Contains(err.Error(), "MCP configuration was installed") {
		t.Fatalf("expected explicit partial-install error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(project, ".mcp.json")); err != nil {
		t.Fatalf("MCP configuration should have been installed: %v", err)
	}
}

func TestEveryTargetInstallsIntoAnIsolatedHomeAndAReinstallChangesNothingElse(t *testing.T) {
	project := t.TempDir()
	t.Setenv("HOME", project)
	t.Setenv("USERPROFILE", project)
	t.Setenv("APPDATA", filepath.Join(project, "AppData"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(project, ".config"))
	installer, err := NewInstaller(project, filepath.Join(project, "testdesk-bin"))
	if err != nil {
		t.Fatal(err)
	}
	targets := []TargetID{TargetUniversal, TargetClaude, TargetCursorGemini, TargetWindsurf, TargetCline, TargetCodex, TargetOpenCode, TargetCLI,
		TargetClaudeCode, TargetClaudeDesktop, TargetAntigravity, TargetCursor, TargetVSCode}
	for _, target := range targets {
		if target == TargetUniversal || target == TargetCLI {
			// These two are copied by hand: installing one is refused by design.
			if _, err := installer.Install(target); err == nil {
				t.Errorf("%s must not be installable", target)
			}
			if strings.TrimSpace(installer.Manual(target)) == "" {
				t.Errorf("%s has no manual instructions", target)
			}
			continue
		}
		first, err := installer.Install(target)
		if err != nil {
			t.Errorf("install %s: %v", target, err)
			continue
		}
		again, err := installer.Install(target)
		if err != nil || again.ConfigPath != first.ConfigPath {
			t.Errorf("reinstall %s: %+v %v", target, again, err)
		}
		if manual := installer.Manual(target); strings.TrimSpace(manual) == "" {
			t.Errorf("%s has no manual instructions", target)
		}
	}
	if _, err := installer.Install(TargetID("no-such-agent")); err == nil {
		t.Error("an unknown target must be refused")
	}
	workspaces, err := installer.Detect()
	if err != nil || len(workspaces) == 0 {
		t.Fatalf("detect: %v %v", workspaces, err)
	}
	Sort(workspaces)
	for i := 1; i < len(workspaces); i++ {
		if workspaces[i-1].Name > workspaces[i].Name {
			t.Errorf("workspaces are sorted by name: %q before %q", workspaces[i-1].Name, workspaces[i].Name)
		}
	}
	codex, err := os.ReadFile(filepath.Join(project, ".codex", "config.toml"))
	if err == nil && strings.Count(string(codex), "[mcp_servers.testdesk]") != 1 {
		t.Errorf("a reinstall must replace the Codex table, not append another: %s", codex)
	}
}
