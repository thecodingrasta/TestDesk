# Changelog

This file records user-visible changes and release-process changes. Release steps are in [docs/RELEASING.md](docs/RELEASING.md).

## 1.46.0

- **Go projects with a failing `TestMain` gate list their tests.** `go test -list` exits non-zero when a package's `TestMain` refuses to run, yet it still prints the names. Discovery now keeps those names and reports the package as a warning. A package that fails to build, or lists nothing, remains an error. A project with 417 tests showed 0.
- **.NET discovery finds the SDK.** When the `dotnet` on `PATH` has runtimes but no SDK, SDK commands (`test`, `build`) now run through a `dotnet` that has one: `DOTNET_ROOT`, then `PATH`, then the standard install locations. Previously every provider failed with host error `0x8000809b`. The .NET row parser also no longer drops tests whose names contain words such as `error:` or invisible characters; a solution with 14,742 tests now lists exactly the number the tools report.
- Generated folders (`node_modules`, `TestResults`, `artifacts`, `bin`, `obj` and similar) are skipped, and a provider is detected only from test-framework evidence, so build output no longer appears as phantom providers.
- **Discovery problems are no longer a wall of text.** Problems are classified, grouped and saved to `.testdesk/discovery.json`, with the provider, a hint and the tool's own output. MCP (`testdesk_discover`, snapshot) and the CLI return the same structured `issues`, and a notice (a provider listed its tests but something deserves attention) is reported as a warning without failing discovery.
- **Whole-provider Playwright and pytest runs use one process** instead of one per test (a 138-test Playwright project went from 383 s to 8 s, a 105-test pytest project from 136 s to 15 s). Each result is matched by identity (Playwright project, file and title; pytest node id), and a test the report never mentions stays `unknown`.
- Captured output has terminal escape sequences removed. pytest runs from the project's `.venv` when one exists. Cargo `#[should_panic]` tests are listed under their real names.
- **A real-project corpus checks every count.** `internal/manager/testdata/corpus` holds ten real projects (Go, .NET, Jest, Vitest, Playwright, pytest, Cargo, Maven, Gradle and Cypress) whose expected counts were taken from each framework's own tooling. TestDesk must list exactly that many and account for every one after a full run, and a second corpus test runs single tests of each and requires that only the selected test changes. CI runs both with `TESTDESK_REAL_CORPUS=1`; a missing toolchain fails the run and is never skipped.
- **Jest lists individual tests.** Jest is run once with a test-name pattern that matches nothing, so it loads every file and reports every registered test without running one (133 tests, not 3 files). One test runs with an anchored `--testNamePattern`, started from Node so the pattern never passes through a Windows command shim. A file Jest cannot load keeps a whole-file entry and a warning.
- **Vitest lists `it.skip` and `it.todo` tests** (Vitest 4), using the same collection API as exact selection. `vitest list` omits them.
- **Cargo doc tests are listed and run.** rustdoc cannot select a doc test by exact name, so each runs with a whitespace-free fragment of its name and is matched by exact name.
- **Maven and Gradle list JUnit 4 and 5 tests** by reading `src/test/java`, including nested and inherited tests, and run one with `-Dtest=Class#method` or `--tests Class.method`. A parameterized, repeated or dynamic test is one entry per method. Kotlin and TestNG sources are not scanned, and the discovery banner says what the scan could not see. Gradle without a wrapper now uses `gradle` from `PATH`. Earlier generated Maven, Gradle and Cypress providers are upgraded automatically; edited ones are left alone.
- **Cypress lists individual tests** and runs one. Cypress cannot list or select tests, but Mocha registers every test before its first root hook runs, so TestDesk runs Cypress once with a generated support file (`--config supportFile=...`; the project is not modified) that records each spec's tests and marks them pending. Nothing of the project's own code runs, tests generated in a loop are found, and `it.skip` / `describe.skip` tests show as skipped. One test runs by marking every other test pending. Checked with Cypress 13 and 16. A spec that cannot load keeps a whole-spec entry and a warning. Each spec of a whole run also keeps its own report now (they previously overwrote one file, so only the last spec was reported).
- Java sources with a `$` in a class name are no longer mistaken for nested classes.
- **Start-up is faster on large workspaces.** Detection walked every folder under the project several times. One workspace has 26,000 folders under `artifacts`, and loading its configuration took 5.3 s. Detection now walks the project once and skips `artifacts` and `TestResults` as it already skipped `node_modules` and `bin`, and `config.LoadUI` reads only the interface settings. On the same machine and workspace loading the configuration takes 0.14 s.
- **The manager can be polled cheaply.** `Overview` returns the snapshot without the test list, and `TestStatuses` returns the recorded results with a catalogue revision that moves when a result is recorded or the catalogue is rewritten, so a client can follow a project with tens of thousands of tests without serialising it every second.
- **Many agents on many projects share one owner.** `TestManyProjectsAndAgentsShareOneOwner` drives the owner in process (20 projects, 16 agents, 5 rounds: 1,600 runs, each recorded once, with goroutines and memory returning to where they started). The lifecycle token is compared in constant time.
- **Test coverage is measured and shown.** A new Coverage workflow runs every Go test, including the ones that drive the real tools, counts statements across all packages and fails below the floor in `scripts/coverage_floor.txt` (84 at this release; the desktop window tests arrive in 1.5.0). A push to main publishes the figure to the README badge. Measured on Debian under WSL with every real tool installed (Go, .NET 8 and 10, Node 22, Java 17 with Maven and Gradle, Python, Rust, Cypress), whole-repository statement coverage is 85.0% (8,265 of 9,718 statements), up from 73.4% on Windows before this work. The command line, the agent installers, the MCP tools, the release tooling and the real-tool providers now have tests; the desktop window logic does not yet. The CI figure on `main` is the one the badge shows.
- The command line reports a bad flag as an ordinary error with exit status 1 (it used to exit 2 from inside the flag package), and `-h` still prints usage and exits 0. `testdesk_diagnostics`, `testdesk_artifacts` and the CLI report an error for a run id that has no log and no record instead of an empty success. `scripts/sync-agent-assets` can now fail with a list of every stale file rather than stopping at the first.
- CI: the real-provider fixture's dependency overrides move to patched glob, minimatch and cross-spawn releases, because newly published advisories made its `npm audit` gate fail. The CI job also sets up Java 17 and checks mvn and gradle for the new Maven and Gradle corpus projects, and installs Cypress's system libraries on Linux.
- The manager no longer caps the catalogue at 10,000 tests, so large projects show every discovered test.
- A .NET discovery command that times out is retried once, and the .NET discovery timeout is 600 seconds (was 180) because it includes the build. Existing `testdesk.json` files keep their saved timeout until regenerated.
- **Adding a test tool is documented.** [CONTRIBUTING.md](CONTRIBUTING.md#add-support-for-a-test-tool) walks through discovery, exact selection, the corpus project and the limits to write down, and the README now says what TestDesk does for each tool.

## 1.42.0

- Discovery now reports distinct completed, empty, partial, failed and cancelled outcomes, and the manager, widget and MCP expose the same authoritative catalog counts and warnings.
- Project switching reuses loaded managers and saved catalogs instead of re-reading configuration, run history and test state for every project entry.
- The native directory chooser is single-flight: repeated requests cannot queue additional dialogs, and the first click no longer builds the full startup state first.
- Projects with missing or corrupt `testdesk.json` can be recovered from the Projects screen with **Regenerate Configuration**. Corrupt files are backed up before replacement; valid files are left unchanged.
- The Test Manager restores its last valid geometry against current monitor work areas. The new **Minimise to system tray** setting (enabled by default) can be disabled for normal OS minimise behaviour.
- Queue pause now enforces the dispatch boundary: after acknowledgement, no new queued item starts. Resume is event-driven, and paused queues can still be stopped.
- Active-run output now stays in a collapsible, resizable panel below the test list, with clear live/latest/saved attribution and a shorter 220px default height. The Active Run column replaces the duplicate output pane with execution timing, current-command details and upcoming tests. The new **Colour-formatted test output** setting (enabled by default) uses provider-aware pass/fail classification while preserving raw output. General settings also include styled checkbox controls and **Reset Position** beside the **Pin to top** selector.
- Configuration loading accepts UTF-8 BOM files written by Windows tooling.

## 1.21b

Published as [v1.21b](https://github.com/thecodingrasta/TestDesk/releases/tag/v1.21b).

- The release version is `1.21b`, the exact tag text. The desktop app, CLI and MCP server report it.
- The tag `v1.21b` is version 1.21.2 in plugin manifests, the macOS bundle and the Windows version resources. A single letter is a patch number (`b` is 2). The mapping is documented in [docs/RELEASING.md](docs/RELEASING.md).
- The Go toolchain is 1.27.4, which fixes GO-2026-6859 (an HTTP/1 server crash in `net/http`) reported by `govulncheck`.
- The VS Code and GitHub Copilot package includes `.vscode/mcp.json`.
- The draft release workflow verifies the tag, creates only drafts, and marks hyphenated prerelease tags such as `v1.0.0-rc.1` as prereleases.
- `scripts/validate.sh` finds a working Python on Windows and runs every gate, including the documentation and version checks.
- The native package build checks the Wails CLI version without a broken pipe, so a CLI that keeps printing cannot fail the check.

## Earlier commits

These commits have no tagged releases.

- `1.21`: hardened tray and MCP startup, polished the desktop interface, and prepared agent distribution and documentation.
- `1.02`: made the project release-ready.
- `1.01`: fixed continuous integration issues.
- `1`: first commit of TestDesk, a desktop test runner for AI agents.
