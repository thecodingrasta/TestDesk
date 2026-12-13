// Regenerates the product screenshots in docs/assets/screenshots.
//
// Usage (from the repository root):
//   node scripts/screenshots/capture.cjs              # all shots
//   node scripts/screenshots/capture.cjs --only compact-running
//   node scripts/screenshots/capture.cjs --check      # render to a temp dir, write nothing
//
// How it works: each shot loads the real desktop UI (internal/desktop/assets/index.html
// and app.js) from disk. A fixture bridge replaces the Go backend (window.go.desktop.App),
// the shot's steps drive the same functions a user would reach, and a headless Chromium-family
// browser, driven over the DevTools protocol, writes a PNG at the shot's size. No server, no npm packages, no Wails build.
//
// Requires a Chromium-family browser: the Playwright headless shell, Chrome or Chromium are
// found automatically (scripts/screenshots/browser.cjs), or set TESTDESK_BROWSER_PATH.

const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const { buildFixtures, SHOTS } = require('./scenarios.cjs');
const { launchBrowser, sleep } = require('./devtools.cjs');
const { bridgeSource } = require('./bridge.cjs');

const repoRoot = path.resolve(__dirname, '..', '..');
const assetsDir = path.join(repoRoot, 'internal', 'desktop', 'assets');
const outDir = path.join(repoRoot, 'docs', 'assets', 'screenshots');
const SCALE = Number(process.env.TESTDESK_SHOT_SCALE || 2);

function parseArgs(argv) {
  const args = { only: null, check: false };
  for (let i = 0; i < argv.length; i += 1) {
    if (argv[i] === '--only') args.only = argv[++i];
    else if (argv[i] === '--check') args.check = true;
    else throw new Error(`unknown argument: ${argv[i]}`);
  }
  return args;
}

function buildHtml(shot, fixtures) {
  let html = fs.readFileSync(path.join(assetsDir, 'index.html'), 'utf8');
  const base = `<base href="${pathToFileURL(assetsDir + path.sep).href}">`;
  // A shot names its state ('live', 'failed', 'notice', 'problems'); anything else is idle.
  const snapshot = fixtures[`${shot.snapshot}Snapshot`] || fixtures.idleSnapshot;
  // The scenario waits for app.js to finish booting, then performs the shot's steps.
  const scenario = `<script>
document.documentElement.style.maxWidth = '${shot.width}px';
document.documentElement.style.maxHeight = '${shot.height}px';
window.addEventListener('load', () => setTimeout(async () => {
  try {
    await new Promise((resolve) => setTimeout(resolve, 1200));
    ${shot.js}
    document.body.dataset.shotReady = 'true';
  } catch (error) {
    document.body.dataset.shotError = String(error && error.stack || error);
  }
}, 0));
</script>`;
  html = html.replace('<head>', `<head>${base}<script>${bridgeSource(fixtures, snapshot)}</script>`);
  html = html.replace('</body>', `${scenario}</body>`);
  return html;
}

// A shot only counts when its steps finished. The scenario marks <body> when it is done or
// when a step threw, so a failed step stops the run instead of producing a screenshot of a
// half-navigated screen.
async function waitForScenario(shot, evaluate, consoleLines) {
  const deadline = Date.now() + 60000;
  while (Date.now() < deadline) {
    const state = await evaluate('(() => { const b = document.body; return b ? { error: b.dataset.shotError || "", ready: b.dataset.shotReady === "true" } : { error: "", ready: false }; })()');
    if (state.error) throw new Error(`${shot.name}: scenario step failed: ${state.error}\n${consoleLines.join('\n')}`);
    if (state.ready) return;
    await sleep(100);
  }
  throw new Error(`${shot.name}: scenario did not finish within 60s\n${consoleLines.join('\n')}`);
}

// The viewport is set through the protocol, so the page is exactly the shot's size whichever
// browser, headless mode or operating system renders it. The window-size flag cannot promise
// that: it sizes the outer window, and the browser frame takes a different share of it on each.
async function renderShot(cdp, shot, fixtures, outPath, workDir) {
  const htmlPath = path.join(workDir, `${shot.name}.html`);
  fs.writeFileSync(htmlPath, buildHtml(shot, fixtures));
  const { targetId } = await cdp.send('Target.createTarget', { url: 'about:blank' });
  const { sessionId } = await cdp.send('Target.attachToTarget', { targetId, flatten: true });
  const consoleLines = [];
  cdp.on((message) => {
    if (message.sessionId !== sessionId) return;
    if (message.method === 'Runtime.exceptionThrown') consoleLines.push(`CONSOLE ${message.params.exceptionDetails.exception?.description || message.params.exceptionDetails.text}`);
    if (message.method === 'Runtime.consoleAPICalled' && message.params.type === 'error') consoleLines.push(`CONSOLE ${message.params.args.map((arg) => arg.value || arg.description).join(' ')}`);
  });
  const send = (method, params) => cdp.send(method, params, sessionId);
  const evaluate = async (expression) => {
    const result = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
    if (result.exceptionDetails) throw new Error(result.exceptionDetails.exception?.description || result.exceptionDetails.text);
    return result.result.value;
  };
  try {
    await send('Page.enable');
    await send('Runtime.enable');
    // 2x device pixels keep text and borders sharp on high-DPI screens. The CSS layout is
    // unchanged, so the same screen is rendered at twice the resolution.
    await send('Emulation.setDeviceMetricsOverride', { width: shot.width, height: shot.height, deviceScaleFactor: SCALE, mobile: false });
    await send('Page.navigate', { url: pathToFileURL(htmlPath).href });
    await waitForScenario(shot, evaluate, consoleLines);
    // Let transitions and the progress animation settle before the picture is taken.
    await sleep(600);
    const image = await send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false });
    fs.writeFileSync(outPath, Buffer.from(image.data, 'base64'));
  } finally {
    await cdp.send('Target.closeTarget', { targetId }).catch(() => {});
  }
  if (!fs.existsSync(outPath) || fs.statSync(outPath).size === 0) throw new Error(`${shot.name}: no image written`);
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  const shots = SHOTS.filter((s) => !args.only || s.name === args.only);
  if (!shots.length) throw new Error(`no shot named ${args.only}`);

  const destination = args.check ? fs.mkdtempSync(path.join(os.tmpdir(), 'testdesk-shots-')) : outDir;
  fs.mkdirSync(destination, { recursive: true });
  const workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'testdesk-shot-work-'));
  const { child, cdp } = await launchBrowser(workDir);
  try {
    const fixtures = buildFixtures(new Date());
    for (const shot of shots) {
      const outPath = path.join(destination, `${shot.name}.png`);
      await renderShot(cdp, shot, fixtures, outPath, workDir);
      console.log(`${shot.name}: ${outPath}`);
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
      console.warn(`could not remove ${workDir}: ${error.code}`);
    }
  }
}

main().catch((error) => {
  console.error(error.message);
  process.exit(1);
});