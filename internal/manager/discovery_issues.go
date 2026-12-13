package manager

import (
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"github.com/thecodingrasta/testdesk/internal/discovery"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/runner"
	"github.com/thecodingrasta/testdesk/internal/toolchain"
)

// Stable issue codes. Clients may key presentation on them.
const (
	IssueDotNetSDKMissing    = "dotnet_sdk_missing"
	IssueToolMissing         = "tool_missing"
	IssueRootMissing         = "root_missing"
	IssueTimedOut            = "timed_out"
	IssueBuildFailed         = "build_failed"
	IssueDependenciesMissing = "dependencies_missing"
	IssueUnreadableOutput    = "unreadable_output"
	IssueExitedNonZero       = "exit_nonzero"
	IssueDiscoveryFailed     = "discovery_failed"
	IssueListedWithFailure   = "listed_with_failure"
	IssueFailedToList        = "failed_to_list"
)

const (
	maxIssueDetail  = 700
	maxIssueSummary = 140
)

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// classifyDiscoveryFailure turns a failed provider discovery into one short,
// actionable issue. The raw tool output is kept only as bounded detail.
func classifyDiscoveryFailure(provider domain.Provider, result runner.Result, runErr error, parseErr error) domain.DiscoveryIssue {
	issue := domain.DiscoveryIssue{
		ProviderID:   provider.ID,
		ProviderName: provider.Name,
		Severity:     domain.IssueError,
		Detail:       outputDetail(result),
	}
	combined := strings.ToLower(result.Stdout + "\n" + result.Stderr)
	exe := provider.Discover.Command.Exe

	switch {
	case toolchain.IsSDKMissing(runErr) || strings.Contains(combined, "no .net sdks were found"):
		issue.Code = IssueDotNetSDKMissing
		issue.Summary, issue.Hint = toolchain.DescribeSDKMissing(runErr)
		if issue.Summary == "" {
			issue.Summary = ".NET SDK not found"
			issue.Hint = "Install a .NET SDK from https://dot.net, or set DOTNET_ROOT to an installation that includes one."
		}
		issue.Detail = ""
	case errors.Is(runErr, exec.ErrNotFound) || (runErr != nil && strings.Contains(runErr.Error(), "executable file not found")):
		issue.Code = IssueToolMissing
		issue.Summary = fmt.Sprintf("%s was not found", quoteTool(exe))
		issue.Hint = fmt.Sprintf("Install %s or add it to PATH, or change this provider's command in testdesk.json.", quoteTool(exe))
		issue.Detail = ""
	case runErr != nil && strings.Contains(runErr.Error(), "working directory"):
		issue.Code = IssueRootMissing
		issue.Summary = "Provider folder not found"
		issue.Hint = "Check the provider's root in testdesk.json, or regenerate the configuration from Projects."
		issue.Detail = clip(runErr.Error(), maxIssueDetail)
	case result.TimedOut:
		issue.Code = IssueTimedOut
		issue.Summary = fmt.Sprintf("Timed out after %ds", provider.Discover.Command.TimeoutSeconds)
		issue.Hint = "Raise discover.command.timeoutSeconds for this provider in testdesk.json, or check whether the build is hanging."
	case parseErr != nil:
		issue.Code = IssueUnreadableOutput
		issue.Summary = "Test list could not be read"
		issue.Hint = "The tool ran but its output was not in the expected format. Check the provider's parser and command."
		issue.Detail = clip(parseErr.Error(), maxIssueDetail)
	case looksLikeMissingDependencies(combined):
		issue.Code = IssueDependenciesMissing
		issue.Summary = "Dependencies are not installed"
		issue.Hint = "Install the project's dependencies (for example npm install, or pip install -r requirements.txt) and refresh."
	case looksLikeBuildFailure(combined):
		issue.Code = IssueBuildFailed
		issue.Summary = "Project did not build"
		issue.Hint = "Fix the build errors shown in the details, then refresh discovery."
	case result.ExitCode != 0:
		issue.Code = IssueExitedNonZero
		issue.Summary = fmt.Sprintf("Exited with code %d", result.ExitCode)
		issue.Hint = "Run the provider's discovery command in a terminal to see the full output."
	case runErr != nil:
		issue.Code = IssueDiscoveryFailed
		issue.Summary = clip(firstLine(runErr.Error()), maxIssueSummary)
		issue.Detail = clip(runErr.Error(), maxIssueDetail)
	default:
		issue.Code = IssueDiscoveryFailed
		issue.Summary = "Discovery did not complete"
	}
	return issue
}

// classifyDiscoveryError covers failures that happen around the process, such
// as a command that cannot be rendered. The cause is shortened, never dumped.
func classifyDiscoveryError(provider domain.Provider, err error) domain.DiscoveryIssue {
	if toolchain.IsSDKMissing(err) {
		return classifyDiscoveryFailure(provider, runner.Result{}, err, nil)
	}
	return domain.DiscoveryIssue{
		ProviderID:   provider.ID,
		ProviderName: provider.Name,
		Code:         IssueDiscoveryFailed,
		Severity:     domain.IssueError,
		Summary:      clip(firstLine(err.Error()), maxIssueSummary),
		Detail:       clip(err.Error(), maxIssueDetail),
	}
}

// issuesFromListing converts package-level Go listing problems. Packages whose
// tests were still listed are warnings; the others are errors for that package.
func issuesFromListing(provider domain.Provider, issues []discovery.ListIssue) []domain.DiscoveryIssue {
	if len(issues) == 0 {
		return nil
	}
	var listedWithFailure, failedToList, buildFailed []discovery.ListIssue
	for _, issue := range issues {
		switch issue.Kind {
		case discovery.ListedWithFailure:
			listedWithFailure = append(listedWithFailure, issue)
		case discovery.BuildFailed:
			buildFailed = append(buildFailed, issue)
		default:
			failedToList = append(failedToList, issue)
		}
	}
	base := domain.DiscoveryIssue{ProviderID: provider.ID, ProviderName: provider.Name}
	var out []domain.DiscoveryIssue
	if len(listedWithFailure) > 0 {
		issue := base
		issue.Code = IssueListedWithFailure
		issue.Severity = domain.IssueWarning
		listed := 0
		for _, item := range listedWithFailure {
			listed += item.Listed
		}
		issue.Listed = listed
		issue.Summary = fmt.Sprintf("%s exited non-zero while listing; %s still listed", count(len(listedWithFailure), "package"), count(listed, "test"))
		issue.Hint = "Usually a TestMain that enforces a gate. The tests are included; run them to see the gate's verdict."
		issue.Detail = packageDetail(listedWithFailure)
		out = append(out, issue)
	}
	if len(buildFailed) > 0 {
		issue := base
		issue.Code = IssueBuildFailed
		issue.Severity = domain.IssueError
		issue.Summary = fmt.Sprintf("%s did not build", count(len(buildFailed), "package"))
		issue.Hint = "Fix the compile errors, then refresh. Tests in these packages are not listed."
		issue.Detail = packageDetail(buildFailed)
		out = append(out, issue)
	}
	if len(failedToList) > 0 {
		issue := base
		issue.Code = IssueFailedToList
		issue.Severity = domain.IssueError
		issue.Summary = fmt.Sprintf("%s failed before listing any test", count(len(failedToList), "package"))
		issue.Hint = "Run go test -list . in these packages to see why."
		issue.Detail = packageDetail(failedToList)
		out = append(out, issue)
	}
	return out
}

func packageDetail(issues []discovery.ListIssue) string {
	var lines []string
	for i, issue := range issues {
		if i == 4 {
			lines = append(lines, fmt.Sprintf("… and %d more", len(issues)-i))
			break
		}
		line := issue.Package
		if issue.Detail != "" {
			line += ": " + firstLine(issue.Detail)
		}
		lines = append(lines, clip(line, 180))
	}
	return clip(strings.Join(lines, "\n"), maxIssueDetail)
}

// summariseIssues renders one sentence for logs, the CLI and MCP clients.
func summariseIssues(issues []domain.DiscoveryIssue, providerCount int) string {
	if len(issues) == 0 {
		return ""
	}
	if len(issues) == 1 {
		// The provider ID is the stable key other tools and configuration use.
		label := issues[0].ProviderID
		if label == "" {
			label = issues[0].ProviderName
		}
		return fmt.Sprintf("%s: %s", label, issues[0].Summary)
	}
	type group struct {
		summary string
		count   int
	}
	var groups []*group
	byKey := map[string]*group{}
	affected := map[string]struct{}{}
	for _, issue := range issues {
		affected[issue.ProviderID] = struct{}{}
		key := issue.Code + "\x00" + issue.Summary
		if existing, ok := byKey[key]; ok {
			existing.count++
			continue
		}
		created := &group{summary: issue.Summary, count: 1}
		byKey[key] = created
		groups = append(groups, created)
	}
	parts := make([]string, 0, len(groups))
	for i, g := range groups {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("and %d more causes", len(groups)-i))
			break
		}
		if g.count > 1 {
			parts = append(parts, fmt.Sprintf("%s (%d)", g.summary, g.count))
		} else {
			parts = append(parts, g.summary)
		}
	}
	return fmt.Sprintf("%d of %s reported problems: %s", len(affected), count(providerCount, "provider"), strings.Join(parts, "; "))
}

// DiscoveryError is returned by discovery when one or more providers failed.
// Its text is a short summary; the structured issues are carried alongside.
type DiscoveryError struct {
	Summary string
	Issues  []domain.DiscoveryIssue
}

func (e *DiscoveryError) Error() string { return e.Summary }

func outputDetail(result runner.Result) string {
	text := result.Stderr
	if strings.TrimSpace(text) == "" {
		text = result.Stdout
	}
	text = ansiEscape.ReplaceAllString(text, "")
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" || strings.HasPrefix(line, `{"`) {
			continue
		}
		kept = append(kept, clip(line, 200))
	}
	// Failure causes sit at the end of tool output, not the start.
	if len(kept) > 8 {
		kept = kept[len(kept)-8:]
	}
	return clip(strings.Join(kept, "\n"), maxIssueDetail)
}

func looksLikeMissingDependencies(lower string) bool {
	for _, marker := range []string{
		"cannot find module", "err_module_not_found", "could not determine executable to run",
		"no module named", "command not found: jest", "'jest' is not recognized", "'vitest' is not recognized",
		"missing script", "enoent: no such file or directory, open", "playwright: command not found",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func looksLikeBuildFailure(lower string) bool {
	return strings.Contains(lower, "build failed") || strings.Contains(lower, ": error cs") ||
		strings.Contains(lower, "error msb") || strings.Contains(lower, "could not compile") ||
		strings.Contains(lower, "compilation failed") || strings.Contains(lower, "[build failed]")
}

func quoteTool(exe string) string {
	if exe == "" {
		return "The command"
	}
	return "`" + exe + "`"
}

func firstLine(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.IndexAny(text, "\r\n"); i >= 0 {
		return text[:i]
	}
	return text
}

func clip(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && cut < len(text) && text[cut]&0xC0 == 0x80 {
		cut-- // never split a UTF-8 sequence
	}
	return strings.TrimSpace(text[:cut]) + "…"
}

func count(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
