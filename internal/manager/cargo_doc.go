package manager

import (
	"strings"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

// isCargoDocTest reports whether a targeted run selects one doc test. Doc tests
// cannot be selected by exact name (rustdoc splits its arguments on whitespace),
// so a run may report neighbours too and the result must be picked by name.
func isCargoDocTest(provider domain.Provider, test *domain.TestCase) bool {
	return test != nil && provider.Kind == domain.ProviderCargo && test.CargoTargetKind == "doc" &&
		strings.EqualFold(strings.TrimSpace(provider.Results.Format), "cargo-text")
}

// cargoDocResults returns the reported results whose name is exactly the test's.
func cargoDocResults(test domain.TestCase, parsed []domain.TestResult) []domain.TestResult {
	var own []domain.TestResult
	for _, result := range parsed {
		if result.Name == test.Selector {
			own = append(own, result)
		}
	}
	return own
}

// cargoDocResultStatus settles a doc test from exactly one result that carries
// its name. Zero or several matches are not evidence of an outcome.
func cargoDocResultStatus(test domain.TestCase, parsed []domain.TestResult) (bool, domain.Status) {
	own := cargoDocResults(test, parsed)
	if len(own) != 1 {
		return false, domain.StatusUnknown
	}
	return true, own[0].Status
}
