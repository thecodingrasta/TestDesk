package runner

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/thecodingrasta/testdesk/internal/domain"
)

// A selection that was discovered before a TestDesk upgrade may lack identity
// that newer commands need. The command must refuse rather than run something broad.
func TestRenderCommandRefusesSelectionsItCannotAimPrecisely(t *testing.T) {
	cargoTarget := domain.CommandSpec{Exe: "cargo", Args: []string{"test", "{{test.cargoTarget}}", "{{test.selector}}", "--", "--exact"}}
	goTest := domain.CommandSpec{Exe: "go", Args: []string{"test", "{{test.goPackage}}", "-run", "^{{test.selector}}$", "-json"}}
	cargo := domain.Provider{Kind: domain.ProviderCargo}

	tests := []struct {
		name string
		spec domain.CommandSpec
		data TemplateData
		want string
	}{
		{"no executable", domain.CommandSpec{}, TemplateData{}, "executable is empty"},
		{"a Go test without its package", goTest, TemplateData{Test: &domain.TestCase{Selector: "TestX"}}, "Go test package is missing"},
		{"a Go template with no test at all", goTest, TemplateData{}, "Go test package is missing"},
		{"a Cargo target without a test", cargoTarget, TemplateData{Provider: cargo}, "Cargo test target identity is missing"},
		{"a Cargo target with an unknown kind", cargoTarget, TemplateData{Provider: cargo, Test: &domain.TestCase{CargoPackage: "p", CargoTargetKind: "weird", CargoTargetName: "n"}}, "unsupported Cargo test target kind"},
		{"a doc test with no usable name", cargoTarget, TemplateData{Provider: cargo, Test: &domain.TestCase{CargoPackage: "p", CargoTargetKind: "doc", CargoTargetName: "p", Selector: "(line 4)"}}, "doc test identity is incomplete"},
		{"a doc test with no package", cargoTarget, TemplateData{Provider: cargo, Test: &domain.TestCase{CargoTargetKind: "doc", CargoTargetName: "p", Selector: "src/lib.rs - f (line 4)"}}, "identity is missing"},
	}
	for _, test := range tests {
		if _, err := RenderCommand(test.spec, test.data); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v, want %q", test.name, err, test.want)
		}
	}
}

func TestRenderCommandResolvesWorkingDirectoriesAndDotNetLegacyDiscovery(t *testing.T) {
	root := t.TempDir()
	data := TemplateData{ProjectRoot: root, Provider: domain.Provider{Root: "service"}}

	got, err := RenderCommand(domain.CommandSpec{Exe: "tool", WorkingDir: "sub"}, data)
	if err != nil || got.WorkingDir != filepath.Join(root, "sub") {
		t.Fatalf("a relative working directory is under the project: %q %v", got.WorkingDir, err)
	}
	if got, err = RenderCommand(domain.CommandSpec{Exe: "tool"}, data); err != nil || got.WorkingDir != filepath.Join(root, "service") {
		t.Fatalf("no working directory means the provider root: %q %v", got.WorkingDir, err)
	}
	absolute := filepath.Join(root, "elsewhere")
	if got, err = RenderCommand(domain.CommandSpec{Exe: "tool", WorkingDir: absolute}, data); err != nil || got.WorkingDir != absolute {
		t.Fatalf("an absolute working directory is kept: %q %v", got.WorkingDir, err)
	}

	dotnet := domain.CommandSpec{Exe: "dotnet", Args: []string{"test", "{{provider.root}}", "--logger", "trx", "--results-directory", "{{artifact.dir}}"}}
	legacy := TemplateData{ProjectRoot: root, Provider: domain.Provider{Kind: domain.ProviderDotNet}, Test: &domain.TestCase{DotNetNUnitLegacy: true}}
	rendered, err := RenderCommand(dotnet, legacy)
	if err != nil || !strings.HasSuffix(strings.Join(rendered.Args, " "), "NUnit.DisplayName=FullName NUnit.DiscoveryMethod=Legacy") {
		t.Fatalf("legacy NUnit tests need the legacy discovery switch: %v %v", rendered.Args, err)
	}
	if isDigits("") || isDigits("12a") || !isDigits("0042") {
		t.Error("isDigits must accept only non-empty runs of digits")
	}
	if got := canonicalDotNetProject("relative/project.csproj"); got != "relative/project.csproj" {
		t.Fatalf("a relative project path is left alone: %q", got)
	}
	if got := canonicalDotNetProject(filepath.Join(root, "missing.csproj")); got != filepath.Join(root, "missing.csproj") {
		t.Fatalf("a project that cannot be resolved keeps its spelling: %q", got)
	}
}
