package manager

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/runner"
	"github.com/thecodingrasta/testdesk/internal/sourcescan"
)

func junitTest(provider domain.Provider, class, method, display string, tags ...string) domain.TestCase {
	cases := junitTestCases(provider, []sourcescan.Test{{Class: class, Method: method, DisplayName: display, Kind: "test", Module: ".", File: "src/test/java/T.java", Line: 3}})
	cases[0].Tags = append(cases[0].Tags, tags...)
	return cases[0]
}

func report(class, name string, status domain.Status) domain.TestResult {
	return domain.TestResult{Name: name, FullName: class + "." + name, Status: status, DurationMillis: 4, Message: string(status) + " message"}
}

func TestSurefireNamesAreAttributedToTheirMethods(t *testing.T) {
	provider := config.MavenProvider()
	tests := []domain.TestCase{
		junitTest(provider, "p.CalcTest", "adds", ""),
		junitTest(provider, "p.CalcTest", "positives", "", "parameterized"),
		junitTest(provider, "p.CalcTest$Inner", "nested", ""),
		junitTest(provider, "p.CalcTest", "adds2", ""),
	}
	results := []domain.TestResult{
		report("p.CalcTest", "adds", domain.StatusPassed),
		report("p.CalcTest", "positives(int)[1]", domain.StatusPassed),
		report("p.CalcTest", "positives(int)[2]", domain.StatusFailed),
		report("p.CalcTest$Inner", "nested", domain.StatusSkipped),
	}
	outcomes, unmatched := junitOutcomes(tests, results)
	if len(unmatched) != 0 {
		t.Fatalf("unmatched: %+v", unmatched)
	}
	want := map[string]domain.Status{tests[0].ID: domain.StatusPassed, tests[1].ID: domain.StatusFailed, tests[2].ID: domain.StatusSkipped}
	for id, status := range want {
		if outcomes[id].status != status {
			t.Errorf("%s: %s, want %s", id, outcomes[id].status, status)
		}
	}
	if _, settled := outcomes[tests[3].ID]; settled {
		t.Error("a method with no result must stay unsettled, and adds must not claim adds2's neighbours")
	}
	if outcomes[tests[1].ID].message == "" || outcomes[tests[1].ID].duration != 8 {
		t.Errorf("failure message and total duration are carried: %+v", outcomes[tests[1].ID])
	}
}

func TestADisplayNameIsMatchedAndAPrefixIsNotAMethod(t *testing.T) {
	provider := config.GradleProvider()
	named := junitTest(provider, "p.T", "renamed", "Readable (name)")
	prefix := junitTest(provider, "p.T", "add", "")
	longer := junitTest(provider, "p.T", "addMore", "")
	results := []domain.TestResult{
		report("p.T", "Readable (name)", domain.StatusPassed),
		report("p.T", "addMore()", domain.StatusFailed),
	}
	outcomes, unmatched := junitOutcomes([]domain.TestCase{named, prefix, longer}, results)
	if outcomes[named.ID].status != domain.StatusPassed || outcomes[longer.ID].status != domain.StatusFailed || len(unmatched) != 0 {
		t.Fatalf("%+v unmatched %+v", outcomes, unmatched)
	}
	if _, settled := outcomes[prefix.ID]; settled {
		t.Fatal("add() must not be settled by addMore()")
	}
}

func TestGradleTemplatedInvocationsAreAttributedOnlyWhenTheClassHasExactlyOneCandidate(t *testing.T) {
	provider := config.GradleProvider()
	one := junitTest(provider, "p.A", "table", "", "parameterized")
	plain := junitTest(provider, "p.A", "adds", "")
	results := []domain.TestResult{
		report("p.A", "adds()", domain.StatusPassed),
		report("p.A", "[1] 1", domain.StatusPassed),
		report("p.A", "[2] 2", domain.StatusFailed),
	}
	outcomes, unmatched := junitOutcomes([]domain.TestCase{one, plain}, results)
	if outcomes[one.ID].status != domain.StatusFailed || outcomes[plain.ID].status != domain.StatusPassed || len(unmatched) != 0 {
		t.Fatalf("a lone templated method owns the nameless invocations: %+v unmatched %+v", outcomes, unmatched)
	}

	two := junitTest(provider, "p.B", "table", "", "parameterized")
	other := junitTest(provider, "p.B", "repeated", "", "repeated")
	ambiguous := []domain.TestResult{report("p.B", "[1] 1", domain.StatusPassed), report("p.B", "repetition 1 of 2", domain.StatusPassed)}
	outcomes, unmatched = junitOutcomes([]domain.TestCase{two, other}, ambiguous)
	if len(outcomes) != 0 || len(unmatched) != 2 {
		t.Fatalf("with two candidates nothing may be guessed: %+v unmatched %+v", outcomes, unmatched)
	}
}

func TestResultsOfUnlistedClassesAreReportedNotDropped(t *testing.T) {
	provider := config.MavenProvider()
	known := junitTest(provider, "p.Known", "t", "")
	outcomes, unmatched := junitOutcomes([]domain.TestCase{known}, []domain.TestResult{
		report("p.Known", "t", domain.StatusPassed),
		report("p.Mystery", "x", domain.StatusFailed),
		{Name: "orphan", FullName: "orphan", Status: domain.StatusPassed},
	})
	if len(outcomes) != 1 || len(unmatched) != 2 {
		t.Fatalf("outcomes %+v unmatched %+v", outcomes, unmatched)
	}
}

func TestAnOverloadedNameNeverSettlesEitherMethodFromTheOther(t *testing.T) {
	provider := config.MavenProvider()
	a := junitTest(provider, "p.T", "same", "")
	b := a
	b.ID = "other"
	outcomes, unmatched := junitOutcomes([]domain.TestCase{a, b}, []domain.TestResult{report("p.T", "same", domain.StatusPassed)})
	if len(outcomes) != 0 || len(unmatched) != 1 {
		t.Fatalf("an ambiguous owner must settle nothing: %+v %+v", outcomes, unmatched)
	}
}

func TestATargetedRunSettlesFromEveryEntryOfItsClassAndNothingElse(t *testing.T) {
	provider := config.GradleProvider()
	test := junitTest(provider, "p.CalcTest", "positives", "", "parameterized")
	ok, status := junitSelectedStatus(test, []domain.TestResult{
		report("p.CalcTest", "[1] 1", domain.StatusPassed),
		report("p.CalcTest", "[2] 2", domain.StatusPassed),
		report("p.Other", "leftover from an older run", domain.StatusFailed),
	})
	if !ok || status != domain.StatusPassed {
		t.Fatalf("got %t %s", ok, status)
	}
	if ok, _ := junitSelectedStatus(test, []domain.TestResult{report("p.Other", "x", domain.StatusPassed)}); ok {
		t.Fatal("a report for another class says nothing about this test")
	}
	if ok, _ := junitSelectedStatus(test, nil); ok {
		t.Fatal("no report means no outcome")
	}
	if ok, status := junitSelectedStatus(test, []domain.TestResult{report("p.CalcTest", "[1] 1", domain.StatusPassed), report("p.CalcTest", "[2] 2", domain.StatusFailed)}); !ok || status != domain.StatusFailed {
		t.Fatalf("one failing invocation fails the method: %t %s", ok, status)
	}
	if ok, _ := junitSelectedStatus(test, []domain.TestResult{report("p.CalcTest", "[1] 1", domain.StatusUnknown)}); ok {
		t.Fatal("an inconclusive invocation must not settle the method")
	}
}

func TestSelectorsFollowEachBuildToolsSyntax(t *testing.T) {
	maven := junitTestCases(config.MavenProvider(), []sourcescan.Test{{Class: "p.Outer$Inner", Method: "m", Kind: "test", Module: "svc/api"}})[0]
	gradle := junitTestCases(config.GradleProvider(), []sourcescan.Test{{Class: "p.Outer$Inner", Method: "m", Kind: "test", Module: "svc/api"}})[0]
	if maven.Selector != "p.Outer$Inner#m" || gradle.Selector != "p.Outer$Inner.m" || maven.FullName != gradle.FullName {
		t.Fatalf("maven %q gradle %q", maven.Selector, gradle.Selector)
	}
	if maven.BuildModule != "svc/api" || maven.Module != "svc/api" || maven.Name != "Outer.Inner.m" {
		t.Fatalf("%+v", maven)
	}
	command, err := runner.RenderCommand(config.MavenProvider().Run.Test, runner.TemplateData{Provider: config.MavenProvider(), Test: &maven, ProjectRoot: "/p"})
	if err != nil || strings.Join(command.Args, " ") != "-B test -f svc/api/pom.xml -Dtest=p.Outer$Inner#m -Dsurefire.failIfNoSpecifiedTests=false -DfailIfNoTests=false" {
		t.Fatalf("maven: %v %v", command.Args, err)
	}
	command, err = runner.RenderCommand(config.GradleProvider().Run.Test, runner.TemplateData{Provider: config.GradleProvider(), Test: &gradle, ProjectRoot: "/p"})
	if err != nil || strings.Join(command.Args, " ") != "--console=plain -p svc/api cleanTest test --tests p.Outer$Inner.m" {
		t.Fatalf("gradle: %v %v", command.Args, err)
	}
	root := junitTestCases(config.MavenProvider(), []sourcescan.Test{{Class: "p.T", Method: "m", Kind: "test", Module: "."}})[0]
	command, _ = runner.RenderCommand(config.MavenProvider().Run.Test, runner.TemplateData{Provider: config.MavenProvider(), Test: &root})
	if command.Args[3] != "./pom.xml" {
		t.Fatalf("a root-module test builds the root pom: %v", command.Args)
	}
}

type noRun struct{ calls int }

func (n *noRun) Run(context.Context, domain.CommandSpec, func(runner.Event)) (runner.Result, error) {
	n.calls++
	return runner.Result{}, nil
}

func TestSourceScannedProvidersDiscoverWithoutRunningAnyProcess(t *testing.T) {
	project := t.TempDir()
	source := "package p;\nimport org.junit.jupiter.api.Test;\nclass OneTest { @Test void a() {} @Test void b() {} }\n"
	dir := filepath.Join(project, "src", "test", "java", "p")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "OneTest.java"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := &noRun{}
	cfg := domain.ProjectConfig{Version: 1, Name: "x", Providers: []domain.Provider{config.MavenProvider()}}
	m, err := New(project, cfg, fake)
	if err != nil {
		t.Fatal(err)
	}
	tests, err := m.Discover(context.Background())
	if err != nil || len(tests) != 2 || fake.calls != 0 {
		t.Fatalf("tests %d err %v process runs %d", len(tests), err, fake.calls)
	}
	// A refresh keeps what was already known about each test.
	first := tests[0]
	first.LastStatus = domain.StatusPassed
	m.mu.Lock()
	err = m.updateCatalogResultsLocked([]domain.TestCase{first})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	again, _ := m.Discover(context.Background())
	for _, test := range again {
		if test.ID == first.ID && test.LastStatus != domain.StatusPassed {
			t.Fatal("rediscovery lost a test's last status")
		}
	}
	if status := m.DiscoveryStatus(); status.Outcome != "completed" || len(status.Issues) != 0 {
		t.Fatalf("a fully scannable project is a clean discovery: %+v", status)
	}
}

func TestAProjectWithNoScannableTestsSaysWhy(t *testing.T) {
	cfg := domain.ProjectConfig{Version: 1, Name: "x", Providers: []domain.Provider{config.GradleProvider()}}
	m, err := New(t.TempDir(), cfg, &noRun{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	status := m.DiscoveryStatus()
	if len(status.Issues) != 1 || status.Issues[0].Severity != domain.IssueWarning || !strings.Contains(status.Issues[0].Detail, "Kotlin") {
		t.Fatalf("an empty scan must explain that Kotlin and TestNG are not scanned: %+v", status.Issues)
	}
}

func TestACustomSurefireIncludeListIsNoticedAndDisablesTheNameFilter(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "pom.xml"), []byte("<project><build><plugins><plugin><configuration><includes><include>**/Check*.java</include></includes></configuration></plugin></plugins></build></project>"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(project, "src", "test", "java", "p")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "CheckThing.java"), []byte("package p;\nimport org.junit.jupiter.api.Test;\nclass CheckThing { @Test void t() {} }\n"), 0o644)
	m, _ := New(project, domain.ProjectConfig{Version: 1, Name: "x", Providers: []domain.Provider{config.MavenProvider()}}, &noRun{})
	tests, _ := m.Discover(context.Background())
	status := m.DiscoveryStatus()
	if len(tests) != 1 || len(status.Issues) != 1 || !strings.Contains(status.Issues[0].Summary, "Surefire includes") {
		t.Fatalf("tests %d issues %+v", len(tests), status.Issues)
	}
}
