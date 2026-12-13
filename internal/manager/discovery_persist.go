package manager

import (
	"encoding/json"
	"time"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

// persistedDiscovery is the part of a discovery outcome worth keeping across
// restarts. Progress and timing detail are deliberately not stored.
type persistedDiscovery struct {
	Outcome           string                  `json:"outcome"`
	Warning           string                  `json:"warning,omitempty"`
	Issues            []domain.DiscoveryIssue `json:"issues,omitempty"`
	TestCount         int                     `json:"testCount"`
	ProviderFailures  int                     `json:"providerFailures"`
	SucceededProvider int                     `json:"succeededProviders"`
	FinishedAt        *time.Time              `json:"finishedAt,omitempty"`
}

// persistDiscoveryStatus saves a finished discovery. Cancelled runs are not
// saved: they say nothing about the project and would hide the earlier outcome.
func (m *Manager) persistDiscoveryStatus(status DiscoveryStatus) {
	if status.Outcome == "" || status.Outcome == "running" || status.Outcome == "cancelled" {
		return
	}
	data, err := json.Marshal(persistedDiscovery{
		Outcome: status.Outcome, Warning: status.Warning, Issues: status.Issues,
		TestCount: status.TestCount, ProviderFailures: status.ProviderFailures,
		SucceededProvider: status.SucceededProvider, FinishedAt: status.FinishedAt,
	})
	if err != nil {
		return
	}
	// Losing this file only loses the explanation, never the catalog.
	_ = m.store.SaveDiscovery(data)
}

// restoreDiscoveryStatus reloads the last outcome so a reopened project still
// explains an empty or partial catalog.
func (m *Manager) restoreDiscoveryStatus() {
	data, err := m.store.LoadDiscovery()
	if err != nil || len(data) == 0 {
		return
	}
	var saved persistedDiscovery
	if json.Unmarshal(data, &saved) != nil || saved.Outcome == "" {
		return
	}
	m.discoveryStatus = DiscoveryStatus{
		Outcome: saved.Outcome, Warning: saved.Warning, Issues: saved.Issues,
		TestCount: saved.TestCount, ProviderFailures: saved.ProviderFailures,
		SucceededProvider: saved.SucceededProvider, FinishedAt: saved.FinishedAt,
	}
}
