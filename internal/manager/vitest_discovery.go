package manager

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/discovery"
	"github.com/thecodingrasta/testdesk/internal/domain"
)

//go:embed vitest_list.mjs
var vitestListScript string

// IssueSkippedTestsUnlisted marks a Vitest provider whose it.skip and it.todo
// tests could not be added to the list `vitest list` produced.
const IssueSkippedTestsUnlisted = "skipped_tests_unlisted"

// vitestSkippedNeedsNewer is what the listing script says when the installed
// Vitest predates the collection API. That is a supported configuration, so it
// is not reported as a problem on every refresh.
const vitestSkippedNeedsNewer = "requires Vitest 4"

type vitestCollected struct {
	Name        string `json:"name"`
	File        string `json:"file"`
	ProjectName string `json:"projectName"`
	Line        int    `json:"line"`
	Mode        string `json:"mode"`
}

func isBuiltInVitestDiscovery(provider domain.Provider) bool {
	return provider.Kind == domain.ProviderVitest && reflect.DeepEqual(provider.Discover, config.VitestProvider().Discover) && isUnsafeBuiltInVitestTarget(provider)
}

// supplementVitestSkipped adds the tests `vitest list` omits. Skipped and todo
// tests never run, but Vitest still collects them, and collection executes no
// test body. Everything `vitest list` returned is kept untouched; only tests the
// collector reports in skip or todo mode and the list lacks are added.
func (m *Manager) supplementVitestSkipped(ctx context.Context, provider domain.Provider, command domain.CommandSpec, listed []domain.TestCase) ([]domain.TestCase, *domain.DiscoveryIssue) {
	warn := func(summary, detail string) *domain.DiscoveryIssue {
		return &domain.DiscoveryIssue{
			ProviderID: provider.ID, ProviderName: provider.Name, Code: IssueSkippedTestsUnlisted, Severity: domain.IssueWarning,
			Summary: summary, Detail: clip(detail, maxIssueDetail),
			Hint: "The tests Vitest lists are all present. Skipped and todo tests may be missing until this is resolved.",
		}
	}
	report, err := os.CreateTemp("", "testdesk-vitest-list-*.json")
	if err != nil {
		return listed, warn("Skipped Vitest tests could not be listed", err.Error())
	}
	reportPath := report.Name()
	_ = report.Close()
	defer os.Remove(reportPath)

	collect := command
	collect.Exe = "node"
	collect.Args = []string{"--input-type=module", "--eval", vitestListScript, "--", reportPath}
	if collect.TimeoutSeconds < 300 {
		collect.TimeoutSeconds = 300
	}
	result, runErr := m.runner.Run(ctx, collect, nil)
	if ctx.Err() != nil {
		return listed, nil
	}
	if runErr != nil || result.ExitCode != 0 || result.TimedOut {
		if strings.Contains(result.Stderr+result.Stdout, vitestSkippedNeedsNewer) {
			return listed, nil
		}
		return listed, warn("Skipped Vitest tests could not be listed", outputDetail(result))
	}
	data, err := os.ReadFile(reportPath)
	var collected []vitestCollected
	if err == nil {
		err = json.Unmarshal(data, &collected)
	}
	if err != nil {
		return listed, warn("Skipped Vitest tests could not be listed", "unreadable collection report: "+err.Error())
	}
	return mergeVitestSkipped(provider, listed, collected)
}

func vitestIdentity(project, file, name string) string {
	file = filepath.ToSlash(file)
	if runtime.GOOS == "windows" {
		file = strings.ToLower(file)
	}
	return project + "\x00" + file + "\x00" + name
}

// mergeVitestSkipped is the pure part of supplementVitestSkipped.
func mergeVitestSkipped(provider domain.Provider, listed []domain.TestCase, collected []vitestCollected) ([]domain.TestCase, *domain.DiscoveryIssue) {
	known := make(map[string]bool, len(listed))
	ids := make(map[string]bool, len(listed))
	for _, test := range listed {
		known[vitestIdentity(test.VitestProject, test.File, test.FullName)] = true
		ids[test.ID] = true
	}
	merged := append([]domain.TestCase(nil), listed...)
	added, ambiguous, unexpected := 0, 0, 0
	for _, item := range collected {
		if known[vitestIdentity(item.ProjectName, item.File, item.Name)] {
			continue
		}
		mode := strings.ToLower(item.Mode)
		if mode != "skip" && mode != "todo" {
			unexpected++
			continue
		}
		test, err := discovery.NewVitestCase(provider, item.Name, item.File, item.ProjectName, item.Line, []string{mode})
		if err != nil || ids[test.ID] {
			ambiguous++
			continue
		}
		ids[test.ID] = true
		merged = append(merged, test)
		added++
	}
	var issue *domain.DiscoveryIssue
	switch {
	case ambiguous > 0:
		issue = &domain.DiscoveryIssue{
			ProviderID: provider.ID, ProviderName: provider.Name, Code: IssueSkippedTestsUnlisted, Severity: domain.IssueWarning,
			Summary: fmt.Sprintf("%s share a name, file and project with another test and cannot be told apart", count(ambiguous, "skipped test")),
			Hint:    "Give them distinct names to list them. The other skipped tests are listed.",
		}
	case unexpected > 0:
		issue = &domain.DiscoveryIssue{
			ProviderID: provider.ID, ProviderName: provider.Name, Code: IssueSkippedTestsUnlisted, Severity: domain.IssueWarning,
			Summary: fmt.Sprintf("%s reported by Vitest's collector is missing from `vitest list`", count(unexpected, "test")),
			Hint:    "They were not added, because their identity could not be confirmed against the list.",
		}
	}
	if added > 0 {
		sort.SliceStable(merged, func(i, j int) bool {
			if merged[i].ProviderID != merged[j].ProviderID {
				return merged[i].ProviderID < merged[j].ProviderID
			}
			return merged[i].FullName < merged[j].FullName
		})
	}
	return merged, issue
}
