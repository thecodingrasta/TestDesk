# Interface rules

These rules decide how TestDesk's windows are laid out and how they behave. They bind the general [design and UX handbook](PRODUCT_DESIGN_AND_UX_HANDBOOK.md) to this app, and a script enforces the checkable ones, so a layout fault fails before it ships.

Read this before you change `internal/desktop/assets/` or `internal/desktop/*window*.go`.

## The rules

### 1. The window belongs to the person

- **Opening a screen never resizes the window.** Projects and Settings open at the size the window already has. They have no maximum. Their minimum is 640 × 480 and the manager's is 800 × 520, and both scroll when they do not fit.
- **Nothing raises the window on its own.** The window comes forward only when the person asks: starting the app, choosing Open from the tray, or clicking the compact controller's Open button. Moving between the manager, Projects and Settings changes the view and nothing else.
- **Leaving the screen is announced once.** When closing or minimising sends TestDesk to the tray, a system notification says it is still running, where its icon is and how to quit. It appears when TestDesk reaches the tray, not when the app starts hidden or when a finished run hides the controller. It is a notice and takes no focus.
- **Only the compact controller can stay on top.** The manager, Projects, Settings and the startup card never do, whatever the preference says. The preference is named *Keep controller on top* so that it says so.
- **Geometry belongs to the person, not the project.** The remembered size and place are stored in user preferences, never in `testdesk.json`.

### 2. The startup card floats

At launch TestDesk shows a small borderless card, not a manager-sized window with a card in the middle.

- On Windows 11 the window is see-through and the page draws the card and its shadow in a 44px margin. On earlier Windows it is a borderless window the size of the card. Other systems open the normal window at once.
- The card is 560 × 330 (`--splash-card-width`, `--splash-card-height` in `style.css`, and `splashCardWidth`, `splashCardHeight` in `splash.go`). Change one and change the other.
- The page hides the card before the window grows, so the card is never seen stretched. The system keeps the foreground while it hands over, so the manager never asks for focus again.
- A borderless window has no close button. If the page does not take over within 45 seconds, the app opens a normal window.

After startup, loading is a small card over the screen that was already open, shown only if the work takes longer than a fifth of a second. A load that finishes quickly shows nothing.

![The manager dimmed behind a small loading card for a project switch](assets/screenshots/loading-overlay.png)

### 3. Layout follows the room, not the window size

- `#app` is exactly the window. Each screen is a header, one scroll region and a one-line footer. Content that does not fit scrolls. It is never cut off and it never overlaps the footer.
- Grids use `repeat(auto-fit, minmax(min(100%, N), 1fr))`, so a card moves under its neighbour when the room runs out. Do not add a breakpoint for a window size you saw.
- The test list uses container queries on its own width, because the width of the list depends on how far the person has dragged the splitter. It drops the detail, then the layer, then the module. The name always stays. What is dropped is still in the details.
- Below 600px of height the four summary counts hide. Primary actions never hide.

### 4. Nothing is cut off without a way to read it

- Text that ends in an ellipsis shows its full text in a tooltip on hover and on keyboard focus. The tooltip is one shared element in `app.js` (`tipFor`). It finds truncated text by itself, so new text needs no extra markup. The compact controller is too small for a tooltip, so it names its text in a `title`.
- Status is an icon, not a repeated word. Each status has its own shape, so colour is never the only signal. The tooltip gives it in words, including how long the test took.
- A test that has not run shows a dashed circle and says *Not run yet* on hover. A test in the active run shows as queued or running before its result is recorded.

### 5. Controls are reachable and named

- Every button, link and field is at least 24 × 24px (WCAG 2.2 target size). Splitters are exempt because they have keyboard resizing.
- Every control has an accessible name. Focus is always visible and never hidden by a sticky header or a sheet.
- Animation stops under `prefers-reduced-motion`. Custom controls keep their meaning under `forced-colors`.

### 6. Agent integrations show the state of every host

- The list is called **Workspace Installs**, and its summary line (active, needing attention, detected) sits inside that card, not above it.
- Every host carries one of five states, each with its own icon and colour: **Active** (green tick), **Misconfigured** (orange triangle), **Broken** (red cross), **Detected** (blue queue mark) and **Available** (dashed circle). The text of a problem is written under the host, not only in a tooltip. The states are explained in the [agent guide](AGENT_GUIDE.md#what-the-status-of-a-host-means).
- The list shows two entries and a quarter and scrolls for the rest, with the app's scrollbar. The cut-off third entry says there is more. The height is measured from the entries (`fitMCPTargetList` in `app.js`), because an entry's height depends on how its text wraps.
- Beside it, the **Manual MCP setup** card ends on the same line as the Workspace Installs card. The grid stretches the two columns to one height and the configuration box takes the spare room.

### 7. Scrollbars are easy to see

Scrollbars are 14px wide, with a rounded track and a thumb that is at least 56px long. The thumb changes hue as a list scrolls, using the `--sb-hue` custom property that `app.js` moves with the distance scrolled. People who ask for reduced motion keep the plain blue.

## The audit

`scripts/ui-audit/audit.cjs` loads the real `index.html` and `app.js` with the fixture backend, drives one browser over the DevTools protocol, resizes it through every window size a person can reach, and fails on:

| Rule | What it catches |
|---|---|
| `page-overflow` | The page spills past the window or scrolls itself |
| `clipped` | Content cut off by something that cannot scroll, or hidden sideways inside a container |
| `obscured`, `overlap` | One element covering another, or two controls overlapping |
| `footer` | The footer is not a slim row inside the window, or something sits on it |
| `unreadable-truncation` | Text ends in an ellipsis and has no tooltip |
| `row-name-too-narrow` | A test row leaves less than 150px to read the name |
| `row-wrapped` | A test row's cells no longer sit on one line, so its columns and cells disagree |
| `target-size`, `no-name` | A control under 24px, or with no accessible name |
| `installs-height`, `installs-scrollbar` | The Workspace Installs list is not two and a quarter entries tall, does not scroll, or is not using the app scrollbar |
| `columns-not-flush` | The Manual MCP setup card does not end on the same line as the Workspace Installs card |

It covers 15 screens, from 640 × 480 up to 1920 × 1080: the manager in each of its states, the discovery dialog, Projects and its Add sheet, both Settings tabs, the loading card over a screen, both startup cards, and both compact controllers. It also fails on any script error the page logs.

```powershell
node scripts/ui-audit/audit.cjs                          # everything
node scripts/ui-audit/audit.cjs --screen settings-agents # one screen
node scripts/ui-audit/audit.cjs --size 700x500           # one more window size
node scripts/ui-audit/audit.cjs --shots out/audit        # also write a PNG per screen and size
node scripts/ui-audit/audit.cjs --verbose                # every finding, not the first four
```

It needs Node 22 or later and a Chromium-based browser. The script looks for `TESTDESK_BROWSER_PATH`, the Playwright headless shell, then Chrome and Chromium in their usual places. Microsoft Edge is used only when nothing else is installed. CI runs it on Linux, Windows and macOS.

### Prove the audit still bites

A check that cannot fail proves nothing. `--inject-css` adds CSS that breaks the layout, and the audit must then report it:

```powershell
node scripts/ui-audit/audit.cjs --screen settings-general --inject-css ".page-scroll{overflow:hidden!important}"
node scripts/ui-audit/audit.cjs --screen settings-general --inject-css ".app-footer{position:absolute;bottom:60px;left:0;right:0}"
```

The first must report `clipped`. The second must report `obscured`, `footer` and `page-overflow`. For the integrations list, `--inject-css ".mcp-targets{max-height:none!important}"` must report `installs-height`, `--inject-css ".manual-card{align-self:start!important}"` must report `columns-not-flush`, and `--inject-css "::-webkit-scrollbar{width:6px!important}"` must report `installs-scrollbar`.

### What the audit cannot tell you

It measures structure: overlap, clipping, size and names. It does not judge taste, check colour contrast, run a screen reader or run on a real display at 125% or 150% scaling. Look at the screenshots, and check contrast with the handbook's token table. Report those as separate checks, never as a conformance claim.

## Changing the interface

1. Start from the rules above. If a rule has to bend, say why in the pull request.
2. Run the audit at every size before and after. Add a screen to `SCREENS` if you add a screen.
3. Add the screen to `scripts/screenshots/scenarios.cjs` if people will meet it, and regenerate the images ([screenshots](SCREENSHOTS.md)).
4. Update the [quickstart](QUICKSTART.md) and [configuration](CONFIGURATION.md) pages if a label, a default or a behaviour changed.
5. Check the real window on Windows at the default size, at the minimum size, and with the window resized in the manager before opening Settings. The audit stands in for a display. It does not replace one.

## Where things live

| Concern | File |
|---|---|
| Window modes, geometry, stay-on-top | `internal/desktop/app_desktop.go`, `window_state.go`, `window_host.go` |
| Startup card | `internal/desktop/splash.go`, `native_window_windows.go` |
| Layout system and tokens | `internal/desktop/assets/style.css`, from the line `Layout system` onward |
| Status icons, tooltip, scrollbar hue | `internal/desktop/assets/app.js`, `index.html` (the icon sprite) |
| Agent integration states and the capped list | `internal/agents/health.go`, `renderMCPTargets` and `fitMCPTargetList` in `app.js` |
| Tray notification | `internal/desktop/notify.go` and the `notify_*.go` file for each system |
| Audit and fixtures | `scripts/ui-audit/audit.cjs`, `scripts/screenshots/scenarios.cjs` |
