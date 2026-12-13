package manager

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/runner"
)

const jestReportFixture = `{"testResults":[
 {"name":"C:\\w\\src\\a.test.js","status":"skipped","assertionResults":[
  {"ancestorTitles":["math","add"],"title":"adds","fullName":"math add adds","location":{"line":4,"column":3}},
  {"ancestorTitles":[],"title":"each row 1 2","fullName":"each row 1 2","location":null}]},
 {"name":"C:\\w\\src\\broken.test.js","status":"failed","assertionResults":[]},
 {"name":"C:\\w\\src\\empty.test.js","status":"skipped","assertionResults":[]},
 {"name":"C:\\w\\src\\untitled.test.js","status":"skipped","assertionResults":[{"ancestorTitles":[],"title":"","fullName":""}]}
]}`

func TestJestReportKeepsOnlyFilesWhoseTestsWereReallyListed(t *testing.T) {
	byFile, err := parseJestListReport([]byte(jestReportFixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(byFile) != 1 || len(byFile[jestPathKey(`C:\w\src\a.test.js`)]) != 2 {
		t.Fatalf("only the file that listed its tests is expandable: %+v", byFile)
	}
	for name, bad := range map[string]string{"not json": "nope", "no files": `{"testResults":[]}`} {
		if _, err := parseJestListReport([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestJestCasesCarryNamesLocationAndAStableDistinctIdentity(t *testing.T) {
	provider := config.JestProvider()
	file := domain.TestCase{Selector: `C:\w\src\a.test.js`}
	byFile, _ := parseJestListReport([]byte(jestReportFixture))
	assertions := byFile[jestPathKey(file.Selector)]
	first := buildJestCases(provider, file, assertions)
	again := buildJestCases(provider, file, assertions)
	if len(first) != 2 {
		t.Fatalf("got %d cases", len(first))
	}
	if first[0].Name != "math > add > adds" || first[0].FullName != "math add adds" || first[0].JestTestName != "math add adds" || first[0].Line != 4 || first[0].Selector != file.Selector || first[0].File != file.Selector {
		t.Fatalf("unexpected case: %+v", first[0])
	}
	if first[1].Name != "each row 1 2" || first[1].Line != 0 {
		t.Fatalf("a test outside any describe: %+v", first[1])
	}
	if first[0].ID == first[1].ID || first[0].ID != again[0].ID {
		t.Fatal("identity must be distinct per test and stable across discoveries")
	}
}

func TestTwoJestTestsWithOneNameInAFileKeepDistinctIdentitiesAndShareAnOutcome(t *testing.T) {
	provider := config.JestProvider()
	root := t.TempDir()
	file := domain.TestCase{Selector: filepath.Join(root, "a.test.js")}
	dup := []jestAssertion{{Title: "same", FullName: "same"}, {Title: "same", FullName: "same"}}
	cases := buildJestCases(provider, file, dup)
	if len(cases) != 2 || cases[0].ID == cases[1].ID {
		t.Fatalf("both tests must stay in the catalog: %+v", cases)
	}
	results := []domain.TestResult{
		{Name: "same", File: "a.test.js", Status: domain.StatusPassed},
		{Name: "same", File: "a.test.js", Status: domain.StatusFailed, Message: "boom"},
	}
	status, message, _, ok := jestCaseOutcome(cases[0], results, root)
	if !ok || status != domain.StatusFailed || message != "boom" {
		t.Fatalf("equal names are indistinguishable to Jest, so a failure must show: %s %q %t", status, message, ok)
	}
}

func TestMultiProjectJestCasesKeepTheirProject(t *testing.T) {
	provider := config.JestProvider()
	file := domain.TestCase{Selector: "/w/a.test.js", JestProject: "web"}
	cases := buildJestCases(provider, file, []jestAssertion{{Title: "t", FullName: "d t", AncestorTitles: []string{"d"}}})
	if cases[0].JestProject != "web" || cases[0].Module != "web" || !strings.HasPrefix(cases[0].Name, "web · ") {
		t.Fatalf("%+v", cases[0])
	}
	other := buildJestCases(provider, domain.TestCase{Selector: "/w/a.test.js", JestProject: "api"}, []jestAssertion{{Title: "t", FullName: "d t", AncestorTitles: []string{"d"}}})
	if other[0].ID == cases[0].ID {
		t.Fatal("the same file and test in two projects are two tests")
	}
}

func TestJestCaseOutcomeMatchesByFileAndNameOnly(t *testing.T) {
	root := t.TempDir()
	test := domain.TestCase{Selector: filepath.Join(root, "src", "a.test.js"), JestTestName: "math add adds"}
	pass := func(name, file string, status domain.Status) domain.TestResult {
		return domain.TestResult{Name: name, File: file, Status: status}
	}
	for name, tc := range map[string]struct {
		results []domain.TestResult
		ok      bool
		want    domain.Status
	}{
		"exact":                   {[]domain.TestResult{pass("math add adds", `src\a.test.js`, domain.StatusPassed)}, true, domain.StatusPassed},
		"neighbours are ignored":  {[]domain.TestResult{pass("math add adds", `src\a.test.js`, domain.StatusPassed), pass("other", `src\a.test.js`, domain.StatusFailed)}, true, domain.StatusPassed},
		"leading template space":  {[]domain.TestResult{pass(" math add adds", `src\a.test.js`, domain.StatusFailed)}, true, domain.StatusFailed},
		"same name, other file":   {[]domain.TestResult{pass("math add adds", `src\b.test.js`, domain.StatusFailed)}, false, domain.StatusUnknown},
		"name is not a substring": {[]domain.TestResult{pass("math add adds more", `src\a.test.js`, domain.StatusPassed)}, false, domain.StatusUnknown},
		"no file attribute":       {[]domain.TestResult{pass("math add adds", "", domain.StatusPassed)}, false, domain.StatusUnknown},
		"inconclusive":            {[]domain.TestResult{pass("math add adds", `src\a.test.js`, domain.StatusUnknown)}, false, domain.StatusUnknown},
		"skipped means skipped":   {[]domain.TestResult{pass("math add adds", `src\a.test.js`, domain.StatusSkipped)}, true, domain.StatusSkipped},
		"nothing reported at all": {nil, false, domain.StatusUnknown},
	} {
		status, _, _, ok := jestCaseOutcome(test, tc.results, root)
		if ok != tc.ok || status != tc.want {
			t.Errorf("%s: got %s ok=%t, want %s ok=%t", name, status, ok, tc.want, tc.ok)
		}
	}
	if _, _, _, ok := jestCaseOutcome(domain.TestCase{Selector: filepath.Join(root, "a.test.js")}, []domain.TestResult{pass("x", "a.test.js", domain.StatusPassed)}, root); ok {
		t.Fatal("a file-level entry has no test name to match")
	}
}

// Jest reports the real path of a test file. A project opened through a
// symlink (macOS keeps temp folders under /var, which links to /private/var)
// names the same file differently, and every result used to stay unsettled.
func TestResultsReportedThroughTheRealPathStillSettleTheirTests(t *testing.T) {
	// The temporary folder may itself be behind a link, as it is on macOS.
	realRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	linkRoot := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Skipf("symlinks are not available here: %v", err)
	}
	file := filepath.Join("src", "a.test.js")
	// The catalog may hold either spelling, and so may the report.
	for _, selectorRoot := range []string{realRoot, linkRoot} {
		for _, reportedRoot := range []string{realRoot, linkRoot} {
			test := domain.TestCase{Selector: filepath.Join(selectorRoot, file), JestTestName: "math add adds"}
			results := []domain.TestResult{{Name: "math add adds", File: filepath.Join(reportedRoot, file), Status: domain.StatusPassed}}
			label := "selector in " + filepath.Base(selectorRoot) + ", report in " + filepath.Base(reportedRoot)
			if status, _, _, ok := jestCaseOutcome(test, results, linkRoot); !ok || status != domain.StatusPassed {
				t.Errorf("%s: jestCaseOutcome = %s ok=%t, want passed", label, status, ok)
			}
			if status, _, _, ok := jestFileOutcome(test, results, linkRoot); !ok || status != domain.StatusPassed {
				t.Errorf("%s: jestFileOutcome = %s ok=%t, want passed", label, status, ok)
			}
			if ok, status := jestResultStatus(test, results, linkRoot); !ok || status != domain.StatusPassed {
				t.Errorf("%s: jestResultStatus = %s ok=%t, want passed", label, status, ok)
			}
		}
	}
	test := domain.TestCase{Selector: filepath.Join(realRoot, file), JestTestName: "math add adds"}

	// A file that only shares a name prefix with the real directory is a different file.
	other := []domain.TestResult{{Name: "math add adds", File: realRoot + "-other" + string(filepath.Separator) + file, Status: domain.StatusPassed}}
	if _, _, _, ok := jestCaseOutcome(test, other, linkRoot); ok {
		t.Error("a sibling directory with a longer name must not match")
	}
}

func TestJestCasePatternSelectsExactlyOneNameWhateverItContains(t *testing.T) {
	names := []string{"plain", "has (parens) and [brackets]", "a+b*c?", "^caret$ and | pipe", `back\slash`, "dot.dot", "table 2 + 3 equals", "日本語 naïve"}
	for _, name := range names {
		pattern := regexp.MustCompile("(?i)" + jestCasePattern(name))
		if !pattern.MatchString(name) {
			t.Errorf("pattern for %q does not select it", name)
		}
		if pattern.MatchString(name+"x") || pattern.MatchString("x"+name) {
			t.Errorf("pattern for %q also selects a longer name", name)
		}
	}
	if regexp.MustCompile("(?i)" + jestCasePattern("a.c")).MatchString("abc") {
		t.Error("a dot in a name must not be a wildcard")
	}
}

func TestTheJestLauncherIsAFileNotAnEvalAndIsReusable(t *testing.T) {
	first, err := jestNodeCommand(domain.CommandSpec{Exe: "npx", WorkingDir: "/w", TimeoutSeconds: 5}, []string{"--ci"})
	if err != nil {
		t.Fatal(err)
	}
	second, _ := jestNodeCommand(domain.CommandSpec{Exe: "npx"}, nil)
	if first.Exe != "node" || first.WorkingDir != "/w" || filepath.Ext(first.Args[0]) != ".mjs" || first.Args[1] != "--ci" {
		t.Fatalf("unexpected launch: %+v", first)
	}
	for _, arg := range first.Args {
		if arg == "--eval" || arg == "-e" {
			t.Fatal("Jest forks workers with the parent's Node options; --eval would make each worker rerun the launcher")
		}
	}
	if first.Args[0] != second.Args[0] {
		t.Fatal("the launcher path must be stable")
	}
	data, err := os.ReadFile(first.Args[0])
	if err != nil || string(data) != jestRunScript {
		t.Fatalf("launcher content: %v", err)
	}
}

type jestFakeRunner struct {
	report   string
	exitCode int
	timedOut bool
	commands []domain.CommandSpec
}

func (f *jestFakeRunner) Run(_ context.Context, command domain.CommandSpec, _ func(runner.Event)) (runner.Result, error) {
	f.commands = append(f.commands, command)
	for _, arg := range command.Args {
		if path, ok := strings.CutPrefix(arg, "--outputFile="); ok && f.report != "" {
			_ = os.WriteFile(path, []byte(f.report), 0o644)
		}
	}
	return runner.Result{ExitCode: f.exitCode, TimedOut: f.timedOut}, nil
}

func newJestManager(t *testing.T, proc runner.Runner) *Manager {
	t.Helper()
	cfg := domain.ProjectConfig{Version: 1, Name: "fixture", Providers: []domain.Provider{config.JestProvider()}}
	m, err := New(t.TempDir(), cfg, proc)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestFilesThatListTheirTestsAreExpandedAndTheRestStayWholeWithAWarning(t *testing.T) {
	provider := config.JestProvider()
	fake := &jestFakeRunner{report: jestReportFixture, exitCode: 1}
	m := newJestManager(t, fake)
	files := []domain.TestCase{
		{ID: "f1", Selector: `C:\w\src\a.test.js`, ProviderID: provider.ID},
		{ID: "f2", Selector: `C:\w\src\broken.test.js`, ProviderID: provider.ID},
	}
	got, issue := m.expandJestCases(context.Background(), provider, domain.CommandSpec{Exe: "npx", WorkingDir: "/w"}, files)
	if len(got) != 3 || got[0].JestTestName == "" || got[2].ID != "f2" || got[2].JestTestName != "" {
		t.Fatalf("a failing suite keeps its file entry: %+v", got)
	}
	if issue == nil || issue.Severity != domain.IssueWarning || issue.Code != IssueJestFilesListedWhole || !strings.Contains(issue.Summary, "1 Jest file") {
		t.Fatalf("issue: %+v", issue)
	}
	args := strings.Join(fake.commands[0].Args, " ")
	for _, want := range []string{"--testNamePattern=(?!)", "--json", "--ci", "--coverage=false", "--forceExit"} {
		if !strings.Contains(args, want) {
			t.Errorf("listing lacks %s: %s", want, args)
		}
	}
}

func TestAJestListingThatProducesNoReportKeepsEveryFileWhole(t *testing.T) {
	provider := config.JestProvider()
	for name, fake := range map[string]*jestFakeRunner{"no report": {exitCode: 1}, "timeout": {timedOut: true}, "garbage": {report: "{", exitCode: 1}} {
		m := newJestManager(t, fake)
		files := []domain.TestCase{{ID: "f1", Selector: "/w/a.test.js"}, {ID: "f2", Selector: "/w/b.test.js"}}
		got, issue := m.expandJestCases(context.Background(), provider, domain.CommandSpec{Exe: "npx"}, files)
		if len(got) != 2 || got[0].ID != "f1" || issue == nil || !strings.Contains(issue.Summary, "2 Jest files") {
			t.Errorf("%s: got %+v issue %+v", name, got, issue)
		}
	}
}

func TestEachJestProjectIsListedOnceWithItsOwnSelection(t *testing.T) {
	provider := config.JestProvider()
	fake := &jestFakeRunner{report: jestReportFixture}
	m := newJestManager(t, fake)
	files := []domain.TestCase{
		{ID: "a", Selector: `C:\w\src\a.test.js`, JestProject: "web"},
		{ID: "b", Selector: `C:\w\src\a.test.js`, JestProject: "api"},
		{ID: "c", Selector: `C:\w\src\a.test.js`, JestProject: "web"},
	}
	m.expandJestCases(context.Background(), provider, domain.CommandSpec{Exe: "npx"}, files)
	if len(fake.commands) != 2 {
		t.Fatalf("want one listing per project, got %d", len(fake.commands))
	}
	joined := strings.Join(fake.commands[0].Args, " ") + "|" + strings.Join(fake.commands[1].Args, " ")
	if !strings.Contains(joined, "--selectProjects=web") || !strings.Contains(joined, "--selectProjects=api") {
		t.Fatalf("projects not selected: %s", joined)
	}
}

func TestNoFilesMeansNoListingRun(t *testing.T) {
	fake := &jestFakeRunner{}
	m := newJestManager(t, fake)
	got, issue := m.expandJestCases(context.Background(), config.JestProvider(), domain.CommandSpec{Exe: "npx"}, nil)
	if len(got) != 0 || issue != nil || len(fake.commands) != 0 {
		t.Fatalf("got %+v %+v after %d runs", got, issue, len(fake.commands))
	}
}

// jestProjectsRunner answers `jest --showConfig` and each project's `--listTests`.
type jestProjectsRunner struct {
	config   string
	listings map[string]string // project -> stdout of its listing
	fail     string            // project whose listing exits non-zero
}

func (r jestProjectsRunner) Run(_ context.Context, command domain.CommandSpec, _ func(runner.Event)) (runner.Result, error) {
	joined := strings.Join(command.Args, " ")
	if strings.Contains(joined, "--showConfig") {
		return runner.Result{Stdout: r.config}, nil
	}
	for project, stdout := range r.listings {
		if strings.Contains(joined, "--selectProjects="+project) {
			if project == r.fail {
				return runner.Result{ExitCode: 1}, nil
			}
			return runner.Result{Stdout: stdout}, nil
		}
	}
	return runner.Result{}, nil
}

func TestJestProjectsAreListedOneByOneAndEachProjectKeepsItsOwnFiles(t *testing.T) {
	provider := config.JestProvider()
	if !isBuiltInJestDiscovery(provider) {
		t.Fatal("the generated Jest provider must be recognised")
	}
	custom := config.JestProvider()
	custom.Discover.Command.Args = []string{"jest", "--listTests", "--bail"}
	if isBuiltInJestDiscovery(custom) {
		t.Fatal("a customised discovery command is the author's to control")
	}
	two := `{"configs":[{"displayName":{"name":"web"}},{"displayName":{"name":"api"}}]}`
	listing := `["/w/shared.test.js"]`
	initial := []domain.TestCase{{ID: "initial", Selector: "/w/a.test.js"}}
	for name, tc := range map[string]struct {
		proc    jestProjectsRunner
		want    int
		wantErr string
	}{
		"one project keeps the plain listing":   {jestProjectsRunner{config: `{"configs":[{}]}`}, 1, ""},
		"two projects list the same file twice": {jestProjectsRunner{config: two, listings: map[string]string{"web": listing, "api": listing}}, 2, ""},
		"a project without a display name":      {jestProjectsRunner{config: `{"configs":[{"displayName":{"name":"web"}},{}]}`, listings: map[string]string{"web": listing}}, 0, "unique non-empty display names"},
		"two projects with one display name":    {jestProjectsRunner{config: `{"configs":[{"displayName":{"name":"web"}},{"displayName":{"name":"web"}}]}`, listings: map[string]string{"web": listing}}, 0, "unique non-empty display names"},
		"a project's listing fails":             {jestProjectsRunner{config: two, listings: map[string]string{"web": listing, "api": listing}, fail: "api"}, 0, `project "api" failed`},
		"a listing that is not JSON":            {jestProjectsRunner{config: two, listings: map[string]string{"web": "nope", "api": listing}}, 0, "invalid Jest file listing"},
		"a file path with a line break":         {jestProjectsRunner{config: two, listings: map[string]string{"web": `["/w/a\nb.test.js"]`, "api": listing}}, 0, "invalid Jest file identity"},
		"the projects cannot be read at all":    {jestProjectsRunner{config: "not json"}, 0, "could not identify Jest projects"},
	} {
		m, err := New(t.TempDir(), domain.ProjectConfig{Version: 1, Name: "jest", Providers: []domain.Provider{provider}}, tc.proc)
		if err != nil {
			t.Fatal(err)
		}
		got, err := m.discoverJestProjects(context.Background(), provider, domain.CommandSpec{Exe: "npx"}, initial)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("%s: error %v, want %q", name, err, tc.wantErr)
			}
			continue
		}
		if err != nil || len(got) != tc.want {
			t.Errorf("%s: %d entries, %v", name, len(got), err)
			continue
		}
		if tc.want == 2 {
			if got[0].ID == got[1].ID || got[0].JestProject == got[1].JestProject || !strings.Contains(got[0].Name, " · ") || got[0].Module != got[0].JestProject {
				t.Errorf("%s: projects must stay distinct: %+v", name, got)
			}
		} else if got[0].ID != "initial" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestALauncherFileIsCreatedReusedAndReplacedAtomically(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "launchers")
	path, err := materialiseFile(dir, "run.mjs", "first")
	if err != nil || filepath.Dir(path) != dir {
		t.Fatalf("create: %q %v", path, err)
	}
	before, _ := os.Stat(path)
	if again, err := materialiseFile(dir, "run.mjs", "first"); err != nil || again != path {
		t.Fatalf("reuse: %q %v", again, err)
	}
	if after, _ := os.Stat(path); !after.ModTime().Equal(before.ModTime()) {
		t.Error("a file that already holds the content must not be rewritten")
	}
	if _, err := materialiseFile(dir, "run.mjs", "second"); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "second" {
		t.Errorf("content %q", data)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(leftovers) != 0 {
		t.Errorf("staging files are removed: %v", leftovers)
	}
	// A path that cannot be a directory, and a name that is a directory, both fail cleanly.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := materialiseFile(filepath.Join(blocker, "sub"), "x", "c"); err == nil {
		t.Error("a directory that cannot be created is an error")
	}
	if err := os.Mkdir(filepath.Join(dir, "taken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := materialiseFile(dir, "taken", "c"); err == nil {
		t.Error("a name that is already a directory is an error")
	}
}
