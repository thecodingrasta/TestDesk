# Troubleshooting

## Build fails

Confirm `go version` meets `go.mod`, `wails version` matches the Wails v2 version in `go.mod` (`go list -m github.com/wailsapp/wails/v2`), and `wails doctor` reports no missing native dependencies. The frontend has no npm install step.

On Linux, install WebKitGTK 4.1 development libraries and pass `-tags webkit2_41` for native builds and tests. Always prefer the repository scripts (`Build-TestDesk.ps1`, `scripts/build.sh`, `scripts/package.py`), which pass `-skipbindings` and prevent Wails from altering `go.mod` on newer Go toolchains. If Windows locks `dist\TestDesk.exe` while rebuilding, close the running app or pass `-OutputDirectory <other-path>`.

## Windows app will not open

Install the [Microsoft Edge WebView2 Evergreen Runtime](https://developer.microsoft.com/en-us/microsoft-edge/webview2/) on Windows 10 if missing, confirm you downloaded the `windows-amd64` build matching your CPU, and verify the checksum against `SHA256SUMS`.

## macOS says the app cannot be opened

Builds are not signed or notarised yet. Open **System Settings**, go to **Privacy & Security**, and click **Open Anyway** next to TestDesk after checking `SHA256SUMS`. Confirm you downloaded `arm64` for Apple silicon or `amd64` for Intel.

## Tray icon missing or MCP startup unavailable

If the desktop's system tray icon fails to register on restricted desktop environments or headless Linux sessions, TestDesk still exposes the MCP loopback service after DOM startup (falling back after a 5-second tray initialization guard). On Linux GNOME desktops, install an AppIndicator extension to see the tray icon cleanly.

When using `testdesk-cli mcp`, keep `testdesk-cli` alongside the desktop executable or set `TESTDESK_DESKTOP_EXECUTABLE` to the desktop executable's absolute path (inside `Contents/MacOS/testdesk` on macOS). Always restart your MCP client host after editing its config. Choosing **Exit TestDesk** ends the desktop owner and disconnects active bridges.

## No tests, ambiguous selection, or `unknown` results

Check provider commands in `testdesk.json` and run **Refresh Discovery** after upgrading TestDesk. If the Projects screen reports **missing config** or **corrupt config**, use **Regenerate Configuration**. Missing files are recreated from provider detection; corrupt files require confirmation and are saved as `testdesk.json.corrupt-<timestamp>.bak` before replacement. An inaccessible directory or permission error is reported without writing.

When discovery finds a problem it is classified and grouped, with the provider, a hint and the tool's own output, and saved in `.testdesk/discovery.json`. `testdesk_discover` over MCP and `testdesk-cli discover` print the same issues. Common causes:

- **Go reports a warning but lists tests.** A package's `TestMain` exited non-zero in list mode. Its tests that were listed are kept. Fix the gate (often a missing environment variable) to clear the warning.
- **.NET fails with `0x8000809b`.** The `dotnet` on `PATH` has runtimes but no SDK. TestDesk looks for an SDK in `DOTNET_ROOT` and the standard install locations. If none exists, install an SDK that matches `global.json`.
- **Providers you do not recognise.** Configurations created by earlier versions can contain providers for generated folders. Use **Regenerate Configuration** on the Projects screen, or remove them from `testdesk.json`.
- **Jest lists a file as one entry.** Jest could not load that file in its listing run (a syntax error, a missing module), so it keeps one whole-file entry and the discovery warning says so. Run `jest --json --testNamePattern="(?!)"` in the project to see why.
- **A Vitest `it.skip` test is missing.** Listing skipped tests needs Vitest 4. With an older version only the tests `vitest list` returns appear.
- **A Maven or Gradle test is missing.** TestDesk reads the Java sources, so it cannot see Kotlin or TestNG tests, tests inherited from a library class, or classes Surefire's name filter or a custom `<includes>` excludes. The discovery banner lists what the scan could not see.
- **A Gradle parameterized test stays `unknown` after running everything.** Gradle names an invocation by its display name only, so a class with several parameterized, repeated or dynamic methods cannot be attributed. Run the method on its own.
- **A Cypress spec is one entry.** The listing run could not load that spec (a syntax error, a missing module), or the support file could not be determined, so the spec keeps one whole-spec entry and the discovery warning says why. Run `cypress run` in the project to see the error.
- **A Cypress test is missing or stale.** Tests are listed by loading each spec once, so a test whose title is computed from data that is not available at load time can differ from a real run. Refresh discovery after changing specs.

Always prefer catalog IDs over bare names when running single cases. Missing, malformed, or ambiguous result reports never produce a passing outcome; TestDesk keeps unmatched items as `unknown`. What each provider can and cannot list is in the [provider reference](PROVIDERS.md).

On Windows, npm-based runners execute through `cmd.exe`, which silently truncates or drops `PATH` entries if the total environment `PATH` exceeds 8,191 characters. If installed JS tools fail with `"is not recognized"`, launch TestDesk from a fresh shell with a shorter `PATH`.

## Run is stuck or output hits the 32 MiB cap

**Pause** stops new queued items from starting without suspending an already-running process. **Stop** (and `kill` over MCP) cancels active work and clears queued runs; child processes that detach from their Windows Job Object or POSIX process group may require manual cleanup.

Each stdout/stderr capture is capped at 32 MiB, including single long lines. Exceeding 32 MiB cancels the run with an explicit capture-limit error. Narrow your test filter or quiet noisy runner logging. Manage saved disk space via **Log & output retention** in **Settings**.

## Undo an agent integration or remove skills

Restore the timestamped `.testdesk-backup-*` config or skill file created next to the target before installation, then restart the client host. For shared instruction files (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `.github/copilot-instructions.md`), delete only the delimited `<!-- testdesk:start -->` through `<!-- testdesk:end -->` block.

## Compact widget window or position looks wrong

Open **Settings**, **General** tab, and click **Reset to Bottom Left** to restore the widget cleanly onto the primary monitor's bottom-left work area. Look under **Compact mode** if the widget is hidden when idle (`Auto` shows it only while tests are running or the manager is minimised).

## Test Manager minimises to the tray when you want the taskbar

**Settings**, **General**, **Minimise to system tray** controls only Test Manager minimise behaviour and is enabled by default. Turn it off to minimise normally to the OS taskbar. This is separate from the tray icon's visibility, which the operating system controls, and from **Compact mode**, which controls the floating widget.

## Find logs and diagnostics from a failed run

Open the **Recent Runs** tab in the manager, click a failing run to view its saved output (`Saved · <runId>`), and click **Copy Diagnostics** or **Rerun Failed**. Click **View Active Run** to return to live output.

![Recent Runs tab with a failed run selected, showing Rerun Failed and saved output attribution](assets/screenshots/manager-recent-failure.png)

## Report a problem cleanly

Include your TestDesk version (`testdesk version`, or `testdesk-cli version`), OS and CPU architecture, test runner version, affected project/provider, minimal reproduction steps, and bounded diagnostics with credentials and private paths removed. See [Support](../SUPPORT.md).
