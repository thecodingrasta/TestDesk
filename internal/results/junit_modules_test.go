package results

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeReport(t *testing.T, path, name string, modified time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `<testsuite name="p.T" tests="1"><testcase classname="p.T" name="` + name + `" time="0.1"/></testsuite>`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
}

func TestEveryModulesReportsAreReadAndStaleOnesAreNot(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	since := now.Add(-time.Minute)
	writeReport(t, filepath.Join(root, "target", "surefire-reports", "TEST-p.Root.xml"), "root", now)
	writeReport(t, filepath.Join(root, "svc", "api", "target", "surefire-reports", "TEST-p.Api.xml"), "api", now)
	writeReport(t, filepath.Join(root, "svc", "old", "target", "surefire-reports", "TEST-p.Old.xml"), "stale", now.Add(-time.Hour))
	writeReport(t, filepath.Join(root, "target", "surefire-reports", "testng-results.xml"), "not a junit report name", now)
	writeReport(t, filepath.Join(root, "node_modules", "pkg", "target", "surefire-reports", "TEST-p.Dep.xml"), "dependency", now)
	writeReport(t, filepath.Join(root, "src", "test", "target", "surefire-reports", "TEST-p.Src.xml"), "source tree", now)

	got, err := ParseJUnitModules(root, "target/surefire-reports", since)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, result := range got {
		seen[result.Name] = true
	}
	if len(got) != 2 || !seen["root"] || !seen["api"] {
		t.Fatalf("want the root and api reports only, got %+v", got)
	}
}

func TestAGradleLayoutAndAMissingTreeAreHandled(t *testing.T) {
	root := t.TempDir()
	writeReport(t, filepath.Join(root, "build", "test-results", "test", "TEST-p.G.xml"), "gradle", time.Now())
	got, err := ParseJUnitModules(root, "build/test-results/test", time.Now().Add(-time.Minute))
	if err != nil || len(got) != 1 || got[0].Name != "gradle" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, missing := range []string{filepath.Join(root, "absent"), root} {
		got, err := ParseJUnitModules(missing, "target/surefire-reports", time.Time{})
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("no reports is an empty, non-nil result, not an error: %+v %v", got, err)
		}
	}
}

func TestACorruptReportIsAnErrorNotSilentlyDropped(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "target", "surefire-reports", "TEST-p.Bad.xml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("<testsuite><testcase"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseJUnitModules(root, "target/surefire-reports", time.Time{}); err == nil {
		t.Fatal("a truncated report must fail the parse so the run is not reported as complete")
	}
}
