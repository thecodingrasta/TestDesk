package manager

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/thecodingrasta/testdesk/internal/discovery"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/runner"
)

type cargoArtifact struct {
	Reason     string `json:"reason"`
	PackageID  string `json:"package_id"`
	Executable string `json:"executable"`
	Success    bool   `json:"success"`
	Target     struct {
		Name string   `json:"name"`
		Kind []string `json:"kind"`
	} `json:"target"`
	Profile struct {
		Test bool `json:"test"`
	} `json:"profile"`
}

var cargoListSummary = regexp.MustCompile(`(?m)^(\d+) tests?, \d+ benchmarks?\r?$`)

// Cargo lists tests separately for every built test executable. Retain the
// package and target, because the same test name can occur in many executables.
func (m *Manager) discoverCargoArtifacts(ctx context.Context, provider domain.Provider, build domain.CommandSpec, stdout string) ([]domain.TestCase, []domain.DiscoveryIssue, error) {
	scanner := bufio.NewScanner(strings.NewReader(stdout))
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	var all []domain.TestCase
	var issues []domain.DiscoveryIssue
	seen := make(map[string]bool)
	finished := false
	for scanner.Scan() {
		var artifact cargoArtifact
		if err := json.Unmarshal(scanner.Bytes(), &artifact); err != nil {
			return nil, nil, fmt.Errorf("invalid Cargo artifact message: %w", err)
		}
		if artifact.Reason == "build-finished" {
			if !artifact.Success {
				return nil, nil, fmt.Errorf("Cargo reported an unsuccessful test build")
			}
			finished = true
		}
		if artifact.Reason != "compiler-artifact" || !artifact.Profile.Test || artifact.Executable == "" {
			continue
		}
		if artifact.PackageID == "" || artifact.Target.Name == "" || len(artifact.Target.Kind) != 1 {
			return nil, nil, fmt.Errorf("Cargo test artifact lacks an unambiguous target identity")
		}
		kind := artifact.Target.Kind[0]
		switch kind {
		case "lib", "bin", "test", "example", "bench":
		default:
			return nil, nil, fmt.Errorf("unsupported Cargo test target kind %q", kind)
		}
		identity := artifact.PackageID + "\x00" + kind + "\x00" + artifact.Target.Name
		if seen[identity] {
			return nil, nil, fmt.Errorf("Cargo produced duplicate test artifact identity %q", artifact.Target.Name)
		}
		seen[identity] = true
		targetArgs, err := runner.CargoTargetArgs(artifact.PackageID, kind, artifact.Target.Name)
		if err != nil {
			return nil, nil, err
		}
		command := build
		command.Args = append([]string{"test"}, targetArgs...)
		command.Args = append(command.Args, "--", "--list")
		listing, err := m.runner.Run(ctx, command, nil)
		if err != nil || listing.ExitCode != 0 || listing.TimedOut || ctx.Err() != nil {
			return nil, nil, fmt.Errorf("list Cargo target %q failed: %v", artifact.Target.Name, err)
		}
		summaries := cargoListSummary.FindAllStringSubmatch(listing.Stdout, -1)
		if len(summaries) != 1 {
			return nil, nil, fmt.Errorf("Cargo target %q did not produce a standard libtest listing", artifact.Target.Name)
		}
		listProvider := provider
		listProvider.Discover.Parser = "cargo-list"
		cases, err := discovery.Parse(listProvider, listing.Stdout)
		if err != nil {
			return nil, nil, err
		}
		expected, err := strconv.Atoi(summaries[0][1])
		if err != nil || len(cases) != expected {
			return nil, nil, fmt.Errorf("Cargo target %q produced an incomplete test listing", artifact.Target.Name)
		}
		packageLabel := cargoPackageLabel(artifact.PackageID)
		for _, tc := range cases {
			hash := sha256.Sum256([]byte(provider.ID + "\x00" + identity + "\x00" + tc.Selector))
			tc.ID = hex.EncodeToString(hash[:8])
			tc.CargoPackage, tc.CargoTargetKind, tc.CargoTargetName = artifact.PackageID, kind, artifact.Target.Name
			tc.Module = packageLabel + " / " + kind + " " + artifact.Target.Name
			all = append(all, tc)
		}
		if kind == "lib" {
			// Doc tests are compiled by rustdoc, so no artifact lists them. A failure
			// here must not discard the unit tests that were listed successfully.
			docs, issue := m.discoverCargoDocTests(ctx, provider, build, artifact, packageLabel)
			all = append(all, docs...)
			if issue != nil {
				issues = append(issues, *issue)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, err
	}
	if !finished {
		return nil, nil, fmt.Errorf("Cargo did not report a complete test build")
	}
	return all, issues, nil
}

// IssueDocTestsUnlisted marks a package whose doc tests could not be listed. The
// package's unit and integration tests are still catalogued.
const IssueDocTestsUnlisted = "doc_tests_unlisted"

var cargoDocLine = regexp.MustCompile(`^(.+) - .*\(line (\d+)\)$`)

func cargoPackageLabel(packageID string) string {
	label := packageID
	if index := strings.LastIndex(label, "#"); index >= 0 {
		fragment := label[index+1:]
		if !strings.Contains(fragment, "@") {
			prefix := strings.TrimRight(label[:index], "/")
			if slash := strings.LastIndex(prefix, "/"); slash >= 0 {
				fragment = prefix[slash+1:] + "@" + fragment
			}
		}
		label = fragment
	}
	return label
}

// discoverCargoDocTests lists a library's doc tests. rustdoc compiles them on
// demand, so they have no build artifact and `cargo test -- --list` on the
// library target never mentions them. A failure is reported as a warning rather
// than an error: the unit tests found alongside are still correct.
func (m *Manager) discoverCargoDocTests(ctx context.Context, provider domain.Provider, build domain.CommandSpec, artifact cargoArtifact, packageLabel string) ([]domain.TestCase, *domain.DiscoveryIssue) {
	warn := func(summary, detail string) *domain.DiscoveryIssue {
		return &domain.DiscoveryIssue{
			ProviderID: provider.ID, ProviderName: provider.Name, Code: IssueDocTestsUnlisted, Severity: domain.IssueWarning,
			Summary: summary, Detail: clip(detail, maxIssueDetail),
			Hint: "Run cargo test --doc -- --list in this package to see why. Its unit and integration tests are still listed.",
		}
	}
	targetArgs, err := runner.CargoTargetArgs(artifact.PackageID, "doc", artifact.Target.Name)
	if err != nil {
		return nil, warn("Doc tests of "+packageLabel+" could not be listed", err.Error())
	}
	command := build
	command.Args = append(append([]string{"test"}, targetArgs...), "--", "--list")
	listing, err := m.runner.Run(ctx, command, nil)
	if ctx.Err() != nil {
		return nil, nil
	}
	if err != nil || listing.ExitCode != 0 || listing.TimedOut {
		return nil, warn("Doc tests of "+packageLabel+" could not be listed", outputDetail(listing))
	}
	names, err := parseCargoDocList(listing.Stdout)
	if err != nil {
		return nil, warn("Doc tests of "+packageLabel+" could not be listed", err.Error())
	}
	identity := artifact.PackageID + "\x00doc\x00" + artifact.Target.Name
	cases := make([]domain.TestCase, 0, len(names))
	for _, name := range names {
		file, line := "", 0
		if match := cargoDocLine.FindStringSubmatch(name); match != nil {
			file = match[1]
			line, _ = strconv.Atoi(match[2])
		}
		tc := discovery.NewTestCase(provider, name, name, name, file, line, nil)
		hash := sha256.Sum256([]byte(provider.ID + "\x00" + identity + "\x00" + name))
		tc.ID = hex.EncodeToString(hash[:8])
		tc.CargoPackage, tc.CargoTargetKind, tc.CargoTargetName = artifact.PackageID, "doc", artifact.Target.Name
		tc.Module = packageLabel + " / doc tests"
		cases = append(cases, tc)
	}
	return cases, nil
}

// parseCargoDocList reads libtest's listing of doc tests. Names contain spaces,
// parentheses and, on Windows, backslashes, so only the trailing ": test" is
// treated as syntax. The listing's own total must agree with what was parsed.
func parseCargoDocList(stdout string) ([]string, error) {
	var names []string
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(strings.NewReader(stdout))
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		name, ok := strings.CutSuffix(line, ": test")
		if !ok || strings.TrimSpace(name) == "" {
			continue
		}
		if seen[name] {
			return nil, fmt.Errorf("doc test %q was listed twice", name)
		}
		seen[name] = true
		names = append(names, name)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	summaries := cargoListSummary.FindAllStringSubmatch(stdout, -1)
	switch {
	case len(summaries) == 1:
		expected, err := strconv.Atoi(summaries[0][1])
		if err != nil || expected != len(names) {
			return nil, fmt.Errorf("doc test listing reported %s tests but %d were read", summaries[0][1], len(names))
		}
	case len(summaries) == 0 && len(names) == 0:
		// A library without doc tests prints no summary on some toolchains.
	default:
		return nil, fmt.Errorf("doc test listing has no single total")
	}
	return names, nil
}
