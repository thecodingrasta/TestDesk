package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// capture runs fn with standard output redirected and returns what it printed.
func capture(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = writer
	done := make(chan string)
	go func() {
		data, _ := io.ReadAll(reader)
		done <- string(data)
	}()
	runErr := fn()
	os.Stdout = original
	_ = writer.Close()
	return <-done, runErr
}

func command(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return capture(t, func() error { return run(args) })
}

// sampleProject is a real Go module with one passing and one failing test, so every
// command below drives the real manager and the real `go test`.
func sampleProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod":         "module sample\n\ngo 1.21\n",
		"sample_test.go": "package sample\n\nimport \"testing\"\n\nfunc TestPasses(t *testing.T) {}\n\nfunc TestFails(t *testing.T) { t.Fatal(\"boom\") }\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestTheCommandLineDrivesAProjectFromInitToDiagnostics(t *testing.T) {
	// Nothing below may touch the developer's own TestDesk state or agent configs.
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	project := sampleProject(t)

	if out, err := command(t, "version"); err != nil || strings.TrimSpace(out) != version {
		t.Fatalf("version: %q %v", out, err)
	}
	if out, err := command(t); err != nil || !strings.Contains(out, "Usage:") {
		t.Fatalf("no arguments print the usage: %q %v", out, err)
	}
	if out, err := command(t, "nonsense"); err == nil || !strings.Contains(err.Error(), `unknown command "nonsense"`) || !strings.Contains(out, "Usage:") {
		t.Fatalf("unknown command: %q %v", out, err)
	}

	out, err := command(t, "init", "--project", project)
	if err != nil || !strings.Contains(out, "created") || !strings.Contains(out, "1 provider(s)") {
		t.Fatalf("init: %q %v", out, err)
	}
	if _, err := command(t, "init", "--project", project); err == nil {
		t.Fatal("init must not overwrite an existing configuration")
	}
	if _, err := command(t, "init", "--project", project, "--force"); err != nil {
		t.Fatalf("init --force: %v", err)
	}
	if out, err := command(t, "doctor", "--project", project); err != nil || !strings.Contains(out, "go-test [go-test/backend] enabled") {
		t.Fatalf("doctor: %q %v", out, err)
	}

	if out, err := command(t, "discover", "--project", project); err != nil || !strings.Contains(out, "discovered 2 test(s)") {
		t.Fatalf("discover: %q %v", out, err)
	}
	var discovered struct {
		Count int `json:"count"`
		Tests []struct {
			ID       string `json:"id"`
			FullName string `json:"fullName"`
		} `json:"tests"`
	}
	out, err = command(t, "discover", "--project", project, "--json")
	if err != nil || json.Unmarshal([]byte(out), &discovered) != nil || discovered.Count != 2 {
		t.Fatalf("discover --json: %q %v", out, err)
	}
	ids := map[string]string{}
	for _, test := range discovered.Tests {
		ids[test.FullName] = test.ID
	}

	for name, args := range map[string][]string{
		"all":          {},
		"one provider": {"--provider", "go-test"},
		"a layer":      {"--layer", "backend"},
		"a query":      {"--query", "Passes", "--limit", "5"},
	} {
		listed, err := command(t, append([]string{"list", "--project", project}, args...)...)
		if err != nil || !strings.Contains(listed, "TestPasses") {
			t.Fatalf("list %s: %q %v", name, listed, err)
		}
	}
	if listed, err := command(t, "list", "--project", project, "--status", "failed"); err != nil || strings.Contains(listed, "TestPasses") {
		t.Fatalf("a status filter must exclude tests that have not run: %q %v", listed, err)
	}
	if listed, err := command(t, "list", "--project", project, "--json"); err != nil || !strings.HasPrefix(strings.TrimSpace(listed), "[") {
		t.Fatalf("list --json: %q %v", listed, err)
	}

	passing := ids["sample.TestPasses"]
	if passing == "" {
		t.Fatalf("sample.TestPasses is not in %v", ids)
	}
	if out, err := command(t, "run", "--project", project, "--tests", passing); err != nil || !strings.Contains(out, "status: passed passed=1") {
		t.Fatalf("run a passing test: %q %v", out, err)
	}
	if out, err := command(t, "run", "--project", project, "--tests", passing, "--json"); err != nil || !strings.Contains(out, `"status": "passed"`) {
		t.Fatalf("run --json: %q %v", out, err)
	}
	if _, err := command(t, "run", "--project", project, "--tests", ids["sample.TestFails"]); err == nil || !strings.Contains(err.Error(), "failures") {
		t.Fatalf("a failing test must make the command fail: %v", err)
	}
	failedRun, err := command(t, "run", "--project", project, "--providers", "go-test", "--json")
	if err == nil || !strings.Contains(err.Error(), "failures") {
		t.Fatalf("a failing provider run must make the command fail: %v", err)
	}
	var finished struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(failedRun), &finished) != nil || finished.ID == "" {
		t.Fatalf("the run is printed as JSON: %q", failedRun)
	}
	if out, err := command(t, "run", "--project", project, "--query", "Passes", "--wait=false"); err != nil || !strings.Contains(out, "queued with") {
		t.Fatalf("run without waiting: %q %v", out, err)
	}

	if out, err := command(t, "status", "--project", project); err != nil || !strings.Contains(out, "2 tests, 1 provider(s)") {
		t.Fatalf("status: %q %v", out, err)
	}
	for _, withTests := range []bool{false, true} {
		args := []string{"status", "--project", project, "--json"}
		if withTests {
			args = append(args, "--tests")
		}
		out, err := command(t, args...)
		var snapshot struct {
			Tests []json.RawMessage `json:"tests"`
		}
		if err != nil || json.Unmarshal([]byte(out), &snapshot) != nil || (len(snapshot.Tests) > 0) != withTests {
			t.Fatalf("status --json tests=%t: %q %v", withTests, out, err)
		}
	}

	if out, err := command(t, "control", "--project", project, "--action", "pause"); err != nil || !strings.Contains(out, "applied control action pause") {
		t.Fatalf("control pause: %q %v", out, err)
	}
	if _, err := command(t, "control", "--project", project, "--action", "levitate"); err == nil {
		t.Fatal("an unknown control action must be refused")
	}
	if out, err := command(t, "diagnostics", "--project", project, "--run", finished.ID); err != nil || strings.TrimSpace(out) == "" {
		t.Fatalf("diagnostics of a run: %q %v", out, err)
	}
	if out, err := command(t, "diagnostics", "--project", project, "--run", finished.ID, "--json", "--max-bytes", "512"); err != nil || !strings.Contains(out, `"log"`) {
		t.Fatalf("diagnostics --json: %q %v", out, err)
	}

	if out, err := command(t, "mcp-smoke", "--project", project); err != nil || !strings.Contains(out, "testdesk_snapshot") {
		t.Fatalf("mcp-smoke: %q %v", out, err)
	}
	if out, err := command(t, "mcp-targets", "--project", project); err != nil || !strings.Contains(out, "cursor") {
		t.Fatalf("mcp-targets: %q %v", out, err)
	}
	if out, err := command(t, "mcp-install", "--project", project, "--target", "cursor"); err != nil || !strings.Contains(out, "installed") {
		t.Fatalf("mcp-install: %q %v", out, err)
	}
	if out, err := command(t, "mcp-targets", "--project", project); err != nil || !strings.Contains(out, "cursor-gemini\tinstalled\t") || !strings.Contains(out, "\tactive") {
		t.Fatalf("an installed agent is listed with its health: %q %v", out, err)
	}
	if _, err := command(t, "mcp-install", "--project", project, "--target", "no-such-agent"); err == nil {
		t.Fatal("an unknown agent target must be refused")
	}
}

func TestSmallHelpersTrimAndSplitTheirInput(t *testing.T) {
	if got := splitCSV(" a, b ,,c "); strings.Join(got, "|") != "a|b|c" {
		t.Errorf("splitCSV: %q", got)
	}
	if splitCSV("  ") != nil {
		t.Error("blank input has no parts")
	}
	if got := splitStatuses("failed,passed"); len(got) != 2 || got[0] != "failed" {
		t.Errorf("splitStatuses: %v", got)
	}
	if errorString(nil) != "" || errorString(os.ErrNotExist) == "" {
		t.Error("errorString")
	}
	if got, err := abs(""); err != nil || !filepath.IsAbs(got) {
		t.Errorf("an empty project means the current directory: %q %v", got, err)
	}
}

// silenceStderr hides the usage text the flag package prints for a bad flag.
func silenceStderr(t *testing.T) {
	t.Helper()
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stderr
	os.Stderr = null
	t.Cleanup(func() { os.Stderr = original; _ = null.Close() })
}

func TestEveryCommandRefusesBadFlagsAndAnUnconfiguredProject(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	silenceStderr(t)
	unconfigured := t.TempDir()

	for _, name := range []string{"init", "doctor", "discover", "list", "run", "status", "control", "diagnostics", "mcp", "mcp-targets", "mcp-install", "mcp-smoke"} {
		if _, err := command(t, name, "--no-such-flag"); err == nil {
			t.Errorf("%s accepted an unknown flag", name)
		}
		if _, err := command(t, name, "-h"); !errors.Is(err, flag.ErrHelp) {
			t.Errorf("%s -h = %v, want the help request to be passed to main", name, err)
		}
	}
	for _, name := range []string{"doctor", "discover", "list", "run", "status", "control", "diagnostics", "mcp-smoke"} {
		if _, err := command(t, name, "--project", unconfigured); err == nil {
			t.Errorf("%s ran against a folder with no configuration", name)
		}
	}
}

// A project that cannot be built still discovers, with a warning that says why,
// and the command reports failure instead of listing zero tests as success.
func TestDiscoverPrintsTheWarningAndFailsWhenAProviderCannotDiscover(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":         "module broken\n\ngo 1.21\n",
		"broken_test.go": "package broken\n\nimport \"testing\"\n\nfunc TestBroken(t *testing.T) { undefinedSymbol() }\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := command(t, "init", "--project", root); err != nil {
		t.Fatal(err)
	}
	out, err := command(t, "discover", "--project", root)
	if err == nil || !strings.Contains(out, "warning:") || !strings.Contains(out, "go-test") {
		t.Fatalf("discover on a broken project: %q %v", out, err)
	}
	out, err = command(t, "discover", "--project", root, "--json")
	if err == nil || !strings.Contains(out, `"warning"`) {
		t.Fatalf("discover --json on a broken project: %q %v", out, err)
	}
}
