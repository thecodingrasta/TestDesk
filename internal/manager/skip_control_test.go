package manager_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/runner"
)

// skipRunner lists two tests, then holds the first until it is cancelled so a
// skip request has a running test to act on.
type skipRunner struct{ started chan string }

func (r skipRunner) Run(ctx context.Context, cmd domain.CommandSpec, onEvent func(runner.Event)) (runner.Result, error) {
	if cmd.Exe == "list" {
		onEvent(runner.Event{Type: runner.EventStdout, Line: "Alpha"})
		onEvent(runner.Event{Type: runner.EventStdout, Line: "Beta"})
		return runner.Result{Stdout: "Alpha\nBeta\n"}, nil
	}
	selector := strings.Join(cmd.Args, " ")
	r.started <- selector
	if selector == "Alpha" {
		<-ctx.Done()
		return runner.Result{ExitCode: -1}, ctx.Err()
	}
	return runner.Result{}, nil
}

// Skipping ends only the running test. The user's choice is recorded on that
// test, the run carries on with the next one, and nothing is reported as failed.
func TestSkipEndsOnlyTheRunningTestAndTheRunContinues(t *testing.T) {
	provider := domain.Provider{
		ID: "fixture", Name: "Fixture", Kind: domain.ProviderCustom, Root: ".", Enabled: true,
		Discover: domain.DiscoverSpec{Command: domain.CommandSpec{Exe: "list"}, Parser: "lines"},
		Run: domain.RunSpec{
			All:  domain.CommandSpec{Exe: "all"},
			Test: domain.CommandSpec{Exe: "one", Args: []string{"{{test.selector}}"}},
		},
		Results: domain.ResultSpec{Format: "none"},
	}
	started := make(chan string, 4)
	mgr, err := manager.New(t.TempDir(), domain.ProjectConfig{Version: 1, Name: "skip", Providers: []domain.Provider{provider}}, skipRunner{started: started})
	if err != nil {
		t.Fatal(err)
	}
	tests, err := mgr.Discover(context.Background())
	if err != nil || len(tests) != 2 {
		t.Fatalf("discovery: %d tests, %v", len(tests), err)
	}
	ids := map[string]string{}
	for _, test := range tests {
		ids[test.Name] = test.ID
	}
	run, err := mgr.Run(context.Background(), manager.RunRequest{TestIDs: []string{ids["Alpha"], ids["Beta"]}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case first := <-started:
		if first != "Alpha" {
			t.Fatalf("the first selected test starts first, got %q", first)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the run never started")
	}
	if err = mgr.Control(manager.ControlSkip); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err = mgr.WaitForIdle(ctx); err != nil {
		t.Fatal(err)
	}

	snapshot, err := mgr.Snapshot(domain.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]domain.TestCase{}
	for _, test := range snapshot.Tests {
		status[test.Name] = test
	}
	if status["Alpha"].LastStatus != domain.StatusSkipped || status["Alpha"].LastFailure != "skipped by user" {
		t.Fatalf("the skipped test: %+v", status["Alpha"])
	}
	if status["Beta"].LastStatus != domain.StatusPassed {
		t.Fatalf("the run must continue with the next test: %+v", status["Beta"])
	}
	diag, err := mgr.Diagnostics(run.ID, 4096)
	if err != nil || diag.Run == nil || diag.Run.Skipped != 1 || diag.Run.Passed != 1 || diag.Run.Failed != 0 {
		t.Fatalf("run totals: %+v %v", diag.Run, err)
	}

	// With nothing running there is nothing to skip.
	if err = mgr.Control(manager.ControlSkip); err == nil {
		t.Fatal("skip with no running test must say so")
	}
}
