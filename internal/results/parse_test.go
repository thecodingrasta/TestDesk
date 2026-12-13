package results

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func TestParseJUnit(t *testing.T) {
	data := []byte(`<testsuite name="suite"><testcase classname="A" name="pass" time="0.25"/><testcase classname="A" name="fail" time="0.10"><failure message="bad">stack</failure></testcase></testsuite>`)
	results, err := ParseJUnit(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].Status != domain.StatusPassed || results[1].Status != domain.StatusFailed {
		t.Fatalf("unexpected statuses: %+v", results)
	}
	if results[0].DurationMillis != 250 {
		t.Fatalf("expected 250ms, got %d", results[0].DurationMillis)
	}
}

func TestParseTRX(t *testing.T) {
	trx := []byte(`<TestRun><Results><UnitTestResult testName="Acme.Tests.Login.Valid" outcome="Passed" duration="00:00:01.5000000"/><UnitTestResult testName="Acme.Tests.Login.Bad" outcome="Failed" duration="00:00:00.1000000"><Output><ErrorInfo><Message>nope</Message></ErrorInfo></Output></UnitTestResult></Results></TestRun>`)
	file := t.TempDir() + "/result.trx"
	if err := osWrite(file, trx); err != nil {
		t.Fatal(err)
	}
	results, err := ParseTRXFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[1].Status != domain.StatusFailed {
		t.Fatalf("unexpected TRX parse: %+v", results)
	}
}

func osWrite(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}

func TestAReportNamingOneSpecGivesItsTestsThatFile(t *testing.T) {
	report := `<testsuites>
  <testsuite name="Root Suite" file="cypress\e2e\a.cy.js" tests="0"></testsuite>
  <testsuite name="outer"><testcase name="outer one" classname="one"/></testsuite>
</testsuites>`
	got, err := ParseJUnit([]byte(report))
	if err != nil || len(got) != 1 || got[0].File != `cypress\e2e\a.cy.js` {
		t.Fatalf("%+v %v", got, err)
	}

	own := `<testsuite name="s" file="suite.js"><testcase name="x" classname="c" file="case.js"/></testsuite>`
	if got, _ := ParseJUnit([]byte(own)); got[0].File != "case.js" {
		t.Fatalf("a test case's own file wins: %+v", got)
	}
	two := `<testsuites><testsuite name="a" file="a.js"><testcase name="x" classname="c"/></testsuite><testsuite name="b" file="b.js"><testcase name="y" classname="c"/></testsuite></testsuites>`
	if got, _ := ParseJUnit([]byte(two)); got[0].File != "" || got[1].File != "" {
		t.Fatalf("a report naming two files must not be guessed at: %+v", got)
	}
	none := `<testsuite name="s"><testcase name="x" classname="c"/></testsuite>`
	if got, _ := ParseJUnit([]byte(none)); got[0].File != "" {
		t.Fatalf("no file stays no file: %+v", got)
	}
}

func TestEveryResultFormatIsDispatchedAndAnUnknownOneIsAnError(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	vitest := write("vitest.json", `{"testResults":[{"name":"a.test.js","assertionResults":[
		{"title":"adds","fullName":"math adds","status":"passed","duration":4},
		{"title":"fails","fullName":"","status":"failed","failureMessages":["boom","detail"]},
		{"title":"later","fullName":"math later","status":"todo"},
		{"title":"odd","fullName":"math odd","status":"weird"}]}]}`)
	junit := write("report.xml", `<testsuite name="s"><testcase classname="c" name="n"/></testsuite>`)
	dirOfReports := filepath.Join(dir, "reports")
	if err := os.MkdirAll(dirOfReports, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirOfReports, "TEST-a.xml"), []byte(`<testsuite name="s"><testcase classname="c" name="n2"/></testsuite>`), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		format, path, stdout string
		want                 int
	}{
		"none":             {"none", "", "", 0},
		"empty format":     {"", "", "", 0},
		"junit":            {"junit", junit, "", 1},
		"junit directory":  {"junit-dir", dirOfReports, "", 1},
		"vitest json":      {"vitest-json", vitest, "", 4},
		"generic json":     {"JSON", vitest, "", 4},
		"go json":          {"go-json", "", `{"Action":"pass","Package":"p","Test":"TestA"}`, 1},
		"go json stream":   {"go-json-stream", "", `{"Action":"pass","Package":"p","Test":"TestA"}`, 1},
		"cargo text":       {"cargo-text", "", "test a::b ... ok\n", 1},
		"trx directory":    {"trx-dir", dir, "", 0},
		"a missing report": {"junit", filepath.Join(dir, "absent.xml"), "", 0},
		"a missing vitest": {"vitest-json", filepath.Join(dir, "absent.json"), "", 0},
	} {
		got, err := Parse(tc.format, tc.path, tc.stdout)
		if err != nil || len(got) != tc.want {
			t.Errorf("%s: %d results, %v (want %d)", name, len(got), err, tc.want)
		}
	}
	if _, err := Parse("tarot", "", ""); err == nil {
		t.Error("an unknown format must be an error, not an empty result")
	}
	results, _ := Parse("vitest-json", vitest, "")
	byName := map[string]domain.TestResult{}
	for _, result := range results {
		byName[result.Name] = result
	}
	if byName["adds"].Status != domain.StatusPassed || byName["adds"].DurationMillis != 4 || byName["fails"].Status != domain.StatusFailed ||
		byName["fails"].FullName != "fails" || byName["fails"].Message != "boom\ndetail" || byName["later"].Status != domain.StatusSkipped || byName["odd"].Status != domain.StatusUnknown {
		t.Errorf("vitest statuses and names: %+v", byName)
	}
	if _, err := Parse("vitest-json", write("broken.json", "{"), ""); err == nil {
		t.Error("a broken vitest report is an error")
	}
}
