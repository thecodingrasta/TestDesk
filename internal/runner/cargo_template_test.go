package runner

import (
	"github.com/thecodingrasta/testdesk/internal/config"
	"github.com/thecodingrasta/testdesk/internal/domain"
	"reflect"
	"testing"
)

func TestCargoTargetRenderingRequiresIdentity(t *testing.T) {
	provider := config.CargoProvider()
	tc := domain.TestCase{Selector: "mod::case", CargoPackage: "fixture@0.1.0", CargoTargetKind: "test", CargoTargetName: "integration"}
	command, err := RenderCommand(provider.Run.Test, TemplateData{Provider: provider, Test: &tc})
	want := []string{"test", "--package", "fixture@0.1.0", "--test", "integration", "mod::case", "--", "--exact"}
	if err != nil || !reflect.DeepEqual(command.Args, want) {
		t.Fatalf("command %+v: %v", command.Args, err)
	}
	tc.CargoPackage = ""
	if _, err := RenderCommand(provider.Run.Test, TemplateData{Provider: provider, Test: &tc}); err == nil {
		t.Fatal("stale catalog was accepted")
	}
}

func TestCargoDocTestRunsByAWhitespaceFreeFilterNeverExact(t *testing.T) {
	provider := config.CargoProvider()
	tc := domain.TestCase{Selector: `src\lib.rs - Foo::bar (line 12)`, CargoPackage: "fixture@0.1.0", CargoTargetKind: "doc", CargoTargetName: "fixture"}
	command, err := RenderCommand(provider.Run.Test, TemplateData{Provider: provider, Test: &tc})
	want := []string{"test", "--package", "fixture@0.1.0", "--doc", "--", "Foo::bar"}
	if err != nil || !reflect.DeepEqual(command.Args, want) {
		t.Fatalf("command %+v: %v", command.Args, err)
	}
	tc.CargoPackage = ""
	if _, err := RenderCommand(provider.Run.Test, TemplateData{Provider: provider, Test: &tc}); err == nil {
		t.Fatal("a doc test without a package was accepted")
	}
}

func TestCargoDocFilterPicksTheMostSpecificWhitespaceFreeFragment(t *testing.T) {
	for name, want := range map[string]string{
		`src\lib.rs - add (line 5)`:                         "add",
		"src/lib.rs - Foo::bar (line 12)":                   "Foo::bar",
		"src/lib.rs - (line 3)":                             "src/lib.rs",
		"src/lib.rs - <impl Trait for Foo>::go (line 9)":    "Foo>::go",
		"src/net/client.rs - net::client::Client (line 40)": "net::client::Client",
	} {
		if got := CargoDocFilter(name); got != want {
			t.Errorf("CargoDocFilter(%q) = %q, want %q", name, got, want)
		}
	}
	if got := CargoDocFilter(" - (line 1)"); got != "" {
		t.Errorf("a name with no usable fragment must yield no filter, got %q", got)
	}
}
