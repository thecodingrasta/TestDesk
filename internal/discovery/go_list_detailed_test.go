package discovery

import (
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/config"
)

// event builds one `go test -json` line.
func event(action string, pkg string, output string) string {
	line := `{"Action":"` + action + `","Package":"` + pkg + `"`
	if output != "" {
		line += `,"Output":` + quote(output)
	}
	return line + "}"
}

func quote(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	value = strings.ReplaceAll(value, "\t", `\t`)
	return `"` + value + `"`
}

func stream(lines ...string) string { return strings.Join(lines, "\n") }

// TestMainGateShape reproduces ParaGit: a package lists its tests, then its
// TestMain coverage gate prints a message and exits 1 because nothing ran.
func gateStream() string {
	return stream(
		event("start", "paragit/internal/mcpserver", ""),
		event("start", "paragit/internal/agents", ""),
		event("output", "paragit/internal/mcpserver", "TestLaneIsBuilt\nTestCallerOwner\n"),
		event("output", "paragit/internal/agents", "TestSelectedAgents\n"),
		event("output", "paragit/internal/mcpserver", "MCP tools never called by a test: paragit_status, paragit_sync\n"),
		event("output", "paragit/internal/mcpserver", "FAIL\tparagit/internal/mcpserver\t0.285s\n"),
		event("fail", "paragit/internal/mcpserver", ""),
		event("pass", "paragit/internal/agents", ""),
	)
}

func TestGoDiscoveryKeepsTestsFromAPackageWhoseTestMainExitsNonZero(t *testing.T) {
	provider := config.GoTestProvider()
	result, err := ParseDetailed(provider, gateStream())
	if err != nil {
		t.Fatalf("a listed package with a failing TestMain gate must not be fatal: %v", err)
	}
	if len(result.Tests) != 3 {
		t.Fatalf("listed %d tests, want 3 (2 from the gated package + 1): %+v", len(result.Tests), result.Tests)
	}
	if len(result.Issues) != 1 {
		t.Fatalf("issues = %+v", result.Issues)
	}
	issue := result.Issues[0]
	if issue.Kind != ListedWithFailure || issue.Package != "paragit/internal/mcpserver" || issue.Listed != 2 {
		t.Fatalf("issue = %+v", issue)
	}
	if !strings.Contains(issue.Detail, "MCP tools never called") || strings.Contains(issue.Detail, "TestLaneIsBuilt") {
		t.Fatalf("detail should carry the package's own message but not the test list: %q", issue.Detail)
	}
}

func TestStrictParseStillRejectsAFailedPackage(t *testing.T) {
	// Parse is the fail-closed form used by callers that cannot take a partial listing.
	if cases, err := Parse(config.GoTestProvider(), gateStream()); err == nil {
		t.Fatalf("strict Parse accepted a failed package: %+v", cases)
	}
}

func TestGoDiscoveryFlagsABuildFailureAndStillListsOtherPackages(t *testing.T) {
	input := stream(
		`{"ImportPath":"example/broken [example/broken.test]","Action":"build-output","Output":"broken.go:3:1: syntax error\n"}`,
		`{"ImportPath":"example/broken [example/broken.test]","Action":"build-fail"}`,
		event("start", "example/broken", ""),
		event("output", "example/broken", "FAIL\texample/broken [build failed]\n"),
		event("fail", "example/broken", ""),
		event("start", "example/good", ""),
		event("output", "example/good", "TestOne\nTestTwo\nBenchmarkSpeed\nExampleUsage\nFuzzParse\n"),
		event("pass", "example/good", ""),
	)
	result, err := ParseDetailed(config.GoTestProvider(), input)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tests) != 5 {
		t.Fatalf("tests = %d, want the 5 from the healthy package", len(result.Tests))
	}
	if len(result.Issues) != 1 || result.Issues[0].Kind != BuildFailed || result.Issues[0].Package != "example/broken" {
		t.Fatalf("issues = %+v", result.Issues)
	}
}

func TestGoDiscoveryReportsAPackageThatFailsBeforeListingAnything(t *testing.T) {
	input := stream(
		event("start", "example/a", ""),
		event("output", "example/a", "panic: init failed\n"),
		event("fail", "example/a", ""),
	)
	result, err := ParseDetailed(config.GoTestProvider(), input)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tests) != 0 || len(result.Issues) != 1 || result.Issues[0].Kind != FailedToList {
		t.Fatalf("result = %+v", result)
	}
}

func TestGoDiscoveryNeverGuessesFromATruncatedStream(t *testing.T) {
	// Tolerance covers a package that finished with failure. A package whose
	// stream simply stops is truncated and nothing it printed can be trusted.
	for name, input := range map[string]string{
		"unfinished package":  stream(event("start", "example/a", ""), event("output", "example/a", "TestOne\n")),
		"second unfinished":   stream(event("start", "example/a", ""), event("pass", "example/a", ""), event("start", "example/b", "")),
		"output before start": stream(event("output", "example/a", "TestOne\n")),
		"output after finish": stream(event("start", "example/a", ""), event("fail", "example/a", ""), event("output", "example/a", "TestLate\n")),
		"no packages":         "",
		"malformed json":      `{"Action":`,
	} {
		if result, err := ParseDetailed(config.GoTestProvider(), input); err == nil {
			t.Errorf("%s: accepted %+v", name, result)
		}
	}
}

func TestGoTestNameFollowsTheGoToolRule(t *testing.T) {
	for name, want := range map[string]bool{
		"TestFoo":         true,
		"Test":            true,
		"Test_underscore": true,
		"Test1":           true,
		"TestÉcole":       true,
		"Testing":         false, // lower-case after the prefix is not a test
		"Testfoo":         false,
		"Benchmarks":      false,
		"BenchmarkFoo":    true,
		"Example":         true,
		"ExampleFoo_bar":  true,
		"Fuzz":            true,
		"FuzzParse":       true,
		"Fuzzy":           false,
		"FAIL":            false,
		"Test setup":      false,
		"":                false,
		"Test-Foo":        false,
	} {
		if got := isGoTestName(name); got != want {
			t.Errorf("isGoTestName(%q) = %t, want %t", name, got, want)
		}
	}
}

func TestOnlyGoListingToleratesANonZeroExit(t *testing.T) {
	if !TolerantExit(config.GoTestProvider()) {
		t.Fatal("go listing must tolerate a non-zero exit")
	}
	for _, provider := range []string{"dotnet-list", "playwright-list", "pytest-collect", "cargo-list", "vitest-json", "lines"} {
		p := config.GoTestProvider()
		p.Discover.Parser = provider
		if TolerantExit(p) {
			t.Errorf("%s must not tolerate a non-zero exit", provider)
		}
	}
}
