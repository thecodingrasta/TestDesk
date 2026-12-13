package discovery

import (
	"encoding/json"
	"fmt"
	"go/token"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

// ListIssueKind classifies a Go package whose listing did not finish cleanly.
type ListIssueKind string

const (
	// ListedWithFailure marks a package that printed its tests and then exited
	// non-zero. A TestMain that enforces a coverage gate does this in -list mode,
	// because nothing runs. The tests are real and are kept.
	ListedWithFailure ListIssueKind = "listed_with_failure"
	// FailedToList marks a package that exited non-zero without printing any test.
	FailedToList ListIssueKind = "failed_to_list"
	// BuildFailed marks a package that did not compile, so its tests are unknown.
	BuildFailed ListIssueKind = "build_failed"
)

// ListIssue is a package-level problem found while listing tests.
type ListIssue struct {
	Package string
	Kind    ListIssueKind
	// Listed is the number of tests that were still printed.
	Listed int
	// Detail is a bounded tail of the package's own output.
	Detail string
}

// Message renders the issue as one short sentence.
func (i ListIssue) Message() string {
	switch i.Kind {
	case ListedWithFailure:
		return fmt.Sprintf("package %s exited non-zero while listing; its %d tests were still listed", i.Package, i.Listed)
	case BuildFailed:
		return fmt.Sprintf("package %s did not build, so its tests could not be listed", i.Package)
	default:
		return fmt.Sprintf("package %s exited non-zero before listing any test", i.Package)
	}
}

// Result is the detailed outcome of parsing discovery output.
type Result struct {
	Tests []domain.TestCase
	// Issues are non-fatal package-level problems. The listed tests are complete
	// for every package that is not named here as FailedToList or BuildFailed.
	Issues []ListIssue
}

// ParseDetailed parses discovery output and also reports non-fatal package
// problems. Parse remains the strict form: it treats any such problem as an error.
func ParseDetailed(provider domain.Provider, stdout string) (Result, error) {
	if strings.EqualFold(strings.TrimSpace(provider.Discover.Parser), "go-json-list") {
		return parseGoJSONListDetailed(provider, stdout)
	}
	tests, err := Parse(provider, stdout)
	return Result{Tests: tests}, err
}

// TolerantExit reports whether a non-zero exit status may still carry a usable
// listing for this provider. Only parsers whose tool is known to exit non-zero
// after listing qualify; every other tool's non-zero exit stays a failure.
func TolerantExit(provider domain.Provider) bool {
	return strings.EqualFold(strings.TrimSpace(provider.Discover.Parser), "go-json-list")
}

// isGoTestName applies the go tool's own rule: the prefix must be followed by
// the end of the name or by a rune that is not a lower-case letter. This rejects
// stray output such as "Testing" or "Benchmarks" that merely starts with a prefix.
func isGoTestName(name string) bool {
	if !token.IsIdentifier(name) {
		return false
	}
	for _, prefix := range []string{"Test", "Benchmark", "Example", "Fuzz"} {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		rest := name[len(prefix):]
		if rest == "" {
			return true
		}
		r, _ := utf8.DecodeRuneInString(rest)
		return !unicode.IsLower(r)
	}
	return false
}

type goPackageListing struct {
	started  bool
	finished bool
	failed   bool
	output   strings.Builder
}

func parseGoJSONListDetailed(provider domain.Provider, stdout string) (Result, error) {
	packages := make(map[string]*goPackageListing)
	buildFailed := make(map[string]bool)
	for _, raw := range strings.Split(stdout, "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var event struct {
			Action     string `json:"Action"`
			Package    string `json:"Package"`
			ImportPath string `json:"ImportPath"`
			Test       string `json:"Test"`
			Output     string `json:"Output"`
		}
		if err := json.Unmarshal([]byte(raw), &event); err != nil {
			return Result{}, fmt.Errorf("invalid Go discovery event: %w", err)
		}
		switch event.Action {
		case "build-output":
			continue
		case "build-fail":
			// The build report names an import path, with an optional " [pkg.test]" suffix.
			path, _, _ := strings.Cut(event.ImportPath, " ")
			if path != "" {
				buildFailed[path] = true
			}
			continue
		}
		if event.Package == "" {
			return Result{}, fmt.Errorf("Go discovery event %q omitted package", event.Action)
		}
		if event.Test != "" {
			return Result{}, fmt.Errorf("unexpected test-level Go discovery event for %q", event.Test)
		}
		listing := packages[event.Package]
		switch event.Action {
		case "start":
			if listing != nil {
				return Result{}, fmt.Errorf("Go discovery repeated package %q", event.Package)
			}
			packages[event.Package] = &goPackageListing{started: true}
		case "pass", "skip", "fail":
			if listing == nil || listing.finished {
				return Result{}, fmt.Errorf("unexpected Go discovery completion for %q", event.Package)
			}
			listing.finished = true
			listing.failed = event.Action == "fail"
		case "output":
			if listing == nil || listing.finished {
				return Result{}, fmt.Errorf("Go discovery output outside package %q", event.Package)
			}
			listing.output.WriteString(event.Output)
		default:
			return Result{}, fmt.Errorf("unexpected Go discovery action %q", event.Action)
		}
	}
	if len(packages) == 0 {
		return Result{}, fmt.Errorf("Go discovery did not report any packages")
	}

	names := make([]string, 0, len(packages))
	for pkg := range packages {
		names = append(names, pkg)
	}
	sort.Strings(names)

	var result Result
	for _, pkg := range names {
		listing := packages[pkg]
		if !listing.finished {
			// A stream that stops mid-package is truncated; never guess what was lost.
			return Result{}, fmt.Errorf("Go discovery did not finish package %q", pkg)
		}
		listed := 0
		for _, line := range strings.Split(listing.output.String(), "\n") {
			name := strings.TrimSpace(line)
			if !isGoTestName(name) {
				continue
			}
			test := newCase(provider, name, pkg+"."+name, name, "", 0, nil)
			test.GoPackage = pkg
			result.Tests = append(result.Tests, test)
			listed++
		}
		if !listing.failed {
			continue
		}
		issue := ListIssue{Package: pkg, Listed: listed, Detail: outputTail(listing.output.String())}
		switch {
		case buildFailed[pkg] || strings.Contains(listing.output.String(), "[build failed]") || strings.Contains(listing.output.String(), "[setup failed]"):
			issue.Kind = BuildFailed
		case listed > 0:
			issue.Kind = ListedWithFailure
		default:
			issue.Kind = FailedToList
		}
		result.Issues = append(result.Issues, issue)
	}
	result.Tests = sortCases(result.Tests)
	return result, nil
}

// outputTail keeps the last few meaningful lines so a failure can be diagnosed
// without carrying the whole package listing.
func outputTail(output string) string {
	var kept []string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || isGoTestName(line) {
			continue
		}
		if len(line) > 220 {
			line = line[:220] + "…"
		}
		kept = append(kept, line)
	}
	if len(kept) > 6 {
		kept = kept[len(kept)-6:]
	}
	return strings.Join(kept, "\n")
}
