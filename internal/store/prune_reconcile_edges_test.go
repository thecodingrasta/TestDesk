package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

// finishedRun leaves an old, completed run whose owner has exited.
func finishedRun(t *testing.T, s *Store, id string, status domain.Status) {
	t.Helper()
	lease, err := s.BeginRun(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRun(domain.Run{ID: id, Status: status, CreatedAt: time.Now().AddDate(0, 0, -90)}); err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPruneDatesRunsByTheirNameThenByModificationTime(t *testing.T) {
	s := New(t.TempDir(), ".testdesk")
	if n, err := s.Prune(7); err != nil || n != 0 {
		t.Fatalf("a store with no runs folder has nothing to prune: %d %v", n, err)
	}
	if err := s.Ensure(); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Prune(0); err != nil || n != 0 {
		t.Fatalf("retention of zero keeps everything: %d %v", n, err)
	}

	// Three naming styles, all old: full timestamp, date prefix, and an arbitrary
	// name that is dated by its folder's modification time.
	stamped := "20200101T010000.000000000"
	datePrefixed := "20200102-manual"
	arbitrary := "imported-run"
	recent := time.Now().UTC().Format("20060102T150405.000000000")
	for _, id := range []string{stamped, datePrefixed, arbitrary, recent} {
		finishedRun(t, s, id, domain.StatusPassed)
	}
	old := time.Now().AddDate(0, 0, -90)
	if err := os.Chtimes(s.RunDir(arbitrary), old, old); err != nil {
		t.Fatal(err)
	}
	// A stray file in the runs folder is not a run.
	if err := os.WriteFile(filepath.Join(s.RunsDir(), "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{stamped, datePrefixed, recent} {
		if err := s.AppendHistory(domain.Run{ID: id, Status: domain.StatusPassed}); err != nil {
			t.Fatal(err)
		}
	}

	n, err := s.Prune(30)
	if err != nil || n != 3 {
		t.Fatalf("pruned %d runs (%v), want the three old ones", n, err)
	}
	for _, id := range []string{stamped, datePrefixed, arbitrary} {
		if _, statErr := os.Stat(s.RunDir(id)); !os.IsNotExist(statErr) {
			t.Errorf("%s should have been removed", id)
		}
	}
	if _, statErr := os.Stat(s.RunDir(recent)); statErr != nil {
		t.Errorf("a recent run must stay: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(s.RunsDir(), "notes.txt")); statErr != nil {
		t.Errorf("files that are not runs are never touched: %v", statErr)
	}
	history, err := s.RecentRuns(10)
	if err != nil || len(history) != 1 || history[0].ID != recent {
		t.Fatalf("history must forget exactly the pruned runs: %+v %v", history, err)
	}
}

func TestReconcileMarksOnlyInterruptedRunsUnknown(t *testing.T) {
	s := New(t.TempDir(), ".testdesk")
	if err := s.ReconcileOrphanRuns(); err != nil {
		t.Fatalf("no runs folder yet: %v", err)
	}
	if err := s.Ensure(); err != nil {
		t.Fatal(err)
	}

	interrupted := "20300101T010000.000000000"
	lease, err := s.BeginRun(interrupted)
	if err != nil {
		t.Fatal(err)
	}
	items := []domain.RunItem{{Status: domain.StatusPassed}, {Status: domain.StatusRunning}, {Status: domain.StatusQueued}, {Status: domain.StatusFailed}}
	if err = s.SaveRun(domain.Run{ID: interrupted, Status: domain.StatusRunning, Items: items}); err != nil {
		t.Fatal(err)
	}
	if err = lease.Close(); err != nil {
		t.Fatal(err)
	}
	finishedRun(t, s, "20300102T010000.000000000", domain.StatusPassed)
	held, err := s.BeginRun("20300103T010000.000000000") // an owner that is still alive, no diagnostics yet
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	// A run directory with no lease is a legacy run and is left alone, as is a plain file.
	if err = os.Mkdir(filepath.Join(s.RunsDir(), "legacy"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(s.RunsDir(), "file.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err = s.ReconcileOrphanRuns(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.DiagnosticsPath(interrupted))
	if err != nil || !strings.Contains(string(data), `"status": "unknown"`) {
		t.Fatalf("an interrupted run must become unknown, not guessed: %s %v", data, err)
	}
	if strings.Count(string(data), "execution owner disconnected") != 2 {
		t.Fatalf("only the unfinished items are marked: %s", data)
	}
	if finished, _ := os.ReadFile(s.DiagnosticsPath("20300102T010000.000000000")); !strings.Contains(string(finished), `"status": "passed"`) {
		t.Fatalf("a finished run is not rewritten: %s", finished)
	}
	history, err := s.RecentRuns(10)
	if err != nil || len(history) != 1 || history[0].Status != domain.StatusUnknown {
		t.Fatalf("the reconciled run is recorded once in history: %+v %v", history, err)
	}

	// Unreadable diagnostics on an orphaned run are an error the caller can see.
	broken := "20300104T010000.000000000"
	finishedRun(t, s, broken, domain.StatusRunning)
	if err = os.WriteFile(s.DiagnosticsPath(broken), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = s.ReconcileOrphanRuns(); err == nil || !strings.Contains(err.Error(), broken) {
		t.Fatalf("corrupt diagnostics: %v", err)
	}
}
