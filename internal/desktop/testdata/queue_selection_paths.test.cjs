const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '..', 'assets', 'app.js'), 'utf8');

function between(startMarker, endMarker) {
  const start = source.indexOf(startMarker);
  const end = source.indexOf(endMarker, start + startMarker.length);
  if (start < 0 || end < 0) throw new Error(`marker not found: ${startMarker} / ${endMarker}`);
  return source.slice(start, end);
}

// Pause clock: the widget timer and run details must stop while the queue is paused.
const clockSource = between('const pauseIntervals = [];', 'function currentElapsed(item)');
const clock = {};
vm.runInNewContext(`${clockSource}
this.pauseIntervals = pauseIntervals;
this.recordPauseState = recordPauseState;
this.activeElapsedMs = activeElapsedMs;
this.pausedMsWithin = pausedMsWithin;`, clock);

test('elapsed time counts normally when the queue was never paused', () => {
  clock.pauseIntervals.length = 0;
  assert.equal(clock.activeElapsedMs(0, 5000), 5000);
});

test('elapsed time excludes the paused span', () => {
  clock.pauseIntervals.length = 0;
  clock.recordPauseState(true, 10000);
  clock.recordPauseState(false, 30000);
  assert.equal(clock.activeElapsedMs(0, 40000), 20000);
});

test('elapsed time freezes while still paused, however long the pause lasts', () => {
  clock.pauseIntervals.length = 0;
  clock.recordPauseState(true, 10000);
  assert.equal(clock.activeElapsedMs(0, 25000), 10000);
  assert.equal(clock.activeElapsedMs(0, 600000), 10000);
});

test('a pause does not reduce a run that started after it ended', () => {
  clock.pauseIntervals.length = 0;
  clock.recordPauseState(true, 10000);
  clock.recordPauseState(false, 30000);
  assert.equal(clock.activeElapsedMs(40000, 50000), 10000);
});

test('repeated pause or resume requests do not create duplicate intervals', () => {
  clock.pauseIntervals.length = 0;
  clock.recordPauseState(true, 10000);
  clock.recordPauseState(true, 12000);
  clock.recordPauseState(false, 30000);
  clock.recordPauseState(false, 31000);
  assert.equal(clock.pauseIntervals.length, 1);
  assert.equal(clock.activeElapsedMs(0, 40000), 20000);
});

test('an unknown start time reports zero rather than a negative or NaN value', () => {
  assert.equal(clock.activeElapsedMs(Number.NaN, 5000), 0);
});

// Path masking: hidden paths must not expose any of their text.
const pathSource = between('let projectPathRevealed = false;', 'function syncPathToggles()');
const paths = {};
vm.runInNewContext(`${pathSource}
this.pathText = pathText;
this.setRevealed = (value) => { projectPathRevealed = value; };`, paths);

test('a hidden project path is replaced with bullets and reveals no text', () => {
  paths.setRevealed(false);
  const shown = paths.pathText('C:\\Users\\AC\\Documents\\GitHub\\Alpha');
  assert.match(shown, /^•+$/);
  assert.ok(!shown.includes('Alpha'));
  assert.ok(!shown.includes('C:'));
});

test('a revealed project path shows the full text', () => {
  paths.setRevealed(true);
  assert.equal(paths.pathText('C:\\Users\\AC\\Documents\\GitHub\\Alpha'), 'C:\\Users\\AC\\Documents\\GitHub\\Alpha');
});

test('masking caps the number of bullets so the length of a path is not leaked', () => {
  paths.setRevealed(false);
  assert.equal(paths.pathText('x'.repeat(200)).length, 24);
  assert.equal(paths.pathText('short').length, 8);
});

test('an empty path shows the fallback in either state', () => {
  paths.setRevealed(false);
  assert.equal(paths.pathText(''), '—');
  paths.setRevealed(true);
  assert.equal(paths.pathText('', 'none'), 'none');
});

// Batch selection: shift-click selects every visible row between two checkboxes.
function row(id, collapsed = false) {
  return {
    dataset: { testCheck: id },
    checked: false,
    closest: () => (collapsed ? {} : null),
  };
}

const rangeSource = between('function setRangeSelected(fromId, toId, checked)', 'function updateSelectionControls()');

function rangeHarness(rows) {
  const context = {
    selected: new Set(),
    document: { querySelectorAll: () => rows },
  };
  vm.runInNewContext(`${rangeSource}\nthis.setRangeSelected = setRangeSelected;`, context);
  return context;
}

test('shift selection covers the inclusive range when the anchor is above', () => {
  const rows = ['a', 'b', 'c', 'd', 'e', 'f'].map(id => row(id));
  const ctx = rangeHarness(rows);
  assert.equal(ctx.setRangeSelected('b', 'e', true), true);
  assert.deepEqual([...ctx.selected].sort(), ['b', 'c', 'd', 'e']);
  assert.deepEqual(rows.map(r => r.checked), [false, true, true, true, true, false]);
});

test('shift selection works in the other direction', () => {
  const rows = ['a', 'b', 'c', 'd', 'e', 'f'].map(id => row(id));
  const ctx = rangeHarness(rows);
  ctx.setRangeSelected('e', 'b', true);
  assert.deepEqual([...ctx.selected].sort(), ['b', 'c', 'd', 'e']);
});

test('rows in collapsed provider groups are skipped and never selected', () => {
  const rows = [row('a'), row('b'), row('c', true), row('d')];
  const ctx = rangeHarness(rows);
  ctx.setRangeSelected('a', 'd', true);
  assert.deepEqual([...ctx.selected].sort(), ['a', 'b', 'd']);
  assert.equal(rows[2].checked, false);
});

test('a range can clear selected rows', () => {
  const rows = ['a', 'b', 'c'].map(id => row(id));
  const ctx = rangeHarness(rows);
  ctx.selected.add('a');
  ctx.selected.add('b');
  ctx.selected.add('c');
  ctx.setRangeSelected('a', 'b', false);
  assert.deepEqual([...ctx.selected], ['c']);
});

test('a range whose anchor is not on screen reports failure and changes nothing', () => {
  const rows = ['a', 'b'].map(id => row(id));
  const ctx = rangeHarness(rows);
  assert.equal(ctx.setRangeSelected('gone', 'b', true), false);
  assert.equal(ctx.selected.size, 0);
});
