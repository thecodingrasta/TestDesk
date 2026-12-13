package mcp_test

import (
	"encoding/json"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/manager"
)

// Tools that no other test calls: settings, history, run artifacts and the skill
// installer, driven against a real sample project.
func TestProjectSettingsHistoryArtifactsAndSkillsAreAvailableOverMCP(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	project := copySampleProject(t)
	root, err := json.Marshal(project)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.NewFromProject(project)
	if err != nil {
		t.Fatal(err)
	}
	if settings := callTool(t, mgr, "testdesk_settings", `{}`); settings["projectName"] != "sample-project" || settings["providers"] == nil {
		t.Fatalf("settings: %v", settings)
	}
	if discovered := callTool(t, mgr, "testdesk_discover", `{}`); discovered["outcome"] != "completed" {
		t.Fatalf("discover: %v", discovered)
	}
	run := callTool(t, mgr, "testdesk_run", `{"query":"ValidOrder"}`)
	runID, _ := run["runId"].(string)
	if runID == "" {
		t.Fatalf("run: %v", run)
	}
	callTool(t, mgr, "testdesk_wait", `{"timeoutMs":20000}`)
	if history := callTool(t, mgr, "testdesk_history", `{}`); history["total"] == float64(0) {
		t.Fatalf("a finished run is in the history: %v", history)
	}
	if artifacts := callTool(t, mgr, "testdesk_artifacts", `{"runId":"`+runID+`"}`); artifacts == nil {
		t.Fatal("artifacts")
	}
	if installed := callTool(t, mgr, "testdesk_skills_install", `{"projectRoot":`+string(root)+`}`); installed == nil {
		t.Fatal("skills")
	}
}
