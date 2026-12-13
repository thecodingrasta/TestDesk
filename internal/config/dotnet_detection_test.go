package config

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func writeProject(t *testing.T, root string, relative string, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func detectedDotNetProjects(root string) []string {
	var found []string
	for _, provider := range Detect(root).Providers {
		if provider.Kind == "dotnet" {
			found = append(found, provider.Root)
		}
	}
	sort.Strings(found)
	return found
}

const xunitProject = `<Project Sdk="Microsoft.NET.Sdk"><ItemGroup>
<PackageReference Include="Microsoft.NET.Test.Sdk" Version="17.14.1" />
<PackageReference Include="xunit" Version="2.9.3" /></ItemGroup></Project>`

// ParaGit commits 25 empty .csproj files under tests/fixtures. They are not test
// projects, and listing them produced 25 providers that could only ever be empty.
func TestEmptyProjectsUnderTestsAreNotTestProviders(t *testing.T) {
	root := t.TempDir()
	for i := 1; i <= 25; i++ {
		name := "project-" + string(rune('a'+i%26))
		writeProject(t, root, "tests/fixtures/large-monorepo/src/"+name+"/"+name+".csproj", `<Project Sdk="Microsoft.NET.Sdk"></Project>`)
	}
	if found := detectedDotNetProjects(root); len(found) != 0 {
		t.Fatalf("empty fixture projects were detected as test providers: %v", found)
	}
}

// Intellagent mixes real xunit projects with exes and fixtures under tests/.
func TestOnlyProjectsThatReferenceATestFrameworkAreDetected(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root, "tests/Unit/Unit.csproj", xunitProject)
	writeProject(t, root, "tests/Integration/Integration.csproj", `<Project Sdk="Microsoft.NET.Sdk"><ItemGroup><PackageReference Include="NUnit" Version="4.1.0"/></ItemGroup></Project>`)
	writeProject(t, root, "tests/Smoke/Smoke.csproj", `<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><OutputType>Exe</OutputType></PropertyGroup></Project>`)
	writeProject(t, root, "tests/ProbeFixture/ProbeFixture.csproj", `<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><OutputType>Exe</OutputType></PropertyGroup></Project>`)
	writeProject(t, root, "src/App/App.csproj", `<Project Sdk="Microsoft.NET.Sdk"></Project>`)

	found := detectedDotNetProjects(root)
	want := []string{"tests/Integration", "tests/Unit"}
	if len(found) != len(want) || found[0] != want[0] || found[1] != want[1] {
		t.Fatalf("detected %v, want %v", found, want)
	}
}

func TestEveryDotNetTestFrameworkIsRecognised(t *testing.T) {
	for name, reference := range map[string]string{
		"xunit":            `<PackageReference Include="xunit" Version="2.9.3"/>`,
		"xunit v3":         `<PackageReference Include="xunit.v3" Version="1.0.0"/>`,
		"nunit":            `<PackageReference Include="NUnit" Version="4.1.0"/>`,
		"mstest":           `<PackageReference Include="MSTest.TestFramework" Version="3.6.0"/>`,
		"mstest sdk":       `<Project Sdk="MSTest.Sdk/3.6.0"></Project>`,
		"tunit":            `<PackageReference Include="TUnit" Version="0.6.0"/>`,
		"test sdk only":    `<PackageReference Include="Microsoft.NET.Test.Sdk" Version="17.14.1"/>`,
		"testing platform": `<PackageReference Include="Microsoft.Testing.Platform" Version="1.5.0"/>`,
		"IsTestProject":    `<PropertyGroup><IsTestProject>true</IsTestProject></PropertyGroup>`,
	} {
		root := t.TempDir()
		writeProject(t, root, "tests/Case/Case.csproj", `<Project Sdk="Microsoft.NET.Sdk"><ItemGroup>`+reference+`</ItemGroup></Project>`)
		if found := detectedDotNetProjects(root); len(found) != 1 {
			t.Errorf("%s: detected %v", name, found)
		}
	}
}

func TestProjectNamedAsATestProjectIsKept(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root, "Example.Tests/Example.Tests.csproj", `<Project />`)
	if found := detectedDotNetProjects(root); len(found) != 1 {
		t.Fatalf("a project named *Tests* must stay detectable: %v", found)
	}
}

func TestSharedBuildFileMarksOnlyProjectsInTestDirectories(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root, "Directory.Build.props", `<Project><ItemGroup><PackageReference Include="xunit" Version="2.9.3"/></ItemGroup></Project>`)
	writeProject(t, root, "tests/Core/Core.csproj", `<Project Sdk="Microsoft.NET.Sdk"></Project>`)
	writeProject(t, root, "src/Lib/Lib.csproj", `<Project Sdk="Microsoft.NET.Sdk"></Project>`)

	found := detectedDotNetProjects(root)
	if len(found) != 1 || found[0] != "tests/Core" {
		t.Fatalf("detected %v; the shared file applies to the tests/ project only", found)
	}
}

func TestBuildOutputDirectoriesAreIgnored(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root, "tests/Real/Real.csproj", xunitProject)
	writeProject(t, root, "tests/Real/obj/Copy.csproj", xunitProject)
	writeProject(t, root, "tests/Real/bin/Copy.csproj", xunitProject)
	writeProject(t, root, ".hidden/tests/Copy.csproj", xunitProject)
	if found := detectedDotNetProjects(root); len(found) != 1 || found[0] != "tests/Real" {
		t.Fatalf("detected %v", found)
	}
}

func TestGeneratedAndDependencyDirectoriesAreNeverScanned(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root, "tests/Real/Real.csproj", xunitProject)
	for _, dir := range []string{"node_modules/pkg", "TestResults/live-certification/run1/tests", "artifacts/out", "packages/x", "target/debug", "dist", "out"} {
		writeProject(t, root, dir+"/Copy.Tests.csproj", xunitProject)
	}
	if found := detectedDotNetProjects(root); len(found) != 1 || found[0] != "tests/Real" {
		t.Fatalf("generated copies were detected as providers: %v", found)
	}
}
