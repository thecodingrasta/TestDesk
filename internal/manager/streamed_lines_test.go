package manager_test

import (
	"context"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/runner"
)

type everyLineStyleRunner struct{}

func (everyLineStyleRunner) Run(_ context.Context, _ domain.CommandSpec, onEvent func(runner.Event)) (runner.Result, error) {
	for _, line := range []string{
		"", "=== RUN   TestA", "--- PASS: TestA (0.00s)", "--- FAIL: TestB (0.00s)", "--- SKIP: TestC (0.00s)",
		`{"Action":"run","Package":"p","Test":"TestD"}`,
		`{"Action":"pass","Package":"p","Test":"TestD"}`, `{"Action":"fail","Package":"p","Test":"TestE"}`, `{"Action":"skip","Package":"p","Test":"TestF"}`,
		`{"Action":"output","Package":"p"}`, "{not json}", "PASSED G", "FAILED H", "--- PASS:",
	} {
		onEvent(runner.Event{Type: runner.EventStdout, Line: line})
	}
	return runner.Result{}, nil
}

// Live counts follow whatever the tool prints while it runs, in every format
// the built-in runners produce, without double counting a test that repeats.
func TestLiveCountsFollowEveryStreamedLineFormat(t *testing.T) {
	provider := domain.Provider{ID: "fixture", Name: "Fixture", Kind: domain.ProviderCustom, Enabled: true, Run: domain.RunSpec{All: domain.CommandSpec{Exe: "fixture"}}}
	m, err := manager.New(t.TempDir(), domain.ProjectConfig{Version: 1, Name: "lines", Providers: []domain.Provider{provider}}, everyLineStyleRunner{})
	if err != nil {
		t.Fatal(err)
	}
	run, err := m.Run(context.Background(), manager.RunRequest{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.WaitForIdle(ctx); err != nil {
		t.Fatal(err)
	}
	diag, err := m.Diagnostics(run.ID, 1<<16)
	if err != nil || diag.Run == nil {
		t.Fatalf("diagnostics: %v", err)
	}
	// Passed: TestA, TestD, G. Failed: TestB, TestE, H. Skipped: TestC, TestF.
	if diag.Run.Passed != 3 || diag.Run.Failed != 3 || diag.Run.Skipped != 2 {
		t.Fatalf("streamed counts: passed=%d failed=%d skipped=%d (%+v)", diag.Run.Passed, diag.Run.Failed, diag.Run.Skipped, diag.Run)
	}
}
