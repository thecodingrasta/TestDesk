package manager

import (
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func jestResults(file string, statuses ...domain.Status) []domain.TestResult {
	var out []domain.TestResult
	for _, status := range statuses {
		out = append(out, domain.TestResult{Name: "a test", File: file, Status: status, DurationMillis: 5, Message: string(status) + " message"})
	}
	return out
}

func TestJestFileOutcomeRollsEveryTestInAFileIntoOneEntry(t *testing.T) {
	entry := domain.TestCase{Selector: "src/a.test.js"}
	root := t.TempDir()
	for name, tc := range map[string]struct {
		results []domain.TestResult
		want    domain.Status
		settled bool
	}{
		"all pass":                   {jestResults(`src\a.test.js`, domain.StatusPassed, domain.StatusPassed), domain.StatusPassed, true},
		"one failure fails the file": {jestResults(`src\a.test.js`, domain.StatusPassed, domain.StatusFailed, domain.StatusPassed), domain.StatusFailed, true},
		"pass plus skip passes":      {jestResults(`src\a.test.js`, domain.StatusSkipped, domain.StatusPassed), domain.StatusPassed, true},
		"all skipped":                {jestResults(`src\a.test.js`, domain.StatusSkipped, domain.StatusSkipped), domain.StatusSkipped, true},
		"slash style differs":        {jestResults(`src/a.test.js`, domain.StatusPassed), domain.StatusPassed, true},
		"other file only":            {jestResults(`src\b.test.js`, domain.StatusFailed), domain.StatusUnknown, false},
		"no file attribute":          {jestResults(``, domain.StatusPassed), domain.StatusUnknown, false},
		"no results":                 {nil, domain.StatusUnknown, false},
		"inconclusive result":        {jestResults(`src\a.test.js`, domain.StatusPassed, domain.StatusUnknown), domain.StatusUnknown, false},
	} {
		status, _, _, settled := jestFileOutcome(entry, tc.results, root)
		if settled != tc.settled || status != tc.want {
			t.Errorf("%s: got %s settled=%t, want %s settled=%t", name, status, settled, tc.want, tc.settled)
		}
	}
}

func TestJestFileOutcomeCarriesTheFirstFailureAndSumsDuration(t *testing.T) {
	entry := domain.TestCase{Selector: "src/a.test.js"}
	results := []domain.TestResult{
		{File: "src/a.test.js", Status: domain.StatusPassed, DurationMillis: 10},
		{File: "src/a.test.js", Status: domain.StatusFailed, DurationMillis: 20, Message: "expected 99"},
		{File: "src/a.test.js", Status: domain.StatusFailed, DurationMillis: 30, Message: "second failure"},
	}
	status, message, duration, ok := jestFileOutcome(entry, results, t.TempDir())
	if !ok || status != domain.StatusFailed || message != "expected 99" || duration != 60 {
		t.Fatalf("status=%s message=%q duration=%d ok=%t", status, message, duration, ok)
	}
}

func TestAJestEntryWithoutASelectorIsNeverSettled(t *testing.T) {
	if _, _, _, ok := jestFileOutcome(domain.TestCase{}, jestResults("a.test.js", domain.StatusPassed), t.TempDir()); ok {
		t.Fatal("an entry with no file identity must not be settled by an unrelated result")
	}
}
