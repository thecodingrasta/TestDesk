package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"github.com/thecodingrasta/testdesk/internal/manager"
	"github.com/thecodingrasta/testdesk/internal/prefs"
	"github.com/thecodingrasta/testdesk/internal/store"
)

func switchFixture(tb testing.TB, projects int, testsPerProject int) *App {
	tb.Helper()
	tb.Setenv("TESTDESK_CONFIG_HOME", tb.TempDir())
	app := &App{managers: map[string]*manager.Manager{}}
	for p := 0; p < projects; p++ {
		root := filepath.Join(tb.TempDir(), fmt.Sprintf("project-%d", p))
		if err := os.MkdirAll(root, 0o755); err != nil {
			tb.Fatal(err)
		}
		provider := domain.Provider{
			ID: "fixture", Name: "Fixture", Kind: domain.ProviderCustom, Root: ".", Enabled: true,
			Discover: domain.DiscoverSpec{Command: domain.CommandSpec{Exe: "fixture"}, Parser: "lines"},
			Run:      domain.RunSpec{All: domain.CommandSpec{Exe: "fixture"}},
		}
		cfg := domain.ProjectConfig{Version: 1, Name: fmt.Sprintf("project-%d", p), Providers: []domain.Provider{provider}}
		if err := config.Save(root, cfg); err != nil {
			tb.Fatal(err)
		}
		tests := make([]domain.TestCase, testsPerProject)
		for i := range tests {
			tests[i] = domain.TestCase{
				ID: fmt.Sprintf("id-%d", i), ProviderID: "fixture", ProviderName: "Fixture",
				ProviderKind: domain.ProviderCustom, Name: fmt.Sprintf("Test%04d", i),
				FullName: fmt.Sprintf("Fixture.Test%04d", i), Selector: fmt.Sprintf("Fixture.Test%04d", i),
				DiscoveredAt: time.Now(),
			}
		}
		if err := store.New(root, cfg.Workspace).SaveCatalog(tests); err != nil {
			tb.Fatal(err)
		}
		if _, err := prefs.UpsertProject(root, cfg.Name); err != nil {
			tb.Fatal(err)
		}
	}
	return app
}

func TestSwitchProjectReturnsRequestedProjectAndCachedState(t *testing.T) {
	app := switchFixture(t, 4, 25)
	projects := app.ListProjects()
	if len(projects) != 4 {
		t.Fatalf("ListProjects returned %d entries, want 4", len(projects))
	}
	for _, project := range projects {
		if project.ConfigurationState != "valid" || project.ProviderCount != 1 {
			t.Fatalf("project entry did not use its saved configuration: %+v", project)
		}
	}
	for _, project := range projects {
		response, err := app.SwitchProject(project.Root, true)
		if err != nil {
			t.Fatalf("switch to %s: %v", project.Root, err)
		}
		if response.ProjectRoot != project.Root {
			t.Fatalf("switch returned project root %q, want %q", response.ProjectRoot, project.Root)
		}
		if response.Snapshot.TestCount != 25 || len(response.Snapshot.Tests) != 25 {
			t.Fatalf("switch returned stale catalog state: %+v", response.Snapshot)
		}
	}
	for _, project := range app.ListProjects() {
		if project.TestCount != 25 {
			t.Fatalf("loaded project did not report its catalog size: %+v", project)
		}
	}
}

func BenchmarkSwitchProjectWarm(b *testing.B) {
	app := switchFixture(b, 5, 2000)
	projects := app.ListProjects()
	if len(projects) == 0 {
		b.Fatal("no fixture projects")
	}
	for _, project := range projects {
		if _, err := app.SwitchProject(project.Root, true); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		project := projects[i%len(projects)]
		if _, err := app.SwitchProject(project.Root, true); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStartupState(b *testing.B) {
	app := switchFixture(b, 5, 2000)
	projects := app.ListProjects()
	if _, err := app.SwitchProject(projects[0].Root, true); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = app.currentStartupState()
	}
}
