package manager_test

import (
	"context"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
)

// A provider-wide run proves that results can be matched back to tests; it does
// not prove that one test can be selected alone. These runs select single tests
// of the corpus projects, one after another, and require that each run settles
// exactly the test it selected and leaves every other test untouched.
type singleRun struct {
	label string
	match func(domain.TestCase) bool
	want  domain.Status
}

func byFullName(name string) func(domain.TestCase) bool {
	return func(test domain.TestCase) bool { return test.FullName == name }
}

// javaSingleRuns are the same sources under Maven and Gradle, so one table.
var javaSingleRuns = []singleRun{
	{"passes", byFullName("corpus.CalcTest#adds"), domain.StatusPassed},
	{"fails", byFullName("corpus.CalcTest#failsOnPurpose"), domain.StatusFailed},
	{"is disabled", byFullName("corpus.CalcTest#disabledOnPurpose"), domain.StatusSkipped},
	{"is parameterized (3 invocations)", byFullName("corpus.CalcTest#positives"), domain.StatusPassed},
	{"is repeated (2 invocations)", byFullName("corpus.CalcTest#repeated"), domain.StatusPassed},
	{"is a dynamic factory (2 invocations)", byFullName("corpus.CalcTest#dynamic"), domain.StatusPassed},
	{"is in a @Nested class", byFullName("corpus.CalcTest$Inner#nestedPasses"), domain.StatusPassed},
	{"is inherited from an abstract class", byFullName("corpus.ChildTest#inheritedPasses"), domain.StatusPassed},
	{"is a JUnit 4 test", byFullName("corpus.LegacyTest#legacyPasses"), domain.StatusPassed},
	{"is an ignored JUnit 4 test", byFullName("corpus.LegacyTest#legacyIgnored"), domain.StatusSkipped},
}

var singleRunCorpus = map[string][]singleRun{
	"node-cypress": {
		{"passes inside nested describes", byFullName("math add adds positives"), domain.StatusPassed},
		{"fails", byFullName("math intentionally fails: wrong sum"), domain.StatusFailed},
		{"is pending", byFullName("math is skipped on purpose"), domain.StatusSkipped},
		{"was generated in a loop", byFullName("other generated 2"), domain.StatusPassed},
		{"is inside a skipped suite", byFullName("a skipped suite inside the skipped suite"), domain.StatusSkipped},
		{"is in a spec in a subfolder", byFullName("deep is found in a subfolder"), domain.StatusPassed},
	},
	"java-maven":  javaSingleRuns,
	"java-gradle": javaSingleRuns,
	"node-jest": {
		{"passes inside nested describes", byFullName("math add integers adds positives"), domain.StatusPassed},
		{"fails", byFullName("math intentionally fails: wrong sum"), domain.StatusFailed},
		{"is skipped on purpose", byFullName("math is skipped on purpose"), domain.StatusSkipped},
		{"has regex metacharacters in its name", byFullName("table 2 + 3 equals the expected sum"), domain.StatusPassed},
		{"is not inside any describe", byFullName("each row 1 2"), domain.StatusPassed},
		{"has a non-ASCII name", func(test domain.TestCase) bool { return strings.HasPrefix(test.FullName, "math na") }, domain.StatusPassed},
		{"shares its name with a test in another file", func(test domain.TestCase) bool {
			return test.FullName == "math adds positives" && strings.HasSuffix(test.File, "other.test.js")
		}, domain.StatusPassed},
	},
	"node-vitest": {
		{"passes inside nested describes", byFullName("math > add > integers > adds positives"), domain.StatusPassed},
		{"fails", byFullName("math > intentionally fails: wrong sum"), domain.StatusFailed},
		{"is skipped on purpose", byFullName("math > is skipped on purpose"), domain.StatusSkipped},
		{"has regex metacharacters in its name", byFullName("table 2 + 3 > equals the expected sum"), domain.StatusPassed},
	},
	"rust-cargo": {
		{"is a doc test", func(test domain.TestCase) bool {
			return test.CargoTargetKind == "doc" && strings.Contains(test.FullName, "- add (line")
		}, domain.StatusPassed},
		{"is another doc test", func(test domain.TestCase) bool {
			return test.CargoTargetKind == "doc" && strings.Contains(test.FullName, "- double (line")
		}, domain.StatusPassed},
		{"is a unit test", byFullName("tests::adds_zero"), domain.StatusPassed},
	},
}

// cypressRow is one spec row of Cypress's final summary table:
// spec, duration, tests, passing, failing, pending, skipped.
var cypressRow = regexp.MustCompile(`(?m)\.cy\.\w+\s+\S+\s+(\d+)\s+(\d+|-)\s+(\d+|-)\s+(\d+|-)\s+(\d+|-)\s*[│|]`)

// cypressExecuted counts the tests Cypress ran (passed or failed) according to its
// summary table, and reports whether it could read that table at all.
func cypressExecuted(log string) (int, bool) {
	number := func(cell string) int {
		n, _ := strconv.Atoi(cell)
		return n
	}
	rows := cypressRow.FindAllStringSubmatch(log, -1)
	total := 0
	for _, row := range rows {
		total += number(row[2]) + number(row[3])
	}
	return total, len(rows) > 0
}
func TestCorpusSingleTestRunsSettleOnlyTheSelectedTest(t *testing.T) {
	specs := loadCorpusSpecs(t)
	for name, runs := range singleRunCorpus {
		spec, ok := specs[name]
		if !ok {
			t.Fatalf("corpus fixture %q is missing", name)
		}
		t.Run(name, func(t *testing.T) {
			requireToolchain(t, spec)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()
			project := copyFixture(t, filepath.Join(corpusRoot(t), spec.Name))
			runSetup(t, ctx, project, spec.Setup)
			cfg := config.Detect(project)
			cfg.Workspace = filepath.Join(t.TempDir(), "workspace")
			mgr, err := manager.New(project, cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := mgr.Discover(ctx); err != nil {
				t.Fatalf("discovery: %v", err)
			}
			for index, single := range runs {
				snapshot, err := mgr.Snapshot(domain.Filter{})
				if err != nil {
					t.Fatal(err)
				}
				var selected []domain.TestCase
				for _, test := range snapshot.Tests {
					if single.match(test) {
						selected = append(selected, test)
					}
				}
				if len(selected) != 1 {
					t.Fatalf("%s: %d catalog tests match, want exactly 1", single.label, len(selected))
				}
				run, err := mgr.Run(ctx, manager.RunRequest{TestIDs: []string{selected[0].ID}})
				if err != nil {
					t.Fatalf("%s: %v", single.label, err)
				}
				if err := mgr.WaitForIdle(ctx); err != nil {
					t.Fatal(err)
				}
				after, err := mgr.Snapshot(domain.Filter{})
				if err != nil {
					t.Fatal(err)
				}
				if spec.Kind == "cypress" {
					// Cypress reports nothing for the tests it did not run, so the
					// settled-count check below cannot tell whether they ran. Cypress's
					// own summary table in the log can.
					diagnostics, _ := mgr.Diagnostics(run.ID, 20000)
					executed, readable := cypressExecuted(diagnostics.Log)
					if !readable {
						t.Fatalf("%s: Cypress's summary table is not in the log, so what ran cannot be checked\n%s", single.label, tail(diagnostics.Log, 1200))
					}
					if executed > 1 {
						t.Fatalf("%s: Cypress executed %d tests for a single-test run\n%s", single.label, executed, tail(diagnostics.Log, 1200))
					}
				}
				settled := 0
				for _, test := range after.Tests {
					if test.LastStatus != domain.StatusUnknown {
						settled++
					}
					if test.ID == selected[0].ID && test.LastStatus != single.want {
						diagnostics, _ := mgr.Diagnostics(run.ID, 2500)
						t.Fatalf("%s (%s): status %s, want %s\nlog tail:\n%s", single.label, test.FullName, test.LastStatus, single.want, tail(diagnostics.Log, 1800))
					}
				}
				if settled != index+1 {
					t.Fatalf("%s: %d tests have a result after %d single runs; a single run must settle only its own test", single.label, settled, index+1)
				}
			}
		})
	}
}
