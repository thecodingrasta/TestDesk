# Configuration

Each project stores its configuration in `testdesk.json` at the repository root. TestDesk creates this file during setup and normalises safe defaults for window dimensions, retention, and provider entries.

When a repository already has a `.gitignore`, setup appends one idempotent entry for the configured `workspace` (default `.testdesk/`). TestDesk never creates a new `.gitignore` if none exists and never adds ignores for absolute external workspace paths.

Compact controller and retention preferences can be changed interactively under **Settings**, **General** tab, which updates both `testdesk.json` and global preferences.

![Settings screen, General tab, showing Compact controller preferences, log retention, Reset Position, and Current workspace details](assets/screenshots/settings-general.png)

## Core `testdesk.json` fields

- `name`: display name shown in project switchers and MCP project lists.
- `workspace`: per-project state folder relative to project root; defaults to `.testdesk`.
- `ui.widgetSize`: `small` (`380px` HUD), `medium` (`480px` balanced, default), or `large` (`580px` spacious).
- `ui.widgetMode`: `when_active` (**Auto (run or minimise)**, default), `always` (**Always visible**), or `off` (**Off (tray only)**).
- `ui.topmostMode`: **Keep controller on top**. `always` (**Always on top**), `when_active` (**While running tests only**), or `off` (**Off (normal window)**). It applies to the compact controller only. The manager, Projects and Settings are never kept on top, whatever it says. Defaults to `always` on legacy configs with `alwaysOnTop: true`, otherwise `off`.
- `ui.alwaysOnTop`: legacy boolean derived from `topmostMode == "always"`.
- `ui.minimiseToTray`: **Minimise to system tray**. Defaults to `true`; when `false`, the Test Manager minimises normally instead of moving to the tray. Widget visibility is controlled separately by `widgetMode`. While it is on, closing or minimising TestDesk to the tray also shows a system notification saying it is still running and how to quit it (see [troubleshooting](TROUBLESHOOTING.md#no-notification-when-testdesk-goes-to-the-tray)).
- `ui.colourFormattedOutput`: **Colour-formatted test output**. Defaults to `true`; passed results are green and failed results red. The underlying captured text is unchanged, and copying/export always use the raw output.
- `ui.liveOutputHeight`: height in pixels of the active-run live output panel (clamped to `140` to `720`, default `220`).
- `ui.liveOutputCollapsed`: whether the live output panel is collapsed.
- Window size and position are not project settings. They are saved per user in `preferences.json` (see below) and never written to `testdesk.json`. Older files may still carry `ui.manager*` or `ui.compact*` position fields; the saved preferences take priority over them.
- `ui.logRetentionDays`: days before pruning old run artifacts (`7` default, `0` to keep indefinitely).
- `providers`: list of test runner adapter objects (`discover`, `run.all`, `run.test`, `results`).

Never place secrets, tokens, or credentials inside `testdesk.json`. Provider commands inherit the process environment so you can supply secrets through normal OS or shell environment variables.

See [Providers](PROVIDERS.md) for adapter schemas and placeholder tokens.

## Recovering project configuration

The **Projects** screen distinguishes a missing `testdesk.json` from a corrupt or inaccessible one. **Regenerate Configuration** reuses the same provider detection as project setup and preserves the registered project identity.

- **Missing config:** a new file is generated from detected providers. The existing `.testdesk` workspace and its run history are left untouched.
- **Corrupt config:** regeneration requires explicit confirmation. The unreadable file is first moved to `testdesk.json.corrupt-<timestamp>.bak`; custom configuration is never silently replaced.
- **Inaccessible directory or permission failure:** the error is surfaced and nothing is written.
- **Valid config:** regeneration is a no-op, so repeated clicks do not rewrite the file.

The operation is also available over MCP through `testdesk_project_add`: without `replaceCorrupt`, corrupt configuration is rejected; with `replaceCorrupt: true`, TestDesk preserves a backup and regenerates.

## Locations and environment

Global preferences and desktop lifecycle files live in the OS configuration directory:

- **Windows:** `%APPDATA%\TestDesk`
- **macOS:** `~/Library/Application Support/TestDesk`
- **Linux:** `$XDG_CONFIG_HOME/TestDesk` (typically `~/.config/TestDesk`)

`preferences.json` in that directory also stores the Test Manager's size, position and maximised state. It is per user, so the same window opens the same way for every project. The first launch uses 940 × 620 (minimum 800 × 520). Projects and Settings open at whatever size the window already has, with no maximum, and can be made as small as 640 × 480; they scroll when the window is smaller than their content. Geometry is saved once the window has stopped moving, never while it is minimised or hidden. On restore it is moved onto a visible monitor, and a saved size larger than the work area is clamped to it.

Each project records its latest discovery in `.testdesk/discovery.json`: the outcome, the test and provider counts, and one `issues` entry per classified problem (provider, `error` or `warning` severity, a short summary, a hint and a bounded excerpt of the tool's output). Every discovery rewrites it.

Set `TESTDESK_CONFIG_HOME` to override the base directory (TestDesk appends `TestDesk` underneath it), which isolates tests and disposable runs from user settings.

Set `TESTDESK_DESKTOP_EXECUTABLE` when invoking `testdesk-cli mcp` and the desktop binary is not in the same directory as the CLI.
