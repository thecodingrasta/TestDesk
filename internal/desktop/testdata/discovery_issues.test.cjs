const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '..', 'assets', 'app.js'), 'utf8');

// Pulls one top-level function (or a block starting at `startMarker`) out of app.js
// so it can run without the DOM, the Wails bridge or the rest of the UI.
function between(startMarker, endMarker) {
  const start = source.indexOf(startMarker);
  const end = source.indexOf(endMarker, start);
  assert.ok(start >= 0 && end > start, `${startMarker} ... ${endMarker} is available`);
  return source.slice(start, end);
}

const countSource = between('function count(', '\nfunction showToast(');
// The block holds the pure helpers (grouping, banner copy, dismissal key, details text)
// and also the DOM renderers between them, which are simply never called here.
const issuesSource = between('function discoveryIssues()', '\nconst DIALOG_PROVIDER_LIMIT');

function context(snapshot, startupState = { projectRoot: '/work/app' }) {
  const ctx = { snapshot, startupState };
  vm.runInNewContext(
    `${countSource}\n${issuesSource}\nthis.groupIssues = groupIssues; this.bannerCopy = bannerCopy; this.issuesKey = issuesKey; this.issueDetailsText = issueDetailsText; this.discoveryIssues = discoveryIssues;`,
    ctx,
  );
  return ctx;
}

const sdk = (name) => ({
  providerId: `dotnet-${name}`, providerName: `.NET: ${name}`, code: 'dotnet_sdk_missing', severity: 'error',
  summary: '.NET SDK not found', hint: 'Install a .NET SDK.',
});

test('twenty-five identical failures read as one cause, not twenty-five', () => {
  const issues = Array.from({ length: 25 }, (_, i) => sdk(`project-${String(i + 1).padStart(2, '0')}`));
  const ctx = context({ testCount: 0, discoveryState: 'failed', discoveryIssues: issues });
  const groups = ctx.groupIssues(issues);
  assert.equal(groups.length, 1);
  assert.equal(groups[0].issues.length, 25);
  const copy = ctx.bannerCopy(issues);
  assert.equal(copy.title, 'No tests could be discovered');
  assert.equal(copy.tone, 'error');
  assert.equal(copy.summary, '.NET SDK not found · 25 providers');
  assert.ok(copy.summary.length < 60, 'the banner sentence must stay short');
});

test('different causes are separate groups, most affected first, errors before notices', () => {
  const issues = [
    { providerId: 'a', code: 'listed_with_failure', severity: 'warning', summary: 'Gate exited non-zero', listed: 5 },
    { providerId: 'b', code: 'exit_nonzero', severity: 'error', summary: 'Exited with code 1' },
    sdk('x'), sdk('y'), sdk('z'),
  ];
  const ctx = context({ testCount: 3, discoveryIssues: issues });
  const groups = ctx.groupIssues(issues);
  assert.deepEqual(Array.from(groups, (group) => group.summary), ['.NET SDK not found', 'Exited with code 1', 'Gate exited non-zero']);
  const copy = ctx.bannerCopy(issues);
  assert.equal(copy.title, 'Some tests could not be discovered');
  assert.match(copy.summary, /\+2 more causes$/);
});

test('a warning-only result is a quiet notice, never an error', () => {
  const issues = [{ providerId: 'go', code: 'listed_with_failure', severity: 'warning', summary: '2 packages exited non-zero while listing; 106 tests still listed', listed: 106 }];
  const copy = context({ testCount: 417, discoveryIssues: issues }).bannerCopy(issues);
  assert.equal(copy.tone, 'notice');
  assert.equal(copy.title, 'Discovery finished with an issue');
});

test('one cause with a single provider has no provider count suffix', () => {
  const issues = [{ providerId: 'go', code: 'exit_nonzero', severity: 'error', summary: 'Exited with code 1' }];
  assert.equal(context({ testCount: 0, discoveryIssues: issues }).bannerCopy(issues).summary, 'Exited with code 1');
});

test('the dismissal key changes when the problems change, so a new problem is not hidden', () => {
  const first = [sdk('a')];
  const second = [sdk('a'), sdk('b')];
  const ctx = context({ testCount: 0, discoveryState: 'failed', discoveryIssues: first });
  const keyFirst = ctx.issuesKey(first);
  assert.equal(ctx.issuesKey(first), keyFirst, 'the same problems keep the same key');
  assert.notEqual(ctx.issuesKey(second), keyFirst);
  assert.notEqual(context({ testCount: 0, discoveryState: 'failed', discoveryIssues: first }, { projectRoot: '/other' }).issuesKey(first), keyFirst, 'another project must not inherit a dismissal');
});

test('missing or malformed issue data never throws', () => {
  for (const snapshot of [null, {}, { discoveryIssues: null }, { discoveryIssues: 'nope' }, { discoveryIssues: {} }]) {
    assert.deepEqual(Array.from(context(snapshot).discoveryIssues()), []);
  }
});

test('the copied details name every provider and keep the technical detail', () => {
  const issues = [{ ...sdk('billing'), detail: 'line one\nline two', retained: 3 }, sdk('catalog')];
  const text = context({ discoveryIssues: issues }).issueDetailsText(issues);
  assert.match(text, /\.NET SDK not found \(2 providers\)/);
  assert.match(text, /\.NET: billing \[dotnet-billing\], 3 earlier results kept/);
  assert.match(text, /\.NET: catalog \[dotnet-catalog\]/);
  assert.match(text, /line one/);
  assert.match(text, /line two/);
});

test('a toast is clamped so tool output can never fill the screen again', () => {
  const toastSource = between('const TOAST_LIMIT', '\nfunction confirmAction(');
  const element = { textContent: '', classList: { remove() {}, add() {} } };
  const ctx = { $: () => element, clearTimeout() {}, setTimeout: () => 0, toastTimer: null };
  vm.runInNewContext(`${toastSource}\nthis.showToast = showToast; this.limit = TOAST_LIMIT;`, ctx);
  const wall = 'Discovery warning: dotnet-project-01: exit status 0x8000809b (retained 0 previously discovered tests); '.repeat(30);
  ctx.showToast(wall);
  assert.ok(element.textContent.length <= ctx.limit, `toast is ${element.textContent.length} characters`);
  assert.ok(element.textContent.endsWith('…'));
  ctx.showToast('Saved.');
  assert.equal(element.textContent, 'Saved.');
  ctx.showToast(undefined);
  assert.equal(element.textContent, '');
});
