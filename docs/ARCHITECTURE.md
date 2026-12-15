# Architecture

TestDesk has a Wails desktop entry point at `main.go` and a standalone CLI at `cmd/testdesk`. The frontend is embedded HTML, CSS and JavaScript under `internal/desktop/assets`. Generated Wails bindings are tracked so packaging can use `-skipbindings`.

## Runtime ownership

The desktop owns project managers and the local MCP service. A stdio MCP bridge starts or connects to that desktop through the lifecycle package's authenticated loopback connection. Client disconnects cancel work owned by that client. Managers are shared within the desktop, while each MCP session has its own default project.

Each project manager owns its queue, catalog and current execution state. Manager mutexes protect shared state; discovery is serialized per project. Different projects can execute concurrently. Returned run snapshots are copied to avoid exposing state that the queue is mutating.

Discovery outcomes are part of manager state, not inferred by the frontend. A refresh records `completed`, `empty`, `partial`, `failed` or `cancelled`, per-provider success/failure counts and an actionable warning while retaining successful and previously valid catalog entries. Desktop and MCP responses carry the same outcome, so a non-empty catalog and a provider warning can be true at the same time. Desktop discovery starts are tracked per manager so a newer refresh cancels an older one, and responses are validated against the originating project before replacing frontend state.

The scheduler owns pause semantics. A dispatch decision and the transition of an item to `running` happen in one critical section; once `pause` returns, no queued item can start. Resume uses an event-driven wake-up, never polling. In-flight provider processes finish normally and remain visible as in-flight work; TestDesk does not suspend operating-system processes.

## Execution and results

Configuration selects provider commands and parsers. Discovery records identities used by targeted execution; identity requirements vary across Go packages, .NET cases, Cargo targets and JavaScript projects. Missing or ambiguous identities fail selection rather than broadening a requested run.

The runner captures stdout/stderr, streams events and enforces timeouts. Each stream has a 32 MiB capture limit, including unterminated lines. Exceeding it cancels execution and reports an error; incomplete output is discarded. Windows uses kill-on-close job objects. Unix uses process groups and bounded output-pipe waits. Processes that escape those boundaries are not guaranteed to be contained.

The manager combines command status with parsed result evidence. A failed command makes the run fail; conclusive per-test report evidence can still retain that case's outcome. Missing or malformed reports do not establish a pass. Exit-only custom providers intentionally use a different contract. See [providers](PROVIDERS.md).

## Desktop presentation

The Test Manager, compact controller and MCP all call the same application/manager methods. Live output has one DOM element and one diagnostics-backed state; when a run is active the element is moved into the resizable panel below the test list, and it returns to the Active Run pane at terminal state. Moving the element preserves the captured text and scroll position. Output is rendered as text nodes, never HTML; classification uses provider/result-aware prefixes rather than substring matching ("0 failed" is not a failure), and the raw log remains authoritative for copy and export.

Window behaviour (mode changes, remembered geometry, where the compact controller sits, widget visibility) goes through the small `windowHost` interface in `internal/desktop/window_host.go`. The Wails runtime aborts the process when it runs without a real window, so the production host wraps it and the tests drive the same rules against a recording fake. `Run` takes the same two seams for the Wails call and the tray, which lets the start-up and MCP hand-off be tested without a display.

Three rules sit in that layer, and the [interface rules](DESIGN.md) explain why. Only the compact controller is ever stay-on-top: `applyTopmost` sets it only in compact mode, so saving a preference from any other window cannot pin that window. Projects and Settings have no maximum size and open at the size the window already has. A move between the manager, Projects and Settings never asks the system to raise the window.

The startup card is the same Wails window with its frame removed (`internal/desktop/splash.go`). Wails fixes `Frameless` and transparency when it creates a window, and a frameless Wails window cannot get its frame back, so the window is created framed and see-through (Windows 11 only) and `nativeSetSplashFrame` strips and restores the frame. The page draws the card and its shadow inside a transparent margin, hides the card before the window grows, and the window then shows the manager without asking for focus. A watchdog opens a normal window if the page never takes over.

The window polls `Overview` every 1.2 seconds, in every view. It is a snapshot without the test list, so a project with tens of thousands of tests is not serialised and sorted every poll. Only the manager view shows the list, so only the manager holds it. It refreshes the list from `TestStatuses` when the snapshot's `catalogRevision` moves, which happens when a result is recorded or when another process (another agent's TestDesk on the same project) rewrites the catalogue. A changed test count fetches the whole list again, once. The widget, setup and settings views never fetch the list; the manager fetches it when it is opened. `internal/desktop/testdata/catalogue_status.test.cjs` checks this, because a poll that fetches the list and does not keep it sends about 10 MB per poll for 15,000 tests and grows the WebView by gigabytes.

Configuration recovery lives in `internal/config`: inspection distinguishes missing, corrupt and inaccessible state, and regeneration reuses detection without touching the project's workspace history. The UI and MCP both call this same path. Manager window geometry is saved in the per-user `preferences.json`. A settle-then-save tracker records it continuously while the window is visible, so minimising cannot lose it, and it is restored against current monitor work areas.

Tool resolution for runner commands lives in `internal/toolchain`. SDK subcommands of `dotnet` resolve to a host that has an SDK, and Python tools resolve from the project's `.venv` first. Discovery problems are classified in `internal/manager`, kept as `domain.DiscoveryIssue` values, and saved to `.testdesk/discovery.json`; the UI, MCP and CLI all read that one structure. `go test -list` output is parsed with `discovery.ParseDetailed`, which accepts a non-zero exit only for the Go list parser and records a failing package that still listed names as a warning.

Frameworks whose own tool cannot list tests are listed by other means, each with a stated limit (see [Test providers](PROVIDERS.md)). `internal/sourcescan` reads Java test sources and Cypress spec files and runs no process. The manager adds a second, non-executing pass for Jest (a dry run that matches no test name), Vitest (its collection API, for `it.skip` and `it.todo`), Cargo (`--doc -- --list`) and Cypress (a run with a generated support file that makes every test pending). A pass that fails never discards what the first pass listed: it adds a warning issue instead, and a result that cannot be attributed to exactly one catalogued test settles nothing.

## Storage

Each project's workspace defaults to `.testdesk/`. It contains a catalog, JSON-lines history, run logs, reports and diagnostics. OS file locks coordinate catalog/history updates and active run leases across processes. Catalog, history and preference replacement uses temporary files and rename; this is not a transactional database or a guarantee of power-loss durability. Diagnostics are written separately from history.

Run IDs are checked before diagnostics reads. New runtime directories and store files use private Unix permissions; existing files and externally generated report permissions are not rewritten. Retention removes eligible old run data while preserving known active or unrecognized ownership state.

Global preferences and lifecycle files are under the OS user configuration directory's `TestDesk` folder. `TESTDESK_CONFIG_HOME` overrides the base directory for isolated runs. See [configuration](CONFIGURATION.md) and [security](../SECURITY.md).

## Agent assets

`internal/agents` detects MCP targets, writes client configuration and provisions instruction blocks and skills. Detection also reads each host's config and reports a health for it (`health.go`): the entry's program must exist and be executable, its arguments must end in `mcp`, and it must not be switched off. It never starts a host or a server, so a state of active means the entry would work, not that it was run. Existing MCP configurations and differing skill files receive backups. Content outside delimited TestDesk instruction blocks is retained. `scripts/sync-agent-assets` keeps the published harness assets aligned with the application's templates.

Leaving the screen for the tray is announced once through the system's own notification service (`internal/desktop/notify.go`). A person's close, minimise or controller close marks the departure as pending, and the notice is shown when the window actually reaches the tray, which may be later: a minimise first hands over to the compact controller, and an idle controller hides itself. Starting hidden and a finished run hiding the controller never mark one. Windows raises a balloon on TestDesk's own tray icon (found by its window class in this process), macOS uses `osascript`, and Linux uses `notify-send`. `showDesktopNotice` is the seam, and the tests replace it so no test shows a real notification.

Windows and Linux use systray's platform loops. macOS adds a native status item to Wails' existing AppKit loop without replacing its application delegate.
