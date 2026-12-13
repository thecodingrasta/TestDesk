// Layout and accessibility audit for the desktop UI.
//
// Usage (from the repository root):
//   node scripts/ui-audit/audit.cjs                       # every screen at every size
//   node scripts/ui-audit/audit.cjs --screen settings-agents
//   node scripts/ui-audit/audit.cjs --size 640x480        # one extra window size
//   node scripts/ui-audit/audit.cjs --shots out/dir       # also write a PNG per screen and size
//   node scripts/ui-audit/audit.cjs --inject-css '.page-scroll{overflow:hidden}'
//                                                         # negative control: add CSS that breaks the layout and
//                                                         # confirm the audit notices
//
// It loads the real index.html and app.js with the fixture backend that the
// screenshot script uses, drives one browser over the DevTools protocol, resizes
// the window through every size a person can reach, and fails if any screen:
//   - spills past the window or scrolls the page itself,
//   - clips content that cannot be scrolled into view,
//   - covers one control with another, or lets the footer overlap content,
//   - cuts text off with an ellipsis that cannot be read on hover,
//   - has a control smaller than the 24px WCAG 2.2 target, or without a name,
//   - throws or logs a script error.
// docs/DESIGN.md explains each rule and why it exists. No npm packages are needed.

const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const { spawn } = require('node:child_process');
const { buildFixtures } = require('../screenshots/scenarios.cjs');
const { resolveBrowser } = require('../screenshots/browser.cjs');
const { bridgeSource } = require('../screenshots/bridge.cjs');

const repoRoot = path.resolve(__dirname, '..', '..');
const indexUrl = pathToFileURL(path.join(repoRoot, 'internal', 'desktop', 'assets', 'index.html')).href;

// Window sizes the app can be at. Pages go down to their own minimum; the manager
// to the manager minimum (internal/domain: MinManagerWidth x MinManagerHeight).
const PAGE_SIZES = [[640, 480], [800, 520], [940, 620], [1157, 770], [1440, 900], [1920, 1080]];
const MANAGER_SIZES = [[800, 520], [940, 620], [1157, 770], [1440, 900], [1920, 1080]];

// Each screen names how to reach it. `js` runs in the page after the app boots.
const SCREENS = [
  { name: 'manager', snapshot: 'idle', sizes: MANAGER_SIZES, js: `await setMode('manager'); await refresh(true); setRunPane('active'); renderManager();` },
  { name: 'manager-expanded-test', snapshot: 'failed', sizes: MANAGER_SIZES, js: `await setMode('manager'); await refresh(true); const failed = catalogueTests.find(t => t.lastStatus === 'failed') || catalogueTests[0]; expandedTests.add(failed.id); lastTestsRenderKey=''; renderManager();` },
  { name: 'manager-live-run', snapshot: 'live', sizes: MANAGER_SIZES, js: `await setMode('manager'); await refresh(true); await new Promise(r => setTimeout(r, 300)); renderManager();` },
  { name: 'manager-recent-runs', snapshot: 'failed', sizes: MANAGER_SIZES, js: `await setMode('manager'); await refresh(true); setRunPane('recent'); renderManager();` },
  { name: 'manager-discovery-problems', snapshot: 'problems', sizes: MANAGER_SIZES, js: `await setMode('manager'); await refresh(true); renderManager();` },
  { name: 'discovery-dialog', snapshot: 'problems', sizes: MANAGER_SIZES, js: `await setMode('manager'); await refresh(true); renderManager(); document.getElementById('discoveryDetailsBtn').click(); await new Promise(r => setTimeout(r, 150));` },
  { name: 'projects', snapshot: 'idle', sizes: PAGE_SIZES, js: `await setMode('setup');` },
  { name: 'projects-add-sheet', snapshot: 'idle', sizes: PAGE_SIZES, js: `await setMode('setup'); setAddProjectSheet(true); await new Promise(r => setTimeout(r, 300));` },
  { name: 'settings-general', snapshot: 'idle', sizes: PAGE_SIZES, js: `await setMode('settings'); setSettingsPane('general');` },
  { name: 'settings-agents', snapshot: 'idle', sizes: PAGE_SIZES, js: `await setMode('settings'); setSettingsPane('agents'); await new Promise(r => setTimeout(r, 200));` },
  { name: 'loading-overlay', snapshot: 'idle', sizes: MANAGER_SIZES, js: `await setMode('manager'); await refresh(true); presentLoading({ active: true, operation: 'switch-project', title: 'Loading project workspace', detail: 'TestDesk', percent: 40 }); applyMode('loading'); await new Promise(r => setTimeout(r, 450));` },
  { name: 'startup-card-floating', snapshot: 'idle', sizes: [[648, 418]], boot: 'floating', js: `lastView = ''; presentLoading({ active: true, operation: 'startup', title: 'Opening your project', detail: 'Intellagent-Workspace', percent: 42 }); applyMode('loading');` },
  { name: 'startup-card-plain', snapshot: 'idle', sizes: [[560, 330]], boot: 'plain', js: `lastView = ''; presentLoading({ active: true, operation: 'startup', title: 'Opening your project', detail: 'Intellagent-Workspace', percent: 42 }); applyMode('loading');` },
  { name: 'compact-medium', snapshot: 'live', sizes: [[480, 106]], js: `await setMode('compact'); await refresh(false); renderPlayer();`, relaxed: true },
  { name: 'compact-small', snapshot: 'live', sizes: [[380, 96]], js: `startupState.ui.widgetSize = 'small'; await setMode('compact'); await refresh(false); renderPlayer();`, relaxed: true },
];

// ---- Checks, run inside the page -------------------------------------------------
// Written as one function so it can be serialised into the page. It returns
// [{ rule, element, detail }].
function layoutChecks(options) {
  const found = [];
  const vw = window.innerWidth;
  const vh = window.innerHeight;
  const viewport = { left: 0, top: 0, right: vw, bottom: vh };
  const TOLERANCE = 1.5;

  const label = (el) => {
    const id = el.id ? `#${el.id}` : '';
    const cls = typeof el.className === 'string' && el.className.trim() ? `.${el.className.trim().split(/\s+/).slice(0, 2).join('.')}` : '';
    const text = (el.getAttribute('aria-label') || el.textContent || el.value || '').trim().replace(/\s+/g, ' ').slice(0, 36);
    return `${el.tagName.toLowerCase()}${id}${cls}${text ? ` "${text}"` : ''}`;
  };
  const report = (rule, el, detail) => found.push({ rule, element: label(el), detail });
  const rectOf = (el) => el.getBoundingClientRect();
  const visible = (el) => {
    const r = rectOf(el);
    if (r.width <= 0 || r.height <= 0) return false;
    for (let a = el; a && a !== document.documentElement; a = a.parentElement) {
      const cs = getComputedStyle(a);
      if (cs.display === 'none' || cs.visibility === 'hidden') return false;
    }
    return true;
  };
  const intersect = (a, b) => {
    const left = Math.max(a.left, b.left);
    const top = Math.max(a.top, b.top);
    const right = Math.min(a.right, b.right);
    const bottom = Math.min(a.bottom, b.bottom);
    return right > left && bottom > top ? { left, top, right, bottom } : null;
  };
  const boxOf = (el) => (el === document.documentElement || el === document.body ? viewport : rectOf(el));

  // The part of an element a person can see or scroll to, or null when an ancestor
  // that cannot scroll cuts it off. `clippedBy` names the ancestor that did it.
  const reach = (el) => {
    let rect = rectOf(el);
    let cutBy = null;
    for (let a = el.parentElement; a; a = a.parentElement) {
      const cs = getComputedStyle(a);
      const box = boxOf(a);
      const scrollsX = cs.overflowX === 'auto' || cs.overflowX === 'scroll';
      const scrollsY = cs.overflowY === 'auto' || cs.overflowY === 'scroll';
      const clipsX = cs.overflowX !== 'visible' && !scrollsX;
      const clipsY = cs.overflowY !== 'visible' && !scrollsY;
      if (clipsX && (rect.left < box.left - TOLERANCE || rect.right > box.right + TOLERANCE)) cutBy = cutBy || { el: a, axis: 'horizontally' };
      if (clipsY && (rect.top < box.top - TOLERANCE || rect.bottom > box.bottom + TOLERANCE)) cutBy = cutBy || { el: a, axis: 'vertically' };
      if (scrollsX || scrollsY || clipsX || clipsY) {
        const inside = intersect(rect, box);
        if (!inside) return { visible: null, cutBy };
        rect = scrollsX || scrollsY ? { left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom } : inside;
        if (scrollsY) rect = { ...rect, top: Math.max(rect.top, box.top), bottom: Math.min(rect.bottom, box.bottom) };
        if (scrollsX) rect = { ...rect, left: Math.max(rect.left, box.left), right: Math.min(rect.right, box.right) };
      }
    }
    return { visible: intersect(rect, viewport), cutBy };
  };

  // Screens under test: whatever workspace, dialog or card is on screen.
  // Whatever sits on top makes the layers behind it inert, so only the top layer is
  // audited: an open dialog, then the add-project sheet, then a loading card, then
  // the workspace itself.
  const layers = ['dialog[open]', '#addProjectSheet', '#splash', '#manager,#setup,#settings,#player'];
  let roots = [];
  for (const selector of layers) {
    roots = [...document.querySelectorAll(selector)].filter(visible);
    if (roots.length) break;
  }
  const inScope = (el) => roots.some((root) => root.contains(el));

  // 1. The page itself never scrolls or spills.
  const doc = document.scrollingElement;
  if (doc.scrollWidth > vw + 1) report('page-overflow', document.body, `the page is ${doc.scrollWidth}px wide in a ${vw}px window`);
  if (doc.scrollHeight > vh + 1) report('page-overflow', document.body, `the page is ${doc.scrollHeight}px tall in a ${vh}px window`);
  const app = document.getElementById('app');
  if (app && (app.scrollWidth > app.clientWidth + 1 || app.scrollHeight > app.clientHeight + 1) && !options.relaxed) {
    report('page-overflow', app, `#app content is ${app.scrollWidth}x${app.scrollHeight} in ${app.clientWidth}x${app.clientHeight}`);
  }

  const controlSelector = 'button,input,select,textarea,a[href],summary,[role=tab],[tabindex="0"]';
  const textSelector = 'h1,h2,h3,label,p,dt,dd,.eyebrow,.hint,.subtle,.field-hint,.pill,strong,small,code';
  const everything = [...document.querySelectorAll(`${controlSelector},${textSelector}`)].filter((el) => inScope(el) && visible(el));
  const controls = everything.filter((el) => el.matches(controlSelector));

  // 2. Everything is reachable: not cut off by something that cannot scroll.
  const reached = new Map();
  for (const el of everything) {
    const result = reach(el);
    reached.set(el, result);
    if (result.cutBy) {
      report('clipped', el, `cut off ${result.cutBy.axis} by ${label(result.cutBy.el)}`);
    }
  }

  // 3. Nothing covers anything else. Sample the visible middle of each element.
  for (const el of everything) {
    const visibleRect = reached.get(el)?.visible;
    if (!visibleRect || visibleRect.right - visibleRect.left < 4 || visibleRect.bottom - visibleRect.top < 4) continue;
    const cs = getComputedStyle(el);
    if (cs.pointerEvents === 'none') continue;
    const x = (visibleRect.left + visibleRect.right) / 2;
    const y = (visibleRect.top + visibleRect.bottom) / 2;
    const hit = document.elementFromPoint(x, y);
    if (hit && !el.contains(hit) && !hit.contains(el) && !hit.closest('#tip')) report('obscured', el, `covered by ${label(hit)}`);
  }
  const placed = controls.map((el) => ({ el, box: reached.get(el)?.visible })).filter((entry) => entry.box);
  for (let i = 0; i < placed.length; i += 1) {
    for (let j = i + 1; j < placed.length; j += 1) {
      const a = placed[i];
      const b = placed[j];
      if (a.el.contains(b.el) || b.el.contains(a.el)) continue;
      const overlap = intersect(a.box, b.box);
      if (overlap && overlap.right - overlap.left > 2 && overlap.bottom - overlap.top > 2) report('overlap', a.el, `overlaps ${label(b.el)}`);
    }
  }

  // 4. The footer is one slim row inside the window, and nothing sits on it.
  for (const footer of document.querySelectorAll('.app-footer')) {
    if (!visible(footer) || !inScope(footer)) continue;
    const r = rectOf(footer);
    if (r.bottom > vh + 1 || r.top < 0) report('footer', footer, `the footer is outside the window (${Math.round(r.top)}..${Math.round(r.bottom)} of ${vh})`);
    if (r.height > 40) report('footer', footer, `the footer is ${Math.round(r.height)}px tall; it should be a slim row`);
    for (const el of everything) {
      if (footer.contains(el)) continue;
      const box = reached.get(el)?.visible;
      const overlap = box && intersect(box, r);
      if (overlap && overlap.bottom - overlap.top > 2) report('footer', el, 'overlaps the footer');
    }
  }

  // 5. Text that is cut off must be readable on hover or focus.
  for (const el of everything) {
    const cs = getComputedStyle(el);
    if (cs.textOverflow === 'ellipsis' && el.scrollWidth > el.clientWidth + 1) {
      // The compact controller is too small to hold a tooltip, so it names its text in a title.
      const readable = el.closest('[title]') || (typeof tipFor === 'function' && tipFor(el));
      if (!readable) report('unreadable-truncation', el, 'text is cut off and has no tooltip');
    }
  }

  // 6. Content clipped sideways inside a layout container (a column that did not fit).
  for (const el of document.querySelectorAll('#manager *,#settings *,#setup *')) {
    if (!inScope(el) || !visible(el) || el.matches('html,body,#app,pre,code,svg,svg *')) continue;
    const cs = getComputedStyle(el);
    if ((cs.overflowX === 'hidden' || cs.overflowX === 'clip') && el.scrollWidth > el.clientWidth + 1 && cs.textOverflow !== 'ellipsis' && el.children.length > 0) {
      report('clipped', el, `its content is ${el.scrollWidth}px wide but it is ${el.clientWidth}px, and the rest is hidden`);
    }
  }

  // A grid row stays one line. A cell that wraps onto a second line means the columns
  // no longer match the cells, which is invisible to the overlap and clipping rules.
  for (const row of document.querySelectorAll('.test-row')) {
    if (!visible(row) || !inScope(row)) continue;
    const centres = [...row.children].filter(visible).map((cell) => { const r = cell.getBoundingClientRect(); return r.top + r.height / 2; });
    if (centres.length > 1 && Math.max(...centres) - Math.min(...centres) > 14) {
      report('row-wrapped', row, 'its cells do not sit on one line');
      break;
    }
  }

  // A test row always leaves room to read the test's name, whatever else it drops.
  for (const cell of document.querySelectorAll('.test-row .name-cell')) {
    if (visible(cell) && inScope(cell) && cell.getBoundingClientRect().width < 150) {
      report('row-name-too-narrow', cell, `the name column is only ${Math.round(cell.getBoundingClientRect().width)}px wide`);
    }
  }

  // The list of workspace installs shows two entries and a quarter of the third and
  // scrolls with the app's own scrollbar. Beside it, the manual setup card ends on
  // the same line as the list's card.
  const installs = document.getElementById('mcpTargets');
  if (installs && visible(installs) && inScope(installs)) {
    const entries = [...installs.querySelectorAll('.mcp-target')];
    if (entries.length > 2) {
      const expected = entries[2].offsetTop + entries[2].offsetHeight * 0.25;
      if (Math.abs(installs.clientHeight - expected) > 2) report('installs-height', installs, `shows ${Math.round(installs.clientHeight)}px; two and a quarter entries is ${Math.round(expected)}px`);
      if (installs.scrollHeight <= installs.clientHeight + 1) report('installs-height', installs, 'the list does not scroll, so the extra entries cannot be reached');
      if (getComputedStyle(installs, '::-webkit-scrollbar').width !== '14px') report('installs-scrollbar', installs, 'the list is not using the app scrollbar');
    }
    const card = installs.closest('.integrations-card');
    const manual = document.querySelector('.manual-card');
    if (card && manual && visible(manual) && Math.abs(rectOf(card).left - rectOf(manual).left) > 20) {
      const gap = Math.abs(rectOf(card).bottom - rectOf(manual).bottom);
      if (gap > 1.5) report('columns-not-flush', manual, `the manual setup card ends ${gap.toFixed(1)}px away from the installs card`);
    }
  }
  // 7. Targets and names.
  for (const el of controls) {
    const r = rectOf(el);
    const isCheck = el.matches('input[type=checkbox],input[type=radio]');
    const minimum = isCheck ? 18 : 24;
    // A splitter is a drag handle with keyboard support, so it is exempt.
    if (!el.matches('a[href],[role=separator]') && Math.min(r.width, r.height) < minimum - 0.5 && !options.relaxed) {
      report('target-size', el, `${Math.round(r.width)}x${Math.round(r.height)}px is under the ${minimum}px minimum`);
    }
    const named = el.getAttribute('aria-label') || el.getAttribute('aria-labelledby') || el.title
      || (el.textContent || '').trim() || (el.labels && el.labels.length) || el.closest('label');
    if (!named && !el.matches('summary')) report('no-name', el, 'a control with no accessible name');
  }
  return found;
}

// ---- DevTools client --------------------------------------------------------------
class Cdp {
  constructor(url) {
    this.socket = new WebSocket(url);
    this.nextId = 1;
    this.pending = new Map();
    this.listeners = [];
    this.opened = new Promise((resolve, reject) => {
      this.socket.addEventListener('open', resolve, { once: true });
      this.socket.addEventListener('error', () => reject(new Error('DevTools connection failed')), { once: true });
    });
    this.socket.addEventListener('message', (event) => {
      const message = JSON.parse(event.data);
      if (message.id && this.pending.has(message.id)) {
        const { resolve, reject } = this.pending.get(message.id);
        this.pending.delete(message.id);
        if (message.error) reject(new Error(`${message.error.message} ${message.error.data || ''}`.trim()));
        else resolve(message.result);
      } else if (message.method) {
        for (const listener of this.listeners) listener(message);
      }
    });
  }

  send(method, params = {}, sessionId) {
    const id = this.nextId++;
    this.socket.send(JSON.stringify({ id, method, params, sessionId }));
    return new Promise((resolve, reject) => this.pending.set(id, { resolve, reject }));
  }

  on(listener) { this.listeners.push(listener); }
  close() { this.socket.close(); }
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

async function launch(workDir) {
  const browser = resolveBrowser();
  if (!fs.existsSync(browser)) throw new Error(`browser not found: ${browser} (set TESTDESK_BROWSER_PATH)`);
  const profile = path.join(workDir, 'profile');
  const child = spawn(browser, [
    '--headless', '--disable-gpu', '--no-first-run', '--no-default-browser-check',
    '--disable-background-networking', '--allow-file-access-from-files',
    '--remote-debugging-port=0', `--user-data-dir=${profile}`, 'about:blank',
  ], { stdio: 'ignore' });
  const portFile = path.join(profile, 'DevToolsActivePort');
  for (let attempt = 0; attempt < 100 && !fs.existsSync(portFile); attempt += 1) await sleep(100);
  if (!fs.existsSync(portFile)) {
    child.kill();
    throw new Error('the browser did not report a DevTools port');
  }
  const [port, endpoint] = fs.readFileSync(portFile, 'utf8').trim().split('\n');
  const cdp = new Cdp(`ws://127.0.0.1:${port}${endpoint}`);
  await cdp.opened;
  return { child, cdp };
}

async function evaluate(cdp, sessionId, expression) {
  const result = await cdp.send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true }, sessionId);
  if (result.exceptionDetails) {
    const detail = result.exceptionDetails.exception?.description || result.exceptionDetails.text;
    throw new Error(detail);
  }
  return result.result.value;
}

async function auditScreen(cdp, fixtures, screen, options, shotsDir) {
  const { targetId } = await cdp.send('Target.createTarget', { url: 'about:blank' });
  const { sessionId } = await cdp.send('Target.attachToTarget', { targetId, flatten: true });
  const errors = [];
  cdp.on((message) => {
    if (message.sessionId !== sessionId) return;
    if (message.method === 'Runtime.exceptionThrown') errors.push(message.params.exceptionDetails.exception?.description || message.params.exceptionDetails.text);
    if (message.method === 'Runtime.consoleAPICalled' && message.params.type === 'error') errors.push(message.params.args.map((arg) => arg.value || arg.description).join(' '));
  });
  const send = (method, params) => cdp.send(method, params, sessionId);
  await send('Page.enable');
  await send('Runtime.enable');
  const snapshot = fixtures[`${screen.snapshot}Snapshot`] || fixtures.idleSnapshot;
  const boot = screen.boot ? `document.documentElement.dataset.splash = ${JSON.stringify(screen.boot)};` : '';
  await send('Page.addScriptToEvaluateOnNewDocument', {
    source: `${bridgeSource(fixtures, snapshot)}\n${screen.boot ? `window.go.desktop.App.SplashStyle = async () => ${JSON.stringify(screen.boot)};` : ''}`,
  });
  const [firstWidth, firstHeight] = screen.sizes[screen.sizes.length - 1];
  await send('Emulation.setDeviceMetricsOverride', { width: firstWidth, height: firstHeight, deviceScaleFactor: 1, mobile: false });
  await send('Page.navigate', { url: indexUrl });
  await sleep(1300);
  if (boot) {
    // The startup card is shown before the app has anywhere to go. Hold it there.
    await evaluate(cdp, sessionId, `${boot} document.documentElement.classList.add('boot');`);
  }
  if (options.css) {
    await evaluate(cdp, sessionId, `(() => { const style = document.createElement('style'); style.textContent = ${JSON.stringify(options.css)}; document.head.appendChild(style); })()`);
  }
  await evaluate(cdp, sessionId, `(async () => { ${screen.js} })()`);
  await sleep(250);

  const rows = [];
  for (const [width, height] of screen.sizes) {
    await send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile: false });
    await sleep(220);
    await evaluate(cdp, sessionId, 'typeof hideTip === "function" && hideTip(); true');
    const violations = await evaluate(cdp, sessionId, `(${layoutChecks.toString()})(${JSON.stringify({ relaxed: Boolean(screen.relaxed) })})`);
    // Identical findings repeat for every cell of a list; report each once.
    const unique = [...new Map(violations.map((v) => [`${v.rule}|${v.element}|${v.detail}`, v])).values()];
    rows.push({ width, height, violations: unique });
    if (shotsDir) {
      const shot = await send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false });
      fs.writeFileSync(path.join(shotsDir, `${screen.name}-${width}x${height}.png`), Buffer.from(shot.data, 'base64'));
    }
  }
  await cdp.send('Target.closeTarget', { targetId });
  return { rows, errors };
}

function parseArgs(argv) {
  const args = { screens: [], sizes: [], shots: '', css: '' };
  for (let i = 0; i < argv.length; i += 1) {
    if (argv[i] === '--screen') args.screens.push(argv[++i]);
    else if (argv[i] === '--size') args.sizes.push(argv[++i].split('x').map(Number));
    else if (argv[i] === '--shots') args.shots = argv[++i];
    else if (argv[i] === '--inject-css') args.css = argv[++i];
    else if (argv[i] === '--verbose') args.verbose = true;
    else throw new Error(`unknown argument: ${argv[i]}`);
  }
  return args;
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  const screens = SCREENS.filter((screen) => !args.screens.length || args.screens.includes(screen.name));
  if (!screens.length) throw new Error(`no screen named ${args.screens.join(', ')}`);
  const workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'testdesk-ui-audit-'));
  if (args.shots) fs.mkdirSync(args.shots, { recursive: true });
  const { child, cdp } = await launch(workDir);
  const fixtures = buildFixtures(new Date());
  let failures = 0;
  let checks = 0;
  try {
    for (const screen of screens) {
      const withSizes = args.sizes.length ? { ...screen, sizes: [...screen.sizes, ...args.sizes] } : screen;
      const { rows, errors } = await auditScreen(cdp, fixtures, withSizes, args, args.shots);
      for (const row of rows) {
        checks += 1;
        const label = `${screen.name} ${row.width}x${row.height}`;
        if (!row.violations.length) {
          console.log(`ok    ${label}`);
          continue;
        }
        failures += row.violations.length;
        console.log(`FAIL  ${label}`);
        const shown = args.verbose ? 40 : 4;
        for (const v of row.violations.slice(0, shown)) console.log(`        [${v.rule}] ${v.element}: ${v.detail}`);
        if (row.violations.length > shown) console.log(`        ... and ${row.violations.length - shown} more`);
      }
      const realErrors = errors.filter((message) => !/Failed to load resource|favicon/.test(message));
      if (realErrors.length) {
        failures += realErrors.length;
        console.log(`FAIL  ${screen.name} script errors:`);
        for (const message of realErrors.slice(0, 5)) console.log(`        ${String(message).split('\n')[0]}`);
      }
    }
  } finally {
    cdp.close();
    // The browser keeps its profile open until it has exited, and Windows will not delete an open file.
    const exited = new Promise((resolve) => child.once('exit', resolve));
    child.kill();
    await Promise.race([exited, sleep(5000)]);
    try {
      fs.rmSync(workDir, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 });
    } catch (error) {
      // A leftover temporary folder is not an audit failure.
      console.warn(`could not remove ${workDir}: ${error.code}`);
    }
  }
  console.log(`\n${checks} screen sizes audited, ${failures} problem${failures === 1 ? '' : 's'} found.`);
  process.exit(failures ? 1 : 0);
}

main().catch((error) => {
  console.error(error);
  process.exit(2);
});
