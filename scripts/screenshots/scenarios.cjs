// Fixture data and screen scenarios for the product screenshots.
// Consumed by capture.cjs. Every value here is sample data: project roots use a
// neutral demo path, and test names are real names taken from the TestDesk and
// Workcopy Go test suites. Timestamps are computed from the capture time so the
// running-run clock and "opened" dates look current.

const DEMO_HOME = 'C:\\Users\\demo\\Documents\\GitHub';
const TESTDESK_ROOT = `${DEMO_HOME}\\TestDesk`;
const WORKCOPY_ROOT = `${DEMO_HOME}\\Workcopy`;

function testCase(providerId, providerName, providerKind, layer, name, module, status, extra = {}) {
  return {
    id: `${providerId}:${module}.${name}`,
    providerId,
    providerName,
    providerKind,
    name,
    fullName: `${module}.${name}`,
    selector: name,
    layer,
    module,
    tags: [],
    lastStatus: status,
    lastDurationMillis: 0,
    discoveredAt: null,
    ...extra,
  };
}

function runItem(run, index, test, status, extra = {}) {
  return {
    id: `${run.id}-${index}`,
    runId: run.id,
    providerId: test.providerId,
    providerName: test.providerName,
    providerKind: test.providerKind,
    testId: test.id,
    testName: test.name,
    commandPreview: `go test -run ^${test.name}$ ./${test.module.split('.')[0]}`,
    status,
    durationMillis: status === 'queued' || status === 'running' ? 0 : 900 + index * 137,
    ...extra,
  };
}

function buildFixtures(now = new Date()) {
  const iso = (msAgo) => new Date(now.getTime() - msAgo).toISOString();

  const testdeskProviders = [
    { id: 'go', name: 'Go', kind: 'go', layer: 'unit', root: TESTDESK_ROOT, enabled: true, tags: [] },
    { id: 'dotnet', name: '.NET (xUnit)', kind: 'dotnet', layer: 'unit', root: TESTDESK_ROOT, enabled: true, tags: [] },
    { id: 'cargo', name: 'Cargo', kind: 'cargo', layer: 'integration', root: TESTDESK_ROOT, enabled: true, tags: [] },
  ];

  const testdeskTests = [
    testCase('go', 'Go', 'go', 'unit', 'TestDisconnectCancelsPendingDiscovery', 'internal/mcpbridge', 'passed', { lastDurationMillis: 1204, lastRunId: 'run-live' }),
    testCase('go', 'Go', 'go', 'unit', 'TestBridgeDiscoveryProgressAndCancellation', 'internal/mcpbridge', 'passed', { lastDurationMillis: 3710, lastRunId: 'run-live' }),
    testCase('go', 'Go', 'go', 'unit', 'TestDiscoveryFailureRetainsPreviousProviderCatalog', 'internal/runner', 'passed', { lastDurationMillis: 842, lastRunId: 'run-live' }),
    testCase('go', 'Go', 'go', 'unit', 'TestDiscoveryPersistsTestsAfterLongOutputLine', 'internal/runner', 'passed', { lastDurationMillis: 615, lastRunId: 'run-live' }),
    testCase('go', 'Go', 'go', 'unit', 'TestDiagnosticsRejectsRunPathTraversal', 'internal/manager', 'skipped', { lastDurationMillis: 12, lastRunId: 'run-live', lastFailure: 'skipped by user' }),
    testCase('go', 'Go', 'go', 'unit', 'TestRerunProviderWideScopeFailsClosed', 'internal/manager', 'unknown'),
    testCase('dotnet', '.NET (xUnit)', 'dotnet', 'unit', 'TestDuplicateDotNetCaseCannotBeTargeted', 'SampleSuite', 'unknown'),
    testCase('dotnet', '.NET (xUnit)', 'dotnet', 'unit', 'TestDotNetAdapterFailurePreservesPreviousCatalog', 'SampleSuite', 'unknown'),
    testCase('cargo', 'Cargo', 'cargo', 'integration', 'TestCargoIncompleteDiscoveryRetainsPriorCatalog', 'cargo_discovery', 'unknown'),
    testCase('cargo', 'Cargo', 'cargo', 'integration', 'TestCargoPartialOutputDoesNotPersistPassingEvidence', 'cargo_partial_output', 'failed', { lastDurationMillis: 5230, lastRunId: 'run-failed', lastFailure: 'expected 2 cargo targets after partial output, found 3' }),
  ];

  const workcopyProviders = [
    { id: 'go', name: 'Go', kind: 'go', layer: 'unit', root: WORKCOPY_ROOT, enabled: true, tags: [] },
  ];
  const workcopyTests = [
    testCase('go', 'Go', 'go', 'unit', 'TestSelectedAgentsServeOnlyTheirFiles', 'internal/agents', 'unknown'),
    testCase('go', 'Go', 'go', 'unit', 'TestOwnerConfigOptInCopiesSettingsButNotCredentials', 'internal/agents', 'unknown'),
    testCase('go', 'Go', 'go', 'unit', 'TestDetectionCopiesInstructionsAndNothingElse', 'internal/plan', 'unknown'),
    testCase('go', 'Go', 'go', 'unit', 'TestSymbolicLinksAreNeverFollowed', 'internal/plan', 'unknown'),
    testCase('go', 'Go', 'go', 'unit', 'TestExecutableBitIsKeptOnlyWhenAsked', 'internal/plan', 'unknown'),
    testCase('go', 'Go', 'go', 'unit', 'TestClientNamesSelectTheirTool', 'internal/agents', 'unknown'),
    testCase('go', 'Go', 'go', 'unit', 'TestSelectionPrecedenceAndFallbacks', 'internal/agents', 'unknown'),
  ];

  const projects = [
    { root: TESTDESK_ROOT, name: 'TestDesk', active: true, configured: true, lastOpened: iso(5 * 60e3), providerCount: testdeskProviders.length, testCount: testdeskTests.length },
    { root: WORKCOPY_ROOT, name: 'Workcopy', active: false, configured: true, lastOpened: iso(42 * 60e3), providerCount: workcopyProviders.length, testCount: workcopyTests.length },
  ];

  const ui = {
    theme: 'dark',
    widgetMode: 'always',
    widgetSize: 'medium',
    alwaysOnTop: true,
    topmostMode: 'always',
    startMinimized: false,
    compactWidth: 400,
    compactHeight: 240,
    compactExpandedHeight: 420,
    managerWidth: 1280,
    managerHeight: 820,
  };

  const startup = {
    configured: true,
    projectRoot: TESTDESK_ROOT,
    projectName: 'TestDesk',
    suggestedProjectRoot: TESTDESK_ROOT,
    preferencePath: `${DEMO_HOME}\\..\\AppData\\Roaming\\TestDesk\\preferences.json`,
    configPath: `${TESTDESK_ROOT}\\testdesk.json`,
    providers: testdeskProviders,
    projects,
    ui,
    detectedPreview: null,
  };

  const testsWithStatus = (tests) => tests.map((t) => ({ ...t }));

  // Run in progress: five tests passed, the sixth is running, the rest are queued.
  const liveRun = {
    id: 'run-live',
    status: 'running',
    createdAt: iso(40e3),
    startedAt: iso(40e3),
    currentIndex: 5,
    total: testdeskTests.length,
    passed: 5,
    failed: 0,
    skipped: 0,
    cancelled: 0,
    items: testdeskTests.map((t, i) =>
      runItem({ id: 'run-live' }, i, t, i < 5 ? 'passed' : i === 5 ? 'running' : 'queued', {
        startedAt: i <= 5 ? iso((40 - i * 5) * 1e3) : null,
        finishedAt: i < 5 ? iso((35 - i * 5) * 1e3) : null,
      })),
  };

  // Completed run with one failure, shown on the Recent Runs tab.
  const failedTestName = 'TestCargoPartialOutputDoesNotPersistPassingEvidence';
  const failedRun = {
    id: 'run-failed',
    status: 'failed',
    createdAt: iso(18 * 60e3),
    startedAt: iso(18 * 60e3),
    finishedAt: iso(17 * 60e3),
    currentIndex: testdeskTests.length,
    total: testdeskTests.length,
    passed: testdeskTests.length - 1,
    failed: 1,
    skipped: 0,
    cancelled: 0,
    logPath: 'run-failed.log',
    items: testdeskTests.map((t, i) => {
      const failed = t.name === failedTestName;
      return runItem({ id: 'run-failed' }, i, t, failed ? 'failed' : 'passed', {
        error: failed ? 'expected 2 cargo targets after partial output, found 3' : undefined,
        startedAt: iso((18 * 60 - i * 9) * 1e3),
        finishedAt: iso((18 * 60 - i * 9 - 6) * 1e3),
      });
    }),
  };

  const runLogs = {
    'run-live': [
      '▶ Discovering Go tests in TestDesk',
      '✔ TestDisconnectCancelsPendingDiscovery  1.2s',
      '✔ TestBridgeDiscoveryProgressAndCancellation  3.7s',
      '✔ TestDiscoveryFailureRetainsPreviousProviderCatalog  0.8s',
      '✔ TestDiscoveryPersistsTestsAfterLongOutputLine  0.6s',
      '▶ TestDiagnosticsRejectsRunPathTraversal',
    ].join('\n'),
    'run-failed': [
      '▶ Running 11 tests for TestDesk',
      '✔ Go: 6 passed',
      '✔ .NET (xUnit): 2 passed',
      '✖ Cargo: TestCargoPartialOutputDoesNotPersistPassingEvidence',
      '    expected 2 cargo targets after partial output, found 3',
      '✔ Cargo: 2 passed',
      'Finished: 10 passed, 1 failed in 18.4s',
    ].join('\n'),
  };

  const snapshot = (tests, running, recentRuns) => ({
    projectName: 'TestDesk',
    providerCount: testdeskProviders.length,
    testCount: tests.length,
    queuedCount: 0,
    paused: false,
    running: running || null,
    recentRuns,
    tests: testsWithStatus(tests),
    activeProviderIds: testdeskProviders.map((p) => p.id),
    generatedAt: now.toISOString(),
  });

  // A project whose Go packages exit non-zero while listing, but whose tests are all listed.
  const noticeSnapshot = {
    ...snapshot(testdeskTests, null, []),
    discoveryState: 'completed',
    discoveryError: 'go-test: 2 packages exited non-zero while listing; 106 tests still listed',
    discoveryIssues: [{
      providerId: 'go', providerName: 'Go', code: 'listed_with_failure', severity: 'warning',
      summary: '2 packages exited non-zero while listing; 106 tests still listed',
      hint: "Usually a TestMain that enforces a gate. The tests are included; run them to see the gate's verdict.",
      detail: 'example/internal/server: MCP tools never called by a test: tool_status, tool_sync\nexample/tests/acceptance: CLI commands never run by an acceptance test: create, destroy',
      listed: 106,
    }],
  };

  // A project where most providers failed for one reason and one for another.
  const sdkHint = 'Only the .NET runtime is installed (C:\\Program Files\\dotnet). Install a .NET SDK from https://dot.net, or set DOTNET_ROOT to an installation that includes one.';
  const sdkProviders = ['Billing', 'Catalog', 'Checkout', 'Customers', 'Inventory', 'Orders', 'Payments', 'Pricing', 'Search', 'Shipping', 'Tax', 'Identity'];
  const problemsSnapshot = {
    ...snapshot([], null, []),
    discoveryState: 'failed',
    discoveryError: '13 of 13 providers reported problems: .NET SDK not found (12); Exited with code 1',
    discoveryIssues: [
      ...sdkProviders.map((name) => ({
        providerId: `dotnet-${name.toLowerCase()}`, providerName: `.NET: ${name}.Tests`, code: 'dotnet_sdk_missing', severity: 'error',
        summary: '.NET SDK not found', hint: sdkHint,
      })),
      {
        providerId: 'go-test', providerName: 'Go test', code: 'exit_nonzero', severity: 'error', summary: 'Exited with code 1',
        hint: "Run the provider's discovery command in a terminal to see the full output.",
        detail: '# example/internal/store\ninternal/store/store.go:41:2: undefined: Open\nFAIL\texample/internal/store [build failed]',
      },
    ],
  };

  // One agent in each state the Agent Integrations list can show, so the list is
  // long enough to scroll and the states can be seen side by side.
  const exe = 'C:\\\\Tools\\\\TestDesk\\\\TestDesk.exe';
  const jsonManual = `{\n  "mcpServers": {\n    "testdesk": {\n      "command": "${exe}",\n      "args": ["mcp"]\n    }\n  }\n}`;
  const mcpTarget = (id, name, description, scope, configPath, state, healthDetail = '') => ({
    id, name, description, scope, configPath,
    detected: state !== 'available', installed: ['active', 'misconfigured', 'broken'].includes(state),
    health: state, healthDetail, canInstall: true, commandPreview: ['TestDesk.exe', 'mcp'],
    manual: id === 'codex' ? `[mcp_servers.testdesk]\ncommand = "${exe}"\nargs = ["mcp"]\nenabled = true\nstartup_timeout_sec = 20\ntool_timeout_sec = 600\n` : jsonManual,
    notes: [], manualOnly: false,
  });
  const mcpTargets = [
    mcpTarget('claude', 'Claude (Desktop & Code)', 'Anthropic Claude Code (.mcp.json) & Claude Desktop application configuration.', 'Project & User config', '.mcp.json / claude_desktop_config.json', 'active'),
    mcpTarget('codex', 'Codex', 'OpenAI Codex CLI / IDE extension stdio MCP configuration.', 'User config', '~/.codex/config.toml', 'misconfigured', 'The entry is switched off in this workspace\'s config. Enable it there or reinstall.'),
    mcpTarget('cursor-gemini', 'Antigravity & Cursor', 'Google Antigravity / Gemini (~/.gemini/config/mcp_config.json) & Cursor IDE (.cursor/mcp.json).', 'Project & User config', 'mcp_config.json / .cursor/mcp.json', 'broken', 'D:\\Old\\TestDesk\\TestDesk.exe was not found, so this workspace cannot start TestDesk. Reinstall to point it at this copy.'),
    mcpTarget('windsurf', 'Windsurf / Cascade', 'Codeium Windsurf IDE & Cascade MCP server configuration.', 'User config', '~/.codeium/windsurf/mcp_config.json', 'detected', 'TestDesk is not set up for this workspace yet.'),
    mcpTarget('cline', 'VS Code / GitHub Copilot (.vscode/mcp.json)', 'VS Code workspace MCP configuration (.vscode/mcp.json) using the servers schema.', 'Project config', '.vscode/mcp.json', 'detected', 'TestDesk is not set up for this workspace yet.'),
    mcpTarget('opencode', 'OpenCode', 'Project opencode.json local MCP server configuration.', 'Project config', 'opencode.json', 'available', 'This workspace was not found on this machine.'),
  ];
  const activeProjectsList = projects.map((p) => ({ root: p.root, name: p.name, active: true, configured: true, providerCount: p.providerCount, testCount: p.testCount, lastOpened: p.lastOpened }));

  return {
    startup,
    projects,
    ui,
    mcpTargets,
    activeProjects: activeProjectsList,
    testdeskTests,
    liveSnapshot: snapshot(testdeskTests, liveRun, []),
    failedSnapshot: snapshot(testdeskTests, null, [failedRun]),
    idleSnapshot: snapshot(testdeskTests, null, []),
    noticeSnapshot,
    problemsSnapshot,
    runLogs,
    workcopyProviders,
    workcopyTests,
  };
}

// Each shot names one screen state. `js` runs in the page after the app has booted.
// Keep each shot distinct: one screen, one purpose, no near-duplicates.
const SHOTS = [
  {
    name: 'manager-overview',
    description: 'Main manager with the discovered test inventory and no active run',
    width: 940,
    height: 620,
    snapshot: 'idle',
    js: `await setMode('manager'); await refresh(true); setRunPane('active'); renderManager();`,
  },
  {
    name: 'manager-live-output',
    description: 'Active run details alongside colour-formatted output below the test list',
    width: 940,
    height: 620,
    snapshot: 'live',
    js: `
      await setMode('manager');
      await refresh(true);
      await new Promise(resolve => setTimeout(resolve, 250));
      const panel = document.getElementById('liveOutputPanel');
      if (panel.classList.contains('hidden')) throw new Error('live output panel is hidden during an active run');
      if (document.getElementById('logOutput').parentElement.id !== 'liveLogHost') throw new Error('live output is not below the test list');
      if (document.getElementById('activeLogHost') || document.getElementById('logSourceBadge') || document.getElementById('copyOutputBtn')) throw new Error('the old Active Run output pane is still present');
      const details = document.getElementById('runDetailsPanel');
      if (!details || !details.textContent.includes('Up next') || !details.textContent.includes('Current command')) throw new Error('run details do not show execution context');
      const outputHeight = Number.parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--live-output-height'));
      // The default is 220px, reduced when the window leaves less room beside the list.
      if (!(outputHeight >= 140 && outputHeight <= 220)) throw new Error('unexpected live output height: ' + outputHeight);
      if (!document.querySelector('.log-line.pass')) throw new Error('passed output is not colour classified');
      document.getElementById('liveOutputToggle').click();
      await new Promise(resolve => setTimeout(resolve, 50));
      if (!panel.classList.contains('collapsed')) throw new Error('live output did not collapse');
      document.getElementById('liveOutputToggle').click();
      await new Promise(resolve => setTimeout(resolve, 50));
      if (panel.classList.contains('collapsed')) throw new Error('live output did not expand');
    `,
  },
  {
    name: 'manager-recent-failure',
    description: 'Manager window showing a failed run on the Recent Runs tab',
    width: 940,
    height: 620,
    snapshot: 'failed',
    js: `await setMode('manager'); await refresh(true); setRunPane('recent'); renderManager();`,
  },
  {
    name: 'manager-discovery-notice',
    description: 'A notice above the list: tests were listed, but a package exited non-zero while listing',
    width: 940,
    height: 620,
    snapshot: 'notice',
    js: `
      await setMode('manager'); await refresh(true); renderManager();
      const banner = document.getElementById('discoveryBanner');
      if (banner.classList.contains('hidden')) throw new Error('the discovery notice is not visible');
      if (!banner.classList.contains('notice')) throw new Error('a warning-only discovery must use the quiet notice style');
      if (document.getElementById('discoveryBannerSummary').textContent.length > 120) throw new Error('the notice is not a short sentence');
    `,
  },
  {
    name: 'manager-discovery-problems',
    description: 'Every provider failed: one grouped cause above an explanatory empty list, not a wall of text',
    width: 940,
    height: 620,
    snapshot: 'problems',
    js: `
      await setMode('manager'); await refresh(true); renderManager();
      const banner = document.getElementById('discoveryBanner');
      if (banner.classList.contains('hidden') || !banner.classList.contains('error')) throw new Error('the problems notice is not shown as an error');
      const summary = document.getElementById('discoveryBannerSummary').textContent;
      if (summary.length > 120 || !summary.includes('.NET SDK not found')) throw new Error('the notice should name one grouped cause concisely: ' + summary);
      if (!document.getElementById('testGroups').textContent.includes('notice above')) throw new Error('the empty list does not point at the notice');
      if (document.getElementById('toast') && !document.getElementById('toast').classList.contains('hidden')) throw new Error('a toast is showing; the notice replaces it');
    `,
  },
  {
    name: 'discovery-details',
    description: 'Details dialog: causes grouped, affected providers as chips, one action per cause',
    width: 940,
    height: 620,
    snapshot: 'problems',
    js: `
      await setMode('manager'); await refresh(true); renderManager();
      document.getElementById('discoveryDetailsBtn').click();
      await new Promise((resolve) => setTimeout(resolve, 100));
      const dialog = document.getElementById('discoveryDialog');
      if (!dialog.open) throw new Error('the details dialog did not open');
      const groups = dialog.querySelectorAll('.discovery-group');
      if (groups.length !== 2) throw new Error('expected 2 grouped causes, found ' + groups.length);
      if (!groups[0].textContent.includes('12 providers')) throw new Error('the 12 identical failures were not grouped');
      if (document.activeElement && document.activeElement.textContent.trim() !== 'Close') throw new Error('focus should start on Close, not on ' + document.activeElement.tagName + ' ' + document.activeElement.textContent.trim());
      const box = dialog.getBoundingClientRect();
      if (box.bottom > window.innerHeight || box.top < 0) throw new Error('the dialog overflows the window');
    `,
  },
  {
    name: 'startup-loading',
    description: 'The startup card: a small borderless window that floats over the desktop, shown here on a stand-in desktop',
    width: 648,
    height: 418,
    snapshot: 'idle',
    js: `
      const root = document.documentElement;
      root.dataset.splash = 'floating';
      root.classList.add('boot');
      root.style.setProperty('background', 'radial-gradient(120% 120% at 20% 10%, #3b4a7a 0%, #1c2540 55%, #121829 100%)', 'important');
      lastView = '';
      presentLoading({ active: true, operation: 'startup', title: 'Opening your project', detail: 'TestDesk', percent: 42 });
      applyMode('loading');
      await new Promise((resolve) => setTimeout(resolve, 100));
      const card = document.querySelector('.splash-card').getBoundingClientRect();
      if (Math.abs(card.width - 560) > 1 || Math.abs(card.height - 330) > 1) throw new Error('the startup card is ' + Math.round(card.width) + 'x' + Math.round(card.height) + ', not 560x330');
      if (card.left < 40 || card.top < 40 || window.innerWidth - card.right < 40 || window.innerHeight - card.bottom < 40) throw new Error('the card has no room around it for its shadow');
    `,
  },
  {
    name: 'loading-overlay',
    description: 'Loading after startup: a small card over the screen that was already open',
    width: 940,
    height: 620,
    snapshot: 'idle',
    js: `
      await setMode('manager'); await refresh(true);
      presentLoading({ active: true, operation: 'switch-project', title: 'Loading project workspace', detail: 'Workcopy', percent: 40 });
      applyMode('loading');
      await new Promise((resolve) => setTimeout(resolve, 450));
      if (document.getElementById('manager').classList.contains('hidden')) throw new Error('the open screen was blanked while loading');
      if (document.getElementById('splash').classList.contains('hidden')) throw new Error('the loading card never appeared');
    `,
  },
  {
    name: 'manager-test-results',
    description: 'Test list after a run: an icon and a colour rail per result, and a tooltip with the full text',
    width: 1157,
    height: 770,
    snapshot: 'failed',
    js: `
      await setMode('manager'); await refresh(true);
      const failedRow = [...document.querySelectorAll('.status-icon.failed')][0];
      if (!failedRow) throw new Error('no failed test is shown');
      if ([...document.querySelectorAll('.test-row')].some((row) => /Not run/.test(row.textContent))) throw new Error('the repeated Not run text is back in the list');
      // Give the list the room: collapse the output panel, then bring the failed test into view.
      const toggle = document.getElementById('liveOutputToggle');
      if (toggle && toggle.getAttribute('aria-expanded') === 'true') toggle.click();
      await new Promise((resolve) => setTimeout(resolve, 100));
      failedRow.scrollIntoView({ block: 'center' });
      // Scroll events arrive after the scroll, and a scroll hides the tooltip, so let them land first.
      await new Promise((resolve) => setTimeout(resolve, 400));
      showTip(tipFor(failedRow));
      if (document.getElementById('tip').hidden) throw new Error('the status tooltip did not open');
    `,
  },  {
    name: 'compact-running',
    description: 'Compact controller while one project runs its tests',
    width: 480,
    height: 106,
    snapshot: 'live',
    js: `await setMode('compact'); await refresh(false); renderPlayer();`,
  },
  {
    name: 'compact-small-running',
    description: 'Small compact HUD (380px) while a run is active, with the optional heading parts collapsed to fit',
    width: 380,
    height: 96,
    snapshot: 'live',
    js: `startupState.ui.widgetSize = 'small'; await setMode('compact'); await refresh(false); renderPlayer();`,
  },
  {
    name: 'compact-multi-project',
    description: 'Compact controller with two active projects, TestDesk and Workcopy',
    width: 480,
    height: 106,
    snapshot: 'live',
    js: `await setMode('compact'); await refresh(false); renderCompactProjects(); renderPlayer();`,
  },
  {
    name: 'projects',
    description: 'Projects page listing the connected TestDesk and Workcopy workspaces',
    width: 940,
    height: 620,
    snapshot: 'idle',
    js: `await setMode('setup');`,
  },
  {
    name: 'settings-general',
    description: 'Settings, General tab: compact controller, styled preferences and Reset Position',
    width: 940,
    height: 620,
    snapshot: 'idle',
    js: `
      await setMode('settings');
      setSettingsPane('general');
      const reset = document.getElementById('resetWidgetBtn');
      const pinRow = document.querySelector('.pin-control-row');
      if (reset.textContent.trim() !== 'Reset Position') throw new Error('reset button label was not updated');
      if (!pinRow || !pinRow.contains(document.getElementById('topmostModeSelect')) || !pinRow.contains(reset)) throw new Error('reset button is not beside the Keep controller on top selector');
      const select = document.getElementById('topmostModeSelect').getBoundingClientRect();
      if (select.width < 150) throw new Error('the Keep controller on top selector is only ' + Math.round(select.width) + 'px wide, so its options are clipped');
      if (!document.getElementById('topmostHint').textContent.includes('never stays on top')) throw new Error('the setting does not say that it only applies to the compact controller');
      const checkbox = document.getElementById('minimiseToTrayToggle');
      const checkboxStyle = getComputedStyle(checkbox);
      if (Number.parseFloat(checkboxStyle.width) < 20 || Number.parseFloat(checkboxStyle.height) < 20) throw new Error('settings checkbox is too small');
      const toggleStyle = getComputedStyle(checkbox.closest('.preference-toggle'));
      if (toggleStyle.flexDirection !== 'row') throw new Error('settings checkbox and label are not on one row');
    `,
  },
  {
    name: 'settings-agent-integrations',
    description: 'Settings, Agent Integrations tab: detected agent workspaces beside the manual MCP configuration',
    width: 1157,
    height: 770,
    snapshot: 'idle',
    js: `await setMode('settings'); setSettingsPane('agents'); await new Promise(r => setTimeout(r, 150)); document.querySelector('.settings-scroll').scrollTop = 1e6;`,
  },
];

module.exports = { buildFixtures, SHOTS, DEMO_HOME, TESTDESK_ROOT, WORKCOPY_ROOT };
