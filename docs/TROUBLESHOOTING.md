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

When discovery finds a problem, the manager shows a one-line banner. **Details** lists each group with its provider, a hint and the tool's own output, **Retry** runs discovery again, and the same data is in `.testdesk/discovery.json`. Common causes:

- **Go reports a warning but lists tests.** A package's `TestMain` exited non-zero in list mode. Its tests that were listed are kept. Fix the gate (often a missing environment variable) to clear the warning.
- **.NET fails with `0x8000809b`.** The `dotnet` on `PATH` has runtimes but no SDK. TestDesk looks for an SDK in `DOTNET_ROOT` and the standard install locations. If none exists, install an SDK that matches `global.json`.
- **Providers you do not recognise.** Configurations created by earlier versions can contain providers for generated folders. Use **Regenerate Configuration** on the Projects screen, or remove them from `testdesk.json`.
- **Jest lists a file as one entry.** Jest could not load that file in its listing run (a syntax error, a missing module), so it keeps one whole-file entry and the discovery banner says so. Run `jest --json --testNamePattern="(?!)"` in the project to see why.
- **A Vitest `it.skip` test is missing.** Listing skipped tests needs Vitest 4. With an older version only the tests `vitest list` returns appear.
- **A Maven or Gradle test is missing.** TestDesk reads the Java sources, so it cannot see Kotlin or TestNG tests, tests inherited from a library class, or classes Surefire's name filter or a custom `<includes>` excludes. The discovery banner lists what the scan could not see.
- **A Gradle parameterized test stays `unknown` after running everything.** Gradle names an invocation by its display name only, so a class with several parameterized, repeated or dynamic methods cannot be attributed. Run the method on its own.
- **A Cypress spec is one entry.** The listing run could not load that spec (a syntax error, a missing module), or the support file could not be determined, so the spec keeps one whole-spec entry and the discovery banner says why. Run `cypress run` in the project to see the error.
- **A Cypress test is missing or stale.** Tests are listed by loading each spec once, so a test whose title is computed from data that is not available at load time can differ from a real run. Refresh discovery after changing specs.

Always prefer catalog IDs over bare names when running single cases. Missing, malformed, or ambiguous result reports never produce a passing outcome; TestDesk keeps unmatched items as `unknown`. What each provider can and cannot list is in the [provider reference](PROVIDERS.md).

On Windows, npm-based runners execute through `cmd.exe`, which silently truncates or drops `PATH` entries if the total environment `PATH` exceeds 8,191 characters. If installed JS tools fail with `"is not recognized"`, launch TestDesk from a fresh shell with a shorter `PATH`.

## Run is stuck or output hits the 32 MiB cap

**Pause** stops new queued items from starting without suspending an already-running process. **Stop** (and `kill` over MCP) cancels active work and clears queued runs; child processes that detach from their Windows Job Object or POSIX process group may require manual cleanup.

Each stdout/stderr capture is capped at 32 MiB, including single long lines. Exceeding 32 MiB cancels the run with an explicit capture-limit error. Narrow your test filter or quiet noisy runner logging. Manage saved disk space via **Log & output retention** in **Settings**.

## Undo an agent integration or remove skills

Restore the timestamped `.testdesk-backup-*` config or skill file created next to the target before installation, then restart the client host. For shared instruction files (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `.github/copilot-instructions.md`), delete only the delimited `<!-- testdesk:start -->` through `<!-- testdesk:end -->` block.

## Compact widget window or position looks wrong

Open **Settings**, **General** tab, and click **Reset Position** (beside **Keep controller on top**) to move the widget back to the bottom-left of the current monitor's work area. Look under **Compact mode** if the widget is hidden when idle (`Auto` shows it only while tests are running or the manager is minimised).

## Test Manager opens in the wrong place or at the wrong size

The manager's size, position and maximised state are saved in `preferences.json` in the TestDesk configuration directory (see [Configuration](CONFIGURATION.md)), including when you minimise. To start from the defaults (940 × 620, centred), close TestDesk and delete the `window` entry from that file.

## A TestDesk window stays above my other windows

Only the compact controller can stay on top. Open **Settings**, **General**, and set **Keep controller on top** to **While running tests only** or **Off (normal window)**. The manager, Projects, Settings and the startup card are ordinary windows and never stay on top. If one does, that is a defect: please [report it](../SUPPORT.md) with your Windows version.

## The startup card stays on screen

The startup card is a borderless window, so it has no close button. If the page does not take over within 45 seconds, TestDesk replaces it with a normal window that you can close. If that happens every time, run `TestDesk.exe` from a terminal and look for a WebView2 error, then see [Installation](INSTALL.md).

## A test shows a dashed circle instead of a result

The dashed circle means the test has not run yet, and hovering it says so. Results appear in the list when a run records them. If you ran tests and the icons did not change, click **Refresh Discovery**, then see the next section.

## Results do not appear for some tests

A provider that runs a whole file or package reports one result for that unit, and TestDesk matches the result to each listed test where the tool names it. A test the tool did not report stays on the dashed circle rather than showing a result nobody measured. Open the run's output in **Recent Runs** to see what the tool reported, and see the [provider reference](PROVIDERS.md) for what each tool can name.
## No notification when TestDesk goes to the tray

Closing or minimising TestDesk with **Minimise to system tray** on sends a system notification: "TestDesk is still running". It is a courtesy and the operating system decides whether to show it.

- **Windows:** the notice comes from TestDesk's own tray icon. It is hidden by Focus Assist or Do not disturb, by turning off notifications for TestDesk in **Settings, System, Notifications**, and when the tray icon itself failed to register. The icon is under the ^ hidden icons if you have not pinned it.
- **macOS:** the notice is posted with `osascript`, so it carries the Script Editor name and icon, and it needs notifications allowed for Script Editor in **System Settings, Notifications**. This path has not been checked on a Mac yet.
- **Linux:** the notice is sent with `notify-send` (package `libnotify-bin` or `libnotify`), and needs a notification daemon. Without them nothing is shown, and TestDesk carries on.

No notice appears when TestDesk starts hidden, when a finished run hides the compact controller, or while the controller stays on screen.

## Test Manager minimises to the tray when you want the taskbar

**Settings**, **General**, **Minimise to system tray** controls only Test Manager minimise behaviour and is enabled by default. Turn it off to minimise normally to the OS taskbar. This is separate from the tray icon's visibility, which the operating system controls, and from **Compact mode**, which controls the floating widget.

## A workspace shows Misconfigured or Broken under Workspace Installs

TestDesk reads each workspace's config file and checks the TestDesk entry. It does not start the agent. See the table in the [agent guide](AGENT_GUIDE.md#what-the-status-of-a-host-means) for each state.

- **Broken, "was not found":** the config points at a TestDesk that has moved or been deleted, for example an old download folder. Click **Repair** to point it at the copy you are running now.
- **Broken, "cannot be read":** the file mentions TestDesk but is not valid JSON. **Repair** keeps a `.bak` and a timestamped backup of the old file.
- **Misconfigured:** the entry is switched off (`disabled`, `enabled = false`), or its arguments do not end in `mcp`. **Repair** rewrites it.
- **Active, "a different copy":** the entry works but starts another TestDesk, such as `testdesk-cli`. Nothing is wrong.

Restart the agent after repairing. An entry that reads Active does not prove the agent started the server. Ask the agent to call `testdesk_capabilities` to check.

## Find logs and diagnostics from a failed run

Open the **Recent Runs** tab in the manager, click a failing run to view its saved output (`Saved · <runId>`), and click **Copy Diagnostics** or **Rerun Failed**. Click **View Active Run** to return to live output.

![Recent Runs tab with a failed run selected, showing Rerun Failed and saved output attribution](assets/screenshots/manager-recent-failure.png)

## Report a problem cleanly

Include your TestDesk version (`testdesk version`, or `testdesk-cli version`), OS and CPU architecture, test runner version, affected project/provider, minimal reproduction steps, and bounded diagnostics with credentials and private paths removed. See [Support](../SUPPORT.md).
