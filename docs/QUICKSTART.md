# Quickstart

1. Open **TestDesk**. On a fresh setup, the **Projects** screen opens first so you can add a repository.
2. Click **Add Project** (or enter a folder path directly if the sheet is already open) and browse to a trusted project folder.
3. Click **Preview Detection** to review the detected test tools, leave **Discover tests immediately** checked, and click **Add Project**.
4. In the manager, filter tests by search text, provider, layer, module, status, or tags. Check individual tests or click **Run Provider** / **Run Selected** / **Run All Filtered**. Each test shows its last result as an icon: a dashed circle if it has not run, a green tick for passed, a red cross for failed, and other shapes for skipped, stopped, timed out, queued and running. Hover the icon for the words, and hover any cut-off text to read all of it.
5. Monitor live output. While a run is active, **Live output** is pinned below the test list: collapse it to reclaim space, drag its top edge to resize, or scroll back to inspect earlier output without being pulled to the latest line. When the run finishes, output returns to the **Active Run** pane. Switch to **Recent Runs** to inspect earlier output, click **Rerun Failed** on a failing run, or click **Copy Diagnostics** for a shareable summary.

![Manager window with a live Go test run, showing the provider groups, filters, active run panel, and live output](assets/screenshots/manager-overview.png)

Use **Projects** in the top bar to switch, refresh, rename, or forget workspaces without restarting TestDesk. If a project shows **missing config** or **corrupt config**, use **Regenerate Configuration** to rebuild `testdesk.json` from detection. Corrupt files are backed up before replacement; missing files are regenerated without deleting existing test history.

Open **Settings**, then switch between the **General** tab (widget size, auto-show behaviour, keep controller on top, minimise-to-tray, colour-formatted output, retention) and **Agent Integrations** tab (installing repo skills or MCP host configs). **Workspace Installs** lists each agent host with a green **Active**, orange **Misconfigured** or red **Broken** state, a **Repair** button where one is needed, and a list that scrolls after two and a quarter entries. Projects and Settings open in the window you already have, at its current size, and scroll when the window is small. Opening them never resizes the window, and TestDesk never raises itself above your other windows.

By default, **Compact mode** is set to **Auto (run or minimise)** (`when_active`), positioning a frameless controller in the bottom-left work area, clear of the taskbar. Drag it anywhere to save a new screen location, or click **Reset Position** in Settings. Use the rightmost inline **Hide to Tray** (`×`) button in the controller to tuck it back into the tray; click **Open Manager** (`↗`) to return to the full window. When closing or minimising sends TestDesk to the tray, a notification says it is still running and where its icon is. To quit, use **Exit TestDesk** in the tray menu.

<img src="assets/screenshots/compact-running.png" width="480" alt="Compact controller at medium size while a test run is active, showing the run status, clock, progress bar, counters, and inline playback controls">
