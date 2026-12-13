package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// isolatedInstaller gives each test its own home and project, and a TestDesk
// binary that really exists, so health reflects the files and not the host.
func isolatedInstaller(t *testing.T) (Installer, string, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("APPDATA", filepath.Join(root, "AppData"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, ".config"))
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(root, "testdesk-bin.exe")
	if err := os.WriteFile(binary, []byte("not a real program"), 0o755); err != nil {
		t.Fatal(err)
	}
	installer, err := NewInstaller(project, binary)
	if err != nil {
		t.Fatal(err)
	}
	return installer, project, binary
}

func healthOf(t *testing.T, installer Installer, target TargetID) (Health, string) {
	t.Helper()
	workspaces, err := installer.Detect()
	if err != nil {
		t.Fatal(err)
	}
	for _, workspace := range workspaces {
		if workspace.ID == target {
			return workspace.Health, workspace.HealthDetail
		}
	}
	t.Fatalf("no workspace for %s", target)
	return "", ""
}

func writeFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHealthReadsAvailableDetectedAndActive(t *testing.T) {
	installer, project, _ := isolatedInstaller(t)

	if health, _ := healthOf(t, installer, TargetOpenCode); health != HealthAvailable {
		t.Fatalf("an agent that is not there is %q, want available", health)
	}
	writeFile(t, filepath.Join(project, "AGENTS.md"), "# rules\n")
	if health, detail := healthOf(t, installer, TargetOpenCode); health != HealthDetected || detail == "" {
		t.Fatalf("a present agent without TestDesk is %q (%q), want detected", health, detail)
	}

	for _, target := range []TargetID{TargetClaude, TargetCursorGemini, TargetWindsurf, TargetCline, TargetCodex, TargetOpenCode} {
		installed, err := installer.Install(target)
		if err != nil {
			t.Fatalf("install %s: %v", target, err)
		}
		if installed.Health != HealthActive || installed.HealthDetail != "" {
			t.Errorf("%s straight after install: %q %q, want a plain active", target, installed.Health, installed.HealthDetail)
		}
		if health, _ := healthOf(t, installer, target); health != HealthActive {
			t.Errorf("%s detected again as %q, want active", target, health)
		}
	}

	workspaces, _ := installer.Detect()
	for _, workspace := range workspaces {
		if workspace.ManualOnly && (workspace.Health != "" || workspace.HealthDetail != "") {
			t.Errorf("%s is copied by hand and has no health, got %q", workspace.ID, workspace.Health)
		}
	}
}

// Each fault below is one an agent would hit when it starts: the entry is there
// and it will not run, or will not run as intended.
func TestHealthReportsEntriesThatWillNotRun(t *testing.T) {
	cases := []struct {
		name    string
		target  TargetID
		mutate  func(t *testing.T, installer Installer, project string, binary string)
		want    Health
		mention string
	}{
		{"program deleted", TargetClaude, func(t *testing.T, _ Installer, _ string, binary string) {
			if err := os.Remove(binary); err != nil {
				t.Fatal(err)
			}
		}, HealthBroken, "was not found"},
		{"program is a folder", TargetWindsurf, func(t *testing.T, installer Installer, _ string, binary string) {
			if err := os.Remove(binary); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(binary, 0o755); err != nil {
				t.Fatal(err)
			}
		}, HealthBroken, "was not found"},
		{"no command", TargetCline, func(t *testing.T, _ Installer, project string, _ string) {
			writeFile(t, filepath.Join(project, ".vscode", "mcp.json"), `{"servers":{"testdesk":{"type":"stdio"}}}`)
		}, HealthBroken, "no command"},
		{"entry is not an object", TargetCline, func(t *testing.T, _ Installer, project string, _ string) {
			writeFile(t, filepath.Join(project, ".vscode", "mcp.json"), `{"servers":{"testdesk":true}}`)
		}, HealthBroken, "cannot be read"},
		{"file damaged", TargetCursorGemini, func(t *testing.T, _ Installer, project string, _ string) {
			writeFile(t, filepath.Join(project, ".cursor", "mcp.json"), `{"mcpServers": {"testdesk": {"command": `)
		}, HealthBroken, "cannot be read"},
		{"mcp argument missing", TargetClaude, func(t *testing.T, installer Installer, project string, binary string) {
			writeFile(t, filepath.Join(project, ".mcp.json"), `{"mcpServers":{"testdesk":{"command":`+quote(binary)+`}}}`)
		}, HealthMisconfigured, "mcp argument"},
		{"entry switched off", TargetCursorGemini, func(t *testing.T, _ Installer, project string, binary string) {
			writeFile(t, filepath.Join(project, ".cursor", "mcp.json"), `{"mcpServers":{"testdesk":{"command":`+quote(binary)+`,"args":["mcp"],"disabled":true}}}`)
		}, HealthMisconfigured, "switched off"},
		{"opencode disabled", TargetOpenCode, func(t *testing.T, _ Installer, project string, binary string) {
			writeFile(t, filepath.Join(project, "opencode.json"), `{"mcp":{"testdesk":{"type":"local","command":[`+quote(binary)+`,"mcp"],"enabled":false}}}`)
		}, HealthMisconfigured, "switched off"},
		{"opencode without mcp", TargetOpenCode, func(t *testing.T, _ Installer, project string, binary string) {
			writeFile(t, filepath.Join(project, "opencode.json"), `{"mcp":{"testdesk":{"type":"local","command":[`+quote(binary)+`],"enabled":true}}}`)
		}, HealthMisconfigured, "mcp argument"},
		{"codex disabled", TargetCodex, func(t *testing.T, _ Installer, _ string, binary string) {
			writeFile(t, filepath.Join(homeDir(), ".codex", "config.toml"), "[mcp_servers.testdesk]\ncommand = "+quote(binary)+"\nargs = [\"mcp\"]\nenabled = false\n")
		}, HealthMisconfigured, "switched off"},
		{"codex without args", TargetCodex, func(t *testing.T, _ Installer, _ string, binary string) {
			writeFile(t, filepath.Join(homeDir(), ".codex", "config.toml"), "[mcp_servers.testdesk]\ncommand = "+quote(binary)+"\n")
		}, HealthMisconfigured, "mcp argument"},
		{"codex program deleted", TargetCodex, func(t *testing.T, _ Installer, _ string, binary string) {
			if err := os.Remove(binary); err != nil {
				t.Fatal(err)
			}
		}, HealthBroken, "was not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			installer, project, binary := isolatedInstaller(t)
			if _, err := installer.Install(tc.target); err != nil {
				t.Fatal(err)
			}
			if health, _ := healthOf(t, installer, tc.target); health != HealthActive {
				t.Fatalf("before the fault the entry is %q, want active", health)
			}
			tc.mutate(t, installer, project, binary)
			health, detail := healthOf(t, installer, tc.target)
			if health != tc.want || !strings.Contains(detail, tc.mention) {
				t.Fatalf("got %q %q, want %q mentioning %q", health, detail, tc.want, tc.mention)
			}
		})
	}
}

func quote(path string) string {
	return `"` + strings.ReplaceAll(path, `\`, `\\`) + `"`
}

// An agent config the user wrote by hand, with no TestDesk in it, is not
// TestDesk's fault and must not show as broken.
func TestHealthIgnoresUnreadableFilesThatNeverMentionTestDesk(t *testing.T) {
	installer, project, _ := isolatedInstaller(t)
	writeFile(t, filepath.Join(project, ".vscode", "mcp.json"), "// the user's own notes\n{")
	if health, _ := healthOf(t, installer, TargetCline); health != HealthDetected {
		t.Fatalf("got %q, want detected", health)
	}
	writeFile(t, filepath.Join(project, ".vscode", "mcp.json"), `{"servers":{"someone-else":{"command":"x"}}}`)
	if health, _ := healthOf(t, installer, TargetCline); health != HealthDetected {
		t.Fatalf("another server's entry must not count: got %q", health)
	}
}

// A working entry in one file does not hide a broken entry in another.
func TestHealthReportsTheWorstOfAnAgentsConfigFiles(t *testing.T) {
	installer, project, binary := isolatedInstaller(t)
	writeFile(t, filepath.Join(project, ".mcp.json"), `{"mcpServers":{"testdesk":{"command":`+quote(binary)+`,"args":["mcp"]}}}`)
	if health, _ := healthOf(t, installer, TargetClaude); health != HealthActive {
		t.Fatalf("project file alone: %q", health)
	}
	writeFile(t, claudeDesktopConfigPath(), `{"mcpServers":{"testdesk":{"command":"/no/such/testdesk","args":["mcp"]}}}`)
	health, detail := healthOf(t, installer, TargetClaude)
	if health != HealthBroken || !strings.Contains(detail, "/no/such/testdesk") {
		t.Fatalf("a dead entry in the desktop config: %q %q", health, detail)
	}
}

// Installs made by the command line point at another TestDesk binary. They work,
// so they are active, and the detail says which copy runs.
func TestHealthAcceptsAnotherWorkingCopyAndNamesIt(t *testing.T) {
	installer, project, _ := isolatedInstaller(t)
	other := filepath.Join(filepath.Dir(installer.BinaryPath), "testdesk-cli-other.exe")
	writeFile(t, other, "x")
	if err := os.Chmod(other, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(project, ".mcp.json"), `{"mcpServers":{"testdesk":{"command":`+quote(other)+`,"args":["mcp"]}}}`)
	health, detail := healthOf(t, installer, TargetClaude)
	if health != HealthActive || !strings.Contains(detail, "different copy") || !strings.Contains(detail, other) {
		t.Fatalf("got %q %q", health, detail)
	}
}

func TestCodexTableReadsEscapedAndLiteralStrings(t *testing.T) {
	content := "model = \"x\"\n\n[mcp_servers.other]\ncommand = \"other\"\n\n[mcp_servers.testdesk]\n" +
		"command = \"C:\\\\Program Files\\\\TestDesk\\\\testdesk.exe\"\nargs = ['serve', \"mcp\"]\nenabled = true\n\n[tools]\nx = 1\n"
	entry, state := readTOMLEntry(content)
	if state != entryFound || entry.Command != `C:\Program Files\TestDesk\testdesk.exe` || len(entry.Args) != 2 || entry.Args[1] != "mcp" || entry.Disabled {
		t.Fatalf("got %+v %v", entry, state)
	}
	if _, state := readTOMLEntry("[mcp_servers.other]\ncommand = \"x\"\n"); state != entryAbsent {
		t.Fatalf("another server's table is not ours: %v", state)
	}
}
