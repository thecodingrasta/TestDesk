// Package toolchain resolves external tool installations that the process PATH
// alone cannot be trusted to describe.
//
// The motivating case is .NET: a machine can have a runtime-only `dotnet` first
// on PATH (for example C:\Program Files\dotnet installed by a desktop runtime
// installer) while the SDK lives in another root such as ~/.dotnet. Running
// `dotnet test` through the first host fails with host error 0x8000809b, so every
// .NET provider would report "no tests" although the project is healthy.
package toolchain

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// DotNetHost describes one dotnet installation root.
type DotNetHost struct {
	// Exe is the absolute path of the dotnet executable.
	Exe string
	// Root is the installation directory (DOTNET_ROOT).
	Root string
	// SDKs lists installed SDK versions, ascending.
	SDKs []string
}

// SDKMissingError reports that no installation with an SDK could be found.
type SDKMissingError struct {
	// Searched lists every installation root that was inspected.
	Searched []string
	// RuntimeOnly lists roots that hold a runtime but no SDK.
	RuntimeOnly []string
}

func (e *SDKMissingError) Error() string {
	message := "no .NET SDK was found"
	if len(e.RuntimeOnly) > 0 {
		message += "; only runtimes are installed in " + strings.Join(e.RuntimeOnly, ", ")
	}
	return message
}

// IsSDKMissing reports whether err is, or wraps, an SDKMissingError.
func IsSDKMissing(err error) bool {
	var missing *SDKMissingError
	return errors.As(err, &missing)
}

// Environment supplies the inputs of resolution so tests can control them.
type Environment struct {
	Getenv     func(string) string
	LookPath   func(string) (string, error)
	HomeDir    func() (string, error)
	GOOS       string
	ReadDir    func(string) ([]os.DirEntry, error)
	FileExists func(string) bool
}

// OSEnvironment is the real process environment.
func OSEnvironment() Environment {
	return Environment{
		Getenv:   os.Getenv,
		LookPath: exec.LookPath,
		HomeDir:  os.UserHomeDir,
		GOOS:     runtime.GOOS,
		ReadDir:  os.ReadDir,
		FileExists: func(path string) bool {
			info, err := os.Stat(path)
			return err == nil && !info.IsDir()
		},
	}
}

// ResolveDotNet chooses the dotnet host that should run SDK commands.
//
// Order of preference: an explicit DOTNET_ROOT, the first dotnet on PATH, then
// the well-known installation roots. A candidate qualifies only when it holds at
// least one SDK. The first qualifying candidate wins, so a working PATH is never
// overridden; later candidates are used only to repair a runtime-only PATH.
func ResolveDotNet(env Environment, overrides map[string]string) (DotNetHost, error) {
	exeName := "dotnet"
	if env.GOOS == "windows" {
		exeName = "dotnet.exe"
	}
	seen := map[string]struct{}{}
	var searched, runtimeOnly []string
	consider := func(root string) (DotNetHost, bool) {
		root = strings.TrimSpace(root)
		if root == "" {
			return DotNetHost{}, false
		}
		key := pathKey(canonicalPath(root), env.GOOS)
		if _, duplicate := seen[key]; duplicate {
			return DotNetHost{}, false
		}
		seen[key] = struct{}{}
		exe := filepath.Join(root, exeName)
		if !env.FileExists(exe) {
			return DotNetHost{}, false
		}
		searched = append(searched, root)
		sdks := listSDKs(env, root)
		if len(sdks) == 0 {
			runtimeOnly = append(runtimeOnly, root)
			return DotNetHost{}, false
		}
		return DotNetHost{Exe: exe, Root: root, SDKs: sdks}, true
	}

	lookup := func(name string) string {
		if value, ok := overrides[name]; ok {
			return value
		}
		return env.Getenv(name)
	}
	if host, ok := consider(lookup("DOTNET_ROOT")); ok {
		return host, nil
	}
	if path, err := env.LookPath("dotnet"); err == nil {
		// PATH entries may be shims or symlinks; resolve to the real installation.
		if resolved, resolveErr := filepath.EvalSymlinks(path); resolveErr == nil {
			path = resolved
		}
		if host, ok := consider(filepath.Dir(path)); ok {
			return host, nil
		}
	}
	for _, root := range wellKnownRoots(env) {
		if host, ok := consider(root); ok {
			return host, nil
		}
	}
	return DotNetHost{}, &SDKMissingError{Searched: searched, RuntimeOnly: runtimeOnly}
}

func wellKnownRoots(env Environment) []string {
	var roots []string
	if home, err := env.HomeDir(); err == nil && home != "" {
		roots = append(roots, filepath.Join(home, ".dotnet"))
	}
	switch env.GOOS {
	case "windows":
		for _, name := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
			if base := env.Getenv(name); base != "" {
				roots = append(roots, filepath.Join(base, "dotnet"))
			}
		}
	case "darwin":
		roots = append(roots, "/usr/local/share/dotnet", "/opt/homebrew/opt/dotnet/libexec", "/opt/homebrew/share/dotnet")
	default:
		roots = append(roots, "/usr/share/dotnet", "/usr/lib/dotnet", "/usr/local/share/dotnet", "/opt/dotnet")
	}
	return roots
}

// listSDKs reads sdk/<version>/dotnet.dll entries; no process is started, so the
// check is cheap enough to repeat before every command.
func listSDKs(env Environment, root string) []string {
	entries, err := env.ReadDir(filepath.Join(root, "sdk"))
	if err != nil {
		return nil
	}
	var versions []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if env.FileExists(filepath.Join(root, "sdk", entry.Name(), "dotnet.dll")) {
			versions = append(versions, entry.Name())
		}
	}
	sort.Strings(versions)
	return versions
}

// canonicalPath returns the real spelling of a directory. One installation can
// be reached as C:\Users\RUNNER~1\... and C:\Users\runneradmin\... on Windows,
// or as /var/... and /private/var/... on macOS, and must be counted once.
func canonicalPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

func pathKey(path string, goos string) string {
	clean := filepath.Clean(path)
	if goos == "windows" || goos == "darwin" {
		return strings.ToLower(clean)
	}
	return clean
}

type cachedHost struct {
	host    DotNetHost
	err     error
	expires time.Time
}

var (
	hostCacheMu sync.Mutex
	hostCache   *cachedHost
)

// hostCacheTTL bounds how long a resolution is reused. Installing an SDK while
// TestDesk is open is picked up within this window without a restart.
const hostCacheTTL = 20 * time.Second

// CachedDotNet resolves with the real environment and caches the answer briefly.
// Commands that carry their own DOTNET_ROOT bypass the cache.
func CachedDotNet(overrides map[string]string) (DotNetHost, error) {
	if len(overrides) > 0 {
		if _, ok := overrides["DOTNET_ROOT"]; ok {
			return ResolveDotNet(OSEnvironment(), overrides)
		}
	}
	hostCacheMu.Lock()
	defer hostCacheMu.Unlock()
	if hostCache != nil && time.Now().Before(hostCache.expires) {
		return hostCache.host, hostCache.err
	}
	host, err := ResolveDotNet(OSEnvironment(), nil)
	hostCache = &cachedHost{host: host, err: err, expires: time.Now().Add(hostCacheTTL)}
	return host, err
}

// IsDotNetExecutable reports whether exe names the dotnet host by bare name.
func IsDotNetExecutable(exe string) bool {
	base := strings.ToLower(filepath.Base(exe))
	if base != "dotnet" && base != "dotnet.exe" {
		return false
	}
	// A path-qualified dotnet is an explicit user choice and is left alone.
	return filepath.Base(exe) == exe
}

// sdkCommands are the dotnet subcommands implemented by the SDK. Anything else
// (`dotnet app.dll`, `dotnet --info`, `dotnet --list-runtimes`) is served by the
// host alone and must keep working on a runtime-only machine.
var sdkCommands = map[string]struct{}{
	"test": {}, "build": {}, "run": {}, "restore": {}, "publish": {}, "pack": {},
	"msbuild": {}, "clean": {}, "vstest": {}, "format": {}, "watch": {}, "tool": {},
	"nuget": {}, "new": {}, "sln": {}, "add": {}, "remove": {}, "list": {}, "store": {},
	"workload": {}, "dev-certs": {}, "user-secrets": {}, "fsi": {}, "package": {}, "reference": {},
}

// NeedsSDK reports whether args start with a subcommand that requires an SDK.
func NeedsSDK(args []string) bool {
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "[") {
			// Leading host options such as `-d` or `--diagnostics` precede the verb.
			continue
		}
		_, ok := sdkCommands[strings.ToLower(arg)]
		return ok
	}
	return false
}

// DescribeSDKMissing renders the actionable explanation shown to users.
func DescribeSDKMissing(err error) (summary string, hint string) {
	var missing *SDKMissingError
	if !errors.As(err, &missing) {
		return "", ""
	}
	summary = ".NET SDK not found"
	if len(missing.RuntimeOnly) > 0 {
		hint = fmt.Sprintf("Only the .NET runtime is installed (%s). Install a .NET SDK from https://dot.net, or set DOTNET_ROOT to an installation that includes one.", strings.Join(missing.RuntimeOnly, ", "))
		return summary, hint
	}
	hint = "Install a .NET SDK from https://dot.net, or set DOTNET_ROOT to an installation that includes one."
	return summary, hint
}
