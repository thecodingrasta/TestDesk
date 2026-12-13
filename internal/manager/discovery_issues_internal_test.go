package manager

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/discovery"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/runner"
)

func discoveryProvider(exe string) domain.Provider {
	return domain.Provider{ID: "p1", Name: "Provider One", Discover: domain.DiscoverSpec{Command: domain.CommandSpec{Exe: exe, TimeoutSeconds: 30}}}
}

// What the tool printed decides what the user is told to do about it, so each
// recognisable failure must map to its own code and advice.
func TestDiscoveryFailuresAreClassifiedByWhatWentWrong(t *testing.T) {
	tests := []struct {
		name    string
		result  runner.Result
		runErr  error
		parse   error
		want    string
		summary string
	}{
		{"tool is not installed", runner.Result{}, exec.ErrNotFound, nil, IssueToolMissing, "`jest` was not found"},
		{"tool missing by message", runner.Result{}, errors.New(`exec: "jest": executable file not found in $PATH`), nil, IssueToolMissing, ""},
		{"working directory is gone", runner.Result{}, errors.New("chdir: invalid working directory"), nil, IssueRootMissing, "Provider folder not found"},
		{"it timed out", runner.Result{TimedOut: true}, errors.New("killed"), nil, IssueTimedOut, "Timed out after 30s"},
		{"output was not understood", runner.Result{ExitCode: 0}, nil, errors.New("bad json"), IssueUnreadableOutput, "Test list could not be read"},
		{"dependencies are missing", runner.Result{ExitCode: 1, Stderr: "Error: Cannot find module 'jest'"}, nil, nil, IssueDependenciesMissing, "Dependencies are not installed"},
		{"the build failed", runner.Result{ExitCode: 1, Stdout: "error CS1002: ; expected [build failed]"}, nil, nil, IssueBuildFailed, "Project did not build"},
		{"it exited non-zero", runner.Result{ExitCode: 3}, nil, nil, IssueExitedNonZero, "Exited with code 3"},
		{"it failed to start", runner.Result{}, errors.New("permission denied\nsecond line"), nil, IssueDiscoveryFailed, "permission denied"},
		{"nothing explains it", runner.Result{}, nil, nil, IssueDiscoveryFailed, "Discovery did not complete"},
	}
	for _, test := range tests {
		issue := classifyDiscoveryFailure(discoveryProvider("jest"), test.result, test.runErr, test.parse)
		if issue.Code != test.want {
			t.Errorf("%s: code %q, want %q (%+v)", test.name, issue.Code, test.want, issue)
		}
		if test.summary != "" && issue.Summary != test.summary {
			t.Errorf("%s: summary %q, want %q", test.name, issue.Summary, test.summary)
		}
		if issue.ProviderID != "p1" || issue.Severity != domain.IssueError {
			t.Errorf("%s: %+v", test.name, issue)
		}
	}
	if issue := classifyDiscoveryFailure(discoveryProvider(""), runner.Result{}, exec.ErrNotFound, nil); issue.Summary != "The command was not found" {
		t.Errorf("a provider with no command still reads sensibly: %q", issue.Summary)
	}

	cause := classifyDiscoveryError(discoveryProvider("jest"), errors.New("render failed\nwith detail"))
	if cause.Code != IssueDiscoveryFailed || cause.Summary != "render failed" || !strings.Contains(cause.Detail, "with detail") {
		t.Errorf("an error around the process keeps its first line as the summary: %+v", cause)
	}
}

func TestGoListingProblemsBecomeOneIssuePerKind(t *testing.T) {
	provider := discoveryProvider("go")
	if issuesFromListing(provider, nil) != nil {
		t.Fatal("no problems, no issues")
	}
	var problems []discovery.ListIssue
	for i := 0; i < 6; i++ {
		problems = append(problems, discovery.ListIssue{Kind: discovery.FailedToList, Package: fmt.Sprintf("example/pkg%d", i), Detail: "boom\nstack"})
	}
	problems = append(problems,
		discovery.ListIssue{Kind: discovery.ListedWithFailure, Package: "example/gate", Listed: 4, Detail: "TestMain exited 1"},
		discovery.ListIssue{Kind: discovery.BuildFailed, Package: "example/broken"},
	)
	issues := issuesFromListing(provider, problems)
	byCode := map[string]domain.DiscoveryIssue{}
	for _, issue := range issues {
		byCode[issue.Code] = issue
	}
	if len(issues) != 3 {
		t.Fatalf("one issue per kind, got %+v", issues)
	}
	if got := byCode[IssueListedWithFailure]; got.Severity != domain.IssueWarning || got.Listed != 4 || !strings.Contains(got.Summary, "4 tests") {
		t.Errorf("listed-with-failure: %+v", got)
	}
	if got := byCode[IssueBuildFailed]; got.Severity != domain.IssueError || !strings.Contains(got.Summary, "1 package") {
		t.Errorf("build failed: %+v", got)
	}
	failed := byCode[IssueFailedToList]
	if !strings.Contains(failed.Summary, "6 packages") || strings.Count(failed.Detail, "example/pkg") != 4 || !strings.Contains(failed.Detail, "and 2 more") {
		t.Errorf("a long package list is cut to four with a remainder: %+v", failed)
	}
}

func TestIssueSummariesStayShortForOneProviderOrMany(t *testing.T) {
	if summariseIssues(nil, 3) != "" {
		t.Fatal("no issues, no summary")
	}
	one := []domain.DiscoveryIssue{{ProviderID: "go", Summary: "Project did not build"}}
	if got := summariseIssues(one, 1); got != "go: Project did not build" {
		t.Errorf("single: %q", got)
	}
	named := []domain.DiscoveryIssue{{ProviderName: "Go tests", Summary: "x"}}
	if got := summariseIssues(named, 1); got != "Go tests: x" {
		t.Errorf("a provider without an id is named: %q", got)
	}
	var many []domain.DiscoveryIssue
	for i := 0; i < 5; i++ {
		many = append(many, domain.DiscoveryIssue{ProviderID: fmt.Sprintf("p%d", i), Code: fmt.Sprintf("c%d", i%5), Summary: fmt.Sprintf("cause %d", i)})
	}
	many = append(many, domain.DiscoveryIssue{ProviderID: "p9", Code: "c0", Summary: "cause 0"})
	got := summariseIssues(many, 7)
	if !strings.HasPrefix(got, "6 of 7 providers reported problems:") || !strings.Contains(got, "cause 0 (2)") || !strings.Contains(got, "and 2 more causes") {
		t.Errorf("grouped summary: %q", got)
	}
}

func TestOutputIsClippedOnCharacterBoundariesAndKeepsTheEnd(t *testing.T) {
	// 'é' is two bytes; a cut in the middle of one must back up to its start.
	clipped := clip(strings.Repeat("é", 20), 11)
	if strings.ContainsRune(clipped, '\uFFFD') || !strings.HasSuffix(clipped, "…") || len([]rune(clipped)) != 6 {
		t.Errorf("clip split a character: %q", clipped)
	}
	if clip("  short  ", 50) != "short" {
		t.Error("short text is only trimmed")
	}

	var lines []string
	for i := 0; i < 20; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	lines = append(lines, `{"Action":"output"}`, "", "\x1b[31mlast red\x1b[0m")
	detail := outputDetail(runner.Result{Stderr: strings.Join(lines, "\n")})
	if strings.Contains(detail, "line 00") || !strings.Contains(detail, "last red") || strings.Contains(detail, `{"`) || strings.Contains(detail, "\x1b") {
		t.Errorf("only the tail, without JSON noise or colour codes: %q", detail)
	}
	if got := outputDetail(runner.Result{Stdout: "from stdout"}); got != "from stdout" {
		t.Errorf("stdout is used when stderr is empty: %q", got)
	}
}
