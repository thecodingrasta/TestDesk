package manager

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/runner"
	"github.com/thecodingrasta/testdesk/internal/toolchain"
)

func nowForTest() time.Time { return time.Now().UTC() }

type scriptedRunner struct {
	calls  atomic.Int32
	result func(call int, command domain.CommandSpec) (runner.Result, error)
}

func (s *scriptedRunner) Run(_ context.Context, command domain.CommandSpec, _ func(runner.Event)) (runner.Result, error) {
	return s.result(int(s.calls.Add(1)), command)
}

func finished(stdout string, stderr string, exit int) runner.Result {
	return runner.Result{Stdout: stdout, Stderr: stderr, ExitCode: exit, Finished: nowForTest()}
}

func goEvent(action string, pkg string, output string) string {
	line := `{"Action":"` + action + `","Package":"` + pkg + `"`
	if output != "" {
		line += `,"Output":"` + strings.NewReplacer("\n", `\n`, "\t", `\t`, `"`, `\"`).Replace(output) + `"`
	}
	return line + "}"
}

func newManagerFor(t *testing.T, proc runner.Runner, providers ...domain.Provider) *Manager {
	t.Helper()
	cfg := domain.ProjectConfig{Version: 1, Name: "fixture", Workspace: ".testdesk", Providers: providers}
	mgr, err := New(t.TempDir(), cfg, proc)
	if err != nil {
		t.Fatal(err)
	}
	return mgr
}

// A package whose TestMain gate fails in -list mode must not hide its tests.
// This is the ParaGit shape that reported zero tests for a project with 417.
func TestGoGateExitIsAWarningAndKeepsEveryTest(t *testing.T) {
	stdout := strings.Join([]string{
		goEvent("start", "p/gated", ""), goEvent("start", "p/plain", ""),
		goEvent("output", "p/gated", "TestA\nTestB\nTestC\n"),
		goEvent("output", "p/gated", "coverage gate: tools never called\n"),
		goEvent("output", "p/plain", "TestD\nTestE\n"),
		goEvent("fail", "p/gated", ""), goEvent("pass", "p/plain", ""),
	}, "\n")
	proc := &scriptedRunner{result: func(int, domain.CommandSpec) (runner.Result, error) {
		return finished(stdout, "", 1), errors.New("exit status 1")
	}}
	mgr := newManagerFor(t, proc, config.GoTestProvider())

	tests, err := mgr.Discover(context.Background())
	if err != nil {
		t.Fatalf("a listed package with a failing gate must not make discovery fail: %v", err)
	}
	if len(tests) != 5 {
		t.Fatalf("discovered %d tests, want all 5", len(tests))
	}
	status := mgr.DiscoveryStatus()
	if status.Outcome != "completed" || status.ProviderFailures != 0 || status.SucceededProvider != 1 {
		t.Fatalf("status = %+v", status)
	}
	if len(status.Issues) != 1 || status.Issues[0].Severity != domain.IssueWarning || status.Issues[0].Code != IssueListedWithFailure || status.Issues[0].Listed != 3 {
		t.Fatalf("issues = %+v", status.Issues)
	}
	if status.Warning == "" || strings.Contains(status.Warning, "coverage gate") {
		t.Fatalf("warning should be a short sentence, not tool output: %q", status.Warning)
	}
}

func TestBrokenPackageKeepsItsEarlierTestsAndOthersRefresh(t *testing.T) {
	healthy := strings.Join([]string{
		goEvent("start", "p/a", ""), goEvent("start", "p/b", ""),
		goEvent("output", "p/a", "TestA1\nTestA2\n"), goEvent("output", "p/b", "TestB1\nTestB2\nTestB3\n"),
		goEvent("pass", "p/a", ""), goEvent("pass", "p/b", ""),
	}, "\n")
	broken := strings.Join([]string{
		`{"ImportPath":"p/b [p/b.test]","Action":"build-fail"}`,
		goEvent("start", "p/a", ""), goEvent("start", "p/b", ""),
		goEvent("output", "p/a", "TestA1\nTestA2\nTestA3\n"),
		goEvent("output", "p/b", "FAIL\tp/b [build failed]\n"),
		goEvent("pass", "p/a", ""), goEvent("fail", "p/b", ""),
	}, "\n")
	phase := 0
	proc := &scriptedRunner{result: func(int, domain.CommandSpec) (runner.Result, error) {
		if phase == 0 {
			return finished(healthy, "", 0), nil
		}
		return finished(broken, "", 1), errors.New("exit status 1")
	}}
	mgr := newManagerFor(t, proc, config.GoTestProvider())
	if tests, err := mgr.Discover(context.Background()); err != nil || len(tests) != 5 {
		t.Fatalf("initial discovery: %d, %v", len(tests), err)
	}
	phase = 1
	tests, err := mgr.Discover(context.Background())
	var discoveryErr *DiscoveryError
	if !errors.As(err, &discoveryErr) {
		t.Fatalf("a package that no longer builds must be reported: %v", err)
	}
	// p/a refreshed to 3 tests; p/b keeps its 3 earlier tests.
	if len(tests) != 6 {
		t.Fatalf("tests = %d, want 3 refreshed + 3 retained", len(tests))
	}
	status := mgr.DiscoveryStatus()
	if status.Outcome != "partial" || status.ProviderFailures != 1 {
		t.Fatalf("status = %+v", status)
	}
	if len(status.Issues) != 1 || status.Issues[0].Code != IssueBuildFailed || status.Issues[0].Retained != 3 {
		t.Fatalf("issues = %+v", status.Issues)
	}
}

// Twenty-five providers failing for one reason are one cause, not 25 paragraphs.
func TestIdenticalFailuresAreSummarisedAsOneCause(t *testing.T) {
	var providers []domain.Provider
	for i := 1; i <= 25; i++ {
		p := config.DotNetProvider()
		p.ID = fmt.Sprintf("dotnet-project-%02d", i)
		p.Name = fmt.Sprintf(".NET: project-%02d", i)
		providers = append(providers, p)
	}
	proc := &scriptedRunner{result: func(int, domain.CommandSpec) (runner.Result, error) {
		return runner.Result{}, fmt.Errorf("cannot run \"dotnet\": %w", &toolchain.SDKMissingError{RuntimeOnly: []string{`C:\Program Files\dotnet`}})
	}}
	mgr := newManagerFor(t, proc, providers...)
	_, err := mgr.Discover(context.Background())
	if err == nil {
		t.Fatal("expected a discovery error")
	}
	if len(err.Error()) > 220 || strings.Contains(err.Error(), "0x8000809b") || strings.Count(err.Error(), "dotnet-project") > 0 {
		t.Fatalf("summary is not short and grouped (%d chars): %q", len(err.Error()), err.Error())
	}
	if !strings.Contains(err.Error(), "25 of 25 providers") || !strings.Contains(err.Error(), ".NET SDK not found (25)") {
		t.Fatalf("summary does not name the one cause: %q", err.Error())
	}
	status := mgr.DiscoveryStatus()
	if len(status.Issues) != 25 || status.Outcome != "failed" {
		t.Fatalf("issues=%d outcome=%s", len(status.Issues), status.Outcome)
	}
	for _, issue := range status.Issues {
		if issue.Code != IssueDotNetSDKMissing || issue.Hint == "" || !strings.Contains(issue.Hint, "runtime") {
			t.Fatalf("issue is not actionable: %+v", issue)
		}
	}
}

func TestCancellationRetainsEverythingAndRecordsNoFailures(t *testing.T) {
	var providers []domain.Provider
	for _, id := range []string{"a", "b", "c"} {
		p := config.GoTestProvider()
		p.ID, p.Name = id, id
		providers = append(providers, p)
	}
	listing := func(pkg string) string {
		return strings.Join([]string{goEvent("start", pkg, ""), goEvent("output", pkg, "TestOne\nTestTwo\n"), goEvent("pass", pkg, "")}, "\n")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancelling := false
	proc := &scriptedRunner{result: func(call int, command domain.CommandSpec) (runner.Result, error) {
		if cancelling && call > 3 {
			cancel()
			return runner.Result{}, context.Canceled
		}
		return finished(listing("p/"+strings.ReplaceAll(command.WorkingDir, `\`, "/")+fmt.Sprint(call)), "", 0), nil
	}}
	mgr := newManagerFor(t, proc, providers...)
	if _, err := mgr.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	before, _ := mgr.Snapshot(domain.Filter{})
	cancelling = true
	tests, _ := mgr.Discover(ctx)
	if len(tests) != before.TestCount {
		t.Fatalf("cancelling lost tests: %d -> %d", before.TestCount, len(tests))
	}
	status := mgr.DiscoveryStatus()
	if status.Outcome != "cancelled" || len(status.Issues) != 0 {
		t.Fatalf("a cancel is not a provider failure: %+v", status)
	}
}

// An empty .NET project has nothing to identify, so the second adapter pass
// (a full extra invocation) must not run. ParaGit has 25 such projects.
func TestEmptyDotNetProjectSkipsTheAdapterIdentityPass(t *testing.T) {
	proc := &scriptedRunner{result: func(int, domain.CommandSpec) (runner.Result, error) {
		return finished("Determining projects to restore...\n", "", 0), nil
	}}
	mgr := newManagerFor(t, proc, config.DotNetProvider())
	tests, err := mgr.Discover(context.Background())
	if err != nil || len(tests) != 0 {
		t.Fatalf("tests=%d err=%v", len(tests), err)
	}
	if calls := proc.calls.Load(); calls != 1 {
		t.Fatalf("an empty project took %d invocations, want 1", calls)
	}
	if outcome := mgr.DiscoveryStatus().Outcome; outcome != "empty" {
		t.Fatalf("outcome = %s", outcome)
	}
}

func TestDiscoveryFailureClassification(t *testing.T) {
	dotnet := config.DotNetProvider()
	dotnet.Discover.Command.Exe = "dotnet"
	node := config.JestProvider()
	node.Discover.Command.Exe = "npx"
	for _, tc := range []struct {
		name     string
		provider domain.Provider
		result   runner.Result
		runErr   error
		parseErr error
		code     string
		summary  string
	}{
		{"sdk missing via host output", dotnet, runner.Result{ExitCode: -2147450725, Stdout: "No .NET SDKs were found.\n"}, errors.New("exit status 0x8000809b"), nil, IssueDotNetSDKMissing, ".NET SDK not found"},
		{"sdk missing via resolver", dotnet, runner.Result{}, &toolchain.SDKMissingError{}, nil, IssueDotNetSDKMissing, ".NET SDK not found"},
		{"tool missing", node, runner.Result{}, fmt.Errorf("start: %w", exec.ErrNotFound), nil, IssueToolMissing, "`npx` was not found"},
		{"timeout", node, runner.Result{TimedOut: true, ExitCode: -1}, errors.New("signal: killed"), nil, IssueTimedOut, "Timed out after"},
		{"dependencies", node, runner.Result{ExitCode: 1, Stderr: "Error: Cannot find module 'jest'\n"}, errors.New("exit status 1"), nil, IssueDependenciesMissing, "Dependencies are not installed"},
		{"build failure", dotnet, runner.Result{ExitCode: 1, Stdout: "Program.cs(3,1): error CS1002: ; expected\nBuild FAILED.\n"}, errors.New("exit status 1"), nil, IssueBuildFailed, "Project did not build"},
		{"unreadable output", node, runner.Result{Stdout: "<html>"}, nil, errors.New("invalid character '<'"), IssueUnreadableOutput, "Test list could not be read"},
		{"plain non-zero exit", node, runner.Result{ExitCode: 3, Stderr: "boom\n"}, errors.New("exit status 3"), nil, IssueExitedNonZero, "Exited with code 3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issue := classifyDiscoveryFailure(tc.provider, tc.result, tc.runErr, tc.parseErr)
			if issue.Code != tc.code || !strings.Contains(issue.Summary, tc.summary) {
				t.Fatalf("issue = %+v", issue)
			}
			if issue.Severity != domain.IssueError || issue.Hint == "" {
				t.Fatalf("every failure needs severity and an action: %+v", issue)
			}
			if len(issue.Summary) > maxIssueSummary+8 || len(issue.Detail) > maxIssueDetail+8 {
				t.Fatalf("issue text is not bounded: %d / %d", len(issue.Summary), len(issue.Detail))
			}
		})
	}
}

func TestIssueDetailIsBoundedCleanAndEndsWithTheCause(t *testing.T) {
	var out strings.Builder
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&out, "\x1b[31mnoise line %d\x1b[0m\n", i)
	}
	out.WriteString(`{"Action":"output","Output":"json noise"}` + "\n")
	out.WriteString("the real cause is here\n")
	issue := classifyDiscoveryFailure(config.JestProvider(), runner.Result{ExitCode: 1, Stderr: out.String()}, errors.New("exit status 1"), nil)
	if strings.Contains(issue.Detail, "\x1b") || strings.Contains(issue.Detail, `{"Action"`) {
		t.Fatalf("detail kept escape codes or JSON events: %q", issue.Detail)
	}
	if !strings.HasSuffix(issue.Detail, "the real cause is here") && !strings.Contains(issue.Detail, "the real cause is here") {
		t.Fatalf("the end of the output, where causes sit, was dropped: %q", issue.Detail)
	}
	if len(issue.Detail) > maxIssueDetail+8 {
		t.Fatalf("detail is %d bytes", len(issue.Detail))
	}
}

func TestSummaryNamesTheProviderWhenThereIsOneIssue(t *testing.T) {
	got := summariseIssues([]domain.DiscoveryIssue{{ProviderID: "go-test", ProviderName: "Go test", Summary: "Exited with code 1"}}, 4)
	if got != "go-test: Exited with code 1" {
		t.Fatalf("summary = %q", got)
	}
	if summariseIssues(nil, 3) != "" {
		t.Fatal("no issues must produce no summary")
	}
}

func TestLastDiscoveryOutcomeSurvivesARestart(t *testing.T) {
	stdout := strings.Join([]string{
		goEvent("start", "p/gated", ""), goEvent("output", "p/gated", "TestA\nTestB\n"),
		goEvent("output", "p/gated", "gate failed\n"), goEvent("fail", "p/gated", ""),
	}, "\n")
	proc := &scriptedRunner{result: func(int, domain.CommandSpec) (runner.Result, error) {
		return finished(stdout, "", 1), errors.New("exit status 1")
	}}
	project := t.TempDir()
	cfg := domain.ProjectConfig{Version: 1, Name: "fixture", Workspace: ".testdesk", Providers: []domain.Provider{config.GoTestProvider()}}
	first, err := New(project, cfg, proc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}

	reopened, err := New(project, cfg, proc)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := reopened.Snapshot(domain.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.TestCount != 2 || len(snapshot.DiscoveryIssues) != 1 || snapshot.DiscoveryIssues[0].Code != IssueListedWithFailure {
		t.Fatalf("a reopened project lost the explanation: tests=%d issues=%+v", snapshot.TestCount, snapshot.DiscoveryIssues)
	}
	if snapshot.DiscoveryState != "completed" || snapshot.DiscoveryError == "" {
		t.Fatalf("state=%q warning=%q", snapshot.DiscoveryState, snapshot.DiscoveryError)
	}
}

func TestCancelledDiscoveryDoesNotOverwriteTheSavedOutcome(t *testing.T) {
	failing := &scriptedRunner{result: func(int, domain.CommandSpec) (runner.Result, error) {
		return runner.Result{}, fmt.Errorf("cannot run: %w", &toolchain.SDKMissingError{})
	}}
	project := t.TempDir()
	cfg := domain.ProjectConfig{Version: 1, Name: "fixture", Workspace: ".testdesk", Providers: []domain.Provider{config.DotNetProvider()}}
	first, err := New(project, cfg, failing)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = first.Discover(context.Background())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = first.Discover(ctx)

	reopened, err := New(project, cfg, failing)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _ := reopened.Snapshot(domain.Filter{})
	if len(snapshot.DiscoveryIssues) != 1 || snapshot.DiscoveryIssues[0].Code != IssueDotNetSDKMissing {
		t.Fatalf("cancelling replaced the earlier outcome: %+v", snapshot.DiscoveryIssues)
	}
}

func TestACorruptSavedOutcomeIsIgnoredNotFatal(t *testing.T) {
	project := t.TempDir()
	cfg := domain.ProjectConfig{Version: 1, Name: "fixture", Workspace: ".testdesk", Providers: []domain.Provider{config.GoTestProvider()}}
	first, err := New(project, cfg, &scriptedRunner{result: func(int, domain.CommandSpec) (runner.Result, error) { return finished("", "", 0), nil }})
	if err != nil {
		t.Fatal(err)
	}
	if err := first.store.SaveDiscovery([]byte("{not json")); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(project, cfg, nil)
	if err != nil {
		t.Fatalf("a damaged discovery.json must not stop the project opening: %v", err)
	}
	if snapshot, _ := reopened.Snapshot(domain.Filter{}); len(snapshot.DiscoveryIssues) != 0 {
		t.Fatalf("garbage produced issues: %+v", snapshot.DiscoveryIssues)
	}
}
