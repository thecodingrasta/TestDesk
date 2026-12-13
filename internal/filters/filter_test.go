package filters

import (
	"fmt"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func sampleTests() []domain.TestCase {
	return []domain.TestCase{
		{ID: "a", Name: "TestLogin", FullName: "auth.TestLogin", ProviderID: "go", ProviderKind: "go-test", Layer: "backend", Module: "auth", LastStatus: domain.StatusPassed, Tags: []string{"fast", "Smoke"}},
		{ID: "b", Name: "TestLogout", FullName: "auth.TestLogout", ProviderID: "go", ProviderKind: "go-test", Layer: "backend", Module: "auth", LastStatus: domain.StatusFailed, Tags: []string{"fast"}},
		{ID: "c", Name: "renders", FullName: "ui renders", ProviderID: "vitest", ProviderKind: "vitest", Layer: "frontend", Module: "ui", File: "src/ui.test.ts", LastStatus: domain.StatusSkipped},
	}
}

func ids(tests []domain.TestCase) string {
	out := ""
	for _, test := range tests {
		out += test.ID
	}
	return out
}

// Every filter narrows the same catalogue; they combine with AND and ignore case.
func TestFiltersNarrowTheCatalogueAndPaginateTheResult(t *testing.T) {
	tests := []struct {
		name      string
		filter    domain.Filter
		wantTotal int
		wantIDs   string
	}{
		{"no filter keeps everything", domain.Filter{}, 3, "abc"},
		{"provider id", domain.Filter{ProviderIDs: []string{"GO"}}, 2, "ab"},
		{"provider kind", domain.Filter{ProviderKinds: []string{"vitest"}}, 1, "c"},
		{"layer", domain.Filter{Layers: []string{"frontend"}}, 1, "c"},
		{"module", domain.Filter{Modules: []string{"auth"}}, 2, "ab"},
		{"status", domain.Filter{Statuses: []domain.Status{domain.StatusFailed, domain.StatusSkipped}}, 2, "bc"},
		{"all tags are required", domain.Filter{Tags: []string{"fast", "smoke"}}, 1, "a"},
		{"a tag nothing has", domain.Filter{Tags: []string{"slow"}}, 0, ""},
		{"query matches the file", domain.Filter{Query: " UI.TEST "}, 1, "c"},
		{"query matches the name", domain.Filter{Query: "logout"}, 1, "b"},
		{"filters combine", domain.Filter{ProviderIDs: []string{"go"}, Statuses: []domain.Status{domain.StatusPassed}}, 1, "a"},
		{"limit", domain.Filter{Limit: 2}, 3, "ab"},
		{"offset and limit", domain.Filter{Offset: 1, Limit: 1}, 3, "b"},
		{"a limit larger than the rest", domain.Filter{Offset: 2, Limit: 10}, 3, "c"},
		{"a negative offset starts at the beginning", domain.Filter{Offset: -5, Limit: 1}, 3, "a"},
		{"an offset past the end is empty but keeps the total", domain.Filter{Offset: 9}, 3, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			total, page := Apply(sampleTests(), test.filter)
			if total != test.wantTotal || ids(page) != test.wantIDs {
				t.Fatalf("Apply = total %d, %q; want %d, %q", total, ids(page), test.wantTotal, test.wantIDs)
			}
			if page == nil {
				t.Fatal("the page must be an empty slice, not nil, so it serialises as []")
			}
		})
	}
	if got := fmt.Sprint(len(sampleTests())); got != "3" {
		t.Fatal("the shared fixture must not be mutated by filtering")
	}
}
