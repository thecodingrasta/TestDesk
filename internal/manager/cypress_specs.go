package manager

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/thecodingrasta/testdesk/internal/discovery"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/sourcescan"
)

// IssueCypressScanLimits explains what the spec listing could not account for.
const IssueCypressScanLimits = "cypress_scan_limits"

func isCypressSpecDiscovery(provider domain.Provider) bool {
	return provider.Kind == domain.ProviderCypress && strings.EqualFold(strings.TrimSpace(provider.Discover.Parser), "cypress-specs")
}

// isCypressSpecRunnable reports whether runs are matched to spec-file entries.
func isCypressSpecRunnable(provider domain.Provider) bool {
	return isCypressSpecDiscovery(provider) && strings.EqualFold(strings.TrimSpace(provider.Results.Format), "junit-dir")
}

// scanCypressSpecs lists a Cypress project's spec files. Cypress can neither list
// specs nor tests, and cannot select one test, so each spec file is one entry
// that runs with --spec and is settled from that spec's report.
func (m *Manager) scanCypressSpecs(provider domain.Provider) ([]domain.TestCase, *domain.DiscoveryIssue) {
	root := filepath.Join(m.projectRoot, filepath.FromSlash(provider.Root))
	specs, err := sourcescan.ScanCypressSpecs(root)
	if err != nil {
		return nil, &domain.DiscoveryIssue{
			ProviderID: provider.ID, ProviderName: provider.Name, Code: IssueDiscoveryFailed, Severity: domain.IssueError,
			Summary: "Cypress specs could not be listed", Detail: clip(err.Error(), maxIssueDetail),
			Hint: "Check the provider's root and the specPattern in the Cypress config.",
		}
	}
	notes := append([]string(nil), specs.Warnings...)
	if len(specs.Specs) == 0 {
		notes = append(notes, "no spec files matched the spec pattern")
	}
	cases := make([]domain.TestCase, 0, len(specs.Specs))
	for _, spec := range specs.Specs {
		test := discovery.NewTestCase(provider, spec, spec, spec, spec, 0, nil)
		test.ID = discovery.StableID("cypress-spec", provider.ID, spec)
		cases = append(cases, test)
	}
	if len(notes) == 0 {
		return cases, nil
	}
	summary := notes[0]
	if len(notes) > 1 {
		summary = fmt.Sprintf("Spec listing limits: %d things it cannot see", len(notes))
	}
	return cases, &domain.DiscoveryIssue{
		ProviderID: provider.ID, ProviderName: provider.Name, Code: IssueCypressScanLimits, Severity: domain.IssueWarning,
		Summary: clip(summary, maxIssueSummary), Detail: clip(strings.Join(notes, "\n"), maxIssueDetail), Listed: len(cases),
		Hint: "Cypress cannot list tests, so each spec file is one entry and runs as a whole.",
	}
}
