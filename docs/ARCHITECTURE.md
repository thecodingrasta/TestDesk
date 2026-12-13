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

Configuration recovery lives in `internal/config`: inspection distinguishes missing, corrupt and inaccessible state, and regeneration reuses detection without touching the project's workspace history. The UI and MCP both call this same path.

Tool resolution for runner commands lives in `internal/toolchain`. SDK subcommands of `dotnet` resolve to a host that has an SDK, and Python tools resolve from the project's `.venv` first. Discovery problems are classified in `internal/manager`, kept as `domain.DiscoveryIssue` values, and saved to `.testdesk/discovery.json`; the UI, MCP and CLI all read that one structure. `go test -list` output is parsed with `discovery.ParseDetailed`, which accepts a non-zero exit only for the Go list parser and records a failing package that still listed names as a warning.

Frameworks whose own tool cannot list tests are listed by other means, each with a stated limit (see [Test providers](PROVIDERS.md)). `internal/sourcescan` reads Java test sources and Cypress spec files and runs no process. The manager adds a second, non-executing pass for Jest (a dry run that matches no test name), Vitest (its collection API, for `it.skip` and `it.todo`), Cargo (`--doc -- --list`) and Cypress (a run with a generated support file that makes every test pending). A pass that fails never discards what the first pass listed: it adds a warning issue instead, and a result that cannot be attributed to exactly one catalogued test settles nothing.

## Storage

Each project's workspace defaults to `.testdesk/`. It contains a catalog, JSON-lines history, run logs, reports and diagnostics. OS file locks coordinate catalog/history updates and active run leases across processes. Catalog, history and preference replacement uses temporary files and rename; this is not a transactional database or a guarantee of power-loss durability. Diagnostics are written separately from history.

Run IDs are checked before diagnostics reads. New runtime directories and store files use private Unix permissions; existing files and externally generated report permissions are not rewritten. Retention removes eligible old run data while preserving known active or unrecognized ownership state.

Global preferences and lifecycle files are under the OS user configuration directory's `TestDesk` folder. `TESTDESK_CONFIG_HOME` overrides the base directory for isolated runs. See [configuration](CONFIGURATION.md) and [security](../SECURITY.md).

## Agent assets

`internal/agents` detects MCP targets, writes client configuration and provisions instruction blocks and skills. Existing MCP configurations and differing skill files receive backups. Content outside delimited TestDesk instruction blocks is retained. `scripts/sync-agent-assets` keeps the published harness assets aligned with the application's templates.

Windows and Linux use systray's platform loops. macOS adds a native status item to Wails' existing AppKit loop without replacing its application delegate.
