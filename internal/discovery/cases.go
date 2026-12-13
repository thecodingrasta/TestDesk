package discovery

import "github.com/thecodingrasta/testdesk/internal/domain"

// NewTestCase builds a catalog entry with the same defaults the parsers use, for
// callers that discover tests by means a parser cannot express (for example by
// running a framework in a dry-run mode). The caller sets the final ID.
func NewTestCase(provider domain.Provider, name, fullName, selector, file string, line int, tags []string) domain.TestCase {
	return newCase(provider, name, fullName, selector, file, line, tags)
}

// StableID is the identity hash the parsers use, exported so supplemental
// discovery produces IDs that cannot collide with a parser's for the same input.
func StableID(parts ...string) string {
	return stableID(parts...)
}
