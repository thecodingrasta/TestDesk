package manager

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/discovery"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/sourcescan"
)

//go:embed cypress_support.js
var cypressSupportScript string

// IssueCypressSpecsListedWhole marks Cypress specs whose tests could not be
// listed. Each stays in the catalog as one whole-spec entry.
const IssueCypressSpecsListedWhole = "cypress_specs_listed_whole"

const cypressListTimeoutSeconds = 1800

// cypressSupportSettings is what one run needs to know. Output is the directory
// the generated support file writes what each spec declares into; Wanted, when
// present, are the tests to run, and every other test is made pending.
type cypressSupportSettings struct {
	Output string     `json:"output"`
	Wanted [][]string `json:"wanted,omitempty"`
}

// cypressSupportSource renders the support file for one run. userSupport is the
// project's own support file, loaded after TestDesk's hook; the bundler needs a
// literal path, so it is written into the source rather than passed as a value.
func cypressSupportSource(settings cypressSupportSettings, userSupport string) (string, error) {
	data, err := json.Marshal(settings)
	if err != nil {
		return "", err
	}
	require := ""
	if userSupport != "" {
		quoted, err := json.Marshal(userSupport)
		if err != nil {
			return "", err
		}
		require = "require(" + string(quoted) + ");"
	}
	source := strings.Replace(cypressSupportScript, "/*TESTDESK_SETTINGS*/ null", string(data), 1)
	return strings.Replace(source, "/*TESTDESK_REQUIRE*/", require, 1), nil
}

// writeCypressSupport writes the generated support file into dir and returns its
// path with forward slashes, which Cypress accepts on every platform.
func writeCypressSupport(dir string, settings cypressSupportSettings, userSupport string) (string, error) {
	source, err := cypressSupportSource(settings, userSupport)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "support.js")
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		return "", err
	}
	return filepath.ToSlash(path), nil
}

// isBuiltInCypressRun reports whether the provider still has the generated
// commands. Generated tests are listed and selected with a support file passed
// to those commands; a customised command is the author's to control.
func isBuiltInCypressRun(provider domain.Provider) bool {
	generated := config.CypressProvider()
	return provider.Kind == domain.ProviderCypress && reflect.DeepEqual(provider.Run, generated.Run)
}

type cypressDeclared struct {
	TitlePath []string `json:"titlePath"`
	Pending   bool     `json:"pending"`
}

type cypressListing struct {
	Spec  string            `json:"spec"`
	Tests []cypressDeclared `json:"tests"`
}

// readCypressListings reads every spec's listing from dir.
func readCypressListings(dir string) (map[string]cypressListing, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	listings := map[string]cypressListing{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var listing cypressListing
		if err := json.Unmarshal(data, &listing); err != nil || listing.Spec == "" {
			return nil, fmt.Errorf("unreadable listing %s", entry.Name())
		}
		listings[listing.Spec] = listing
	}
	return listings, nil
}

// listCypressSpecs runs Cypress once, with every test made pending, so each spec
// loads and registers its tests but runs none of them. This is exact, unlike
// reading the source: tests generated in a loop or with computed titles are
// registered by the code that creates them.
func (m *Manager) listCypressSpecs(ctx context.Context, provider domain.Provider, root string) (map[string]cypressListing, error) {
	support := sourcescan.ResolveCypressSupport(root)
	if support.Unresolved != "" {
		return nil, fmt.Errorf("%s", support.Unresolved)
	}
	work, err := os.MkdirTemp("", "testdesk-cypress-list-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	output := filepath.Join(work, "listing")
	supportPath, err := writeCypressSupport(work, cypressSupportSettings{Output: filepath.ToSlash(output)}, support.Path)
	if err != nil {
		return nil, err
	}
	command := domain.CommandSpec{
		Exe: provider.Run.All.Exe, Args: []string{"cypress", "run", "--quiet", "--config", "supportFile=" + supportPath},
		WorkingDir: root, TimeoutSeconds: cypressListTimeoutSeconds,
	}
	result, runErr := m.runner.Run(ctx, command, nil)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if result.TimedOut {
		return nil, fmt.Errorf("timed out after %ds", command.TimeoutSeconds)
	}
	// Cypress exits non-zero when one spec cannot load, yet the others still
	// write their listings, so what was written decides, not the exit code.
	listings, readErr := readCypressListings(output)
	if readErr != nil || len(listings) == 0 {
		detail := firstLine(outputDetail(result))
		if runErr != nil {
			detail = runErr.Error()
		}
		return nil, fmt.Errorf("Cypress listed no specs: %s", detail)
	}
	return listings, nil
}

// expandCypressCases replaces each spec-file entry with the spec's tests. A spec
// that did not list keeps its whole-spec entry, and a spec Cypress lists that the
// spec pattern did not find is added, because Cypress is the authority on what a
// project's specs are.
func (m *Manager) expandCypressCases(ctx context.Context, provider domain.Provider, specs []domain.TestCase) ([]domain.TestCase, *domain.DiscoveryIssue) {
	if len(specs) == 0 || !isBuiltInCypressRun(provider) {
		return specs, nil
	}
	root := filepath.Join(m.projectRoot, filepath.FromSlash(provider.Root))
	listings, err := m.listCypressSpecs(ctx, provider, root)
	if ctx.Err() != nil {
		return specs, nil
	}
	if err != nil {
		return specs, &domain.DiscoveryIssue{
			ProviderID: provider.ID, ProviderName: provider.Name, Code: IssueCypressSpecsListedWhole, Severity: domain.IssueWarning,
			Summary: fmt.Sprintf("%s could not be listed test by test", count(len(specs), "Cypress spec")),
			Hint:    "Each spec is listed as one entry and runs as a whole. Run cypress run in the project to see why a spec does not load.",
			Detail:  clip(err.Error(), maxIssueDetail), Listed: 0,
		}
	}
	var expanded []domain.TestCase
	known := map[string]bool{}
	whole := 0
	for _, entry := range specs {
		known[entry.Selector] = true
		listing, listed := listings[entry.Selector]
		if !listed {
			whole++
			expanded = append(expanded, entry)
			continue
		}
		expanded = append(expanded, buildCypressCases(provider, entry.Selector, listing.Tests)...)
	}
	var extra []string
	for spec := range listings {
		if !known[spec] {
			extra = append(extra, spec)
		}
	}
	sort.Strings(extra)
	for _, spec := range extra {
		expanded = append(expanded, buildCypressCases(provider, spec, listings[spec].Tests)...)
	}
	if whole == 0 {
		return expanded, nil
	}
	return expanded, &domain.DiscoveryIssue{
		ProviderID: provider.ID, ProviderName: provider.Name, Code: IssueCypressSpecsListedWhole, Severity: domain.IssueWarning,
		Summary: fmt.Sprintf("%s could not be listed test by test", count(whole, "Cypress spec")),
		Hint:    "Each is listed as one entry and runs as a whole. Run cypress run to see why a spec does not load.",
		Listed:  len(expanded) - whole,
	}
}

// buildCypressCases turns one spec's declared tests into catalog entries. Two
// tests with the same titles in one spec cannot be selected apart (selection is
// by title), so they get distinct identities, run together and share an outcome.
func buildCypressCases(provider domain.Provider, spec string, declared []cypressDeclared) []domain.TestCase {
	cases := make([]domain.TestCase, 0, len(declared))
	occurrences := map[string]int{}
	for _, item := range declared {
		if len(item.TitlePath) == 0 {
			continue
		}
		full := strings.Join(item.TitlePath, " ")
		ordinal := occurrences[full]
		occurrences[full]++
		var tags []string
		if item.Pending {
			tags = append(tags, "skipped")
		}
		test := discovery.NewTestCase(provider, strings.Join(item.TitlePath, " > "), full, spec, spec, 0, tags)
		test.ID = discovery.StableID("cypress-case", provider.ID, spec, strings.Join(item.TitlePath, "\x00"), strconv.Itoa(ordinal))
		test.TitlePath = append([]string(nil), item.TitlePath...)
		cases = append(cases, test)
	}
	return cases
}

func isCypressCase(test domain.TestCase) bool { return len(test.TitlePath) > 0 }

func cypressFullTitle(test domain.TestCase) string { return strings.Join(test.TitlePath, " ") }

func hasTag(test domain.TestCase, tag string) bool {
	for _, candidate := range test.Tags {
		if candidate == tag {
			return true
		}
	}
	return false
}

// prepareCypressSelection adds a generated support file to a targeted run so
// that only the selected test runs, and returns the directory in which that file
// records what the spec declares.
func prepareCypressSelection(command domain.CommandSpec, test domain.TestCase, dir string) (domain.CommandSpec, string, error) {
	support := sourcescan.ResolveCypressSupport(command.WorkingDir)
	if support.Unresolved != "" {
		return command, "", fmt.Errorf("a single Cypress test cannot be selected: %s", support.Unresolved)
	}
	output := filepath.Join(dir, "selection")
	path, err := writeCypressSupport(dir, cypressSupportSettings{Output: filepath.ToSlash(output), Wanted: [][]string{test.TitlePath}}, support.Path)
	if err != nil {
		return command, "", err
	}
	command.Args = append(append([]string(nil), command.Args...), "--config", "supportFile="+path)
	return command, output, nil
}

// cypressSelectionOutcome says what the generated support file saw: whether the
// spec declares the selected test, and whether it declares it pending (it.skip,
// describe.skip). A pending test is never run, and Cypress's report omits it, so
// the declaration is the only evidence of its outcome.
func cypressSelectionOutcome(output string, test domain.TestCase) (declared, pending bool) {
	listings, err := readCypressListings(output)
	if err != nil {
		return false, false
	}
	listing, ok := listings[filepath.ToSlash(test.Selector)]
	if !ok {
		return false, false
	}
	for _, item := range listing.Tests {
		if reflect.DeepEqual(item.TitlePath, test.TitlePath) {
			return true, item.Pending
		}
	}
	return false, false
}

// cypressCaseOutcome settles one Cypress test from a whole-spec run. A test the
// report omits and the spec declares pending is skipped, but only when the spec
// produced some result, which shows it ran.
func cypressCaseOutcome(test domain.TestCase, results []domain.TestResult, workingDir string) (domain.Status, string, int64, bool) {
	status, message, duration, ok := fileCaseOutcome(test, cypressFullTitle(test), results, workingDir)
	if ok || !hasTag(test, "skipped") {
		return status, message, duration, ok
	}
	keyOf := reportedPathKeyer(workingDir)
	want := keyOf(test.Selector)
	for _, result := range results {
		if result.File != "" && keyOf(result.File) == want {
			return domain.StatusSkipped, "", 0, true
		}
	}
	return domain.StatusUnknown, "", 0, false
}

// reportedPathKeyer returns a function that gives every spelling of one test
// file the same key. A runner may report the real path of a file (macOS
// /private/var/...) while the project is opened through a symlink (/var/...),
// so a path under the real working directory is rewritten onto the one that was
// given. The directory is resolved once, not once per result.
func reportedPathKeyer(workingDir string) func(string) string {
	givenKey := jestPathKey(workingDir)
	realKey := givenKey
	if real, err := filepath.EvalSymlinks(workingDir); err == nil {
		realKey = jestPathKey(real)
	}
	return func(path string) string {
		key := jestPathKey(resolveReportedPath(workingDir, path))
		if realKey != givenKey && (key == realKey || strings.HasPrefix(key, realKey+string(filepath.Separator))) {
			return givenKey + key[len(realKey):]
		}
		return key
	}
}

func resolveReportedPath(workingDir, path string) string {
	path = filepath.FromSlash(strings.ReplaceAll(path, `\`, "/"))
	if !filepath.IsAbs(path) {
		path = filepath.Join(workingDir, path)
	}
	return path
}
