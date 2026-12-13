const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '..', 'assets', 'app.js'), 'utf8');

function extract(name, nextName) {
  const start = source.indexOf(`function ${name}(`);
  const end = source.indexOf(`\nfunction ${nextName}(`, start);
  assert.ok(start >= 0 && end > start, `${name} is available`);
  return source.slice(start, end);
}

const toneSource = extract('logEntryTone', 'logEntries');
const pinnedSource = extract('runForOutput', 'clampLiveOutputHeight');
const entriesSource = extract('logEntries', 'formatLog');
const formatStart = source.indexOf('function formatLog(');
const formatEnd = source.indexOf('\nasync function refresh(', formatStart);
assert.ok(formatStart >= 0 && formatEnd > formatStart, 'formatLog is available');
const formatSource = source.slice(formatStart, formatEnd);

function context() {
  const ctx = { snapshot: { running: { currentIndex: 0, items: [{ providerKind: 'go-test' }] } } };
  vm.runInNewContext(`${toneSource}\n${entriesSource}\n${formatSource}\nthis.logEntryTone = logEntryTone; this.logEntries = logEntries; this.formatLog = formatLog;`, ctx);
  return ctx;
}

test('summary lines with zero failures are not coloured as failures', () => {
  const ctx = context();
  assert.equal(ctx.logEntryTone('0 failed'), '');
  assert.equal(ctx.logEntryTone('Tests: 0 failed, 5 passed, 5 total'), '');
  assert.equal(ctx.logEntryTone('1 failed, 4 passed'), 'fail');
  assert.equal(ctx.logEntryTone('12 failed'), 'fail');
});

test('provider-aware result prefixes classify pass, fail and skip', () => {
  const ctx = context();
  assert.equal(ctx.logEntryTone('--- PASS: TestAlpha'), 'pass');
  assert.equal(ctx.logEntryTone('✔ TestAlpha'), 'pass');
  assert.equal(ctx.logEntryTone('✖ TestBeta'), 'fail');
  assert.equal(ctx.logEntryTone('--- FAIL: TestBeta'), 'fail');
  assert.equal(ctx.logEntryTone('↷ TestSkipped'), 'skip');
});

test('go json events retain their text and classify by action', () => {
  const ctx = context();
  const entries = ctx.logEntries('{"Action":"pass","Test":"TestAlpha"}\n{"Action":"fail","Test":"TestBeta"}');
  assert.deepEqual(Array.from(entries, entry => ({ text: entry.text, tone: entry.tone })), [
    { text: '[PASS] TestAlpha', tone: 'pass' },
    { text: '[FAIL] TestBeta', tone: 'fail' },
  ]);
});

test('untrusted markup remains text and raw formatting is not altered', () => {
  const ctx = context();
  const raw = '<img src=x onerror=alert(1)>\n<script>alert(1)</script>';
  assert.equal(ctx.formatLog(raw), raw);
  const entries = ctx.logEntries(raw);
  assert.equal(entries[0].text, '<img src=x onerror=alert(1)>');
  assert.equal(entries[1].text, '<script>alert(1)</script>');
});

test('live output stays pinned for active and paused runs and returns at terminal state', () => {
  const ctx = { snapshot: { running: { id: 'run-1', status: 'running' } }, selectedRunId: '', liveOutputRunId: '' };
  vm.runInNewContext(`${pinnedSource}\nthis.liveOutputPinned = liveOutputPinned; this.runForOutput = runForOutput;`, ctx);
  assert.equal(ctx.liveOutputPinned(), true);
  ctx.snapshot.running.status = 'queued';
  assert.equal(ctx.liveOutputPinned(), true);
  ctx.snapshot.paused = true;
  assert.equal(ctx.liveOutputPinned(), true);
  for (const status of ['passed', 'failed', 'skipped', 'cancelled', 'timed_out', 'unknown']) {
    ctx.snapshot.running.status = status;
    assert.equal(ctx.liveOutputPinned(), false, `${status} must return output to Active Run`);
  }
  ctx.snapshot.running = null;
  assert.equal(ctx.liveOutputPinned(), false);
});

test('a saved run shares the output panel without being treated as live', () => {
  const ctx = {
    snapshot: {
      running: { id: 'run-1', status: 'running' },
      recentRuns: [{ id: 'run-old', status: 'failed' }],
    },
    selectedRunId: '',
    liveOutputRunId: '',
  };
  vm.runInNewContext(`${pinnedSource}\nthis.liveOutputPinned = liveOutputPinned; this.runForOutput = runForOutput;`, ctx);
  assert.equal(ctx.liveOutputPinned(), true);
  ctx.selectedRunId = 'run-old';
  assert.equal(ctx.runForOutput().id, 'run-old');
  assert.equal(ctx.liveOutputPinned(), false, 'saved output must not be labelled as live');
  ctx.selectedRunId = 'run-1';
  assert.equal(ctx.liveOutputPinned(), true);
  ctx.snapshot.running = { id: 'run-2', status: 'running' };
  assert.equal(ctx.runForOutput().id, 'run-2');
  assert.equal(ctx.liveOutputPinned(), true, 'a new run takes over from the previous selection');
  assert.equal(ctx.selectedRunId, 'run-2');
});

test('the latest saved run remains available when no run is active', () => {
  const ctx = {
    snapshot: { running: null, recentRuns: [{ id: 'run-latest', status: 'passed' }] },
    selectedRunId: '',
    liveOutputRunId: '',
  };
  vm.runInNewContext(`${pinnedSource}\nthis.liveOutputPinned = liveOutputPinned; this.runForOutput = runForOutput;`, ctx);
  assert.equal(ctx.runForOutput().id, 'run-latest');
  assert.equal(ctx.liveOutputPinned(), false);
  ctx.selectedRunId = 'run-earlier';
  assert.equal(ctx.runForOutput().id, 'run-latest', 'unknown selections fall back to the latest saved run');
});
