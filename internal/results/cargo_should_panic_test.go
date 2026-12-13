package results

import (
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func TestCargoShouldPanicAnnotationIsNotPartOfTheTestName(t *testing.T) {
	out := "running 3 tests\n" +
		"test tests::panics_as_expected - should panic ... ok\n" +
		"test tests::panics_wrongly - should panic ... FAILED\n" +
		"test tests::plain ... ok\n"
	parsed, err := ParseCargoText(out)
	if err != nil || len(parsed) != 3 {
		t.Fatalf("parsed %d results, err=%v", len(parsed), err)
	}
	want := []struct {
		name   string
		status domain.Status
	}{{"tests::panics_as_expected", domain.StatusPassed}, {"tests::panics_wrongly", domain.StatusFailed}, {"tests::plain", domain.StatusPassed}}
	for i, w := range want {
		if parsed[i].Name != w.name || parsed[i].FullName != w.name || parsed[i].Selector != w.name || parsed[i].Status != w.status {
			t.Errorf("result %d = %+v, want %s %s", i, parsed[i], w.name, w.status)
		}
	}
}

func TestCargoNamesContainingTheWordsShouldPanicElsewhereAreKept(t *testing.T) {
	parsed, err := ParseCargoText("test tests::should_panic_handler ... ok\ntest tests::a - should panic later ... ok\n")
	if err != nil || len(parsed) != 2 {
		t.Fatalf("parsed %d, err=%v", len(parsed), err)
	}
	if parsed[0].Name != "tests::should_panic_handler" || parsed[1].Name != "tests::a - should panic later" {
		t.Fatalf("only a trailing annotation may be stripped: %+v", parsed)
	}
}
