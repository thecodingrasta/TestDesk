package manager_test

import (
	"context"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
)

// The window polls Overview every second and holds the test list itself. These
// check that the poll never carries the list, that results reach the window
// through TestStatuses, and that a second manager on the same project (another
// agent's TestDesk) sees results recorded by the first.
func TestOverviewCarriesNoTestsAndStatusesFollowRuns(t *testing.T) {
	project := copySampleProject(t)
	mgr, err := manager.NewFromProject(project)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if _, err := mgr.Discover(ctx); err != nil {
		t.Fatal(err)
	}

	before, err := mgr.Overview()
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Tests) != 0 || before.TestCount != 8 {
		t.Fatalf("the overview must count tests without carrying them: %d tests, count %d", len(before.Tests), before.TestCount)
	}
	if _, statuses := mgr.TestStatuses(); len(statuses) != 0 {
		t.Fatalf("nothing has run, yet %d results are recorded", len(statuses))
	}

	other, err := manager.NewFromProject(project)
	if err != nil {
		t.Fatal(err)
	}
	otherBefore, err := other.Overview()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := mgr.Run(ctx, manager.RunRequest{Filter: domain.Filter{Query: "ValidOrder"}}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.WaitForIdle(ctx); err != nil {
		t.Fatal(err)
	}

	after, err := mgr.Overview()
	if err != nil {
		t.Fatal(err)
	}
	if after.CatalogRevision == before.CatalogRevision {
		t.Fatalf("a recorded result must move the catalogue revision (still %d)", after.CatalogRevision)
	}
	// Revisions are counted per manager, so each is compared with its own earlier reading.
	revision, statuses := mgr.TestStatuses()
	if revision != after.CatalogRevision || len(statuses) != 1 {
		t.Fatalf("revision %d (overview says %d), %d results", revision, after.CatalogRevision, len(statuses))
	}
	if statuses[0].LastStatus != domain.StatusPassed || statuses[0].LastRunID == "" || statuses[0].ID == "" {
		t.Fatalf("the recorded result is incomplete: %+v", statuses[0])
	}
	if again, _ := mgr.Overview(); again.CatalogRevision != after.CatalogRevision {
		t.Fatal("polling must not move the revision when nothing changed")
	}

	otherRevision, otherStatuses := other.TestStatuses()
	if len(otherStatuses) != 1 || otherStatuses[0].ID != statuses[0].ID || otherRevision == otherBefore.CatalogRevision {
		t.Fatalf("a second manager on the project must see the result: revision %d, %+v", otherRevision, otherStatuses)
	}
}
