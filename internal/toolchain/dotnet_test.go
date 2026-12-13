package toolchain

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// installation lays out a dotnet root. A root with no SDK versions models a
// runtime-only installation such as the one that broke discovery.
func installation(t *testing.T, root string, sdks ...string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "shared", "Microsoft.NETCore.App", "10.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dotnet.exe"), []byte("host"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, version := range sdks {
		dir := filepath.Join(root, "sdk", version)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "dotnet.dll"), []byte("sdk"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// sameDirectory compares two spellings of one directory. The PATH candidate is
// resolved to its real location, while a test directory may be spelled through
// an 8.3 short name (Windows) or a symlink such as /var (macOS).
func sameDirectory(t *testing.T, got, want string) bool {
	t.Helper()
	realGot, err := filepath.EvalSymlinks(got)
	if err != nil {
		t.Fatal(err)
	}
	realWant, err := filepath.EvalSymlinks(want)
	if err != nil {
		t.Fatal(err)
	}
	return strings.EqualFold(realGot, realWant)
}

func testEnvironment(home string, pathRoot string, vars map[string]string) Environment {
	env := OSEnvironment()
	env.GOOS = "windows"
	env.HomeDir = func() (string, error) { return home, nil }
	env.Getenv = func(name string) string { return vars[name] }
	env.LookPath = func(string) (string, error) {
		if pathRoot == "" {
			return "", exec.ErrNotFound
		}
		return filepath.Join(pathRoot, "dotnet.exe"), nil
	}
	return env
}

func TestRuntimeOnlyPathIsRepairedFromAnotherInstallation(t *testing.T) {
	base := t.TempDir()
	programFiles := installation(t, filepath.Join(base, "Program Files", "dotnet"))
	userRoot := installation(t, filepath.Join(base, "home", ".dotnet"), "10.0.404", "11.0.100")
	env := testEnvironment(filepath.Join(base, "home"), programFiles, map[string]string{"ProgramFiles": filepath.Join(base, "Program Files")})

	host, err := ResolveDotNet(env, nil)
	if err != nil {
		t.Fatalf("an SDK exists in %s but resolution failed: %v", userRoot, err)
	}
	if !strings.EqualFold(host.Root, userRoot) {
		t.Fatalf("resolved %s, want the installation that has the SDK (%s)", host.Root, userRoot)
	}
	if len(host.SDKs) != 2 || host.SDKs[1] != "11.0.100" {
		t.Fatalf("SDKs = %v", host.SDKs)
	}
}

func TestWorkingPathIsNeverOverridden(t *testing.T) {
	base := t.TempDir()
	onPath := installation(t, filepath.Join(base, "path-dotnet"), "9.0.100")
	installation(t, filepath.Join(base, "home", ".dotnet"), "11.0.100")
	env := testEnvironment(filepath.Join(base, "home"), onPath, nil)

	host, err := ResolveDotNet(env, nil)
	if err != nil || !sameDirectory(t, host.Root, onPath) {
		t.Fatalf("host = %+v, err = %v; a PATH dotnet that has an SDK must be kept", host, err)
	}
}

func TestExplicitDotNetRootWins(t *testing.T) {
	base := t.TempDir()
	onPath := installation(t, filepath.Join(base, "path-dotnet"), "9.0.100")
	chosen := installation(t, filepath.Join(base, "chosen"), "10.0.100")
	env := testEnvironment(filepath.Join(base, "home"), onPath, map[string]string{"DOTNET_ROOT": chosen})

	host, err := ResolveDotNet(env, nil)
	if err != nil || !strings.EqualFold(host.Root, chosen) {
		t.Fatalf("host = %+v, err = %v; DOTNET_ROOT must be honoured", host, err)
	}

	// A provider-level override outranks the process environment.
	override := installation(t, filepath.Join(base, "override"), "8.0.100")
	host, err = ResolveDotNet(env, map[string]string{"DOTNET_ROOT": override})
	if err != nil || !strings.EqualFold(host.Root, override) {
		t.Fatalf("host = %+v, err = %v; a command-level DOTNET_ROOT must win", host, err)
	}
}

func TestMissingSDKReportsWhereOnlyRuntimesWereFound(t *testing.T) {
	base := t.TempDir()
	runtimeOnly := installation(t, filepath.Join(base, "Program Files", "dotnet"))
	env := testEnvironment(filepath.Join(base, "home"), runtimeOnly, map[string]string{"ProgramFiles": filepath.Join(base, "Program Files")})

	_, err := ResolveDotNet(env, nil)
	if err == nil {
		t.Fatal("resolved a host although no installation has an SDK")
	}
	if !IsSDKMissing(err) {
		t.Fatalf("error %T is not an SDK-missing error", err)
	}
	var missing *SDKMissingError
	if !errors.As(err, &missing) || len(missing.RuntimeOnly) != 1 || !sameDirectory(t, missing.RuntimeOnly[0], runtimeOnly) {
		t.Fatalf("runtime-only roots not reported: %+v", missing)
	}
	summary, hint := DescribeSDKMissing(err)
	if summary != ".NET SDK not found" || !strings.Contains(hint, "runtime") || !strings.Contains(hint, "DOTNET_ROOT") {
		t.Fatalf("explanation is not actionable: %q / %q", summary, hint)
	}
}

func TestNoDotNetAtAllIsAnSDKMissingError(t *testing.T) {
	base := t.TempDir()
	env := testEnvironment(filepath.Join(base, "home"), "", nil)
	if _, err := ResolveDotNet(env, nil); !IsSDKMissing(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestSDKDirectoryWithoutHostLibraryDoesNotCount(t *testing.T) {
	base := t.TempDir()
	root := installation(t, filepath.Join(base, "dotnet"))
	// A leftover, half-removed SDK directory must not make the root look usable.
	if err := os.MkdirAll(filepath.Join(root, "sdk", "10.0.1"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := testEnvironment(filepath.Join(base, "home"), root, nil)
	if _, err := ResolveDotNet(env, nil); !IsSDKMissing(err) {
		t.Fatalf("an empty sdk directory was accepted: %v", err)
	}
}

func TestOnlySDKSubcommandsNeedAnSDK(t *testing.T) {
	for args, want := range map[string]bool{
		"test . --list-tests --nologo":    true,
		"build -c Release":                true,
		"-d test .":                       true,
		"--diagnostics build":             true,
		"TEST .":                          true,
		"--info":                          false,
		"--list-runtimes":                 false,
		"--list-sdks":                     false,
		"app.dll --flag":                  false,
		"exec app.dll":                    false,
		"":                                false,
		"--version":                       false,
		"vstest result.dll":               true,
		"tool run dotnet-reportgenerator": true,
		"/abs/path/runner.dll test":       false,
		"some-global-tool test":           false,
	} {
		if got := NeedsSDK(strings.Fields(args)); got != want {
			t.Errorf("NeedsSDK(%q) = %t, want %t", args, got, want)
		}
	}
}

func TestOnlyBareDotNetIsRewritten(t *testing.T) {
	for exe, want := range map[string]bool{
		"dotnet":                  true,
		"dotnet.exe":              true,
		"DOTNET.EXE":              true,
		`C:\tools\dotnet.exe`:     false,
		"/opt/dotnet/dotnet":      false,
		"./dotnet":                false,
		"dotnet-script":           false,
		"go":                      false,
		"":                        false,
		"dotnet.exe.config":       false,
		"my-dotnet":               false,
		`C:\Program Files\dotnet`: false,
	} {
		if got := IsDotNetExecutable(exe); got != want {
			t.Errorf("IsDotNetExecutable(%q) = %t, want %t", exe, got, want)
		}
	}
}
