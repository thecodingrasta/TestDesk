# Changelog

This file records user-visible changes and release-process changes. Release steps are in [docs/RELEASING.md](docs/RELEASING.md).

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
