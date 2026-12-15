// Browser journey for the compact controller and the manager's status handling.
//
//   node internal/desktop/testdata/widget_browser_journey.cjs
//
// The real index.html and app.js run in a headless browser against a faked
// backend, and the page reports what it observed back to this script. It runs in
// every browser it finds, in this order of preference: Firefox, then a
// Chromium-family browser. Microsoft Edge is used only when TESTDESK_BROWSER_PATH
// names it. With no browser installed the script says so and exits 0.
//
// TESTDESK_BROWSER_PATH selects one browser (Firefox or Chromium, by file name).
// Nothing is started natively and nothing outside a disposable profile is touched.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { spawn, spawnSync } = require('node:child_process');
const { resolveBrowser } = require('../../../scripts/screenshots/browser.cjs');
const { sandboxFlags } = require('../../../scripts/screenshots/devtools.cjs');

const ASSETS = path.resolve(__dirname, '..', 'assets');
const TYPES = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.css': 'text/css; charset=utf-8', '.png': 'image/png', '.svg': 'image/svg+xml', '.ico': 'image/x-icon', '.woff2': 'font/woff2' };

function onPath(names) {
  for (const dir of (process.env.PATH || '').split(path.delimiter)) {
    for (const name of names) {
      const candidate = path.join(dir, process.platform === 'win32' ? `${name}.exe` : name);
      if (dir && fs.existsSync(candidate)) return candidate;
    }
  }
  return null;
}

function findFirefox() {
  const known = [
    'C:\\Program Files\\Mozilla Firefox\\firefox.exe',
    'C:\\Program Files (x86)\\Mozilla Firefox\\firefox.exe',
    '/Applications/Firefox.app/Contents/MacOS/firefox',
    '/usr/bin/firefox',
    '/usr/lib/firefox/firefox',
    '/snap/bin/firefox',
  ];
  return known.find((candidate) => fs.existsSync(candidate)) || onPath(['firefox']);
}

// Chromium-family only: Edge counts when it is named explicitly, never by default.
function findChromium() {
  const found = resolveBrowser();
  if (!found || !fs.existsSync(found) || (/msedge/i.test(found) && !process.env.TESTDESK_BROWSER_PATH)) return null;
  return found;
}

function browsersToRun() {
  const chosen = process.env.TESTDESK_BROWSER_PATH;
  if (chosen) return [{ name: /firefox/i.test(chosen) ? 'firefox' : 'chromium', path: chosen }];
  const list = [];
  const firefox = findFirefox();
  if (firefox) list.push({ name: 'firefox', path: firefox });
  const chromium = findChromium();
  if (chromium) list.push({ name: 'chromium', path: chromium });
  return list;
}

function fixtureHtml() {
  let html = fs.readFileSync(path.join(ASSETS, 'index.html'), 'utf8');
  html = html.replace('<head>', '<head><base href="/assets/">');
  const probe = `<script>
window.addEventListener('load', () => setTimeout(async () => {
  const record = value => { fetch('/result', { method: 'POST', body: JSON.stringify(value) }); };
  try {
    // Fonts differ by system, so a box can overshoot its parent by a fraction of a pixel (0.02px was seen on Linux). A real overflow is whole pixels.
    const SLACK = 1;
    const startup = root => ({configured:true, projectRoot:root, projectName:root === 'A' ? 'Alpha' : 'Beta', ui:{widgetSize:'small',widgetMode:'always'}});
    const makeSnapshot = root => ({running:{id:root,currentIndex:0,total:1,passed:0,failed:0,items:[{status:'running',testName:'Test '+root}]},recentRuns:[],queuedCount:0,testCount:0,catalogRevision:0});
    let root = 'A'; let fail = false; let hangSnapshot = false; let releaseSnapshot; let hangProjects = false; let releaseProjects; let hangStartup = false; let releaseStartup; const controls = [];
    const projects = [{root:'A',name:'Alpha',active:true},{root:'B',name:'Beta',active:true}];
    window.go = {desktop:{App:{Overview:async()=>{if(fail) throw Error('fixture disconnected'); if(hangSnapshot) return new Promise(resolve => {releaseSnapshot=resolve}); return makeSnapshot(root)},Startup:()=>hangStartup ? new Promise(resolve => {releaseStartup=resolve}) : Promise.resolve(startup(root)),ActiveProjects:()=>hangProjects ? new Promise(resolve => {releaseProjects=resolve}) : Promise.resolve(projects),ApplyWidgetVisibility:async()=>{},Control:async(action)=>{controls.push({root,action})},SwitchProject:async(next)=>{root=next; return {startup:startup(root),snapshot:makeSnapshot(root)}}}}};
    startupState = startup(root); activeProjects = projects; acceptSnapshot(makeSnapshot(root));
    document.getElementById('app').style.width = '380px';
    applyMode('compact'); renderCompactProjects();
    projects[1].active = false; renderCompactProjects();
    const idleProjectHidden = document.getElementById('compactProjectSelect').classList.contains('hidden');
    projects[1].active = true; renderCompactProjects();
    const twoActiveProjectsVisible = !document.getElementById('compactProjectSelect').classList.contains('hidden');
    const before = document.getElementById('widgetStateLabel').textContent;
    fail = true; await refresh(false);
    const unavailable = document.getElementById('widgetStateLabel').textContent;
    const hidden = document.getElementById('runClock').classList.contains('hidden');
    const count = document.getElementById('widgetPassed').textContent;
    const heading = document.querySelector('.widget-heading').getBoundingClientRect();
    const badge = document.getElementById('widgetState').getBoundingClientRect();
    const geometry = { heading: [heading.left, heading.right], badge: [badge.left, badge.right], staleBadge: [], font: getComputedStyle(document.body).fontFamily };
    const badgeVisible = badge.left >= heading.left - SLACK && badge.right <= heading.right + SLACK && badge.width > 0;
    fail = false; await refresh(false);
    const recovered = document.getElementById('widgetStateLabel').textContent;
    const select = document.getElementById('compactProjectSelect'); select.value = 'B'; select.dispatchEvent(new Event('change',{bubbles:true}));
    await new Promise(resolve => setTimeout(resolve,20));
    const selected = startupState.projectRoot; const title = document.getElementById('testTitle').textContent;
    document.getElementById('widgetActionBtn').click();
    await new Promise(resolve => setTimeout(resolve,20));
    const previous = {status:'failed',total:1,failed:1,items:[{status:'failed'}]};
    wasRunning = true; runInitiatedFromManager = true;
    acceptSnapshot({running:null,recentRuns:[previous],queuedCount:1,paused:false}); renderPlayer();
    const queued = document.getElementById('widgetStateLabel').textContent;
    const queuedTitle = document.getElementById('testTitle').textContent;
    const trackingQueued = wasRunning && runInitiatedFromManager;
    acceptSnapshot({running:null,recentRuns:[],queuedCount:1,paused:true}); renderPlayer();
    const paused = document.getElementById('widgetStateLabel').textContent;
    const terminal = {};
    for (const status of ['passed','failed','cancelled']) {
      acceptSnapshot({running:null,recentRuns:[{...previous,status}],queuedCount:0,paused:false}); renderPlayer();
      terminal[status] = document.getElementById('widgetStateLabel').textContent;
    }
    const trackingFinished = wasRunning || runInitiatedFromManager;
    await new Promise(resolve => setTimeout(resolve,20));
    hangProjects = true; lastActiveProjectsUpdate = Date.now() - 7000;
    await refresh(false); await refresh(false); renderCompactProjects();
    const warning = document.getElementById('widgetProjectsStatus');
    const projectsUnavailable = !warning.classList.contains('hidden');
    const unknownProjects = Array.from(select.options).every(option => option.textContent.includes('unknown'));
    const warningRect = warning.getBoundingClientRect();
    const staleBadgeRect = document.getElementById('widgetState').getBoundingClientRect();
    geometry.staleBadge = [staleBadgeRect.left, staleBadgeRect.right]; geometry.warning = [warningRect.left, warningRect.right];
    const staleIndicatorsVisible = warningRect.left >= heading.left - SLACK && staleBadgeRect.right <= heading.right + SLACK && warningRect.width > 0;
    hangProjects = false; releaseProjects(projects);
    await new Promise(resolve => setTimeout(resolve,20));
    const projectsRecovered = warning.classList.contains('hidden') && Array.from(select.options).every(option => option.textContent.includes('active'));
    hangStartup = true; mode = 'manager';
    await refresh(true); mode = 'compact'; root = 'A'; await refresh(false);
    const startupDoesNotBlock = snapshot.running.id === 'A';
    const currentState = startupState; releaseStartup({...startup('B'), projectName:'Updated Beta'});
    await new Promise(resolve => setTimeout(resolve,20));
    const startupRecovered = startupState !== currentState && startupState.projectName === 'Updated Beta';
    mode = 'manager'; hangSnapshot = true; const pendingSnapshot = refresh(false);
    lastStatusUpdate = Date.now() - 7000;
    await new Promise(resolve => setTimeout(resolve,300));
    const managerUnavailable = !document.getElementById('managerStatusUnavailable').classList.contains('hidden') && document.getElementById('runPanel').textContent.includes('Status unavailable') && document.getElementById('queueCount').textContent === '—';
    hangSnapshot = false; releaseSnapshot(makeSnapshot(root)); await pendingSnapshot;
    const managerRecovered = document.getElementById('managerStatusUnavailable').classList.contains('hidden') && document.getElementById('runPanel').textContent.includes('Test A');
    record({geometry,idleProjectHidden,twoActiveProjectsVisible,before,unavailable,hidden,count,badgeVisible,recovered,selected,title,controls,queued,queuedTitle,trackingQueued,paused,terminal,trackingFinished,projectsUnavailable,unknownProjects,staleIndicatorsVisible,projectsRecovered,startupDoesNotBlock,startupRecovered,managerUnavailable,managerRecovered});
  } catch (error) { record({error:String(error),stack:error.stack}); }
},0));
</script>`;
  return html.replace('</body>', `${probe}</body>`);
}

// A tiny server gives the page a real origin: it serves the app's own files and
// receives the observation. Both browsers behave the same against it.
function serve(html) {
  return new Promise((resolve) => {
    let received;
    const arrived = new Promise((done) => { received = done; });
    const server = http.createServer((req, res) => {
      if (req.method === 'POST' && req.url === '/result') {
        const chunks = [];
        req.on('data', (chunk) => chunks.push(chunk));
        req.on('end', () => { res.end('ok'); received(Buffer.concat(chunks).toString('utf8')); });
        return;
      }
      if (req.url === '/fixture.html') {
        res.writeHead(200, { 'Content-Type': TYPES['.html'], 'Cache-Control': 'no-store' });
        res.end(html);
        return;
      }
      if (req.url.startsWith('/assets/')) {
        const file = path.join(ASSETS, path.normalize(decodeURIComponent(req.url.slice('/assets/'.length).split('?')[0])));
        if (file.startsWith(ASSETS) && fs.existsSync(file) && fs.statSync(file).isFile()) {
          res.writeHead(200, { 'Content-Type': TYPES[path.extname(file)] || 'application/octet-stream' });
          res.end(fs.readFileSync(file));
          return;
        }
      }
      res.writeHead(404);
      res.end();
    });
    server.listen(0, '127.0.0.1', () => resolve({ server, arrived, url: `http://127.0.0.1:${server.address().port}/fixture.html` }));
  });
}

const FIREFOX_PREFS = [
  'user_pref("browser.shell.checkDefaultBrowser", false);',
  'user_pref("browser.startup.page", 0);',
  'user_pref("datareporting.policy.dataSubmissionEnabled", false);',
  'user_pref("toolkit.telemetry.enabled", false);',
  'user_pref("app.update.auto", false);',
  'user_pref("app.update.enabled", false);',
  'user_pref("network.captive-portal-service.enabled", false);',
  'user_pref("browser.aboutwelcome.enabled", false);',
].join('\n');

function launch(browser, url, profile) {
  fs.mkdirSync(profile, { recursive: true });
  let args;
  if (browser.name === 'firefox') {
    fs.writeFileSync(path.join(profile, 'user.js'), FIREFOX_PREFS);
    args = ['--headless', '--no-remote', '--profile', profile, '--width', '380', '--height', '160', url];
  } else {
    args = ['--headless', '--disable-gpu', '--disable-background-networking', '--no-first-run', '--no-default-browser-check', ...sandboxFlags(), '--window-size=380,160', `--user-data-dir=${profile}`, url];
  }
  return spawn(browser.path, args, { stdio: 'ignore', detached: process.platform !== 'win32' });
}

// Browsers start helper processes, so the whole tree is stopped.
function stop(child) {
  if (!child.pid) return;
  if (process.platform === 'win32') spawnSync('taskkill', ['/pid', String(child.pid), '/T', '/F'], { stdio: 'ignore' });
  else { try { process.kill(-child.pid, 'SIGKILL'); } catch { child.kill('SIGKILL'); } }
}

const EXPECTED = { idleProjectHidden:true,twoActiveProjectsVisible:true,before: 'Running', unavailable: 'Status unavailable', hidden: true, count: '—', badgeVisible: true, recovered: 'Running', selected: 'B', title: 'Test B', controls: [{root:'B',action:'pause'}], queued:'Queued', queuedTitle:'Tests queued', trackingQueued:true, paused:'Paused', terminal:{passed:'Passed',failed:'Failed',cancelled:'Stopped'}, trackingFinished:false,projectsUnavailable:true,unknownProjects:true,staleIndicatorsVisible:true,projectsRecovered:true,startupDoesNotBlock:true,startupRecovered:true,managerUnavailable:true,managerRecovered:true };

async function journey(browser) {
  const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'testdesk-widget-journey-'));
  const { server, arrived, url } = await serve(fixtureHtml());
  const child = launch(browser, url, path.join(temp, 'profile'));
  let launchError;
  child.on('error', (error) => { launchError = error; });
  try {
    const raw = await Promise.race([
      arrived,
      new Promise((resolve) => setTimeout(() => resolve(null), 60000)),
    ]);
    assert.equal(launchError, undefined, launchError?.message);
    assert.ok(raw, `${browser.name}: the page never reported back (${browser.path})`);
    const { geometry, ...observed } = JSON.parse(raw);
    assert.equal(observed.error, undefined, observed.stack);
    assert.deepEqual(observed, EXPECTED, `${browser.name} observed something different. Measured boxes in CSS pixels: ${JSON.stringify(geometry)}`);
    console.log(`${browser.name}: ${browser.path}\n  every check passed`);
  } finally {
    stop(child);
    server.close();
    fs.rmSync(temp, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 });
  }
}

(async () => {
  const browsers = browsersToRun();
  if (!browsers.length) {
    console.log('No Firefox or Chromium-family browser was found, so the widget journey was not run. Install Firefox or set TESTDESK_BROWSER_PATH.');
    return;
  }
  for (const browser of browsers) await journey(browser);
})().catch((error) => {
  console.error(error.stack || error);
  process.exit(1);
});