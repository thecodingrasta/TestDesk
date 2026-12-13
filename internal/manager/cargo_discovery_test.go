package manager_test

import (
	"context"
	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/runner"
	"strings"
	"testing"
)

type cargoDiscoveryRunner struct {
	incomplete, incompleteListing bool
	// docListing and docExit answer `cargo test --doc -- --list`; an empty listing
	// means the library has no doc tests.
	docListing string
	docExit    int
}

func (r *cargoDiscoveryRunner) Run(_ context.Context, command domain.CommandSpec, _ func(runner.Event)) (runner.Result, error) {
	if len(command.Args) > 1 && command.Args[1] == "--package" {
		for _, arg := range command.Args {
			if arg == "--doc" {
				if r.docListing == "" && r.docExit == 0 {
					return runner.Result{Stdout: "\n0 tests, 0 benchmarks\n"}, nil
				}
				return runner.Result{Stdout: r.docListing, ExitCode: r.docExit}, nil
			}
		}
		if r.incompleteListing {
			return runner.Result{Stdout: "module::known: test\n\n2 tests, 0 benchmarks\n"}, nil
		}
		return runner.Result{Stdout: "module::known: test\n\n1 test, 0 benchmarks\n"}, nil
	}
	build := `{"reason":"compiler-artifact","package_id":"path+file:///work/fixture#fixture@0.1.0","executable":"fixture-binary","target":{"name":"fixture","kind":["lib"]},"profile":{"test":true}}` + "\n"
	if !r.incomplete {
		build += `{"reason":"build-finished","success":true}` + "\n"
	}
	return runner.Result{Stdout: build}, nil
}
func TestCargoIncompleteDiscoveryRetainsPriorCatalog(t *testing.T) {
	root := t.TempDir()
	proc := &cargoDiscoveryRunner{}
	cfg := domain.ProjectConfig{Version: 1, Name: "fixture", Providers: []domain.Provider{config.CargoProvider()}}
	m, err := manager.New(root, cfg, proc)
	if err != nil {
		t.Fatal(err)
	}
	before, err := m.Discover(context.Background())
	if err != nil || len(before) != 1 {
		t.Fatalf("initial catalog: %+v %v", before, err)
	}
	proc.incomplete = true
	after, err := m.Discover(context.Background())
	if err == nil || len(after) != 1 || before[0].ID != after[0].ID {
		t.Fatalf("partial build replaced catalog: %+v %v", after, err)
	}
	proc.incomplete = false
	proc.incompleteListing = true
	after, err = m.Discover(context.Background())
	if err == nil || len(after) != 1 || before[0].ID != after[0].ID {
		t.Fatalf("partial listing replaced catalog: %+v %v", after, err)
	}
}

func TestCargoDocTestsAreListedAndAFailedOrIncompleteListingOnlyWarns(t *testing.T) {
	complete := "src\\lib.rs - add (line 5): test\nsrc\\lib.rs - double (line 14): test\n\n2 tests, 0 benchmarks\n"
	for name, tc := range map[string]struct {
		runner  *cargoDiscoveryRunner
		doc     int  // doc tests that must be catalogued
		warning bool // whether discovery must say the doc tests could not be listed
	}{
		"listed with file, line and target": {&cargoDiscoveryRunner{docListing: complete}, 2, false},
		"none in the library":               {&cargoDiscoveryRunner{}, 0, false},
		"the listing command fails":         {&cargoDiscoveryRunner{docListing: "error: could not compile\n", docExit: 101}, 0, true},
		"the total disagrees":               {&cargoDiscoveryRunner{docListing: "src/lib.rs - a (line 1): test\n\n5 tests, 0 benchmarks\n"}, 0, true},
	} {
		cfg := domain.ProjectConfig{Version: 1, Name: "fixture", Providers: []domain.Provider{config.CargoProvider()}}
		m, err := manager.New(t.TempDir(), cfg, tc.runner)
		if err != nil {
			t.Fatal(err)
		}
		tests, err := m.Discover(context.Background())
		if err != nil {
			t.Fatalf("%s: a doc-test problem must not fail discovery: %v", name, err)
		}
		docs, unit := 0, 0
		ids := map[string]bool{}
		for _, test := range tests {
			ids[test.ID] = true
			if test.CargoTargetKind != "doc" {
				unit++
				continue
			}
			docs++
			if test.File != `src\lib.rs` || test.Line == 0 || test.Selector != test.FullName || !strings.Contains(test.Module, "doc tests") || test.CargoPackage == "" {
				t.Errorf("%s: incomplete doc test identity: %+v", name, test)
			}
		}
		if unit != 1 || docs != tc.doc || len(ids) != len(tests) {
			t.Errorf("%s: %d unit and %d doc tests (want 1 and %d), %d distinct identities", name, unit, docs, tc.doc, len(ids))
		}
		issues := m.DiscoveryStatus().Issues
		if tc.warning != (len(issues) == 1 && issues[0].Severity == domain.IssueWarning && issues[0].Code == manager.IssueDocTestsUnlisted) || (!tc.warning && len(issues) != 0) {
			t.Errorf("%s: issues %+v", name, issues)
		}
	}
}
