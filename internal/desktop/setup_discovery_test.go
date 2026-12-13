package desktop

import (
	"os"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
)

func TestSetupWithImmediateDiscoveryReturnsAndPersistsTests(t *testing.T) {
	t.Setenv("TESTDESK_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	provider := domain.Provider{
		ID: "fixture", Name: "Fixture", Kind: domain.ProviderCustom, Root: ".", Enabled: true,
		Discover: domain.DiscoverSpec{
			Command: domain.CommandSpec{
				Exe:  os.Args[0],
				Args: []string{"-test.run=TestDiscoveryHelperProcess", "--", "discover"},
				Env:  map[string]string{"GO_WANT_HELPER_PROCESS": "1"},
			},
			Parser: "lines",
		},
		Run: domain.RunSpec{All: domain.CommandSpec{Exe: "fixture"}},
	}
	cfg := domain.ProjectConfig{Version: 1, Name: "fixture", Providers: []domain.Provider{provider}}
	if err := config.Save(root, cfg); err != nil {
		t.Fatal(err)
	}
	mgr, err := manager.New(root, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{managers: map[string]*manager.Manager{root: mgr}, suggestedProjectRoot: root}

	response, err := app.SetupProject(SetupRequest{ProjectRoot: root, AutoDiscover: true})
	if err != nil {
		t.Fatalf("setup with immediate discovery: %v", err)
	}
	if response.DiscoverWarning != "" {
		t.Fatalf("unexpected discovery warning: %q", response.DiscoverWarning)
	}
	if response.Snapshot.TestCount != 2 || len(response.Snapshot.Tests) != 2 {
		t.Fatalf("setup response must present discovered tests: count=%d tests=%d", response.Snapshot.TestCount, len(response.Snapshot.Tests))
	}
	if response.Snapshot.DiscoveryState != "completed" {
		t.Fatalf("discovery state = %q, want completed", response.Snapshot.DiscoveryState)
	}

	// Re-discovery reconciles through the same manager and remains duplicate-free.
	again, err := app.Discover(true)
	if err != nil {
		t.Fatalf("refresh discovery: %v", err)
	}
	if again.Snapshot.TestCount != 2 || len(again.Snapshot.Tests) != 2 {
		t.Fatalf("rediscovery changed the catalog: count=%d tests=%d", again.Snapshot.TestCount, len(again.Snapshot.Tests))
	}
}

func TestDiscoveryHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	_, _ = os.Stdout.WriteString("Fixture.Alpha\nFixture.Beta\n")
	os.Exit(0)
}
