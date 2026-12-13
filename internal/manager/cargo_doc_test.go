package manager

import (
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func TestCargoDocListingIsReadByItsTrailingSyntaxOnlyAndMustAgreeWithItsTotal(t *testing.T) {
	for name, tc := range map[string]struct {
		listing string
		want    []string // nil with wantErr false means "no doc tests"
		wantErr bool
	}{
		"names with spaces, parentheses, backslashes and a colon-test inside": {
			"src\\lib.rs - add (line 5): test\nsrc/lib.rs - Foo::bar (line 12): test\nsrc/lib.rs - tests: test (line 3): test\n\n3 tests, 0 benchmarks\n",
			[]string{`src\lib.rs - add (line 5)`, "src/lib.rs - Foo::bar (line 12)", "src/lib.rs - tests: test (line 3)"}, false},
		"the total disagrees":         {"src/lib.rs - a (line 1): test\n\n2 tests, 0 benchmarks\n", nil, true},
		"a name is listed twice":      {"src/lib.rs - a (line 1): test\nsrc/lib.rs - a (line 1): test\n\n2 tests, 0 benchmarks\n", nil, true},
		"names but no total":          {"src/lib.rs - a (line 1): test\n", nil, true},
		"an explicit zero total":      {"\n0 tests, 0 benchmarks\n", nil, false},
		"a library without doc tests": {"", nil, false},
	} {
		names, err := parseCargoDocList(tc.listing)
		if (err != nil) != tc.wantErr || strings.Join(names, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%s: got %q, %v", name, names, err)
		}
	}
}
func TestCargoDocResultStatusNeedsExactlyOneResultWithTheTestsName(t *testing.T) {
	test := domain.TestCase{Selector: `src\lib.rs - add (line 5)`, CargoTargetKind: "doc"}
	neighbour := domain.TestResult{Name: `src\lib.rs - double (line 14)`, Status: domain.StatusFailed}
	for name, tc := range map[string]struct {
		parsed  []domain.TestResult
		matched bool
		status  domain.Status
	}{
		"own result among neighbours": {[]domain.TestResult{neighbour, {Name: test.Selector, Status: domain.StatusPassed}}, true, domain.StatusPassed},
		"own failure":                 {[]domain.TestResult{{Name: test.Selector, Status: domain.StatusFailed}}, true, domain.StatusFailed},
		"ignored doc test":            {[]domain.TestResult{{Name: test.Selector, Status: domain.StatusSkipped}}, true, domain.StatusSkipped},
		"only neighbours":             {[]domain.TestResult{neighbour}, false, domain.StatusUnknown},
		"substring is not a match":    {[]domain.TestResult{{Name: test.Selector + "0", Status: domain.StatusPassed}}, false, domain.StatusUnknown},
		"reported twice":              {[]domain.TestResult{{Name: test.Selector, Status: domain.StatusPassed}, {Name: test.Selector, Status: domain.StatusPassed}}, false, domain.StatusUnknown},
		"nothing":                     {nil, false, domain.StatusUnknown},
	} {
		matched, status := cargoDocResultStatus(test, tc.parsed)
		if matched != tc.matched || status != tc.status {
			t.Errorf("%s: got matched=%t %s, want matched=%t %s", name, matched, status, tc.matched, tc.status)
		}
	}
}
