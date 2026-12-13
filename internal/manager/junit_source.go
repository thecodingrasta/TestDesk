package manager

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/thecodingrasta/testdesk/internal/discovery"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/sourcescan"
)

// IssueJUnitScanLimits explains what a source scan could not see. Maven and
// Gradle cannot list their tests, so TestDesk reads the test sources instead,
// and anything the sources do not state is invisible to it.
const IssueJUnitScanLimits = "junit_scan_limits"

func isJUnitSourceDiscovery(provider domain.Provider) bool {
	return (provider.Kind == domain.ProviderMaven || provider.Kind == domain.ProviderGradle) &&
		strings.EqualFold(strings.TrimSpace(provider.Discover.Parser), "junit-source")
}

// isJUnitSourceRunnable reports whether results are matched to scanned tests.
func isJUnitSourceRunnable(provider domain.Provider) bool {
	return isJUnitSourceDiscovery(provider) && strings.EqualFold(strings.TrimSpace(provider.Results.Format), "junit-modules")
}

// customSurefireIncludes reports whether any pom.xml configures Surefire's
// includes, which makes the default class-name filter wrong for that project.
func customSurefireIncludes(root string) bool {
	found := false
	_ = filepath.WalkDir(root, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "node_modules", "target", ".testdesk":
				return fs.SkipDir
			}
			return nil
		}
		if entry.Name() == "pom.xml" {
			if data, readErr := os.ReadFile(current); readErr == nil && strings.Contains(string(data), "<include>") {
				found = true
				return fs.SkipAll
			}
		}
		return nil
	})
	return found
}

// scanJUnitSource lists a Maven or Gradle project's tests from its sources.
func (m *Manager) scanJUnitSource(provider domain.Provider) ([]domain.TestCase, *domain.DiscoveryIssue) {
	root := filepath.Join(m.projectRoot, filepath.FromSlash(provider.Root))
	options := sourcescan.Options{SurefireDefaultIncludes: provider.Kind == domain.ProviderMaven}
	var notes []string
	if options.SurefireDefaultIncludes && customSurefireIncludes(root) {
		options.SurefireDefaultIncludes = false
		notes = append(notes, "a pom.xml configures Surefire includes, so every class with tests is listed, including any Maven would skip")
	}
	scan, err := sourcescan.ScanJUnit(root, options)
	if err != nil {
		return nil, &domain.DiscoveryIssue{
			ProviderID: provider.ID, ProviderName: provider.Name, Code: IssueDiscoveryFailed, Severity: domain.IssueError,
			Summary: "Test sources could not be read", Detail: clip(err.Error(), maxIssueDetail),
			Hint: "Check the provider's root in testdesk.json.",
		}
	}
	tests := junitTestCases(provider, scan.Tests)
	notes = append(notes, scan.Warnings...)
	if len(scan.Tests) == 0 {
		notes = append(notes, "no JUnit tests were found under src/test/java (Kotlin and TestNG sources are not scanned)")
	}
	var issue *domain.DiscoveryIssue
	if len(notes) > 0 {
		summary := notes[0]
		if len(notes) > 1 {
			summary = fmt.Sprintf("Source scan limits: %d things it cannot see", len(notes))
		}
		issue = &domain.DiscoveryIssue{
			ProviderID: provider.ID, ProviderName: provider.Name, Code: IssueJUnitScanLimits, Severity: domain.IssueWarning,
			Summary: clip(summary, maxIssueSummary), Detail: clip(strings.Join(notes, "\n"), maxIssueDetail), Listed: len(tests),
			Hint: "Tests are found by reading source files. A parameterized, repeated or dynamic test is one entry per method.",
		}
	}
	return tests, issue
}

func junitSimpleName(class string) string {
	if index := strings.LastIndex(class, "."); index >= 0 {
		class = class[index+1:]
	}
	return strings.ReplaceAll(class, "$", ".")
}

func junitSelector(kind domain.ProviderKind, class, method string) string {
	if kind == domain.ProviderMaven {
		return class + "#" + method
	}
	return class + "." + method
}

func junitTestCases(provider domain.Provider, scanned []sourcescan.Test) []domain.TestCase {
	cases := make([]domain.TestCase, 0, len(scanned))
	for _, found := range scanned {
		fullName := found.Class + "#" + found.Method
		tags := []string(nil)
		if found.Kind != "test" {
			tags = append(tags, found.Kind)
		}
		if found.Disabled {
			tags = append(tags, "disabled")
		}
		test := discovery.NewTestCase(provider, junitSimpleName(found.Class)+"."+found.Method, fullName, junitSelector(provider.Kind, found.Class, found.Method), found.File, found.Line, tags)
		test.ID = discovery.StableID("junit", provider.ID, found.Module, found.Class, found.Method)
		test.BuildModule = found.Module
		if found.Module != "." {
			test.Module = found.Module
		}
		test.JUnitDisplayName = found.DisplayName
		cases = append(cases, test)
	}
	return cases
}

// junitClassOf recovers the class a report entry belongs to. The parser builds
// FullName as "<classname>.<name>", and a name may itself contain dots.
func junitClassOf(result domain.TestResult) string {
	if result.Name == "" {
		return ""
	}
	class, ok := strings.CutSuffix(result.FullName, "."+result.Name)
	if !ok {
		return ""
	}
	return class
}

func junitClassAndMethod(test domain.TestCase) (string, string) {
	class, method, _ := strings.Cut(test.FullName, "#")
	return class, method
}

// junitNameMatches says whether a reported test name can belong to a method.
// Surefire reports the method name, with the parameter types and invocation
// index for a templated test ("positives(int)[1]"); Gradle reports "adds()" or,
// for a templated invocation, only the invocation's display name. A method with
// a @DisplayName is reported under that name.
func junitNameMatches(test domain.TestCase, name string) bool {
	_, method := junitClassAndMethod(test)
	if method == "" {
		return false
	}
	if test.JUnitDisplayName != "" && name == test.JUnitDisplayName {
		return true
	}
	return name == method || strings.HasPrefix(name, method+"(")
}

func junitTemplated(test domain.TestCase) bool {
	for _, tag := range test.Tags {
		switch tag {
		case "parameterized", "repeated", "dynamic", "template":
			return true
		}
	}
	return false
}

type junitOutcome struct {
	status   domain.Status
	message  string
	duration int64
}

func (o *junitOutcome) add(result domain.TestResult) {
	o.duration += result.DurationMillis
	switch result.Status {
	case domain.StatusFailed:
		o.status = domain.StatusFailed
		if o.message == "" {
			o.message = result.Message
			if o.message == "" {
				o.message = result.Name
			}
		}
	case domain.StatusPassed:
		if o.status != domain.StatusFailed && o.status != domain.StatusUnknown {
			o.status = domain.StatusPassed
		}
	case domain.StatusSkipped:
		if o.status == "" {
			o.status = domain.StatusSkipped
		}
	default:
		// An inconclusive invocation makes the whole method inconclusive.
		o.status = domain.StatusUnknown
	}
}

// junitOutcomes settles scanned tests from a provider-wide run.
//
// A result is attributed to a test only when exactly one test of its class can
// own it. Gradle names a parameterized, repeated or dynamic invocation without
// the method, so such results are attributed only when the class has exactly one
// templated test left without a result of its own. Everything else is returned
// as unmatched and settles nothing.
func junitOutcomes(tests []domain.TestCase, results []domain.TestResult) (map[string]junitOutcome, []domain.TestResult) {
	byClass := map[string][]domain.TestCase{}
	for _, test := range tests {
		class, _ := junitClassAndMethod(test)
		byClass[class] = append(byClass[class], test)
	}
	outcomes := map[string]*junitOutcome{}
	leftovers := map[string][]domain.TestResult{}
	var unmatched []domain.TestResult
	for _, result := range results {
		class := junitClassOf(result)
		candidates := byClass[class]
		var owners []domain.TestCase
		for _, test := range candidates {
			if junitNameMatches(test, result.Name) {
				owners = append(owners, test)
			}
		}
		switch {
		case len(owners) == 1:
			outcome := outcomes[owners[0].ID]
			if outcome == nil {
				outcome = &junitOutcome{}
				outcomes[owners[0].ID] = outcome
			}
			outcome.add(result)
		case len(owners) == 0 && len(candidates) > 0:
			leftovers[class] = append(leftovers[class], result)
		default:
			unmatched = append(unmatched, result)
		}
	}
	for class, rest := range leftovers {
		var open []domain.TestCase
		for _, test := range byClass[class] {
			if junitTemplated(test) && outcomes[test.ID] == nil {
				open = append(open, test)
			}
		}
		if len(open) != 1 {
			unmatched = append(unmatched, rest...)
			continue
		}
		outcome := &junitOutcome{}
		for _, result := range rest {
			outcome.add(result)
		}
		outcomes[open[0].ID] = outcome
	}
	settled := make(map[string]junitOutcome, len(outcomes))
	for id, outcome := range outcomes {
		if outcome.status != "" {
			settled[id] = *outcome
		}
	}
	return settled, unmatched
}

// junitSelectedStatus settles the one test a targeted run selected. The run was
// restricted to that method, so every report entry of its class belongs to it,
// whatever name the runner gave each invocation.
func junitSelectedStatus(test domain.TestCase, results []domain.TestResult) (bool, domain.Status) {
	class, _ := junitClassAndMethod(test)
	var outcome junitOutcome
	seen := false
	for _, result := range results {
		if junitClassOf(result) != class {
			continue
		}
		seen = true
		outcome.add(result)
	}
	if !seen || outcome.status == "" || outcome.status == domain.StatusUnknown {
		return false, domain.StatusUnknown
	}
	return true, outcome.status
}
