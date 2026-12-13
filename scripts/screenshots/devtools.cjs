// A minimal DevTools protocol client and browser launcher, shared by the layout audit
// (scripts/ui-audit/audit.cjs) and the screenshot script (capture.cjs). No npm packages.
//
// The page size is always set through the protocol (Emulation.setDeviceMetricsOverride).
// The --window-size flag is not used for that: it sizes the outer window, and a browser's
// frame takes a different amount on each operating system and headless mode.

const fs = require('node:fs');
const path = require('node:path');
const { spawn } = require('node:child_process');
const { resolveBrowser } = require('./browser.cjs');

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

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

// Chromium's sandbox needs unprivileged user namespaces. A root user (a container, WSL) is
// refused outright, and Ubuntu 24.04 restricts them by default, so the browser would exit
// before it opens a DevTools port. These scripts only ever open this repository's own
// fixture pages, so on Linux CI or as root the sandbox is switched off.
function sandboxFlags() {
  if (process.platform !== 'linux') return [];
  const asRoot = typeof process.getuid === 'function' && process.getuid() === 0;
  return asRoot || process.env.CI ? ['--no-sandbox', '--disable-dev-shm-usage'] : [];
}

// Starts the browser with a DevTools port and connects to it. When the browser exits or
// stays silent, the error carries what it printed, so a CI log shows why.
async function launchBrowser(workDir) {
  const browser = resolveBrowser();
  if (!fs.existsSync(browser)) throw new Error(`browser not found: ${browser} (set TESTDESK_BROWSER_PATH)`);
  const profile = path.join(workDir, 'profile');
  const child = spawn(browser, [
    '--headless', '--disable-gpu', '--no-first-run', '--no-default-browser-check',
    '--disable-background-networking', '--allow-file-access-from-files',
    ...sandboxFlags(),
    '--remote-debugging-port=0', `--user-data-dir=${profile}`, 'about:blank',
  ], { stdio: ['ignore', 'ignore', 'pipe'] });
  let printed = '';
  child.stderr.on('data', (chunk) => { printed = (printed + chunk).slice(-2000); });
  let exitCode = null;
  child.once('exit', (code, signal) => { exitCode = code ?? signal; });
  const spawnFailure = new Promise((resolve) => child.once('error', resolve));

  const portFile = path.join(profile, 'DevToolsActivePort');
  const deadline = Date.now() + 20000;
  while (!fs.existsSync(portFile) && exitCode === null && Date.now() < deadline) {
    const failure = await Promise.race([spawnFailure, sleep(100).then(() => null)]);
    if (failure) throw new Error(`could not start ${browser}: ${failure.message}`);
  }
  if (!fs.existsSync(portFile)) {
    child.kill();
    const state = exitCode === null ? 'did not report a DevTools port within 20s' : `exited with ${exitCode} before it reported a DevTools port`;
    throw new Error(`the browser ${state}\n  browser: ${browser}\n  output: ${printed.trim() || '(none)'}`);
  }
  const [port, endpoint] = fs.readFileSync(portFile, 'utf8').trim().split('\n');
  const cdp = new Cdp(`ws://127.0.0.1:${port}${endpoint}`);
  await cdp.opened;
  return { child, cdp };
}

module.exports = { Cdp, launchBrowser, sandboxFlags, sleep };
