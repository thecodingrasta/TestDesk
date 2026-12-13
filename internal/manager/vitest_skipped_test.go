package manager

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/discovery"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/runner"
)

func listedVitest(t *testing.T, provider domain.Provider, name, file, project string) domain.TestCase {
	t.Helper()
	test, err := discovery.NewVitestCase(provider, name, file, project, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	return test
}

func TestSkippedAndTodoTestsAreAddedAndListedTestsAreKeptUntouched(t *testing.T) {
	provider := config.VitestProvider()
	listed := []domain.TestCase{
		listedVitest(t, provider, "math > adds", "C:/work/tests/math.test.js", ""),
		listedVitest(t, provider, "math > subtracts", "C:/work/tests/math.test.js", ""),
	}
	listed[0].LastStatus = domain.StatusPassed
	collected := []vitestCollected{
		{Name: "math > adds", File: "C:/work/tests/math.test.js", Mode: "run"},
		{Name: "math > subtracts", File: "C:/work/tests/math.test.js", Mode: "run"},
		{Name: "math > is skipped on purpose", File: "C:/work/tests/math.test.js", Mode: "skip", Line: 12},
		{Name: "math > later", File: "C:/work/tests/math.test.js", Mode: "todo"},
	}
	merged, issue := mergeVitestSkipped(provider, listed, collected)
	if issue != nil {
		t.Fatalf("unexpected issue: %+v", issue)
	}
	if len(merged) != 4 {
		t.Fatalf("want 4 tests, got %d: %+v", len(merged), merged)
	}
	byName := map[string]domain.TestCase{}
	for _, test := range merged {
		byName[test.FullName] = test
	}
	if byName["math > adds"].LastStatus != domain.StatusPassed {
		t.Fatal("a listed test was replaced")
	}
	skipped := byName["math > is skipped on purpose"]
	if skipped.Selector != skipped.FullName || skipped.File == "" || skipped.Line != 12 || skipped.ProviderID != provider.ID || !strings.Contains(strings.Join(skipped.Tags, ","), "skip") {
		t.Fatalf("incomplete skipped test identity: %+v", skipped)
	}
	if byName["math > later"].ID == skipped.ID {
		t.Fatal("two added tests share an identity")
	}
}

func TestOnlyUnlistedSkipAndTodoTestsAreAddedAndNothingIsEverGuessed(t *testing.T) {
	provider := config.VitestProvider()
	listed := []domain.TestCase{listedVitest(t, provider, "s > t", "C:/w/a.test.js", "alpha")}
	once, _ := mergeVitestSkipped(provider, nil, []vitestCollected{{Name: "a > skipped", File: "C:/w/a.test.js", Mode: "skip"}})
	for name, tc := range map[string]struct {
		listed    []domain.TestCase
		collected []vitestCollected
		want      int
		warning   bool
	}{
		"a copy in another project or file is a different test": {listed, []vitestCollected{
			{Name: "s > t", File: "C:/w/a.test.js", ProjectName: "alpha", Mode: "run"},
			{Name: "s > t", File: "C:/w/a.test.js", ProjectName: "beta", Mode: "skip"},
			{Name: "s > t", File: "C:/w/b.test.js", ProjectName: "alpha", Mode: "skip"}}, 3, false},
		"merging the same report twice adds nothing": {once, []vitestCollected{{Name: "a > skipped", File: "C:/w/a.test.js", Mode: "skip"}}, 1, false},
		"names that cannot be told apart are reported, not guessed": {nil, []vitestCollected{
			{Name: "dup", File: "C:/w/a.test.js", Mode: "skip"}, {Name: "dup", File: "C:/w/a.test.js", Mode: "skip"}, {Name: "unique", File: "C:/w/a.test.js", Mode: "todo"}}, 2, true},
		"an ordinary test missing from the list is a mismatch, not a skip": {nil, []vitestCollected{{Name: "ordinary", File: "C:/w/a.test.js", Mode: "run"}}, 0, true},
	} {
		merged, issue := mergeVitestSkipped(provider, tc.listed, tc.collected)
		if len(merged) != tc.want || (issue != nil) != tc.warning || (issue != nil && (issue.Severity != domain.IssueWarning || issue.Code != IssueSkippedTestsUnlisted)) {
			t.Errorf("%s: %d tests (want %d), issue %+v", name, len(merged), tc.want, issue)
		}
	}
}

type fakeVitestRunner struct {
	collected []vitestCollected
	result    runner.Result
	err       error
	commands  []domain.CommandSpec
}

func (f *fakeVitestRunner) Run(_ context.Context, command domain.CommandSpec, _ func(runner.Event)) (runner.Result, error) {
	f.commands = append(f.commands, command)
	if f.err != nil || f.result.ExitCode != 0 {
		return f.result, f.err
	}
	data, _ := json.Marshal(f.collected)
	_ = os.WriteFile(command.Args[len(command.Args)-1], data, 0o644)
	return f.result, nil
}

func newVitestManager(t *testing.T, proc runner.Runner) *Manager {
	t.Helper()
	cfg := domain.ProjectConfig{Version: 1, Name: "fixture", Providers: []domain.Provider{config.VitestProvider()}}
	m, err := New(t.TempDir(), cfg, proc)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSupplementRunsTheCollectorInNodeWithoutRunningAnyTest(t *testing.T) {
	provider := config.VitestProvider()
	fake := &fakeVitestRunner{collected: []vitestCollected{{Name: "s > skipped", File: "C:/w/a.test.js", Mode: "skip"}}}
	m := newVitestManager(t, fake)
	base := domain.CommandSpec{Exe: "npx", Args: []string{"vitest", "list", "--json"}, WorkingDir: t.TempDir(), TimeoutSeconds: 120}
	merged, issue := m.supplementVitestSkipped(context.Background(), provider, base, nil)
	if issue != nil || len(merged) != 1 {
		t.Fatalf("merged=%d issue=%+v", len(merged), issue)
	}
	command := fake.commands[0]
	if command.Exe != "node" || command.WorkingDir != base.WorkingDir || command.TimeoutSeconds < 300 {
		t.Fatalf("unexpected collector command: %+v", command)
	}
	for _, arg := range command.Args {
		if arg == "run" || arg == "vitest" {
			t.Fatalf("the collector must not invoke a test run: %v", command.Args)
		}
	}
}

func TestACollectorFailureKeepsTheListedTestsAndWarns(t *testing.T) {
	provider := config.VitestProvider()
	listed := []domain.TestCase{listedVitest(t, provider, "a > b", "C:/w/a.test.js", "")}
	fake := &fakeVitestRunner{result: runner.Result{ExitCode: 1, Stderr: "Error: Vitest collection reported an error in C:/w/a.test.js"}}
	m := newVitestManager(t, fake)
	merged, issue := m.supplementVitestSkipped(context.Background(), provider, domain.CommandSpec{Exe: "npx", TimeoutSeconds: 120}, listed)
	if len(merged) != 1 || issue == nil || issue.Severity != domain.IssueWarning || !strings.Contains(issue.Detail, "collection reported") {
		t.Fatalf("merged=%d issue=%+v", len(merged), issue)
	}
}

func TestAnOlderVitestIsNotReportedAsAProblemOnEveryRefresh(t *testing.T) {
	provider := config.VitestProvider()
	fake := &fakeVitestRunner{result: runner.Result{ExitCode: 1, Stderr: "Error: Skipped-test listing currently requires Vitest 4; found 3.2.4"}}
	m := newVitestManager(t, fake)
	merged, issue := m.supplementVitestSkipped(context.Background(), provider, domain.CommandSpec{Exe: "npx", TimeoutSeconds: 120}, nil)
	if issue != nil || len(merged) != 0 {
		t.Fatalf("merged=%d issue=%+v", len(merged), issue)
	}
}

func TestOnlyTheGeneratedVitestDiscoveryIsSupplemented(t *testing.T) {
	if !isBuiltInVitestDiscovery(config.VitestProvider()) {
		t.Fatal("the generated provider must be supplemented")
	}
	custom := config.VitestProvider()
	custom.Discover.Command.Args = []string{"vitest", "list", "--json", "--project=unit"}
	if isBuiltInVitestDiscovery(custom) {
		t.Fatal("a customised discovery command is the author's to control")
	}
	other := config.JestProvider()
	if isBuiltInVitestDiscovery(other) {
		t.Fatal("only Vitest providers are supplemented")
	}
}
