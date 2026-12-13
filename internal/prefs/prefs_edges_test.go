package prefs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectRegistryRulesAndPathResolution(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TESTDESK_CONFIG_HOME", home)
	root := t.TempDir()

	if path, err := Path(); err != nil || path != filepath.Join(home, "TestDesk", "preferences.json") {
		t.Fatalf("the override decides where preferences live: %q %v", path, err)
	}

	// A blank name falls back to the folder name.
	value, err := UpsertProject(root, "  ")
	if err != nil || len(value.Projects) != 1 || value.Projects[0].Name != filepath.Base(root) {
		t.Fatalf("upsert without a name: %+v %v", value.Projects, err)
	}
	// Renaming is display-only and needs a name and a known project.
	if _, err = RenameProject(root, "  "); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("rename to nothing: %v", err)
	}
	if _, err = RenameProject(filepath.Join(root, "stranger"), "x"); err == nil || !strings.Contains(err.Error(), "not known") {
		t.Fatalf("rename of an unknown project: %v", err)
	}
	if value, err = RenameProject(root, "Display"); err != nil || value.Projects[0].Name != "Display" {
		t.Fatalf("rename: %+v %v", value.Projects, err)
	}

	// A last-opened root that is not in the list is kept, and forgetting the last
	// project moves the "last" marker to one that remains.
	other := t.TempDir()
	if err = Save(Preferences{LastProjectRoot: other}); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load()
	if err != nil || len(loaded.Projects) != 1 || loaded.LastProjectRoot != other || loaded.Projects[0].Name != filepath.Base(other) {
		t.Fatalf("a bare last project becomes a registry entry: %+v %v", loaded, err)
	}
	if _, err = UpsertProject(root, "Display"); err != nil {
		t.Fatal(err)
	}
	after, err := ForgetProject(root)
	if err != nil || len(after.Projects) != 1 || after.LastProjectRoot != other {
		t.Fatalf("forgetting the last project hands the marker to another: %+v %v", after, err)
	}
	empty, err := ForgetProject(other)
	if err != nil || len(empty.Projects) != 0 || empty.LastProjectRoot != "" {
		t.Fatalf("forgetting everything empties the registry: %+v %v", empty, err)
	}

	// A corrupt preferences file is an error, not silently replaced by defaults.
	path, _ := Path()
	if err = os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(); err == nil {
		t.Fatal("corrupt preferences must be reported")
	}
	if _, err = UpsertProject(root, "x"); err == nil {
		t.Fatal("an update must not overwrite preferences it cannot read")
	}
}

func TestPathFallsBackToTheUserConfigDirectory(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", "")
	path, err := Path()
	if err != nil {
		t.Skipf("no user config directory in this environment: %v", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(path), "TestDesk/preferences.json") {
		t.Fatalf("default location: %s", path)
	}
}
