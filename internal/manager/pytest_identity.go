package manager

import (
	"reflect"
	"strings"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
)

// pytest spells one test two ways. Collection prints a node id,
//
//	tests/test_math.py::TestGrouped::TestNested::test_deep
//	tests/test_math.py::test_free_text_ids[a::b]
//
// and the JUnit report splits it into classname="tests.test_math.TestGrouped.TestNested"
// and name="test_deep" / name="test_free_text_ids[a::b]". Both describe the same
// test, so results are matched by that shared identity.

type pytestIdentity struct {
	class string
	name  string
}

// splitPytestNodeID splits a node id on "::" but never inside the [parameter id],
// which may contain "::" itself.
func splitPytestNodeID(id string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(id); i++ {
		switch id[i] {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 && i+1 < len(id) && id[i+1] == ':' {
				parts = append(parts, id[start:i])
				start = i + 2
				i++
			}
		}
	}
	return append(parts, id[start:])
}

func pytestNodeIdentity(test domain.TestCase) (pytestIdentity, bool) {
	parts := splitPytestNodeID(strings.TrimSpace(test.FullName))
	if len(parts) < 2 {
		return pytestIdentity{}, false
	}
	file := strings.ReplaceAll(parts[0], `\`, "/")
	file = strings.TrimSuffix(file, ".py")
	module := strings.ReplaceAll(strings.Trim(file, "/"), "/", ".")
	if module == "" {
		return pytestIdentity{}, false
	}
	class := strings.Join(append([]string{module}, parts[1:len(parts)-1]...), ".")
	name := parts[len(parts)-1]
	return pytestIdentity{class: class, name: name}, name != ""
}

func pytestResultIdentity(result domain.TestResult) (pytestIdentity, bool) {
	if result.Name == "" {
		return pytestIdentity{}, false
	}
	class := strings.TrimSuffix(result.FullName, "."+result.Name)
	if class == result.FullName || class == "" {
		return pytestIdentity{}, false
	}
	return pytestIdentity{class: class, name: result.Name}, true
}

func isBuiltInPytestTarget(provider domain.Provider) bool {
	generated := config.PytestProvider()
	return provider.Kind == domain.ProviderPytest && provider.Results == generated.Results && reflect.DeepEqual(provider.Run.Test, generated.Run.Test)
}

// isPytestRunnable reports whether a provider-wide run can use one process.
func isPytestRunnable(provider domain.Provider) bool {
	return provider.Kind == domain.ProviderPytest && !provider.Run.All.IsZero() && strings.EqualFold(strings.TrimSpace(provider.Results.Format), "junit")
}

// pytestResultStatus settles one targeted test from a run's results.
func pytestResultStatus(test domain.TestCase, results []domain.TestResult) (bool, domain.Status) {
	want, ok := pytestNodeIdentity(test)
	if !ok {
		return false, domain.StatusUnknown
	}
	status, matched := domain.StatusUnknown, false
	for _, result := range results {
		got, ok := pytestResultIdentity(result)
		if !ok || got != want {
			continue
		}
		matched = true
		switch result.Status {
		case domain.StatusFailed, domain.StatusPassed, domain.StatusSkipped:
			status = worse(status, result.Status)
		default:
			return false, domain.StatusUnknown
		}
	}
	return matched && status != domain.StatusUnknown, status
}

// pytestOutcomes settles every catalogued test from a full run, by identity. A
// test the report never mentions is left alone.
func pytestOutcomes(tests []domain.TestCase, results []domain.TestResult) map[string]playwrightOutcome {
	byIdentity := make(map[pytestIdentity]playwrightOutcome, len(results))
	for _, result := range results {
		identity, ok := pytestResultIdentity(result)
		if !ok {
			continue
		}
		outcome := byIdentity[identity]
		next := worse(outcome.status, result.Status)
		if next == domain.StatusFailed && outcome.status != domain.StatusFailed {
			outcome.message = result.Message
		}
		outcome.status = next
		outcome.duration += result.DurationMillis
		byIdentity[identity] = outcome
	}
	settled := make(map[string]playwrightOutcome)
	for _, test := range tests {
		identity, ok := pytestNodeIdentity(test)
		if !ok {
			continue
		}
		if outcome, found := byIdentity[identity]; found && outcome.status != domain.StatusUnknown {
			settled[test.ID] = outcome
		}
	}
	return settled
}
