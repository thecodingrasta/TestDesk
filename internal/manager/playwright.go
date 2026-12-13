package manager

import (
	"path/filepath"
	"reflect"
	"strings"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
)

// Playwright identifies a test by project, file and title chain. The list prints
//
//	[alpha] › suite.spec.js:7:7 › math › add › adds zero
//
// and the JUnit report spells the same test as hostname="alpha",
// classname="suite.spec.js", name="math › add › adds zero". With several
// projects every test appears once per project, so only the three together are
// unique; the file:line selector alone cannot tell the copies apart.

const playwrightSeparator = " › "

type playwrightIdentity struct {
	project string
	file    string
	title   string
}

func normalisePlaywrightFile(file string) string {
	file = strings.ReplaceAll(strings.TrimSpace(file), `\`, "/")
	return strings.ToLower(filepath.ToSlash(filepath.Clean(file)))
}

// playwrightListIdentity reads the identity out of a catalogued list line.
func playwrightListIdentity(test domain.TestCase) (playwrightIdentity, bool) {
	parts := strings.Split(test.FullName, playwrightSeparator)
	identity := playwrightIdentity{}
	if len(parts) > 0 && strings.HasPrefix(parts[0], "[") && strings.HasSuffix(parts[0], "]") {
		identity.project = strings.TrimSuffix(strings.TrimPrefix(parts[0], "["), "]")
		parts = parts[1:]
	}
	if len(parts) < 2 {
		return playwrightIdentity{}, false
	}
	file := parts[0]
	// Drop the ":line:col" location.
	if cut := strings.Index(file, ":"); cut > 0 && cut != 1 {
		file = file[:cut]
	}
	identity.file = normalisePlaywrightFile(file)
	identity.title = strings.Join(parts[1:], playwrightSeparator)
	return identity, identity.file != "" && identity.title != ""
}

// playwrightResultIdentity reads the identity out of a JUnit result.
func playwrightResultIdentity(result domain.TestResult) (playwrightIdentity, bool) {
	file := strings.TrimSuffix(result.FullName, "."+result.Name)
	if file == result.FullName || file == "" {
		return playwrightIdentity{}, false
	}
	return playwrightIdentity{project: result.Project, file: normalisePlaywrightFile(file), title: result.Name}, result.Name != ""
}

func (a playwrightIdentity) matches(b playwrightIdentity) bool {
	if a.file != b.file || a.title != b.title {
		return false
	}
	// A project-less list line (a config with no named project) matches any
	// project's report; otherwise the project must agree.
	return a.project == "" || b.project == "" || a.project == b.project
}

// isBuiltInPlaywrightTarget reports whether a provider uses TestDesk's generated
// Playwright commands, which is what makes project-aware targeting safe.
func isBuiltInPlaywrightTarget(provider domain.Provider) bool {
	generated := config.PlaywrightProvider()
	return provider.Kind == domain.ProviderPlaywright && provider.Results == generated.Results && reflect.DeepEqual(provider.Run.Test, generated.Run.Test)
}

// isPlaywrightRunnable reports whether a provider-wide run can use one process:
// any Playwright provider that produces a JUnit report.
func isPlaywrightRunnable(provider domain.Provider) bool {
	return provider.Kind == domain.ProviderPlaywright && !provider.Run.All.IsZero() && strings.EqualFold(strings.TrimSpace(provider.Results.Format), "junit")
}

func worse(current domain.Status, next domain.Status) domain.Status {
	rank := map[domain.Status]int{domain.StatusUnknown: 0, domain.StatusSkipped: 1, domain.StatusPassed: 2, domain.StatusFailed: 3}
	if rank[next] > rank[current] {
		return next
	}
	return current
}

// playwrightResultStatus settles one targeted test from a run's results.
func playwrightResultStatus(test domain.TestCase, results []domain.TestResult) (bool, domain.Status) {
	want, ok := playwrightListIdentity(test)
	if !ok {
		return false, domain.StatusUnknown
	}
	status, matched := domain.StatusUnknown, false
	for _, result := range results {
		got, ok := playwrightResultIdentity(result)
		if !ok || !want.matches(got) {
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

type playwrightOutcome struct {
	status   domain.Status
	message  string
	duration int64
}

// playwrightOutcomes settles every catalogued test of a provider from a full
// run, by identity. A test with no matching result is left alone: nothing is
// reported as passed on the strength of a run that never mentioned it.
func playwrightOutcomes(tests []domain.TestCase, results []domain.TestResult) map[string]playwrightOutcome {
	type resultKey struct{ project, file, title string }
	byKey := make(map[resultKey]playwrightOutcome, len(results))
	for _, result := range results {
		identity, ok := playwrightResultIdentity(result)
		if !ok {
			continue
		}
		key := resultKey{identity.project, identity.file, identity.title}
		outcome := byKey[key]
		next := worse(outcome.status, result.Status)
		if next == domain.StatusFailed && outcome.status != domain.StatusFailed {
			outcome.message = result.Message
		}
		outcome.status = next
		outcome.duration += result.DurationMillis
		byKey[key] = outcome
	}
	settled := make(map[string]playwrightOutcome)
	for _, test := range tests {
		want, ok := playwrightListIdentity(test)
		if !ok {
			continue
		}
		outcome, found := byKey[resultKey{want.project, want.file, want.title}]
		if !found && want.project == "" {
			for key, candidate := range byKey {
				if key.file == want.file && key.title == want.title {
					outcome, found = candidate, true
					break
				}
			}
		}
		if found && outcome.status != domain.StatusUnknown {
			settled[test.ID] = outcome
		}
	}
	return settled
}
