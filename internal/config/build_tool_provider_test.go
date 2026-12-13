package config

import (
	"reflect"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

func TestMavenAndGradleProvidersAreSourceScannedAndRunOneTestAtATime(t *testing.T) {
	for _, provider := range []domain.Provider{MavenProvider(), GradleProvider()} {
		if provider.Discover.Parser != "junit-source" || !provider.Discover.Command.IsZero() {
			t.Errorf("%s: discovery %+v", provider.ID, provider.Discover)
		}
		if provider.Run.All.IsZero() || provider.Run.Test.IsZero() || provider.Results.Format != "junit-modules" {
			t.Errorf("%s: run %+v results %+v", provider.ID, provider.Run, provider.Results)
		}
	}
}

func TestGradleUsesTheWrapperOnlyWhenTheProjectShipsOne(t *testing.T) {
	without := t.TempDir()
	writeProject(t, without, "build.gradle.kts", "plugins { java }\n")
	if exe := Detect(without).Providers[0].Run.All.Exe; exe != "gradle" {
		t.Errorf("no wrapper: %q", exe)
	}
	with := t.TempDir()
	writeProject(t, with, "build.gradle.kts", "plugins { java }\n")
	writeProject(t, with, "gradlew", "#!/bin/sh\n")
	writeProject(t, with, "gradlew.bat", "@echo off\n")
	if exe := Detect(with).Providers[0].Run.All.Exe; exe != GradleProvider().Run.All.Exe {
		t.Errorf("wrapper present: %q", exe)
	}
}

func TestEarlierGeneratedBuildToolProvidersAreUpgradedAndEditedOnesAreNot(t *testing.T) {
	legacyMaven := domain.Provider{ID: "maven", Kind: domain.ProviderMaven, Enabled: true, Root: ".",
		Discover: domain.DiscoverSpec{Parser: "none"},
		Run:      domain.RunSpec{All: domain.CommandSpec{Exe: "mvn", Args: []string{"test"}, TimeoutSeconds: 1800}},
		Results:  domain.ResultSpec{Format: "junit-dir", Path: "target/surefire-reports"}}
	upgraded := migrateLegacyBuildToolProvider(legacyMaven)
	if upgraded.Discover.Parser != "junit-source" || upgraded.Run.Test.IsZero() || upgraded.Results.Format != "junit-modules" {
		t.Fatalf("not upgraded: %+v", upgraded)
	}
	if again := migrateLegacyBuildToolProvider(upgraded); !reflect.DeepEqual(again, upgraded) {
		t.Fatal("migration must be idempotent")
	}

	legacyGradle := domain.Provider{ID: "gradle", Kind: domain.ProviderGradle, Enabled: true, Root: ".",
		Discover: domain.DiscoverSpec{Parser: "none"},
		Run:      domain.RunSpec{All: domain.CommandSpec{Exe: "gradlew.bat", Args: []string{"test"}, TimeoutSeconds: 1800}},
		Results:  domain.ResultSpec{Format: "junit-dir", Path: "build/test-results/test"}}
	if got := migrateLegacyBuildToolProvider(legacyGradle); got.Run.All.Exe != "gradlew.bat" || got.Discover.Parser != "junit-source" {
		t.Fatalf("the executable the user already had is kept: %+v", got)
	}

	edited := legacyMaven
	edited.Run.All.Args = []string{"verify", "-Pci"}
	if got := migrateLegacyBuildToolProvider(edited); !reflect.DeepEqual(got, edited) {
		t.Fatal("a provider the user changed must be left alone")
	}
	custom := legacyMaven
	custom.Discover = domain.DiscoverSpec{Parser: "lines", Command: domain.CommandSpec{Exe: "my-lister"}}
	if got := migrateLegacyBuildToolProvider(custom); !reflect.DeepEqual(got, custom) {
		t.Fatal("a provider with its own discovery must be left alone")
	}
	other := domain.Provider{ID: "x", Kind: domain.ProviderGo}
	if got := migrateLegacyBuildToolProvider(other); !reflect.DeepEqual(got, other) {
		t.Fatal("other kinds are untouched")
	}
}

func TestNormaliseUpgradesAStoredLegacyMavenProvider(t *testing.T) {
	cfg := Normalise(t.TempDir(), domain.ProjectConfig{Version: 1, Providers: []domain.Provider{{
		ID: "maven", Kind: domain.ProviderMaven, Enabled: true,
		Discover: domain.DiscoverSpec{Parser: "none"},
		Run:      domain.RunSpec{All: domain.CommandSpec{Exe: "mvn", Args: []string{"test"}}},
		Results:  domain.ResultSpec{Format: "junit-dir", Path: "target/surefire-reports"},
	}}})
	if cfg.Providers[0].Discover.Parser != "junit-source" {
		t.Fatalf("%+v", cfg.Providers[0])
	}
	if err := Validate(cfg); err != nil {
		t.Fatal(err)
	}
}

func TestEarlierGeneratedCypressProviderIsUpgradedAndEditedOneIsNot(t *testing.T) {
	legacy := domain.Provider{ID: "cypress", Kind: domain.ProviderCypress, Enabled: true, Root: ".",
		Discover: domain.DiscoverSpec{Parser: "none"},
		Run:      domain.RunSpec{All: domain.CommandSpec{Exe: "npx", Args: []string{"cypress", "run", "--reporter", "junit", "--reporter-options", "mochaFile={{artifact.path}}"}, TimeoutSeconds: 1800}},
		Results:  domain.ResultSpec{Format: "junit", Path: "{{artifact.path}}"}}
	upgraded := migrateLegacyCypressProvider(legacy)
	if upgraded.Discover.Parser != "cypress-specs" || upgraded.Run.Test.IsZero() || upgraded.Results.Format != "junit-dir" {
		t.Fatalf("not upgraded: %+v", upgraded)
	}
	if !reflect.DeepEqual(migrateLegacyCypressProvider(upgraded), upgraded) {
		t.Fatal("migration must be idempotent")
	}
	edited := legacy
	edited.Run.All.Args = append(append([]string(nil), legacy.Run.All.Args...), "--browser", "chrome")
	if !reflect.DeepEqual(migrateLegacyCypressProvider(edited), edited) {
		t.Fatal("a provider the user changed must be left alone")
	}
	for _, arg := range CypressProvider().Run.All.Args {
		if arg == "mochaFile={{artifact.path}}" {
			t.Fatal("every spec of one run would overwrite the same report")
		}
	}
}
