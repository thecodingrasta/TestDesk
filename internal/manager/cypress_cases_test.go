package manager

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/runner"
)

// cypressFake stands in for `npx cypress run`. It reads the generated support
// file the manager passes (so it checks that file is really written and parses)
// and behaves as Cypress would for the three kinds of command: a listing run, a
// run of one selected test, and a run of whole specs.
type cypressFake struct {
	listing    map[string][]cypressDeclared // spec -> what the spec declares
	listErr    error
	listExit   int
	timedOut   bool
	selection  map[string][]cypressDeclared // what a selection run records, by spec
	junit      string                       // report written by any non-listing run
	exit       int
	commands   []domain.CommandSpec
	supportSrc []string
}

var supportSettings = regexp.MustCompile(`(?m)^const TESTDESK = (\{.*\});$`)

func (f *cypressFake) Run(_ context.Context, command domain.CommandSpec, _ func(runner.Event)) (runner.Result, error) {
	f.commands = append(f.commands, command)
	var settings *cypressSupportSettings
	for i, arg := range command.Args {
		if path, ok := strings.CutPrefix(arg, "supportFile="); ok && i > 0 && command.Args[i-1] == "--config" {
			source, err := os.ReadFile(filepath.FromSlash(path))
			if err != nil {
				return runner.Result{}, err
			}
			f.supportSrc = append(f.supportSrc, string(source))
			match := supportSettings.FindStringSubmatch(string(source))
			if match == nil {
				return runner.Result{}, errors.New("generated support file has no settings")
			}
			settings = &cypressSupportSettings{}
			if err := json.Unmarshal([]byte(match[1]), settings); err != nil {
				return runner.Result{}, err
			}
		}
	}
	write := func(dir, spec string, tests []cypressDeclared) {
		data, _ := json.Marshal(cypressListing{Spec: spec, Tests: tests})
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, strings.ReplaceAll(spec, "/", "__")+".json"), data, 0o644)
	}
	switch {
	case settings != nil && settings.Wanted == nil:
		if f.listErr != nil || f.timedOut {
			return runner.Result{TimedOut: f.timedOut}, f.listErr
		}
		for spec, tests := range f.listing {
			write(settings.Output, spec, tests)
		}
		return runner.Result{ExitCode: f.listExit}, nil
	case settings != nil:
		for i, arg := range command.Args {
			if arg == "--spec" {
				if tests, ok := f.selection[command.Args[i+1]]; ok {
					write(settings.Output, command.Args[i+1], tests)
				}
			}
		}
	}
	for _, arg := range command.Args {
		if file, ok := strings.CutPrefix(arg, "mochaFile="); ok && f.junit != "" {
			_ = os.MkdirAll(filepath.Dir(file), 0o755)
			_ = os.WriteFile(strings.Replace(file, "[hash]", "abc", 1), []byte(f.junit), 0o644)
		}
	}
	return runner.Result{ExitCode: f.exit}, nil
}

func cypressProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, text := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func newCypressManager(t *testing.T, root string, provider domain.Provider, proc runner.Runner) *Manager {
	t.Helper()
	m, err := New(root, domain.ProjectConfig{Version: 1, Name: "cypress", Providers: []domain.Provider{provider}}, proc)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func titles(parts ...string) cypressDeclared { return cypressDeclared{TitlePath: parts} }

func pendingTitles(parts ...string) cypressDeclared {
	return cypressDeclared{TitlePath: parts, Pending: true}
}

const cypressConfigFile = "module.exports = { e2e: {} }\n"

func TestCypressSupportSourceCarriesTheSettingsAndTheProjectsSupportFile(t *testing.T) {
	cases := map[string]struct {
		settings cypressSupportSettings
		support  string
	}{
		"listing, no project support":  {cypressSupportSettings{Output: "/tmp/out"}, ""},
		"one test, project support":    {cypressSupportSettings{Output: "C:/Users/a b/out", Wanted: [][]string{{"suite", "test"}}}, "C:/proj/cypress/support/e2e.js"},
		"awkward characters in titles": {cypressSupportSettings{Output: "/o", Wanted: [][]string{{"a \"quoted\" </script>", "it's\u2028here \\ done"}}}, "/p/it's.js"},
	}
	for name, tc := range cases {
		source, err := cypressSupportSource(tc.settings, tc.support)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(source, "TESTDESK_SETTINGS") || strings.Contains(source, "TESTDESK_REQUIRE") {
			t.Errorf("%s: a placeholder was left in the source", name)
		}
		match := supportSettings.FindStringSubmatch(source)
		var round cypressSupportSettings
		if match == nil || json.Unmarshal([]byte(match[1]), &round) != nil || round.Output != tc.settings.Output || len(round.Wanted) != len(tc.settings.Wanted) {
			t.Errorf("%s: settings did not survive: %v", name, match)
		}
		for i := range tc.settings.Wanted {
			if strings.Join(round.Wanted[i], "|") != strings.Join(tc.settings.Wanted[i], "|") {
				t.Errorf("%s: titles changed: %q vs %q", name, round.Wanted[i], tc.settings.Wanted[i])
			}
		}
		quoted, _ := json.Marshal(tc.support)
		if has := strings.Contains(source, "require("+string(quoted)+");"); has != (tc.support != "") {
			t.Errorf("%s: require present=%t, want %t", name, has, tc.support != "")
		}
		// The bundler must be able to read it: a syntax error would fail every spec.
		if node, err := exec.LookPath("node"); err == nil {
			path := filepath.Join(t.TempDir(), "support.js")
			if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(node, "--check", path).CombinedOutput(); err != nil {
				t.Errorf("%s: generated support file is not valid JavaScript: %v\n%s", name, err, out)
			}
		}
	}
}

func TestCypressTestsAreListedFromWhatEachSpecRegistersAndWhatCannotBeListedStaysWhole(t *testing.T) {
	root := cypressProject(t, map[string]string{
		"cypress.config.js":        cypressConfigFile,
		"cypress/support/e2e.js":   "// project support\n",
		"cypress/e2e/a.cy.js":      "",
		"cypress/e2e/empty.cy.js":  "",
		"cypress/e2e/broken.cy.js": "",
	})
	fake := &cypressFake{listing: map[string][]cypressDeclared{
		"cypress/e2e/a.cy.js":     {titles("math", "adds"), pendingTitles("math", "later"), titles("generated 1"), titles("generated 1")},
		"cypress/e2e/empty.cy.js": {},
		"cypress/e2e/extra.cy.js": {titles("found only by Cypress")},
	}}
	m := newCypressManager(t, root, config.CypressProvider(), fake)
	tests, err := m.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]domain.TestCase{}
	ids := map[string]bool{}
	for _, test := range tests {
		byName[test.FullName+"#"+test.File] = test
		if ids[test.ID] {
			t.Errorf("identity %s is shared", test.ID)
		}
		ids[test.ID] = true
	}
	// a.cy.js: 4 tests (the two equal titles stay apart); empty.cy.js: nothing to list;
	// broken.cy.js: kept whole; extra.cy.js: Cypress knows it, the glob did not.
	if len(tests) != 6 {
		t.Fatalf("got %d entries: %+v", len(tests), tests)
	}
	adds := byName["math adds#cypress/e2e/a.cy.js"]
	if adds.Name != "math > adds" || adds.Selector != adds.File || strings.Join(adds.TitlePath, "/") != "math/adds" || hasTag(adds, "skipped") {
		t.Errorf("%+v", adds)
	}
	if later := byName["math later#cypress/e2e/a.cy.js"]; !hasTag(later, "skipped") {
		t.Errorf("a pending test is tagged: %+v", later)
	}
	if _, whole := byName["cypress/e2e/broken.cy.js#cypress/e2e/broken.cy.js"]; !whole {
		t.Errorf("a spec that did not list stays as one entry: %v", byName)
	}
	if _, found := byName["found only by Cypress#cypress/e2e/extra.cy.js"]; !found {
		t.Errorf("a spec Cypress lists is added: %v", byName)
	}
	status := m.DiscoveryStatus()
	if len(status.Issues) != 1 || status.Issues[0].Code != IssueCypressSpecsListedWhole || !strings.Contains(status.Issues[0].Summary, "1 Cypress spec") {
		t.Errorf("issues: %+v", status.Issues)
	}
	command := fake.commands[0]
	if command.Exe != "npx" || command.WorkingDir != root || !strings.Contains(strings.Join(command.Args, " "), "cypress run --quiet --config supportFile=") {
		t.Errorf("listing command: %+v", command)
	}
	if !strings.Contains(fake.supportSrc[0], `require("`+filepath.ToSlash(filepath.Join(root, "cypress", "support", "e2e.js"))+`");`) {
		t.Errorf("the project's support file is not loaded:\n%s", fake.supportSrc[0])
	}
}

func TestCypressListingProblemsKeepWholeSpecsOrNothingAtAll(t *testing.T) {
	spec := map[string]string{"cypress.config.js": cypressConfigFile, "cypress/e2e/a.cy.js": ""}
	custom := config.CypressProvider()
	custom.Run.All.Args = append(append([]string(nil), custom.Run.All.Args...), "--browser", "chrome")
	for name, tc := range map[string]struct {
		files    map[string]string
		fake     *cypressFake
		provider domain.Provider
		wantRuns int
		warning  string
	}{
		"cypress failed to start":      {spec, &cypressFake{listErr: errors.New("cypress: command not found")}, config.CypressProvider(), 1, "command not found"},
		"timed out":                    {spec, &cypressFake{timedOut: true}, config.CypressProvider(), 1, "timed out"},
		"nothing was written":          {spec, &cypressFake{listing: map[string][]cypressDeclared{}}, config.CypressProvider(), 1, "listed no specs"},
		"support file is computed":     {map[string]string{"cypress.config.js": "module.exports = { e2e: { supportFile: pick() } }", "cypress/e2e/a.cy.js": ""}, &cypressFake{}, config.CypressProvider(), 0, "not a string literal"},
		"customised command is theirs": {spec, &cypressFake{}, custom, 0, ""},
	} {
		m := newCypressManager(t, cypressProject(t, tc.files), tc.provider, tc.fake)
		tests, err := m.Discover(context.Background())
		if err != nil || len(tests) != 1 || tests[0].Selector != "cypress/e2e/a.cy.js" || len(tests[0].TitlePath) != 0 {
			t.Errorf("%s: want the one whole-spec entry, got %+v (%v)", name, tests, err)
		}
		if len(tc.fake.commands) != tc.wantRuns {
			t.Errorf("%s: %d processes ran, want %d", name, len(tc.fake.commands), tc.wantRuns)
		}
		issues := m.DiscoveryStatus().Issues
		if tc.warning == "" && len(issues) != 0 {
			t.Errorf("%s: unexpected issues %+v", name, issues)
		}
		if tc.warning != "" && (len(issues) != 1 || issues[0].Severity != domain.IssueWarning || !strings.Contains(issues[0].Detail, tc.warning)) {
			t.Errorf("%s: issues %+v", name, issues)
		}
	}
	m := newCypressManager(t, cypressProject(t, spec), config.CypressProvider(), &cypressFake{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, issue := m.expandCypressCases(ctx, config.CypressProvider(), []domain.TestCase{{Selector: "cypress/e2e/a.cy.js"}}); issue != nil {
		t.Errorf("a cancelled discovery is not a listing problem: %+v", issue)
	}
}

func TestAProjectWithNoCypressSpecsRunsNothingAndSaysSo(t *testing.T) {
	fake := &cypressFake{}
	m := newCypressManager(t, cypressProject(t, map[string]string{"cypress.config.js": cypressConfigFile}), config.CypressProvider(), fake)
	if tests, err := m.Discover(context.Background()); err != nil || len(tests) != 0 || len(fake.commands) != 0 {
		t.Fatalf("tests %d err %v process runs %d", len(tests), err, len(fake.commands))
	}
	issues := m.DiscoveryStatus().Issues
	if len(issues) != 1 || issues[0].Code != IssueCypressScanLimits || !strings.Contains(issues[0].Detail, "no spec files matched") {
		t.Fatalf("%+v", issues)
	}
}

const (
	specPath    = "cypress/e2e/a.cy.js"
	reportHead  = `<testsuites><testsuite name="Root Suite" file="cypress\e2e\a.cy.js" tests="0"></testsuite>`
	reportTail  = `</testsuites>`
	passingCase = `<testsuite name="math"><testcase name="math adds" classname="adds"/></testsuite>`
)

func TestOneCypressTestRunsAloneAndIsSettledFromWhatTheSpecDeclared(t *testing.T) {
	declared := []cypressDeclared{titles("math", "adds"), titles("math", "fails"), pendingTitles("math", "later")}
	for name, tc := range map[string]struct {
		target    string
		selection map[string][]cypressDeclared
		junit     string
		exit      int
		files     map[string]string
		want      domain.Status
		log       string
	}{
		"passes": {target: "math adds", selection: map[string][]cypressDeclared{specPath: declared},
			junit: reportHead + passingCase + reportTail, want: domain.StatusPassed},
		"fails": {target: "math fails", selection: map[string][]cypressDeclared{specPath: declared}, exit: 1,
			junit: reportHead + `<testsuite name="math"><testcase name="math fails" classname="fails"><failure message="boom"/></testcase></testsuite>` + reportTail, want: domain.StatusFailed},
		"pending is never run, so its declaration settles it": {target: "math later", selection: map[string][]cypressDeclared{specPath: declared},
			junit: reportHead + reportTail, want: domain.StatusSkipped},
		"no longer declared": {target: "math adds", selection: map[string][]cypressDeclared{specPath: {titles("renamed")}},
			junit: reportHead + reportTail, want: domain.StatusUnknown, log: "does not declare this test"},
		"the spec never loaded": {target: "math adds", want: domain.StatusUnknown},
		"support file cannot be determined": {target: "math adds", files: map[string]string{"cypress.config.js": "module.exports = { e2e: { supportFile: pick() } }"},
			want: domain.StatusUnknown},
	} {
		files := map[string]string{"cypress.config.js": cypressConfigFile, specPath: ""}
		for rel, text := range tc.files {
			files[rel] = text
		}
		root := cypressProject(t, files)
		fake := &cypressFake{listing: map[string][]cypressDeclared{specPath: declared}, selection: tc.selection, junit: tc.junit, exit: tc.exit}
		m := newCypressManager(t, root, config.CypressProvider(), fake)
		// An unresolvable support file also blocks the listing, so the catalog is
		// built before the config is damaged.
		if tc.files != nil {
			_ = os.WriteFile(filepath.Join(root, "cypress.config.js"), []byte(cypressConfigFile), 0o644)
		}
		tests, err := m.Discover(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if tc.files != nil {
			_ = os.WriteFile(filepath.Join(root, "cypress.config.js"), []byte(tc.files["cypress.config.js"]), 0o644)
		}
		var target domain.TestCase
		for _, test := range tests {
			if test.FullName == tc.target {
				target = test
			}
		}
		if target.ID == "" {
			t.Fatalf("%s: %q is not in the catalog %+v", name, tc.target, tests)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		run, err := m.Run(ctx, RunRequest{TestIDs: []string{target.ID}})
		if err != nil {
			cancel()
			t.Fatalf("%s: %v", name, err)
		}
		if err := m.WaitForIdle(ctx); err != nil {
			cancel()
			t.Fatal(err)
		}
		cancel()
		snapshot, _ := m.Snapshot(domain.Filter{})
		for _, test := range snapshot.Tests {
			if test.ID == target.ID && test.LastStatus != tc.want {
				diagnostics, _ := m.Diagnostics(run.ID, 4000)
				t.Errorf("%s: status %s, want %s\n%s", name, test.LastStatus, tc.want, diagnostics.Log)
			}
			if test.ID != target.ID && test.LastStatus != domain.StatusUnknown {
				t.Errorf("%s: %s changed although it was not selected", name, test.FullName)
			}
		}
		if tc.log != "" {
			if diagnostics, _ := m.Diagnostics(run.ID, 4000); !strings.Contains(diagnostics.Log, tc.log) {
				t.Errorf("%s: the log does not say %q:\n%s", name, tc.log, diagnostics.Log)
			}
		}
		// A selection run must carry the generated support file and the spec.
		if tc.want != domain.StatusUnknown || tc.selection != nil {
			last := fake.commands[len(fake.commands)-1]
			if joined := strings.Join(last.Args, " "); !strings.Contains(joined, "--spec "+specPath) || !strings.Contains(joined, "supportFile=") {
				t.Errorf("%s: selection command %s", name, joined)
			}
		}
	}
}

func TestCypressWholeRunSettlesEachTestAndSkipsWhatItDeclaredPending(t *testing.T) {
	declared := []cypressDeclared{titles("math", "adds"), titles("math", "fails"), pendingTitles("math", "later"), titles("never reported")}
	junit := reportHead + `<testsuite name="math"><testcase name="math adds" classname="adds"/><testcase name="math fails" classname="fails"><failure message="boom"/></testcase></testsuite>` + reportTail
	root := cypressProject(t, map[string]string{"cypress.config.js": cypressConfigFile, specPath: "", "cypress/e2e/silent.cy.js": ""})
	fake := &cypressFake{listing: map[string][]cypressDeclared{specPath: declared, "cypress/e2e/silent.cy.js": {pendingTitles("silent", "pending only")}}, junit: junit, exit: 1}
	m := newCypressManager(t, root, config.CypressProvider(), fake)
	if _, err := m.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := m.Run(ctx, RunRequest{ProviderIDs: []string{"cypress"}}); err != nil {
		t.Fatal(err)
	}
	if err := m.WaitForIdle(ctx); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := m.Snapshot(domain.Filter{})
	want := map[string]domain.Status{
		"math adds": domain.StatusPassed, "math fails": domain.StatusFailed, "math later": domain.StatusSkipped,
		"never reported":      domain.StatusUnknown, // a test that should have run and was not reported is never guessed
		"silent pending only": domain.StatusUnknown, // the spec produced no report at all, so nothing shows it ran
	}
	for _, test := range snapshot.Tests {
		if test.LastStatus != want[test.FullName] {
			t.Errorf("%s: %s, want %s", test.FullName, test.LastStatus, want[test.FullName])
		}
	}
	if strings.Contains(strings.Join(fake.commands[len(fake.commands)-1].Args, " "), "supportFile") {
		t.Error("a whole run must not use the generated support file")
	}
}

func TestCypressCaseOutcomeNeedsTheSpecToHaveRun(t *testing.T) {
	dir := t.TempDir()
	pending := domain.TestCase{Selector: specPath, TitlePath: []string{"s", "later"}, Tags: []string{"skipped"}}
	plain := domain.TestCase{Selector: specPath, TitlePath: []string{"s", "plain"}}
	report := func(file, name string, status domain.Status) domain.TestResult {
		return domain.TestResult{File: file, Name: name, Status: status}
	}
	ran := []domain.TestResult{report(`cypress\e2e\a.cy.js`, "s other", domain.StatusPassed)}
	elsewhere := []domain.TestResult{report(`cypress\e2e\b.cy.js`, "s other", domain.StatusPassed)}
	for name, tc := range map[string]struct {
		test    domain.TestCase
		results []domain.TestResult
		ok      bool
		want    domain.Status
	}{
		"reported":                     {plain, []domain.TestResult{report(`cypress\e2e\a.cy.js`, "s plain", domain.StatusFailed)}, true, domain.StatusFailed},
		"pending, spec ran":            {pending, ran, true, domain.StatusSkipped},
		"pending, another spec ran":    {pending, elsewhere, false, domain.StatusUnknown},
		"pending, nothing ran":         {pending, nil, false, domain.StatusUnknown},
		"not pending and not reported": {plain, ran, false, domain.StatusUnknown},
	} {
		status, _, _, ok := cypressCaseOutcome(tc.test, tc.results, dir)
		if ok != tc.ok || status != tc.want {
			t.Errorf("%s: %s ok=%t, want %s ok=%t", name, status, ok, tc.want, tc.ok)
		}
	}
}

func TestCypressSelectionRecordIsReadOnlyWhenItIsWellFormed(t *testing.T) {
	dir := t.TempDir()
	test := domain.TestCase{Selector: specPath, TitlePath: []string{"s", "t"}}
	if declared, pending := cypressSelectionOutcome(filepath.Join(dir, "absent"), test); declared || pending {
		t.Error("a missing record declares nothing")
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if declared, _ := cypressSelectionOutcome(dir, test); declared {
		t.Error("an unreadable record declares nothing")
	}
	if _, err := readCypressListings(dir); err == nil {
		t.Error("an unreadable listing must be an error, not an empty listing")
	}
}
