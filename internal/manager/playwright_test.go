package manager

import (
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func pwTest(id string, line string) domain.TestCase {
	return domain.TestCase{ID: id, FullName: line, ProviderKind: domain.ProviderPlaywright}
}

func pwResult(project string, file string, name string, status domain.Status) domain.TestResult {
	return domain.TestResult{Project: project, FullName: file + "." + name, Name: name, Status: status, DurationMillis: 3, Message: string(status)}
}

// The real shapes: a list line and a JUnit case (hostname, classname, name).
func TestPlaywrightIdentityIsProjectFileAndTitle(t *testing.T) {
	list, ok := playwrightListIdentity(pwTest("a", "[alpha] › suite.spec.js:7:7 › math › add › adds zero"))
	if !ok || list != (playwrightIdentity{project: "alpha", file: "suite.spec.js", title: "math › add › adds zero"}) {
		t.Fatalf("list identity = %+v ok=%t", list, ok)
	}
	report, ok := playwrightResultIdentity(pwResult("alpha", "suite.spec.js", "math › add › adds zero", domain.StatusPassed))
	if !ok || !list.matches(report) {
		t.Fatalf("report identity = %+v ok=%t does not match %+v", report, ok, list)
	}
}

func TestTheSameTestInTwoProjectsIsTwoTests(t *testing.T) {
	alpha := pwTest("a", "[alpha] › suite.spec.js:7:7 › adds zero")
	beta := pwTest("b", "[beta] › suite.spec.js:7:7 › adds zero")
	results := []domain.TestResult{
		pwResult("alpha", "suite.spec.js", "adds zero", domain.StatusPassed),
		pwResult("beta", "suite.spec.js", "adds zero", domain.StatusFailed),
	}
	if matched, status := playwrightResultStatus(alpha, results); !matched || status != domain.StatusPassed {
		t.Fatalf("alpha: %t %s", matched, status)
	}
	if matched, status := playwrightResultStatus(beta, results); !matched || status != domain.StatusFailed {
		t.Fatalf("beta: %t %s", matched, status)
	}
	settled := playwrightOutcomes([]domain.TestCase{alpha, beta}, results)
	if settled["a"].status != domain.StatusPassed || settled["b"].status != domain.StatusFailed {
		t.Fatalf("settled = %+v", settled)
	}
}

func TestATestTheRunNeverMentionedStaysUnsettled(t *testing.T) {
	mentioned := pwTest("a", "[alpha] › suite.spec.js:7:7 › adds zero")
	silent := pwTest("b", "[alpha] › suite.spec.js:9:7 › never ran")
	results := []domain.TestResult{pwResult("alpha", "suite.spec.js", "adds zero", domain.StatusPassed)}
	settled := playwrightOutcomes([]domain.TestCase{mentioned, silent}, results)
	if _, ok := settled["b"]; ok {
		t.Fatalf("a test absent from the report was settled: %+v", settled["b"])
	}
	if matched, _ := playwrightResultStatus(silent, results); matched {
		t.Fatal("a targeted run matched a result that is not its test")
	}
}

func TestPlaywrightFilesMatchAcrossSlashStylesAndCase(t *testing.T) {
	test := pwTest("a", "[alpha] › Sub/Dir/A.spec.js:3:1 › works")
	results := []domain.TestResult{pwResult("alpha", `sub\dir\a.spec.js`, "works", domain.StatusPassed)}
	if matched, status := playwrightResultStatus(test, results); !matched || status != domain.StatusPassed {
		t.Fatalf("%t %s", matched, status)
	}
}

func TestAConfigWithNoNamedProjectMatchesAnyReportedProject(t *testing.T) {
	test := pwTest("a", "suite.spec.js:7:7 › adds zero")
	results := []domain.TestResult{pwResult("chromium", "suite.spec.js", "adds zero", domain.StatusPassed)}
	if matched, status := playwrightResultStatus(test, results); !matched || status != domain.StatusPassed {
		t.Fatalf("%t %s", matched, status)
	}
	if got := playwrightOutcomes([]domain.TestCase{test}, results); got["a"].status != domain.StatusPassed {
		t.Fatalf("outcomes = %+v", got)
	}
}

func TestRepeatedAndFailingResultsFoldToTheWorst(t *testing.T) {
	test := pwTest("a", "[alpha] › suite.spec.js:7:7 › retried")
	results := []domain.TestResult{
		pwResult("alpha", "suite.spec.js", "retried", domain.StatusPassed),
		pwResult("alpha", "suite.spec.js", "retried", domain.StatusFailed),
	}
	if _, status := playwrightResultStatus(test, results); status != domain.StatusFailed {
		t.Fatalf("status = %s, a failure must not be hidden by a pass", status)
	}
}

func TestAnInconclusiveResultSettlesNothing(t *testing.T) {
	test := pwTest("a", "[alpha] › suite.spec.js:7:7 › odd")
	results := []domain.TestResult{pwResult("alpha", "suite.spec.js", "odd", domain.StatusUnknown)}
	if matched, _ := playwrightResultStatus(test, results); matched {
		t.Fatal("an unknown outcome was treated as conclusive")
	}
}

func TestMalformedListLinesAreIgnoredSafely(t *testing.T) {
	for _, line := range []string{"", "no separators here", "[alpha] › onlyfile.spec.js", "› ›"} {
		if _, ok := playwrightListIdentity(pwTest("a", line)); ok {
			t.Errorf("%q produced an identity", line)
		}
	}
}
