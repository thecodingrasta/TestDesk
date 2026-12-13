package desktop

import (
	"context"
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/runner"
)

type discoveryOutcomeRunner struct{}

func (discoveryOutcomeRunner) Run(_ context.Context, cmd domain.CommandSpec, _ func(runner.Event)) (runner.Result, error) {
	if cmd.Exe == "bad-discovery" {
		return runner.Result{ExitCode: 1, Stderr: "provider unavailable"}, nil
	}
	return runner.Result{Stdout: "Fixture.Alpha\nFixture.Beta\n"}, nil
}

func TestDiscoverPresentsSuccessfulTestsWhenAnotherProviderFails(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	providers := []domain.Provider{
		{
			ID: "good", Name: "Good provider", Kind: domain.ProviderCustom, Enabled: true,
			Discover: domain.DiscoverSpec{Command: domain.CommandSpec{Exe: "good-discovery"}, Parser: "lines"},
			Run:      domain.RunSpec{All: domain.CommandSpec{Exe: "good-run"}},
		},
		{
			ID: "bad", Name: "Bad provider", Kind: domain.ProviderCustom, Enabled: true,
			Discover: domain.DiscoverSpec{Command: domain.CommandSpec{Exe: "bad-discovery"}, Parser: "lines"},
			Run:      domain.RunSpec{All: domain.CommandSpec{Exe: "bad-run"}},
		},
	}
	mgr, err := manager.New(root, domain.ProjectConfig{Version: 1, Name: "mixed", Providers: providers}, discoveryOutcomeRunner{})
	if err != nil {
		t.Fatal(err)
	}
	app := &App{projectRoot: root, managers: map[string]*manager.Manager{root: mgr}}

	response, err := app.Discover(true)
	if err != nil {
		t.Fatalf("partial discovery must still return the usable workspace: %v", err)
	}
	if response.ProjectRoot != root {
		t.Fatalf("response lost its project identity: %q", response.ProjectRoot)
	}
	if response.Snapshot.TestCount != 2 || len(response.Snapshot.Tests) != 2 {
		t.Fatalf("successful provider tests were not presented: %+v", response.Snapshot)
	}
	if response.Snapshot.DiscoveryState != "partial" {
		t.Fatalf("partial discovery must be distinguishable: %q", response.Snapshot.DiscoveryState)
	}
	if !strings.Contains(response.Warning, "bad") {
		t.Fatalf("provider failure was not surfaced: %q", response.Warning)
	}
	if status := mgr.DiscoveryStatus(); status.Outcome != "partial" || status.ProviderFailures != 1 || status.SucceededProvider != 1 || status.TestCount != 2 {
		t.Fatalf("unexpected discovery status: %+v", status)
	}
}
