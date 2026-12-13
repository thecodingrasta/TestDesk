package manager_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
)

// The corpus is a set of small but real projects, one per supported framework,
// each with test counts that were established independently with the framework's
// own tooling and recorded in its corpus.json. TestDesk must reproduce them
// exactly: if a project has 19 tests, TestDesk must list 19, no more and no fewer,
// and a full run must account for every one of them.
//
// Go always runs. Every other framework needs its toolchain and package registry,
// so those run when TESTDESK_REAL_CORPUS=1 (set in CI). In that mode a missing
// toolchain is a failure, not a skip, so coverage cannot quietly disappear;
// TESTDESK_CORPUS_SKIP_MISSING=1 relaxes that for a developer machine.

type corpusSpec struct {
	Name     string     `json:"name"`
	Kind     string     `json:"kind"`
	Requires []string   `json:"requires"`
	Setup    [][]string `json:"setup"`
	// Discovered is the exact number of test cases TestDesk must list.
	Discovered int `json:"discovered"`
	// Outcomes after running every test. They must add up to Discovered.
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
	// Unknown are listed tests that a full run legitimately does not execute
	// (for example Go benchmarks).
	Unknown int    `json:"unknown"`
	Notes   string `json:"notes"`
	// Providers is the number of providers detection must produce for this kind.
	// Zero means "at least one".
	Providers int `json:"providers"`
	// Requirements, when set, names a pip requirements file. The harness then
	// creates a .venv in the project and installs it there, the way a Python
	// project keeps its tools off PATH.
	Requirements string `json:"requirements,omitempty"`
}

func corpusRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("testdata", "corpus")
}

func loadCorpusSpecs(t *testing.T) map[string]corpusSpec {
	t.Helper()
	specs := map[string]corpusSpec{}
	matches, err := filepath.Glob(filepath.Join(corpusRoot(t), "*", "corpus.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var spec corpusSpec
		if err := json.Unmarshal(data, &spec); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if spec.Name != filepath.Base(filepath.Dir(path)) {
			t.Fatalf("%s: name %q must match its directory", path, spec.Name)
		}
		if spec.Passed+spec.Failed+spec.Skipped+spec.Unknown != spec.Discovered {
			t.Fatalf("%s: outcomes %d+%d+%d+%d do not add up to %d discovered tests", spec.Name, spec.Passed, spec.Failed, spec.Skipped, spec.Unknown, spec.Discovered)
		}
		specs[spec.Name] = spec
	}
	return specs
}

func copyFixture(t *testing.T, from string) string {
	t.Helper()
	to := t.TempDir()
	ignored := map[string]bool{"node_modules": true, "target": true, "bin": true, "obj": true, ".testdesk": true, "__pycache__": true, ".pytest_cache": true, "test-results": true}
	err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		if entry.IsDir() && ignored[entry.Name()] {
			return filepath.SkipDir
		}
		target := filepath.Join(to, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return to
}

// requireToolchain skips or fails depending on the mode, and reports which.
func requireToolchain(t *testing.T, spec corpusSpec) {
	t.Helper()
	if spec.Kind != "go-test" && os.Getenv("TESTDESK_REAL_CORPUS") != "1" {
		t.Skipf("set TESTDESK_REAL_CORPUS=1 to run the %s corpus", spec.Name)
	}
	for _, tool := range spec.Requires {
		if _, err := exec.LookPath(tool); err != nil {
			if os.Getenv("TESTDESK_CORPUS_SKIP_MISSING") == "1" {
				t.Skipf("%s: %s is not installed", spec.Name, tool)
			}
			t.Fatalf("%s: required tool %q is not installed. CI must provide it; set TESTDESK_CORPUS_SKIP_MISSING=1 to skip locally", spec.Name, tool)
		}
	}
}

func runSetup(t *testing.T, ctx context.Context, dir string, commands [][]string) {
	t.Helper()
	for _, command := range commands {
		cmd := exec.CommandContext(ctx, command[0], command[1:]...)
		cmd.Dir = dir
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("setup %v failed: %v\n%s", command, err, tail(string(output), 1500))
		}
	}
}

// createVirtualenv builds <project>/.venv and installs the requirements into it,
// leaving the tools off PATH exactly as a real Python project does.
func createVirtualenv(t *testing.T, ctx context.Context, project string, requirements string) {
	t.Helper()
	interpreter := "python"
	if _, err := exec.LookPath(interpreter); err != nil {
		interpreter = "python3"
	}
	python := filepath.Join(".venv", "bin", "python")
	if runtime.GOOS == "windows" {
		python = filepath.Join(".venv", "Scripts", "python.exe")
	}
	runSetup(t, ctx, project, [][]string{
		{interpreter, "-m", "venv", ".venv"},
		{filepath.Join(project, python), "-m", "pip", "install", "--disable-pip-version-check", "-q", "-r", requirements},
	})
}

func tail(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return "…" + text[len(text)-limit:]
}

func statusCounts(tests []domain.TestCase) map[domain.Status]int {
	counts := map[domain.Status]int{}
	for _, test := range tests {
		counts[test.LastStatus]++
	}
	return counts
}

func TestCorpusDiscoversAndRunsEveryTest(t *testing.T) {
	specs := loadCorpusSpecs(t)
	if len(specs) == 0 {
		t.Fatal("no corpus fixtures found under testdata/corpus")
	}
	names := make([]string, 0, len(specs))
	for name := range specs {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		spec := specs[name]
		t.Run(name, func(t *testing.T) {
			requireToolchain(t, spec)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
			defer cancel()

			project := copyFixture(t, filepath.Join(corpusRoot(t), spec.Name))
			t.Setenv("DOTNET_CLI_TELEMETRY_OPTOUT", "1")
			t.Setenv("DOTNET_NOLOGO", "1")
			runSetup(t, ctx, project, spec.Setup)
			if spec.Requirements != "" {
				createVirtualenv(t, ctx, project, spec.Requirements)
			}

			// 1. Detection must find the framework without any help.
			cfg := config.Detect(project)
			cfg.Workspace = filepath.Join(t.TempDir(), "workspace")
			var providerIDs []string
			for _, provider := range cfg.Providers {
				if string(provider.Kind) == spec.Kind {
					providerIDs = append(providerIDs, provider.ID)
				}
			}
			if len(providerIDs) == 0 {
				kinds := []string{}
				for _, provider := range cfg.Providers {
					kinds = append(kinds, string(provider.Kind))
				}
				t.Fatalf("detection did not find a %q provider; found %v", spec.Kind, kinds)
			}
			if spec.Providers > 0 && len(providerIDs) != spec.Providers {
				t.Fatalf("detected %d %q providers, want %d: %v", len(providerIDs), spec.Kind, spec.Providers, providerIDs)
			}

			mgr, err := manager.New(project, cfg, nil)
			if err != nil {
				t.Fatal(err)
			}

			// 2. Discovery must list exactly the tests the framework knows about.
			tests, discoverErr := mgr.Discover(ctx)
			status := mgr.DiscoveryStatus()
			if discoverErr != nil {
				t.Fatalf("discovery reported a failure: %v\nissues: %+v", discoverErr, status.Issues)
			}
			if len(tests) != spec.Discovered {
				t.Fatalf("listed %d tests, the framework has %d.\nnotes: %s\nissues: %+v", len(tests), spec.Discovered, spec.Notes, status.Issues)
			}
			ids := map[string]struct{}{}
			for _, test := range tests {
				if strings.TrimSpace(test.Name) == "" || strings.TrimSpace(test.FullName) == "" {
					t.Fatalf("a listed test has no name: %+v", test)
				}
				if _, duplicate := ids[test.ID]; duplicate {
					t.Fatalf("two tests share the identity %s (%s); one would hide the other", test.ID, test.FullName)
				}
				ids[test.ID] = struct{}{}
			}

			// 3. A full run must account for every listed test.
			run, err := mgr.Run(ctx, manager.RunRequest{ProviderIDs: providerIDs})
			if err != nil {
				t.Fatal(err)
			}
			if err := mgr.WaitForIdle(ctx); err != nil {
				t.Fatal(err)
			}
			snapshot, err := mgr.Snapshot(domain.Filter{})
			if err != nil {
				t.Fatal(err)
			}
			counts := statusCounts(snapshot.Tests)
			got := corpusSpec{Discovered: len(snapshot.Tests), Passed: counts[domain.StatusPassed], Failed: counts[domain.StatusFailed] + counts[domain.StatusTimedOut], Skipped: counts[domain.StatusSkipped] + counts[domain.StatusCancelled], Unknown: counts[domain.StatusUnknown]}
			if got.Discovered != spec.Discovered || got.Passed != spec.Passed || got.Failed != spec.Failed || got.Skipped != spec.Skipped || got.Unknown != spec.Unknown {
				diagnostics, _ := mgr.Diagnostics(run.ID, 3000)
				var unsettled []string
				for _, test := range snapshot.Tests {
					if test.LastStatus == domain.StatusUnknown && len(unsettled) < 6 {
						unsettled = append(unsettled, test.FullName)
					}
				}
				t.Logf("first unsettled tests: %q", unsettled)
				t.Fatalf("after a full run: passed=%d failed=%d skipped=%d unknown=%d (of %d); want passed=%d failed=%d skipped=%d unknown=%d (of %d)\nnotes: %s\nlog tail:\n%s",
					got.Passed, got.Failed, got.Skipped, got.Unknown, got.Discovered,
					spec.Passed, spec.Failed, spec.Skipped, spec.Unknown, spec.Discovered, spec.Notes, tail(diagnostics.Log, 1500))
			}
		})
	}
}

// A package whose TestMain gate fails in list mode must surface as a notice with
// the tests intact, never as a failed discovery.
func TestCorpusGoGateIsReportedAsANoticeNotAFailure(t *testing.T) {
	specs := loadCorpusSpecs(t)
	spec, ok := specs["go-gated"]
	if !ok {
		t.Fatal("go-gated corpus is missing")
	}
	requireToolchain(t, spec)
	project := copyFixture(t, filepath.Join(corpusRoot(t), spec.Name))
	cfg := config.Detect(project)
	cfg.Workspace = filepath.Join(t.TempDir(), "workspace")
	mgr, err := manager.New(project, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	tests, err := mgr.Discover(ctx)
	if err != nil {
		var discoveryErr *manager.DiscoveryError
		if errors.As(err, &discoveryErr) {
			t.Fatalf("a gated package was reported as a failure: %v", discoveryErr.Issues)
		}
		t.Fatal(err)
	}
	status := mgr.DiscoveryStatus()
	if status.Outcome != "completed" || len(tests) != spec.Discovered {
		t.Fatalf("outcome=%s tests=%d", status.Outcome, len(tests))
	}
	if len(status.Issues) != 1 || status.Issues[0].Severity != domain.IssueWarning || status.Issues[0].Listed != 5 {
		t.Fatalf("expected one warning that 5 gated tests were still listed: %+v", status.Issues)
	}
}
