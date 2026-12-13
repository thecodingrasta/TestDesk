package toolchain

import (
	"path/filepath"
	"testing"
)

func fakeFiles(paths ...string) func(string) bool {
	set := map[string]bool{}
	for _, p := range paths {
		set[filepath.Clean(p)] = true
	}
	return func(path string) bool { return set[filepath.Clean(path)] }
}

func TestPytestIsFoundInTheProjectVirtualenv(t *testing.T) {
	root := filepath.FromSlash("/work/app")
	for goos, bin := range map[string]string{"windows": "Scripts/pytest.exe", "linux": "bin/pytest", "darwin": "bin/pytest"} {
		exists := fakeFiles(filepath.Join(root, ".venv", "pyvenv.cfg"), filepath.Join(root, ".venv", filepath.FromSlash(bin)))
		got, ok := resolveProjectTool(root, "pytest", goos, exists)
		if !ok || got != filepath.Join(root, ".venv", filepath.FromSlash(bin)) {
			t.Errorf("%s: got %q ok=%t", goos, got, ok)
		}
	}
}

func TestOnlyARealVirtualenvCounts(t *testing.T) {
	root := filepath.FromSlash("/work/app")
	// A folder named "env" that is not a virtualenv (no pyvenv.cfg) must be ignored.
	exists := fakeFiles(filepath.Join(root, "env", "bin", "pytest"))
	if got, ok := resolveProjectTool(root, "pytest", "linux", exists); ok {
		t.Fatalf("used %q although env has no pyvenv.cfg", got)
	}
}

func TestVirtualenvWithoutTheToolFallsBackToPath(t *testing.T) {
	root := filepath.FromSlash("/work/app")
	exists := fakeFiles(filepath.Join(root, ".venv", "pyvenv.cfg"))
	if _, ok := resolveProjectTool(root, "pytest", "linux", exists); ok {
		t.Fatal("a virtualenv without pytest must leave PATH resolution in charge")
	}
}

func TestPreferredVirtualenvNameWins(t *testing.T) {
	root := filepath.FromSlash("/work/app")
	exists := fakeFiles(
		filepath.Join(root, "venv", "pyvenv.cfg"), filepath.Join(root, "venv", "bin", "pytest"),
		filepath.Join(root, ".venv", "pyvenv.cfg"), filepath.Join(root, ".venv", "bin", "pytest"),
	)
	got, _ := resolveProjectTool(root, "pytest", "linux", exists)
	if got != filepath.Join(root, ".venv", "bin", "pytest") {
		t.Fatalf("got %q, want .venv first", got)
	}
}

func TestToolNamesThatAreNotBareAreNeverResolved(t *testing.T) {
	root := filepath.FromSlash("/work/app")
	exists := func(string) bool { return true }
	for _, name := range []string{"", "../pytest", `..\pytest`, "bin/pytest", "/usr/bin/pytest"} {
		if got, ok := resolveProjectTool(root, name, "linux", exists); ok {
			t.Errorf("%q resolved to %q", name, got)
		}
	}
	if _, ok := resolveProjectTool("", "pytest", "linux", exists); ok {
		t.Error("an empty working directory resolved")
	}
}

func TestOnlyPytestNamesAreRecognised(t *testing.T) {
	for exe, want := range map[string]bool{"pytest": true, "PYTEST": true, "py.test": true, "python": false, "pip": false, "": false, "pytest-xdist": false} {
		if got := IsProjectPythonTool(exe); got != want {
			t.Errorf("IsProjectPythonTool(%q) = %t", exe, got)
		}
	}
}
