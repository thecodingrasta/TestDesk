package manager

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/thecodingrasta/testdesk/internal/discovery"
	"github.com/thecodingrasta/testdesk/internal/domain"
)

//go:embed jest_run.mjs
var jestRunScript string

// IssueJestFilesListedWhole marks Jest files whose individual tests could not
// be listed. Each such file stays in the catalog as one entry.
const IssueJestFilesListedWhole = "jest_files_listed_whole"

// jestListTimeoutSeconds bounds the per-test listing. It loads every test file
// (transforms included) without running a test, so it is slower than
// `jest --listTests`.
const jestListTimeoutSeconds = 600

// jestNodeCommand runs the project's own Jest from Node with the given
// arguments. Starting Jest through npx would pass a regular expression such as
// "(?!)" or "^a (b)$" through a Windows command shim that re-interprets it.
//
// The launcher is a file, not `node --eval`: Jest forks worker processes with
// the parent's Node options, and a worker started with --eval would run the
// launcher again instead of Jest's worker.
func jestNodeCommand(base domain.CommandSpec, jestArgs []string) (domain.CommandSpec, error) {
	launcher, err := jestLauncherPath()
	if err != nil {
		return domain.CommandSpec{}, fmt.Errorf("prepare the Jest launcher: %w", err)
	}
	command := base
	command.Exe = "node"
	command.Args = append([]string{launcher}, jestArgs...)
	return command, nil
}

var (
	jestLauncherOnce sync.Once
	jestLauncher     string
	jestLauncherErr  error
)

// jestLauncherPath writes the embedded launcher to a content-addressed file in
// the temp directory, once per process.
func jestLauncherPath() (string, error) {
	jestLauncherOnce.Do(func() {
		sum := sha256.Sum256([]byte(jestRunScript))
		name := "jest-run-" + hex.EncodeToString(sum[:6]) + ".mjs"
		jestLauncher, jestLauncherErr = materialiseFile(filepath.Join(os.TempDir(), "testdesk-launchers"), name, jestRunScript)
	})
	return jestLauncher, jestLauncherErr
}

// materialiseFile makes dir/name hold exactly content and returns its path.
// Concurrent TestDesk processes agree on the name, a file that already holds the
// right bytes is left alone, and a file with other bytes is replaced atomically
// so a process reading it never sees a partial write.
func materialiseFile(dir, name, content string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if existing, err := os.ReadFile(path); err == nil && string(existing) == content {
		return path, nil
	}
	staging, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return "", err
	}
	_, writeErr := staging.WriteString(content)
	closeErr := staging.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(staging.Name())
		return "", err
	}
	if err := os.Rename(staging.Name(), path); err != nil {
		_ = os.Remove(staging.Name())
		// Another process may have won the race with identical content.
		if existing, readErr := os.ReadFile(path); readErr == nil && string(existing) == content {
			return path, nil
		}
		return "", err
	}
	return path, nil
}

// jestCasePattern selects exactly one test by its full name. Jest compares the
// pattern, case-insensitively, with "describe titles + test title".
func jestCasePattern(fullName string) string {
	return "^" + regexp.QuoteMeta(fullName) + "$"
}

type jestAssertion struct {
	AncestorTitles []string `json:"ancestorTitles"`
	Title          string   `json:"title"`
	FullName       string   `json:"fullName"`
	Location       *struct {
		Line int `json:"line"`
	} `json:"location"`
}

type jestSuite struct {
	Name             string          `json:"name"`
	Status           string          `json:"status"`
	AssertionResults []jestAssertion `json:"assertionResults"`
}

type jestListReport struct {
	TestResults []jestSuite `json:"testResults"`
}

func jestPathKey(path string) string {
	path = filepath.Clean(filepath.FromSlash(strings.ReplaceAll(path, `\`, "/")))
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

// parseJestListReport indexes the report by test file. A file whose suite
// failed to load, or which reports no tests, is left out so it keeps its
// whole-file entry rather than vanishing from the catalog.
func parseJestListReport(data []byte) (map[string][]jestAssertion, error) {
	var report jestListReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("unreadable Jest report: %w", err)
	}
	if len(report.TestResults) == 0 {
		return nil, fmt.Errorf("Jest reported no test files")
	}
	byFile := make(map[string][]jestAssertion, len(report.TestResults))
	for _, suite := range report.TestResults {
		if suite.Name == "" || suite.Status == "failed" || len(suite.AssertionResults) == 0 {
			continue
		}
		usable := true
		for _, assertion := range suite.AssertionResults {
			if strings.TrimSpace(assertion.FullName) == "" || strings.TrimSpace(assertion.Title) == "" {
				usable = false
				break
			}
		}
		if usable {
			byFile[jestPathKey(suite.Name)] = suite.AssertionResults
		}
	}
	return byFile, nil
}

// listJestCases asks Jest for every test it would run. A pattern that matches
// nothing makes Jest load each file, register its tests and run none of them,
// and Jest's JSON report still names every registered test.
func (m *Manager) listJestCases(ctx context.Context, command domain.CommandSpec, project string) (map[string][]jestAssertion, error) {
	report, err := os.CreateTemp("", "testdesk-jest-list-*.json")
	if err != nil {
		return nil, err
	}
	reportPath := report.Name()
	_ = report.Close()
	defer os.Remove(reportPath)

	args := []string{"--json", "--outputFile=" + reportPath, "--ci", "--silent", "--forceExit", "--coverage=false", "--testLocationInResults", "--testNamePattern=(?!)"}
	if project != "" {
		args = append(args, "--selectProjects="+project)
	}
	spec, err := jestNodeCommand(command, args)
	if err != nil {
		return nil, err
	}
	if spec.TimeoutSeconds < jestListTimeoutSeconds {
		spec.TimeoutSeconds = jestListTimeoutSeconds
	}
	result, runErr := m.runner.Run(ctx, spec, nil)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if result.TimedOut {
		return nil, fmt.Errorf("timed out after %ds", spec.TimeoutSeconds)
	}
	// Jest exits 1 when a suite cannot load, yet still reports the others, so
	// the exit code alone does not decide; a readable report does.
	data, readErr := os.ReadFile(reportPath)
	if readErr != nil || len(strings.TrimSpace(string(data))) == 0 {
		detail := outputDetail(result)
		if runErr != nil {
			detail = runErr.Error()
		}
		return nil, fmt.Errorf("Jest produced no report: %s", firstLine(detail))
	}
	return parseJestListReport(data)
}

// expandJestCases replaces each file entry with the file's individual tests.
// Whatever cannot be expanded keeps its file entry and is reported once.
func (m *Manager) expandJestCases(ctx context.Context, provider domain.Provider, command domain.CommandSpec, files []domain.TestCase) ([]domain.TestCase, *domain.DiscoveryIssue) {
	if len(files) == 0 {
		return files, nil
	}
	type listing struct {
		files map[string][]jestAssertion
		err   error
	}
	listings := map[string]listing{}
	var firstErr error
	failedFiles := 0
	for _, entry := range files {
		if _, done := listings[entry.JestProject]; done {
			continue
		}
		byFile, err := m.listJestCases(ctx, command, entry.JestProject)
		if ctx.Err() != nil {
			return files, nil
		}
		listings[entry.JestProject] = listing{byFile, err}
	}
	var expanded []domain.TestCase
	for _, entry := range files {
		l := listings[entry.JestProject]
		assertions, ok := l.files[jestPathKey(entry.Selector)]
		if l.err != nil || !ok {
			if l.err != nil && firstErr == nil {
				firstErr = l.err
			}
			failedFiles++
			expanded = append(expanded, entry)
			continue
		}
		expanded = append(expanded, buildJestCases(provider, entry, assertions)...)
	}
	if failedFiles == 0 {
		return expanded, nil
	}
	detail := ""
	if firstErr != nil {
		detail = firstErr.Error()
	}
	return expanded, &domain.DiscoveryIssue{
		ProviderID: provider.ID, ProviderName: provider.Name, Code: IssueJestFilesListedWhole, Severity: domain.IssueWarning,
		Summary: fmt.Sprintf("%s could not be listed test by test", count(failedFiles, "Jest file")),
		Hint:    "Each is listed as one entry and runs as a whole file. Run jest --json --testNamePattern=\"(?!)\" to see why a file does not load.",
		Detail:  clip(detail, maxIssueDetail),
		Listed:  len(expanded) - failedFiles,
	}
}

// buildJestCases turns one file's reported tests into catalog entries. Two
// tests with the same full name in one file cannot be selected apart (Jest
// selects by name), so they get distinct identities but run together.
func buildJestCases(provider domain.Provider, file domain.TestCase, assertions []jestAssertion) []domain.TestCase {
	cases := make([]domain.TestCase, 0, len(assertions))
	occurrences := make(map[string]int, len(assertions))
	for _, assertion := range assertions {
		ordinal := occurrences[assertion.FullName]
		occurrences[assertion.FullName]++
		display := strings.Join(append(append([]string(nil), assertion.AncestorTitles...), assertion.Title), " > ")
		line := 0
		if assertion.Location != nil {
			line = assertion.Location.Line
		}
		test := discovery.NewTestCase(provider, display, assertion.FullName, file.Selector, file.Selector, line, nil)
		test.ID = discovery.StableID("jest-case", provider.ID, file.JestProject, file.Selector, assertion.FullName, strconv.Itoa(ordinal))
		test.JestTestName = assertion.FullName
		if file.JestProject != "" {
			test.JestProject = file.JestProject
			test.Name = file.JestProject + " · " + display
			test.Module = file.JestProject
		}
		cases = append(cases, test)
	}
	return cases
}

// fileCaseResults returns the reported results that belong to one catalog test
// that is identified by its file and its full name: Jest and Cypress tests.
func fileCaseResults(test domain.TestCase, name string, results []domain.TestResult, workingDir string) []domain.TestResult {
	if test.Selector == "" || name == "" {
		return nil
	}
	resolve := func(path string) string { return jestPathKey(resolveReportedPath(workingDir, path)) }
	want := resolve(test.Selector)
	// jest-junit builds a name as "{classname} {title}", which leaves a leading
	// space on a test that is not inside a describe block.
	name = strings.TrimSpace(name)
	var own []domain.TestResult
	for _, result := range results {
		if result.File != "" && strings.TrimSpace(result.Name) == name && resolve(result.File) == want {
			own = append(own, result)
		}
	}
	return own
}

// fileCaseOutcome settles one test from the results that name it. Equal names in
// one file share an outcome: failed if any failed, passed if any passed,
// skipped otherwise. No matching result settles nothing.
func fileCaseOutcome(test domain.TestCase, name string, results []domain.TestResult, workingDir string) (domain.Status, string, int64, bool) {
	own := fileCaseResults(test, name, results, workingDir)
	if len(own) == 0 {
		return domain.StatusUnknown, "", 0, false
	}
	status := domain.StatusSkipped
	var message string
	var duration int64
	for _, result := range own {
		duration += result.DurationMillis
		switch result.Status {
		case domain.StatusFailed:
			status = domain.StatusFailed
			if message == "" {
				message = result.Message
				if message == "" {
					message = result.Name
				}
			}
		case domain.StatusPassed:
			if status != domain.StatusFailed {
				status = domain.StatusPassed
			}
		case domain.StatusSkipped:
		default:
			return domain.StatusUnknown, "", 0, false
		}
	}
	return status, message, duration, true
}

func jestCaseOutcome(test domain.TestCase, results []domain.TestResult, workingDir string) (domain.Status, string, int64, bool) {
	return fileCaseOutcome(test, test.JestTestName, results, workingDir)
}

// jestCaseResultStatus is the targeted-run form of jestCaseOutcome.
func jestCaseResultStatus(test domain.TestCase, results []domain.TestResult, workingDir string) (bool, domain.Status) {
	status, _, _, ok := jestCaseOutcome(test, results, workingDir)
	return ok, status
}
