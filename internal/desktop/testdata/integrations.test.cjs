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

// A page element with just what the integrations code touches.
function element() {
  const properties = new Map();
  return {
    textContent: '', innerHTML: '', value: '', clientWidth: 400, properties,
    style: {
      setProperty: (name, value) => properties.set(name, value),
      removeProperty: (name) => properties.delete(name),
    },
    items: [],
    querySelectorAll() { return this.items; },
  };
}

function integrationsContext(targets) {
  const elements = {};
  const get = (id) => (elements[id] ||= element());
  const context = {
    mcpTargets: targets, mcpInstallStatus: '', mcpSelectedTarget: '', startupState: { projectName: 'TestDesk' },
    $: get, window: {}, call: async () => ({}), showToast: () => {},
    escapeHtml: (value) => String(value ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c])),
    escapeAttr: (value) => String(value ?? '').replace(/"/g, '&quot;'),
    elements,
  };
  context.renderManualMCP = () => {};
  // const declarations are not properties of the context, so the table is exported by hand.
  vm.runInNewContext(between('const MCP_HEALTH', 'function renderManualMCP(') + '\n;this.MCP_HEALTH = MCP_HEALTH;', context);
  return context;
}

const target = (id, extra = {}) => ({ id, name: id, description: `${id} agent`, scope: 'User config', configPath: `~/${id}.json`, detected: true, installed: false, manualOnly: false, ...extra });

test('each health state has its own label, shape and call to action', () => {
  const context = integrationsContext([]);
  assert.equal(context.mcpHealth(target('a', { health: 'active', installed: true })), 'active');
  assert.equal(context.mcpHealth(target('a', { health: 'broken', installed: true })), 'broken');
  assert.equal(context.mcpHealth(target('a', { health: 'misconfigured', installed: true })), 'misconfigured');
  // A backend that does not report health still gets a sensible state.
  assert.equal(context.mcpHealth(target('a', { installed: true })), 'active');
  assert.equal(context.mcpHealth(target('a')), 'detected');
  assert.equal(context.mcpHealth(target('a', { detected: false })), 'available');

  const icons = ['active', 'misconfigured', 'broken', 'detected', 'available'].map((state) => context.MCP_HEALTH[state].icon);
  assert.equal(new Set(icons).size, 5, 'no two states share a glyph, so colour is never the only signal');
  assert.equal(context.mcpActionLabel('active'), 'Reinstall / Update');
  assert.equal(context.mcpActionLabel('broken'), 'Repair');
  assert.equal(context.mcpActionLabel('misconfigured'), 'Repair');
  assert.equal(context.mcpActionLabel('detected'), 'One-Click Install');
});

test('the summary counts active installs, the ones that need attention, and detected agents', () => {
  const context = integrationsContext([]);
  const targets = [
    target('a', { health: 'active', installed: true }),
    target('b', { health: 'broken', installed: true }),
    target('c', { health: 'misconfigured', installed: true }),
    target('d', { health: 'detected' }),
    target('e', { health: 'available', detected: false }),
  ];
  assert.equal(context.mcpCountsText(targets), '1 active configuration · 2 need attention · 4 detected CLI/workspaces');
  assert.equal(context.mcpCountsText([target('a', { health: 'broken', installed: true })]), '0 active configurations · 1 needs attention · 1 detected CLI/workspace');
  assert.equal(context.mcpCountsText([]), '0 active configurations · 0 detected CLI/workspaces');
});

test('workspace installs render with their state, the reason when something is wrong, and the summary inside the section', () => {
  const targets = [
    target('claude', { health: 'active', installed: true }),
    target('codex', { health: 'misconfigured', installed: true, healthDetail: 'The entry is switched off <b>.' }),
    target('cursor', { health: 'broken', installed: true, healthDetail: 'D:\\old\\TestDesk.exe was not found.' }),
    target('windsurf', { health: 'detected', healthDetail: 'TestDesk is not set up for this workspace yet.' }),
    target('universal', { manualOnly: true }),
  ];
  const context = integrationsContext(targets);
  context.renderMCPTargets();
  const html = context.elements.mcpTargets.innerHTML;

  assert.match(html, /health-active[\s\S]*Active/);
  assert.match(html, /class="pill health health-misconfigured"[^>]*>[\s\S]*Misconfigured/);
  assert.match(html, /class="pill health health-broken"[^>]*>[\s\S]*Broken/);
  assert.match(html, /#i-pass/);
  assert.match(html, /#i-warn/);
  assert.match(html, /#i-fail/);
  // What is wrong is written out, and escaped.
  assert.match(html, /switched off &lt;b&gt;/);
  assert.match(html, /was not found/);
  // A detected agent's generic line is not repeated as a warning.
  assert.doesNotMatch(html, /mcp-health-note health-detected/);
  // Repair is the main action only where something needs repairing.
  assert.match(html, /class="button primary" data-install-mcp="codex">Repair/);
  assert.match(html, /class="button " data-install-mcp="claude">Reinstall/);
  // Manual-only targets are not workspaces.
  assert.doesNotMatch(html, /universal/);
  assert.equal(context.elements.mcpCounts.textContent, '1 active configuration · 2 need attention · 4 detected CLI/workspaces');
  assert.match(context.elements.mcpActiveProject.textContent, /Active project: TestDesk/);
});

test('the list is capped at two entries and a quarter, measured from the entries', () => {
  const context = integrationsContext([]);
  const list = context.$('mcpTargets');
  list.items = [
    { offsetTop: 0, offsetHeight: 150 },
    { offsetTop: 158, offsetHeight: 190 },
    { offsetTop: 356, offsetHeight: 200 },
    { offsetTop: 564, offsetHeight: 150 },
  ];
  context.fitMCPTargetList();
  assert.equal(list.properties.get('--mcp-list-cap'), `${356 + 50}px`);

  // Entries that fit are not capped, and a stale cap is removed.
  list.items = list.items.slice(0, 2);
  context.fitMCPTargetList();
  assert.equal(list.properties.has('--mcp-list-cap'), false);
});
