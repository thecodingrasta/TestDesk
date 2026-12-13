package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallRefusesIncompleteOrUnknownTargets(t *testing.T) {
	root := t.TempDir()
	for name, installer := range map[string]Installer{
		"no project":     {BinaryPath: "testdesk"},
		"no binary":      {ProjectRoot: root},
		"unknown target": {ProjectRoot: root, BinaryPath: "testdesk"},
	} {
		target := TargetCline
		want := "required"
		if name == "unknown target" {
			target, want = TargetID("bogus"), "unknown MCP target"
		}
		if _, err := installer.Install(target); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
	if _, err := NewInstaller("", ""); err != nil {
		t.Fatalf("a blank project root resolves to the working directory: %v", err)
	}
	for _, manual := range []TargetID{TargetUniversal, TargetCLI} {
		installer := Installer{ProjectRoot: root, BinaryPath: "testdesk"}
		if _, err := installer.Install(manual); err == nil || !strings.Contains(err.Error(), "manual") {
			t.Errorf("%s cannot be installed automatically: %v", manual, err)
		}
	}
}

func TestManualCommandQuotesPathsWithSpaces(t *testing.T) {
	plain := Installer{BinaryPath: "/usr/local/bin/testdesk"}
	spaced := Installer{BinaryPath: `C:\Program Files\TestDesk\testdesk.exe`}
	if got := plain.Manual(TargetCLI); got != "/usr/local/bin/testdesk mcp" {
		t.Errorf("plain path: %q", got)
	}
	if got := spaced.Manual(TargetCLI); got != `"C:\\Program Files\\TestDesk\\testdesk.exe" mcp` {
		t.Errorf("spaced path: %q", got)
	}
}

// An existing MCP file that is not JSON is never discarded: a copy is kept, and
// the new file keeps working for the editor that reads it.
func TestInstallKeepsACopyOfAnMCPFileItCannotParse(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".vscode", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("// comments are not JSON\n{"), 0o644); err != nil {
		t.Fatal(err)
	}
	installer, err := NewInstaller(root, filepath.Join(root, "testdesk"))
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := installer.Install(TargetCline)
	if err != nil || !workspace.Installed {
		t.Fatalf("install: %+v %v", workspace, err)
	}
	if workspace.BackupPath == "" {
		t.Fatal("the replaced file must be backed up")
	}
	if body, readErr := os.ReadFile(workspace.BackupPath); readErr != nil || !strings.Contains(string(body), "comments are not JSON") {
		t.Fatalf("backup content: %q %v", body, readErr)
	}
	if body, _ := os.ReadFile(path + ".bak"); !strings.Contains(string(body), "comments are not JSON") {
		t.Fatalf("the unparseable original must also be kept beside the file: %q", body)
	}
}

func TestInstructionBlocksAreAddedUpdatedAndNeverDuplicated(t *testing.T) {
	root := t.TempDir()
	agentsPath := filepath.Join(root, "AGENTS.md")
	if err := os.WriteFile(agentsPath, []byte("# Project rules\n\nKeep this.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallSkills(root); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(agentsPath)
	if !strings.HasPrefix(string(first), "# Project rules") || !strings.Contains(string(first), BlockStartTag) {
		t.Fatalf("existing content stays and the block is appended:\n%s", first)
	}

	// Content around an outdated block is preserved while the block is replaced.
	stale := strings.Replace(string(first), "Use TestDesk MCP tools", "OUTDATED", 1) + "\nTrailing notes.\n"
	if err := os.WriteFile(agentsPath, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := InstallSkills(root)
	if err != nil {
		t.Fatal(err)
	}
	updated, _ := os.ReadFile(agentsPath)
	if strings.Contains(string(updated), "OUTDATED") || !strings.Contains(string(updated), "Trailing notes.") || strings.Count(string(updated), BlockStartTag) != 1 {
		t.Fatalf("the block must be refreshed in place, once:\n%s", updated)
	}
	if !contains(result.UpdatedFiles, "AGENTS.md") {
		t.Fatalf("AGENTS.md should be reported as updated: %+v", result)
	}

	if got := updateDelimitedBlock("   \n", BlockStartTag, BlockEndTag, "block"); got != "block\n" {
		t.Errorf("an empty file becomes just the block: %q", got)
	}
}

func TestInstallSkillsRequiresAProjectRoot(t *testing.T) {
	if _, err := InstallSkills("  "); err == nil || !strings.Contains(err.Error(), "project root") {
		t.Fatalf("blank root: %v", err)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
