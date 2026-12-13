package manager

import (
	"reflect"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func pyTest(id string, node string) domain.TestCase {
	return domain.TestCase{ID: id, FullName: node, ProviderKind: domain.ProviderPytest}
}

func pyResult(class string, name string, status domain.Status) domain.TestResult {
	return domain.TestResult{FullName: class + "." + name, Name: name, Status: status, DurationMillis: 2, Message: string(status)}
}

func TestPytestNodeIdsSplitOutsideParameterBrackets(t *testing.T) {
	for id, want := range map[string][]string{
		"tests/test_a.py::test_x":                 {"tests/test_a.py", "test_x"},
		"tests/test_a.py::TestC::test_y":          {"tests/test_a.py", "TestC", "test_y"},
		"tests/test_a.py::TestC::TestN::test_z":   {"tests/test_a.py", "TestC", "TestN", "test_z"},
		"tests/test_a.py::test_p[a::b]":           {"tests/test_a.py", "test_p[a::b]"},
		"tests/test_a.py::test_p[[nested]::x]":    {"tests/test_a.py", "test_p[[nested]::x]"},
		"tests/test_a.py::test_p[1-2-3]":          {"tests/test_a.py", "test_p[1-2-3]"},
		"tests/test_a.py::TestC::test_p[x::y::z]": {"tests/test_a.py", "TestC", "test_p[x::y::z]"},
		"tests/test_a.py::test_p[unbalanced":      {"tests/test_a.py", "test_p[unbalanced"},
		"tests/test_a.py::test_p]stray[":          {"tests/test_a.py", "test_p]stray["},
	} {
		if got := splitPytestNodeID(id); !reflect.DeepEqual(got, want) {
			t.Errorf("splitPytestNodeID(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestPytestNodeIdAndJUnitCaseAreTheSameIdentity(t *testing.T) {
	for node, report := range map[string]pytestIdentity{
		"tests/test_math.py::test_adds_positives":                {class: "tests.test_math", name: "test_adds_positives"},
		"tests/test_math.py::TestGrouped::test_one":              {class: "tests.test_math.TestGrouped", name: "test_one"},
		"tests/test_math.py::TestGrouped::TestNested::test_deep": {class: "tests.test_math.TestGrouped.TestNested", name: "test_deep"},
		"tests/test_math.py::test_free_text_ids[a::b]":           {class: "tests.test_math", name: "test_free_text_ids[a::b]"},
		`tests\test_win.py::test_x`:                              {class: "tests.test_win", name: "test_x"},
		"tests/sub/dir/test_deep.py::test_q":                     {class: "tests.sub.dir.test_deep", name: "test_q"},
	} {
		got, ok := pytestNodeIdentity(pyTest("a", node))
		if !ok || got != report {
			t.Errorf("%s: got %+v ok=%t, want %+v", node, got, ok, report)
		}
		result, ok := pytestResultIdentity(pyResult(report.class, report.name, domain.StatusPassed))
		if !ok || result != got {
			t.Errorf("%s: report identity %+v does not equal the node identity %+v", node, result, got)
		}
	}
}

func TestSameTestNameInTwoModulesIsTwoTests(t *testing.T) {
	math := pyTest("m", "tests/test_math.py::test_adds_positives")
	other := pyTest("o", "tests/test_other.py::test_adds_positives")
	results := []domain.TestResult{
		pyResult("tests.test_math", "test_adds_positives", domain.StatusPassed),
		pyResult("tests.test_other", "test_adds_positives", domain.StatusFailed),
	}
	settled := pytestOutcomes([]domain.TestCase{math, other}, results)
	if settled["m"].status != domain.StatusPassed || settled["o"].status != domain.StatusFailed {
		t.Fatalf("settled = %+v", settled)
	}
	if matched, status := pytestResultStatus(other, results); !matched || status != domain.StatusFailed {
		t.Fatalf("targeted: %t %s", matched, status)
	}
}

func TestAPytestTestTheReportNeverMentionedStaysUnsettled(t *testing.T) {
	silent := pyTest("s", "tests/test_math.py::test_never_ran")
	results := []domain.TestResult{pyResult("tests.test_math", "test_other", domain.StatusPassed)}
	if _, ok := pytestOutcomes([]domain.TestCase{silent}, results)["s"]; ok {
		t.Fatal("a test absent from the report was settled")
	}
	if matched, _ := pytestResultStatus(silent, results); matched {
		t.Fatal("a targeted run matched someone else's result")
	}
}

func TestMalformedPytestIdsAreIgnoredSafely(t *testing.T) {
	for _, id := range []string{"", "no-separator", "::", "tests/a.py::", "::name"} {
		if got, ok := pytestNodeIdentity(pyTest("a", id)); ok && got.name == "" {
			t.Errorf("%q produced an empty identity", id)
		}
	}
	if _, ok := pytestResultIdentity(domain.TestResult{}); ok {
		t.Error("an empty result produced an identity")
	}
}
