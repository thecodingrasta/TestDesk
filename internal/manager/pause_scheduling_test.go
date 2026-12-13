package manager

import (
	"context"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/runner"
)

type gatedPauseRunner struct {
	started chan struct{}
	release chan struct{}
}

func newGatedPauseRunner() *gatedPauseRunner {
	return &gatedPauseRunner{started: make(chan struct{}, 8), release: make(chan struct{}, 8)}
}

func (r *gatedPauseRunner) Run(ctx context.Context, _ domain.CommandSpec, _ func(runner.Event)) (runner.Result, error) {
	r.started <- struct{}{}
	select {
	case <-r.release:
		return runner.Result{}, nil
	case <-ctx.Done():
		return runner.Result{}, ctx.Err()
	}
}

func pauseTestManager(t *testing.T, proc runner.Runner) *Manager {
	t.Helper()
	provider := domain.Provider{
		ID: "fixture", Name: "Fixture", Kind: domain.ProviderCustom, Enabled: true,
		Discover: domain.DiscoverSpec{Command: domain.CommandSpec{Exe: "fixture"}, Parser: "lines"},
		Run:      domain.RunSpec{All: domain.CommandSpec{Exe: "fixture"}, Test: domain.CommandSpec{Exe: "fixture"}},
	}
	mgr, err := New(t.TempDir(), domain.ProjectConfig{Version: 1, Name: "fixture", Providers: []domain.Provider{provider}}, proc)
	if err != nil {
		t.Fatal(err)
	}
	mgr.mu.Lock()
	tests := make([]domain.TestCase, 0, 3)
	for _, id := range []string{"one", "two", "three"} {
		test := domain.TestCase{ID: id, ProviderID: "fixture", ProviderName: "Fixture", ProviderKind: domain.ProviderCustom, Name: id, FullName: id, Selector: id}
		mgr.tests[id] = test
		tests = append(tests, test)
	}
	if err := mgr.store.SaveCatalog(tests); err != nil {
		mgr.mu.Unlock()
		t.Fatal(err)
	}
	mgr.catalogLoadedAt, _ = mgr.store.CatalogModTime()
	mgr.mu.Unlock()
	return mgr
}

func startPauseTestRun(t *testing.T, mgr *Manager) {
	t.Helper()
	if _, err := mgr.Run(context.Background(), RunRequest{TestIDs: []string{"one", "two", "three"}}); err != nil {
		t.Fatal(err)
	}
}

func waitStarted(t *testing.T, started <-chan struct{}) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for an item to start")
	}
}

func requireNoStart(t *testing.T, started <-chan struct{}, message string) {
	t.Helper()
	select {
	case <-started:
		t.Fatal(message)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestPauseIsTheDispatchBoundaryAndResumeContinues(t *testing.T) {
	proc := newGatedPauseRunner()
	mgr := pauseTestManager(t, proc)
	startPauseTestRun(t, mgr)
	waitStarted(t, proc.started)

	if err := mgr.Control(ControlPause); err != nil {
		t.Fatal(err)
	}
	proc.release <- struct{}{}
	requireNoStart(t, proc.started, "an item was dispatched after the pause acknowledgement")

	// Repeated pause and resume calls are idempotent.
	if err := mgr.Control(ControlPause); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Control(ControlResume); err != nil {
		t.Fatal(err)
	}
	waitStarted(t, proc.started)

	if err := mgr.Control(ControlPause); err != nil {
		t.Fatal(err)
	}
	proc.release <- struct{}{}
	requireNoStart(t, proc.started, "a third item was dispatched after the second pause")
	if err := mgr.Control(ControlResume); err != nil {
		t.Fatal(err)
	}
	waitStarted(t, proc.started)
	proc.release <- struct{}{}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := mgr.WaitForIdle(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestPausedRunCanBeStoppedWithoutDispatch(t *testing.T) {
	proc := newGatedPauseRunner()
	mgr := pauseTestManager(t, proc)
	startPauseTestRun(t, mgr)
	waitStarted(t, proc.started)
	if err := mgr.Control(ControlPause); err != nil {
		t.Fatal(err)
	}
	proc.release <- struct{}{}
	requireNoStart(t, proc.started, "an item started before the paused run was stopped")

	if err := mgr.Control(ControlStop); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := mgr.WaitForIdle(ctx); err != nil {
		t.Fatal(err)
	}
	requireNoStart(t, proc.started, "stop resumed a paused queue")
	snapshot, err := mgr.Snapshot(domain.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Paused {
		t.Fatal("a drained queue must not remain paused")
	}
}

func TestWaitForDispatchUsesPauseNotifications(t *testing.T) {
	mgr := pauseTestManager(t, newGatedPauseRunner())
	mgr.mu.Lock()
	mgr.paused = true
	mgr.mu.Unlock()

	returned := make(chan struct{})
	go func() {
		ok := mgr.waitForDispatch(context.Background())
		if !ok {
			t.Error("waitForDispatch cancelled without a stop request")
		}
		mgr.mu.Unlock()
		close(returned)
	}()
	select {
	case <-returned:
		t.Fatal("paused dispatch returned before resume")
	case <-time.After(100 * time.Millisecond):
	}
	if err := mgr.Control(ControlResume); err != nil {
		t.Fatal(err)
	}
	select {
	case <-returned:
	case <-time.After(3 * time.Second):
		t.Fatal("resume did not wake the dispatcher")
	}
}

func TestPauseFromOneProjectDoesNotPauseAnother(t *testing.T) {
	first := pauseTestManager(t, newGatedPauseRunner())
	second := pauseTestManager(t, newGatedPauseRunner())
	firstProc := first.runner.(*gatedPauseRunner)
	secondProc := second.runner.(*gatedPauseRunner)
	startPauseTestRun(t, first)
	waitStarted(t, firstProc.started)
	startPauseTestRun(t, second)
	waitStarted(t, secondProc.started)

	if err := first.Control(ControlPause); err != nil {
		t.Fatal(err)
	}
	if firstSnapshot, _ := first.Snapshot(domain.Filter{}); !firstSnapshot.Paused {
		t.Fatal("first project did not record its pause")
	}
	if secondSnapshot, _ := second.Snapshot(domain.Filter{}); secondSnapshot.Paused {
		t.Fatal("pause leaked into an independent project")
	}
	firstProc.release <- struct{}{}
	requireNoStart(t, firstProc.started, "paused project dispatched another item")
	secondProc.release <- struct{}{}
	waitStarted(t, secondProc.started)
	_ = first.Control(ControlStop)
	_ = second.Control(ControlStop)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := first.WaitForIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if err := second.WaitForIdle(ctx); err != nil {
		t.Fatal(err)
	}
}
