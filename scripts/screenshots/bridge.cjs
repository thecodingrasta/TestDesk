// The fake Go backend the screenshot and layout-audit scripts give the real UI.
// Shared so both tools exercise the page with exactly the same data.

// The bridge answers every call the page makes. Unknown methods resolve to undefined
// instead of throwing, so an unexpected call shows up as a visible gap in the screenshot
// rather than a silent test pass.
function bridgeSource(fixtures, snapshot) {
  const payload = JSON.stringify({ ...fixtures, snapshot });
  return `(() => {
  const data = ${payload};
  const api = {
    LoadingState: async () => ({ active: false }),
    Initialise: async () => ({ startup: data.startup, snapshot: data.snapshot }),
    Startup: async () => data.startup,
    Snapshot: async () => JSON.parse(JSON.stringify(data.snapshot)),
    Overview: async () => { const { tests, ...rest } = JSON.parse(JSON.stringify(data.snapshot)); return rest; },
    TestStatuses: async () => ({ revision: data.snapshot.catalogRevision || 0, statuses: (data.snapshot.tests || []).filter((test) => test.lastStatus && test.lastStatus !== 'unknown').map((test) => ({ id: test.id, lastStatus: test.lastStatus, lastDurationMillis: test.lastDurationMillis, lastRunId: test.lastRunId, lastFailure: test.lastFailure })) }),
    SplashStyle: async () => '',
    ActiveProjects: async () => data.activeProjects,
    ListProjects: async () => data.projects,
    MCPWorkspaces: async () => data.mcpTargets,
    SetWindowMode: async () => {},
    SetCompactExpanded: async () => {},
    ApplyWidgetVisibility: async () => {},
    SaveUI: async () => data.ui,
    SavePreferences: async () => data.ui,
    SetLiveOutputLayout: async (height, collapsed) => ({ ...data.ui, liveOutputHeight: height, liveOutputCollapsed: collapsed }),
    Control: async () => {},
    SwitchProject: async () => ({ startup: data.startup, snapshot: data.snapshot }),
    Diagnostics: async (runId) => ({ run: [data.snapshot.running, ...data.snapshot.recentRuns].find((r) => r && r.id === runId) || null, log: data.runLogs[runId] || '', path: '' }),
    Discover: async () => data.snapshot,
    WindowSize: async () => ({ width: 1280, height: 820 }),
  };
  window.go = { desktop: { App: new Proxy(api, { get: (target, prop) => (prop in target ? target[prop] : async () => undefined) }) } };
})();`;
}


module.exports = { bridgeSource };
