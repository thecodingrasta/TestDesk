<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/testdesk-logo-on-dark.png">
    <img src="docs/assets/testdesk-logo-on-light.png" alt="TestDesk logo" width="400">
  </picture>
</p>

<p align="center">
  <strong>Find, run, and debug project tests from one desktop window, or let your AI agent drive them safely over local MCP.</strong>
</p>

<p align="center">
  <a href="https://github.com/thecodingrasta/TestDesk/actions/workflows/ci.yml"><img alt="Native validation" src="https://github.com/thecodingrasta/TestDesk/actions/workflows/ci.yml/badge.svg"></a>
<a href="https://github.com/thecodingrasta/TestDesk/actions/workflows/coverage.yml"><img alt="Test coverage" src="https://img.shields.io/endpoint?url=https%3A%2F%2Fraw.githubusercontent.com%2Fthecodingrasta%2FTestDesk%2Fbadges%2Fcoverage.json"></a>
  <a href="https://github.com/thecodingrasta/TestDesk/releases"><img alt="Releases" src="https://img.shields.io/github/v/release/thecodingrasta/TestDesk?include_prereleases"></a>
  <a href="LICENSE"><img alt="Licence: GPL-3.0" src="https://img.shields.io/badge/licence-GPL--3.0-blue.svg"></a>
</p>

Long test runs are hard to follow when output scrolls off screen or when an AI agent runs checks in the background. TestDesk gives every project its own discovery catalog, run queue, live output viewer, and failure history. You can keep the full manager open while working, or opt to have a compact floating controller appear whenever tests are active.

TestDesk runs the test tools already installed on your machine (Go, .NET, Vitest, Jest, Cargo, Playwright, pytest, Maven, Gradle, and Cypress). It does not install compilers or language runtimes for you. Read the [changelog](CHANGELOG.md), [release checks](docs/RELEASING.md), and [security policy](SECURITY.md) before using it on sensitive repositories.

---

## What makes it different

TestDesk is built to show what your test tools report and nothing else. A count it cannot back up, a green it did not measure and a run it cannot attribute to a test are all treated as bugs.

- **Every test, counted truthfully.** For each tool, TestDesk lists what the tool itself lists. The repository holds [ten real projects](docs/PROVIDERS.md#discovery-accuracy) (Go, .NET, Jest, Vitest, Playwright, pytest, Cargo, Maven, Gradle and Cypress) whose expected counts were taken from each tool's own tooling. CI discovers and runs all of them and fails on a single test too many or too few. A test the report does not mention stays `unknown`. It never turns green by omission.
- **Discovery for tools that cannot list their tests.** Several runners have no listing mode, so TestDesk found a reliable way for each one, and states the limit of each:
  - **Jest** is run once with a test-name pattern that matches nothing, so every file is loaded and every test is registered, but no test runs.
  - **Vitest** adds `it.skip` and `it.todo` tests, which `vitest list` leaves out, through its own collection API.
  - **Cypress** is loaded for real with a generated support file that marks every test pending, so no project code runs and tests built in loops or with computed titles are still found.
  - **Cargo** lists doc tests as well as unit and integration tests, and selects a doc test by a fragment of its name because rustdoc cannot match one exactly.
  - **Maven and Gradle** are read from the Java test sources, following `extends` and `implements`, so inherited tests are listed under the class that runs them.
  - **.NET** tells apart xUnit and NUnit cases, including parameterized ones, in mixed solutions and multi-target projects.
  - **Go** keeps the tests of a package whose `TestMain` exits non-zero, and shows the package as a warning rather than dropping it.
- **Exact selection, with proof it ran.** One test, one file, one provider or everything. A command that exits 0 does not count as a pass. A selected run needs result evidence for that test.
- **Any other tool.** A provider in `testdesk.json` is a discovery command, a parser, a run command and a result format. Anything that can print test names and report results can be added without changing TestDesk. See [custom providers](docs/PROVIDERS.md#provider-configuration-schema).
- **Built for agents.** A local MCP server with 24 tools (no network listener), bounded diagnostics (32 KiB by default, 4 KiB on request), lean skills that load on demand, and one-click setup for Claude, Codex, Antigravity and Cursor, VS Code, OpenCode and Windsurf. Many agents can work on many projects at once through one desktop: [measured results are here](docs/MULTI_PROJECT.md#many-agents-one-desktop).
- **Quick and quiet.** Detection skips build output and dependency folders, so a workspace with tens of thousands of folders opens in seconds. The window polls for changed results, not the whole test list. TestDesk never raises itself over the window you are working in, and when it moves to the tray it tells you.

Each claim above names a test or a document that checks it. Where something is not verified, such as a framework version or an operating system, the [provider reference](docs/PROVIDERS.md) and [release checks](docs/RELEASING.md) say so.

---

## Download and run

Grab the latest published build from [GitHub Releases](https://github.com/thecodingrasta/TestDesk/releases/latest). No Go toolchain or build steps are needed. The release page lists the current version and all platform assets; older versions remain available under [all releases](https://github.com/thecodingrasta/TestDesk/releases).

| Platform | CPU | Desktop app (single file) | Optional CLI | Full package (with licence texts) |
| --- | --- | --- | --- | --- |
| Windows 10 / 11 | x64 (`amd64`) | `TestDesk-<version>-windows-amd64.exe` | `testdesk-cli-<version>-windows-amd64.exe` | `TestDesk-<version>-windows-amd64.zip` |
| Linux | x64 (`amd64`) | `TestDesk-<version>-linux-amd64` | `testdesk-cli-<version>-linux-amd64` | `TestDesk-<version>-linux-amd64.tar.gz` |
| macOS | Apple silicon (`arm64`) | Inside full package (`.app`) | `testdesk-cli-<version>-macos-arm64` | `TestDesk-<version>-macos-arm64.tar.gz` |
| macOS | Intel (`amd64`) | Inside full package (`.app`) | `testdesk-cli-<version>-macos-amd64` | `TestDesk-<version>-macos-amd64.tar.gz` |

The desktop app also includes the local MCP server (`testdesk mcp`), so the app download alone is enough for agent integrations. Keep `testdesk-cli` in the same folder as the desktop app if you want the CLI to launch it automatically. On macOS, desktop apps are `.app` bundle folders, so the app is distributed inside the `.tar.gz` archive.

Not sure which Mac chip you have? Open the Apple menu, choose **About This Mac**, and check **Chip** or **Processor**.

<details open>
<summary><strong>Windows</strong></summary>

Double-click `TestDesk-<version>-windows-amd64.exe` to launch directly without changing `PATH`.

If you also want `testdesk` and `testdesk-cli` on your user `PATH`, run this in PowerShell from your Downloads folder, then open a new terminal:

```powershell
New-Item -ItemType Directory -Force "$HOME\bin" | Out-Null
Move-Item .\TestDesk-*-windows-amd64.exe "$HOME\bin\testdesk.exe"
Move-Item .\testdesk-cli-*-windows-amd64.exe "$HOME\bin\testdesk-cli.exe"
[Environment]::SetEnvironmentVariable('Path', "$([Environment]::GetEnvironmentVariable('Path', 'User'));$HOME\bin", 'User')
```

- **SmartScreen prompt:** Builds are not code-signed yet. After verifying the checksum below, choose **More info**, then **Run anyway**.
- **WebView2 runtime:** Windows 11 includes Microsoft Edge WebView2. On Windows 10, install the [Evergreen WebView2 Runtime](https://developer.microsoft.com/en-us/microsoft-edge/webview2/) if the window fails to open.

</details>

<details>
<summary><strong>Linux</strong></summary>

Install the GTK 3, WebKitGTK 4.1, and AppIndicator runtime libraries, make the binary executable, and run it (Ubuntu 24.04 package names shown):

```bash
sudo apt-get install libgtk-3-0t64 libwebkit2gtk-4.1-0 libayatana-appindicator3-1
install -D -m 755 TestDesk-*-linux-amd64 ~/.local/bin/testdesk
install -D -m 755 testdesk-cli-*-linux-amd64 ~/.local/bin/testdesk-cli   # optional
testdesk
```

Other Linux distributions package WebKitGTK 4.1 and `libayatana-appindicator3` under their own package names. If your desktop environment is GNOME, tray icons may require an AppIndicator shell extension. `~/.local/bin` is optional; you can also mark the downloaded file `chmod +x` and run `./TestDesk-*-linux-amd64` directly.

</details>

<details>
<summary><strong>macOS</strong></summary>

1. Open the `.tar.gz` matching your chip (`arm64` for Apple silicon, `amd64` for Intel) and drag `TestDesk.app` to **Applications**.
2. Open the app. Because builds are not signed or notarised yet, macOS Gatekeeper blocks the first launch. Open **System Settings**, go to **Privacy & Security**, and choose **Open Anyway**.

For the optional CLI (`testdesk-cli`), mark it executable and place it in a `PATH` directory such as `/usr/local/bin/testdesk-cli`:

```bash
chmod +x testdesk-cli-*-macos-*
xattr -d com.apple.quarantine testdesk-cli-*-macos-*   # after verifying SHA256SUMS
```

When using `testdesk-cli mcp` separately from the `.app`, set `TESTDESK_DESKTOP_EXECUTABLE` to `/Applications/TestDesk.app/Contents/MacOS/testdesk` (or invoke that binary directly with `mcp`).

</details>

<details>
<summary><strong>Verify checksums</strong></summary>

Every release ships a `SHA256SUMS` file covering all archives and standalone binaries. Download `SHA256SUMS` beside your file and verify before running:

```powershell
# Windows (PowerShell): compare output with the matching line in SHA256SUMS
Get-FileHash .\TestDesk-*-windows-amd64.exe -Algorithm SHA256
```

```bash
# Linux
sha256sum -c SHA256SUMS --ignore-missing

# macOS
shasum -a 256 -c SHA256SUMS --ignore-missing
```

</details>

---

## Your first run

1. Open **TestDesk**. On first launch, choose a folder on the **Projects** screen (or click **Add Project** later from the top bar).
2. Click **Preview Detection** to confirm the detected test providers, keep **Discover tests immediately** checked, and click **Add Project**.
3. Filter tests in the manager by search query, provider, layer, module, status, or tags. Check individual tests or click **Run Provider** / **Run Selected**.
4. Watch live progress and captured stdout/stderr. The **Active Run** panel now shows run timing, the current command and upcoming tests, while the **Live output** panel stays below the test list: collapse it when you need the list back, drag its top edge to resize, and keep reading earlier output without being pulled to the bottom. Selecting a run in **Recent Runs** shows its saved output in the same panel with clear **Live**, **Latest**, or **Saved** attribution. Use **Rerun Failed** to re-test only failures, or **Copy Diagnostics** for a bounded report.
   If a provider cannot list some or all of its tests, a one-line banner appears above the list with **Details**, **Retry** and **Dismiss**. Tests that were listed are still shown. What each provider can and cannot list is in the [provider reference](docs/PROVIDERS.md).
   Each test shows its last result as an icon. A dashed circle means it has not run, a green tick means passed, a red cross means failed, and other shapes mean skipped, stopped, timed out, queued or running. Hover an icon for the words, and hover any text that ends in an ellipsis to read all of it. A test that the active run has queued or started shows as queued or running before its result is recorded.
   TestDesk opens as a small floating card, then the manager at 940 × 620. The manager remembers its size, position and maximised state, including after you minimise it. Projects and Settings open in the same window at the same size and scroll when they do not fit, so opening them never resizes it. TestDesk never raises itself above your other windows. Only the compact controller can stay on top.
5. Open **Settings**, **General** tab to tune the compact controller:
   - **Compact mode:** defaults to **Auto (run or minimise)** (`when_active`), or choose **Always visible** or **Off (tray only)**.
   - **Widget size:** **Small (380px HUD)**, **Medium (480px balanced)** (default), or **Large (580px spacious)**.
   - **Keep controller on top:** keep the compact controller above other windows: **Always on top**, **While running tests only**, or **Off (normal window)**. It applies to the controller only. Use **Reset Position** beside the selector to move the compact controller back to the bottom-left of the current work area.
   - **Minimise to system tray:** enabled by default. Turn it off to use normal taskbar minimise behaviour. When closing or minimising sends TestDesk to the tray, a system notification says it is still running and where to find its icon to quit (Windows: under the ^ hidden icons).
   - **Colour-formatted test output:** enabled by default. Passed lines are green, failed lines red, and raw output remains available for copying and export.

If a registered project is missing `testdesk.json`, or the file cannot be parsed, the **Projects** screen shows its state and a **Regenerate Configuration** action. Missing files are regenerated from provider detection; corrupt files require explicit confirmation and are preserved as a timestamped backup.

More detail on every screen and keyboard shortcut is in the [quickstart](docs/QUICKSTART.md) and [configuration guide](docs/CONFIGURATION.md).

---

## Screenshots

Select any screenshot to view it at full size. All images are rendered from sample data; [how they are captured](docs/SCREENSHOTS.md) explains the harness.

<p align="center">
  <a href="docs/assets/screenshots/manager-live-output.png"><img src="docs/assets/screenshots/manager-live-output.png" alt="Main TestDesk manager showing run details, current command and upcoming tests beside a resizable colour-formatted live output panel below the test list" width="100%"></a>
  <br><sub><strong>Main manager.</strong> Filter by provider, layer, module, or status, resize the inspector, and monitor run details and colour-formatted live output below the test list while a run is active.</sub>
</p>

<table>
  <tr>
    <td width="50%" valign="top">
      <a href="docs/assets/screenshots/manager-recent-failure.png"><img src="docs/assets/screenshots/manager-recent-failure.png" alt="Manager inspector switched to Recent Runs showing a failed run with a Rerun Failed action and saved output badge" width="100%"></a>
      <br><sub><strong>Failure recovery.</strong> Switch to <strong>Recent Runs</strong> to inspect saved logs with clear run attribution and queue <strong>Rerun Failed</strong> directly.</sub>
    </td>
    <td width="50%" valign="top">
      <a href="docs/assets/screenshots/projects.png"><img src="docs/assets/screenshots/projects.png" alt="Projects screen listing TestDesk as the active workspace and Workcopy with a Switch action, plus Add Project" width="100%"></a>
      <br><sub><strong>Multiple projects.</strong> Add repositories, preview detected test providers, or switch between independent workspaces without losing queues.</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <a href="docs/assets/screenshots/compact-running.png"><img src="docs/assets/screenshots/compact-running.png" alt="Medium 480px compact controller displaying RUNNING status, elapsed clock, progress bar, pass/fail counters, and inline Pause, Skip, Stop, Open Manager, and Hide to Tray buttons" width="100%"></a>
      <br><sub><strong>Compact controller (medium, 480px).</strong> Keep progress, clock, and playback controls floating in view while editing code.</sub>
    </td>
    <td width="50%" valign="top">
      <a href="docs/assets/screenshots/compact-small-running.png"><img src="docs/assets/screenshots/compact-small-running.png" alt="Small 380px compact HUD fitting project selector, status, progress, and all five inline control buttons without clipping" width="100%"></a>
      <br><sub><strong>Small 380px HUD &amp; multi-project switcher.</strong> Switch active project queues directly inside the floating bar or view <a href="docs/assets/screenshots/compact-multi-project.png">two active projects</a>.</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <a href="docs/assets/screenshots/settings-general.png"><img src="docs/assets/screenshots/settings-general.png" alt="Settings General tab showing Compact controller preferences, styled checkboxes, log retention, Reset Position beside Keep controller on top, and Current workspace facts" width="100%"></a>
      <br><sub><strong>General settings.</strong> Choose compact widget size, auto-show behavior, pinning, and log retention, with <strong>Reset Position</strong> beside the pin selector and clearly styled toggles.</sub>
    </td>
    <td width="50%" valign="top">
      <a href="docs/assets/screenshots/settings-agent-integrations.png"><img src="docs/assets/screenshots/settings-agent-integrations.png" alt="Settings Agent Integrations tab with Agent Skills installation, a scrolling Workspace Installs list showing Active, Misconfigured and Broken states, and the manual MCP configuration beside it" width="100%"></a>
      <br><sub><strong>Agent Integrations.</strong> Install skills and instructions into your repo, see which agents are active, misconfigured or broken, repair them in one click, or copy exact JSON/TOML snippets.</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <a href="docs/assets/screenshots/manager-test-results.png"><img src="docs/assets/screenshots/manager-test-results.png" alt="Test list after a run with a status icon and a colour rail on each row, and a tooltip naming a failed test's result" width="100%"></a>
      <br><sub><strong>Results at a glance.</strong> An icon and a colour rail per test, a tooltip with the words, and tooltips for any text that is cut off.</sub>
    </td>
    <td width="50%" valign="top">
      <a href="docs/assets/screenshots/startup-loading.png"><img src="docs/assets/screenshots/startup-loading.png" alt="The startup card floating over a desktop, with the TestDesk logo, a progress bar and the project being opened" width="100%"></a>
      <br><sub><strong>Startup card.</strong> A small floating card, not a full window, shown while the project loads. After startup, loading is a small card over the screen you were on.</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <a href="docs/assets/screenshots/manager-discovery-problems.png"><img src="docs/assets/screenshots/manager-discovery-problems.png" alt="Manager with a one-line discovery banner above the test list offering Details, Retry and Dismiss, while the discovered tests remain listed" width="100%"></a>
      <br><sub><strong>Discovery problems.</strong> One line, with the tests that were found still listed. No wall of text.</sub>
    </td>
    <td width="50%" valign="top">
      <a href="docs/assets/screenshots/discovery-details.png"><img src="docs/assets/screenshots/discovery-details.png" alt="Discovery details dialog listing grouped problems with provider, hint and the tool's own output" width="100%"></a>
      <br><sub><strong>Details on demand.</strong> Problems are grouped by cause, each with a hint and the tool's own output.</sub>
    </td>
  </tr>
</table>

---

## Connect an AI agent (MCP and Agent Skills)

The TestDesk binary runs a local stdio MCP server (`testdesk mcp`) with no network listener. Every project keeps an isolated queue and catalog, so agents can test across several repositories concurrently without interfering with one another.

### Easiest setup

1. Open **Settings**, switch to the **Agent Integrations** tab, and click **Install Agent Skills** to write the lean project skills (`SKILL.md` plus on-demand `references/`) and delimited instruction blocks (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `.cursor/rules/testdesk.mdc`, `.github/copilot-instructions.md`).
2. Under **Workspace Installs**, click **One-Click Install** beside your host (TestDesk creates a timestamped `.testdesk-backup-*` file before modifying existing configs), or pick a target under **Manual MCP setup** and click **Copy Configuration**. Each host shows its state: a green **Active** when its config launches an existing TestDesk, an orange **Misconfigured** when the entry is switched off or lacks the `mcp` argument, a red **Broken** when the program it points at is gone or the file cannot be read, and **Detected** or **Available** when TestDesk is not set up there yet. **Repair** fixes the first three.
3. Restart your agent host and ask:

> "Use TestDesk MCP to find the tests in this repository, run the ones my change affects, and show bounded diagnostics for any failure."

### Host installation matrix

| Host / Standard | Recommended route | Config or artifact | Prerequisite & scope |
| --- | --- | --- | --- |
| Portable Agent Plugins | `testdesk_agent_plugin_v<VER>.zip` (Devin, Hermes, Kiro Power) | Root `plugin.json`, `mcp.json`, `skills/` | `testdesk` on `PATH` |
| Claude Code | `.claude-plugin/marketplace.json` or **Install** / `testdesk_agent_claude-code` | `.mcp.json` (`mcpServers`) + `.claude/skills/` | Repo or user config |
| OpenAI Codex | **Install** (`codex mcp-install`), `examples/codex-mcp-config.toml`, `.agents/skills/` | `~/.codex/config.toml` (`[mcp_servers.testdesk]`) | User config; `testdesk_agent_openai-skills-only` fallback |
| Google Antigravity | **Install** or `testdesk_agent_antigravity` | `~/.gemini/config/mcp_config.json`, `assets/logo.png` | User config |
| Cursor | `.cursor-plugin/marketplace.json` or **Install** (`cursor`) / `testdesk_agent_cursor` | `.cursor/mcp.json` + `.cursor/rules/testdesk.mdc` | Repo config |
| VS Code / GitHub Copilot | `.github/plugin/marketplace.json` or **Install** (`vscode` / `cline`) | `.vscode/mcp.json` (`servers.testdesk`) + `.github/` | Repo config |
| OpenCode | **Install** (`opencode`) or `testdesk_agent_opencode` | `opencode.json` (`mcp.testdesk` local) + `.agents/skills/` | Repo config |
| Windsurf | **Install** (`windsurf`) | `~/.codeium/windsurf/mcp_config.json` | User config |
| Other MCP hosts | Universal manual JSON in **Settings** or `testdesk mcp` | Standard `mcpServers` JSON stdio entry | Host-managed |

Plugin archives do not bundle the `TestDesk` executable. Install the matching TestDesk release first and make sure `testdesk` (or `TestDesk.exe`) is on `PATH` or referenced by absolute path. Detailed schemas, progressive-disclosure skill metrics, and verification steps live in [the agent guide](docs/AGENT_GUIDE.md) and [the MCP reference](docs/MCP.md).

---

## Mac users, we need you

No maintainer owns a Mac. GitHub Actions validates and smoke-tests both `macos-arm64` (Apple silicon) and `macos-15-intel` (`amd64`) binaries and MCP startup on every change, but automated runners cannot check Gatekeeper prompts, window ergonomics, or menu bar feel by hand.

If you use a Mac, running a release build on a real project helps hugely. Open a [compatibility report](https://github.com/thecodingrasta/TestDesk/issues/new?template=compatibility_report.yml) with your **Mac chip**, **macOS version**, **TestDesk version**, what you tried, and what happened. Short "worked cleanly" notes are just as welcome as bug reports.

---

## Build from source

Only needed when modifying TestDesk or testing an unreleased commit. Install Go (matching [go.mod](go.mod)), Node.js 22+ (for frontend JS checks; there are no frontend npm packages), Python 3.12+, and the Wails v2 CLI matching `go.mod`.

```powershell
# Windows
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\windows\Build-TestDesk.ps1
.\dist\TestDesk.exe
```

```bash
# Linux (install WebKitGTK 4.1 & GTK 3 dev packages first) and macOS (Xcode CLT)
bash scripts/build.sh
```

See [installation and source build](docs/INSTALL.md#build-from-source-advanced) for Linux packages, validation commands, and local packaging (`python scripts/package.py`).

---

## Safety and limits

- **Trusted projects only:** Provider commands in `testdesk.json` execute with your OS user permissions. Review untrusted configurations before running or installing agent assets.
- **No secrets in reports or config:** Stdout/stderr captures are capped at 32 MiB per stream, and `testdesk_diagnostics` defaults to 32 KiB (use `maxBytes: 4096` first). Always review and redact logs before sharing.
- **Runner granularity:** Some providers only support running an entire file or provider rather than an isolated case. Check the [provider matrix](docs/PROVIDERS.md).
- **Unsigned builds:** Releases are not code-signed or notarised yet.

Report suspected security issues privately following [SECURITY.md](SECURITY.md).

---

## Documentation

| Topic | Document |
| --- | --- |
| Install, update, uninstall, and build | [Installation guide](docs/INSTALL.md) |
| First run and daily workflow | [Quickstart](docs/QUICKSTART.md) |
| `testdesk.json`, UI preferences, paths | [Configuration](docs/CONFIGURATION.md) |
| Supported runners and result parsers | [Test providers](docs/PROVIDERS.md) |
| Skills, plugins, and host matrix | [Agent guide](docs/AGENT_GUIDE.md) |
| Stdio JSON-RPC tools, limits, concurrency | [MCP reference](docs/MCP.md) |
| Managing concurrent repositories | [Multi-project operation](docs/MULTI_PROJECT.md) |
| Common errors and recovery | [Troubleshooting](docs/TROUBLESHOOTING.md), [Support](SUPPORT.md) |
| Window and layout rules, UI audit | [Interface rules](docs/DESIGN.md) |
| Design, release checks, CI, screenshots | [Architecture](docs/ARCHITECTURE.md), [Releases](docs/RELEASING.md), [Automation](docs/AUTOMATION.md), [Screenshots](docs/SCREENSHOTS.md) |

---

## Contribute

TestDesk is a young project and the most valuable help is the kind that makes it truthful for more people:

- **Teach it a test tool.** Rust, .NET, Java, JavaScript, Python and Go are covered. Ruby (RSpec, Minitest), PHP (PHPUnit, Pest), Kotlin, Swift, Dart, Elixir, C and C++ (CTest, GoogleTest), and TestNG have no built-in support, and a custom provider can already run any of them. [Adding support for a tool](CONTRIBUTING.md#add-support-for-a-test-tool) walks through the discovery, selection and result checks a provider needs.
- **Try it on a Mac or another Linux desktop.** Nobody on the project owns a Mac. [Compatibility reports](https://github.com/thecodingrasta/TestDesk/issues/new?template=compatibility_report.yml) of what worked are as useful as bug reports.
- **Bring a project that breaks it.** A repository where the count is wrong, a test cannot be selected, or a result is attributed to the wrong test is the best bug report there is.
- **Improve the interface.** There are written [interface rules](docs/DESIGN.md) and a script that checks them at every window size.

Bug reports, provider tests, doc fixes and platform reports are all welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) for local validation scripts and guidelines.

## Licence

Licensed under [GPL-3.0](LICENSE). Commercial use and redistribution are allowed under its terms. Third-party runtime dependencies retain their own licences in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
