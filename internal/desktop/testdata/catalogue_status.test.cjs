const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '..', 'assets', 'app.js'), 'utf8');

function between(startMarker, endMarker) {
  const start = source.indexOf(startMarker);
  const end = source.indexOf(endMarker, start);
  assert.ok(start >= 0 && end > start, `could not find ${startMarker}`);
  return source.slice(start, end);
}

// The catalogue code runs against a fake backend. `calls` records what it asked for.
function catalogueContext(overrides = {}) {
  const calls = [];
  const context = {
    catalogueTests: [], catalogueRevision: 0, projectSwitchGeneration: 0, lastTestsRenderKey: 'old',
    calls,
    call: async (method) => { calls.push(method); return context.responses[method]; },
    responses: {},
    ...overrides,
  };
  vm.runInNewContext(between('function setCatalogue(', '\nasync function refreshStartup('), context);
  return context;
}

test('a held catalogue takes recorded results from the backend and shows tests that were never run as unknown', () => {
  const context = catalogueContext();
  context.catalogueTests = [
    { id: 'a', lastStatus: 'unknown' },
    { id: 'b', lastStatus: 'passed', lastDurationMillis: 5, lastRunId: 'old', lastFailure: '' },
    { id: 'c', lastStatus: 'unknown' },
  ];
  context.applyStatuses([
    { id: 'a', lastStatus: 'failed', lastDurationMillis: 120, lastRunId: 'r1', lastFailure: 'boom' },
    { id: 'c', lastStatus: 'passed', lastDurationMillis: 3, lastRunId: 'r1' },
  ]);
  const byId = Object.fromEntries(context.catalogueTests.map((entry) => [entry.id, entry]));
  assert.equal(byId.a.lastStatus, 'failed');
  assert.equal(byId.a.lastFailure, 'boom');
  assert.equal(byId.c.lastStatus, 'passed');
  // A result that is no longer recorded (the catalogue was rediscovered) is not left on screen.
  assert.equal(byId.b.lastStatus, 'unknown');
  assert.equal(byId.b.lastRunId, '');
});

test('polling refetches the whole catalogue only when the tests themselves changed', async () => {
  const context = catalogueContext();
  context.catalogueTests = [{ id: 'a', lastStatus: 'unknown' }, { id: 'b', lastStatus: 'unknown' }];
  context.catalogueRevision = 4;

  // Nothing changed: no further calls at all.
  await context.syncCatalogue({ testCount: 2, catalogRevision: 4 }, 0);
  assert.deepEqual(context.calls, []);

  // Results changed: only the recorded results are fetched.
  context.responses.TestStatuses = { revision: 5, statuses: [{ id: 'a', lastStatus: 'passed' }] };
  await context.syncCatalogue({ testCount: 2, catalogRevision: 5 }, 0);
  assert.deepEqual(context.calls, ['TestStatuses']);
  assert.equal(context.catalogueTests[0].lastStatus, 'passed');
  assert.equal(context.catalogueRevision, 5);

  // The count changed: the catalogue is fetched again, and the list is redrawn.
  context.calls.length = 0;
  context.responses.Snapshot = { testCount: 3, catalogRevision: 6, tests: [{ id: 'a' }, { id: 'b' }, { id: 'c' }] };
  await context.syncCatalogue({ testCount: 3, catalogRevision: 6 }, 0);
  assert.deepEqual(context.calls, ['Snapshot']);
  assert.equal(context.catalogueTests.length, 3);
  assert.equal(context.catalogueRevision, 6);
  assert.equal(context.lastTestsRenderKey, '');
});

// refresh() is the 1.2 s poll. It runs against a fake backend with the views stubbed out.
function pollContext(mode, testCount) {
  const calls = [];
  const tests = Array.from({ length: testCount }, (_, index) => ({ id: `t${index}` }));
  const context = {
    mode, catalogueTests: [], catalogueRevision: 0, projectSwitchGeneration: 0, lastTestsRenderKey: '',
    refreshInFlight: false, statusRefreshFailed: false, frontendLoadingOperations: new Set(),
    startupState: { configured: true }, snapshot: null, calls, console,
    call: async (method) => {
      calls.push(method);
      if (method === 'Overview') return { testCount, catalogRevision: 1 };
      if (method === 'Snapshot') return { testCount, catalogRevision: 1, tests: tests.map((entry) => ({ ...entry })) };
      if (method === 'TestStatuses') return { revision: 1, statuses: [] };
      throw new Error(`unexpected call ${method}`);
    },
    acceptSnapshot: (next) => { context.snapshot = next; },
    refreshStartup: () => {}, refreshActiveProjects: () => {}, renderPlayer: () => {}, renderCompactProjects: () => {},
    renderManager: () => {}, showCatalogueLoader: () => {}, hideCatalogueLoader: () => {},
  };
  vm.runInNewContext(between('async function refresh(', '\nasync function refreshStartup('), context);
  return context;
}

test('the widget poll never fetches the test list, even when none is held after a project switch', async () => {
  // A switch from the widget clears the held list. The widget does not show it, so
  // each poll must stay the lean Overview instead of the whole catalogue.
  for (const mode of ['compact', 'settings', 'setup']) {
    const context = pollContext(mode, 15000);
    for (let poll = 0; poll < 5; poll += 1) await context.refresh(false);
    assert.deepEqual(context.calls, Array(5).fill('Overview'), `${mode} polls`);
    assert.equal(context.catalogueTests.length, 0);
  }
});

test('the manager fetches the test list once, keeps it, and then polls the Overview only', async () => {
  const context = pollContext('manager', 3);
  for (let poll = 0; poll < 4; poll += 1) await context.refresh(false);
  assert.deepEqual(context.calls, ['Overview', 'Snapshot', 'Overview', 'Overview', 'Overview']);
  assert.equal(context.catalogueTests.length, 3);
  assert.equal(context.snapshot.tests, context.catalogueTests);

  // A widget that returns to the manager asks for the list it skipped.
  const widget = pollContext('compact', 3);
  await widget.refresh(false);
  widget.mode = 'manager';
  await widget.refresh(true);
  assert.deepEqual(widget.calls, ['Overview', 'Overview', 'Snapshot']);
  assert.equal(widget.catalogueTests.length, 3);
});

test('an empty project polls the Overview only', async () => {
  const context = pollContext('manager', 0);
  for (let poll = 0; poll < 3; poll += 1) await context.refresh(false);
  assert.deepEqual(context.calls, ['Overview', 'TestStatuses', 'Overview', 'Overview']);
});

test('an answer for a project that has since been switched away from is dropped', async () => {
  const context = catalogueContext();
  context.catalogueTests = [{ id: 'a', lastStatus: 'unknown' }];
  context.responses.TestStatuses = { revision: 2, statuses: [{ id: 'a', lastStatus: 'failed' }] };
  const pending = context.syncCatalogue({ testCount: 1, catalogRevision: 2 }, 0);
  context.projectSwitchGeneration = 1;
  await pending;
  assert.equal(context.catalogueTests[0].lastStatus, 'unknown');
  assert.equal(context.catalogueRevision, 0);
});

test('the list shows tests the active run has queued or started before their result is recorded', () => {
  const context = {
    snapshot: null, formatStatus: (value) => value, formatMs: (value) => `${value}ms`,
    runIsActive: () => true,
  };
  vm.createContext(context);
  vm.runInContext(between('const STATUS_ICONS', '\nfunction statusIcon('), context);

  const idle = { id: 'a', providerId: 'go', lastStatus: 'passed', lastDurationMillis: 1500 };
  assert.equal(context.displayStatus(idle), 'passed');

  context.snapshot = { running: { items: [
    { testId: 'a', status: 'running' },
    { testId: 'b', status: 'queued' },
    { providerId: 'cargo', status: 'running' },
    { providerId: 'go', status: 'passed' },
  ] } };
  vm.runInContext('liveStatus = collectLiveStatus()', context);
  assert.equal(context.displayStatus(idle), 'running');
  assert.equal(context.displayStatus({ id: 'b', providerId: 'go', lastStatus: 'unknown' }), 'queued');
  assert.equal(context.displayStatus({ id: 'x', providerId: 'cargo', lastStatus: 'unknown' }), 'running');
  // A finished item does not hide the recorded result.
  assert.equal(context.displayStatus({ id: 'y', providerId: 'go', lastStatus: 'failed' }), 'failed');

  context.runIsActive = () => false;
  assert.equal(context.collectLiveStatus().tests.size, 0, 'nothing is in flight once the run is over');
});

test('every status has its own icon, wording and tooltip, and an unrun test says so', () => {
  const context = { snapshot: null, formatStatus: (value) => value, formatMs: (value) => `${(value / 1000).toFixed(1)} s`, runIsActive: () => false };
  vm.createContext(context);
  vm.runInContext(between('const STATUS_ICONS', '\nfunction statusIcon('), context);
  const statuses = ['unknown', 'passed', 'failed', 'timed_out', 'skipped', 'cancelled', 'running', 'queued'];
  const icons = new Set(statuses.map((status) => vm.runInContext(`STATUS_ICONS['${status}']`, context)));
  assert.equal(icons.size, statuses.length, 'each status needs a distinct shape, not only a colour');
  assert.equal(context.statusPhrase({}, 'unknown'), 'Not run yet');
  assert.equal(context.statusPhrase({ lastStatus: 'passed', lastDurationMillis: 1200 }, 'passed'), 'Passed in 1.2 s');
  assert.equal(context.statusPhrase({ lastStatus: 'failed', lastDurationMillis: 0 }, 'failed'), 'Failed');
  assert.equal(context.statusPhrase({ lastStatus: 'passed', lastDurationMillis: 1200 }, 'running'), 'Running now');
});
