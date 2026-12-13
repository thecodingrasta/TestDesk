# Contributing

Thanks for helping. Bug reports, fixes, new test-tool support, doc corrections and "this confused me" are all useful, and nothing is too small.

## Easiest ways to help

- **Try TestDesk on a Mac.** Nobody on the project owns one. Install a [release](https://github.com/thecodingrasta/TestDesk/releases), run it on a real project and file a [compatibility report](https://github.com/thecodingrasta/TestDesk/issues/new?template=compatibility_report.yml) with your macOS version and chip. Working and broken are both useful.
- **Try a test tool we haven't tested.** The [provider table](docs/PROVIDERS.md) lists which ones. Tell us how discovery, running a single test and diagnostics behaved.
- **Report a bug** with the [issue form](https://github.com/thecodingrasta/TestDesk/issues/new/choose). Include your TestDesk version, OS and chip, and the smallest project that reproduces it.
- **Fix the docs** when something is wrong, missing or unclear.

For vulnerabilities, use [SECURITY.md](SECURITY.md) instead of a public issue. Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).

## Add support for a test tool

This is the most useful change you can make, and it is a well-worn path. The ten real projects in `internal/manager/testdata/corpus` are the bar: for each, the number of tests TestDesk lists was taken from the framework's own tooling, and a test that is listed but never reported stays `unknown`.

Start from the nearest existing tool and do these in order.

1. **Find out how the tool lists and selects tests, and what it reports.** Use its own commands, not a guess from the source. Write down how many tests a small project has, and which pass, fail and skip. If the tool cannot list tests, say how you will find them (Jest, Vitest, Cypress, Cargo doc tests, Maven and Gradle each needed their own approach, described in the [provider reference](docs/PROVIDERS.md#how-each-framework-is-listed)). If you can only guess by reading source, say what you cannot see.
2. **Try it as a custom provider first.** A provider in `testdesk.json` is a discovery command with a [parser](docs/PROVIDERS.md#discovery-parsers), a run command for everything, one for a single test, and a [result format](docs/PROVIDERS.md#result-formats). If your tool prints names one per line and writes JUnit XML, no code is needed, and the configuration is a good start for the documentation.
3. **Add a built-in provider when a template is worth sharing.** A kind goes in `internal/domain`, its detection and generated commands in `internal/config/config.go`, a parser in `internal/discovery`, a result reader in `internal/results`, and anything the tool needs beyond one command (a second discovery pass, source scanning, a generated file) in `internal/manager` or `internal/sourcescan`. Detection must look for the tool's own configuration, and never for build output.
4. **Add a corpus project.** Put a small real project in `internal/manager/testdata/corpus/<name>` with a `corpus.json` that records the counts from the tool itself and a note on how you measured them. A project with passing, failing and skipped tests, a parameterized test and a name that needs quoting is worth ten that pass. `TESTDESK_REAL_CORPUS=1 go test ./internal/manager -run TestCorpus -count=1 -v` must list the exact count, account for every test after a full run, and pass the single-test check.
5. **Test the unhappy paths.** Missing and malformed reports, a test that fails to load, two tests with the same name, a path with spaces, a timeout, and a run that is cancelled. A parser fixture on its own does not show that a framework works.
6. **Write down the limits.** Add the tool to the table in [docs/PROVIDERS.md](docs/PROVIDERS.md) with the versions and platforms you ran, and say plainly what it cannot see. A limit that is written down is a feature. One that is not is a bug.

Open a draft pull request early if you want a second opinion on the approach. Ask in an issue first if you are unsure whether a tool fits.

## Set up to change code

You need Go (version in `go.mod`), Node.js 22+, Python 3.12+ and the Wails CLI at the version `go.mod` pins. Platform libraries and exact build commands are in [INSTALL.md](docs/INSTALL.md#build-from-source-advanced). The frontend is plain JavaScript, HTML and CSS with no npm install.

Run the checks the same way CI does:

```bash
bash scripts/validate.sh        # Linux and macOS
```
```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/validate.ps1   # Windows
```

They cover formatting, `go vet`, Go and frontend tests, documentation links, agent-asset drift and version strings. On Linux they use the `webkit2_41` build tag. Use focused `go test` runs while you work and the full script before you open a pull request. `python scripts/package.py` builds the same native package a release ships.

The sample project in `examples/sample-project` uses simulated providers, so you can try TestDesk without installing every framework. It isn't evidence that a real runner works.

Tests against real frameworks are opt-in through `TESTDESK_REAL_*` variables. CI runs them for Cargo, .NET, Jest and Vitest, and runs a corpus of ten real projects (`TESTDESK_REAL_CORPUS=1`, which also needs Java 17, Maven, Gradle, Python and the Cypress system libraries on Linux; a missing tool fails the corpus rather than skipping it). To run them yourself, install Rust with a working linker, .NET 8 and 10, Node.js 22 and npm 11.6.2, then:

```bash
python scripts/prepare_provider_tests.py --root <new-empty-directory>
```

Add `<that directory>/node/node_modules/.bin` to PATH. Set `TESTDESK_REAL_CARGO_TESTS=1`, `TESTDESK_REAL_DOTNET_TESTS=1`, and point `TESTDESK_JEST_INSTALL` and `TESTDESK_VITEST_FIXTURE` at its `node` folder. Then run `go test ./internal/manager -count=1 -timeout=25m`, and add `TESTDESK_REAL_CORPUS=1 go test ./internal/manager -run TestCorpus -count=1 -timeout=50m` for the corpus. On Windows, use a Visual C++ developer shell. The script installs test tools into that directory and fills your user NuGet cache. Pass `--npm-cli path/to/npm-cli.js` to use a separate npm.

## Guidelines

- Keep changes focused and keep existing custom provider configurations working.
- Format Go with `gofmt`. Test the change, including failure and cancellation paths where they matter.
- Keep result evidence and test identity intact. A command that exits 0 doesn't prove the selected test ran.
- Update user documentation when commands, configuration or behaviour change.
- Keep binaries, caches, logs, local preferences, screenshots and private notes out of Git. `python scripts/check_repository.py` and `git diff --check` catch most of it.

## Changing the interface

Read [interface rules](docs/DESIGN.md) first. It sets the window and layout rules, and a script checks them. After a change to internal/desktop/assets/ or the window code:

```bash
node scripts/ui-audit/audit.cjs            # layout, overlap, clipping, target size and names at every window size
node scripts/screenshots/capture.cjs --check
```

Add a screen to the audit when you add a screen, and check that the audit still fails on a deliberately broken layout (the document shows how). Look at the real window at its default and minimum sizes before you open a pull request, because the audit stands in for a display and does not replace one.

The compact controller and the manager's status handling also have a browser journey. It loads the real page against a faked backend and checks what a person would see, in every browser it finds:

```bash
node internal/desktop/testdata/widget_browser_journey.cjs
```

It tries Firefox first, then a Chromium-family browser (the Playwright headless shell, Chrome or Chromium). Microsoft Edge is used only when `TESTDESK_BROWSER_PATH` names it. With no browser installed it says so and exits 0. CI runs it on Linux, Windows and macOS.

## Coverage

The [Coverage workflow](docs/RELEASING.md) measures Go statement coverage on Linux with every real-tool test enabled and feeds the README badge. To measure locally:

```bash
go test ./... -count=1 -covermode=atomic -coverprofile=coverage.out -coverpkg=./internal/...,./cmd/...,./tools/...,./scripts/...
python scripts/coverage_report.py coverage.out --top 20
python scripts/coverage_functions.py coverage.out --top 20 --path internal/manager
```

`coverage_report.py` counts statements in the profile itself because `go tool cover -func` leaves out files behind build tags. A local run without the real tools reports less than CI. Windows-only and macOS-only files count only on their own platform. Add tests that assert behaviour; a test that only executes lines does not count as coverage worth having. `scripts/coverage_floor.txt` is the enforced minimum and only goes up.

Windows, Linux and macOS run the same checks in CI: the Go and JavaScript suites, the race detector, the packaged desktop started and driven over MCP (on Linux under a virtual display), the multi-project stability check, the layout audit and the browser journey. A change to a platform-specific file (`*_windows.go`, `*_darwin.go`, `tray_*.go`, `notify_*.go`) should come with a test that runs on the other platforms for the part that is not platform-specific, as `tray_actions_test.go` does for the tray menu.

A new provider needs tests for discovery, exact selection, passing, failing and skipped outcomes, missing or malformed reports, and paths with spaces. Say which framework versions and platforms you ran. A parser fixture alone doesn't show a framework works.

Agent assets are generated from `internal/agents/skills.go`. After changing them, run `go run ./scripts/sync-agent-assets`. Add `-check` to see drift without writing files.

## Pull requests

Use the pull request template. Describe the problem, the fix, what you ran and what you couldn't run (for instance, "no Mac available"). Leave out credentials, personal paths, generated packages and unrelated cleanup.

Contributions are licensed under [GPL-3.0](LICENSE). Check [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) before adding or copying third-party material.

Maintainers: see [Releases](docs/RELEASING.md).
