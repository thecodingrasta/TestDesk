// Finds a Chromium-based browser for the screenshot and layout-audit scripts.
//
// Order: TESTDESK_BROWSER_PATH, the newest Playwright headless shell in the local
// ms-playwright cache, then the usual Chrome and Chromium install locations. Microsoft
// Edge is only a last resort, for a machine that has no other Chromium-family browser.
// The headless shell is a console-subsystem binary, so its output reaches the
// calling process. A GUI build can return before it writes output.

const fs = require('node:fs');
const path = require('node:path');

function playwrightShell() {
  const roots = [
    process.env.PLAYWRIGHT_BROWSERS_PATH,
    process.env.LOCALAPPDATA && path.join(process.env.LOCALAPPDATA, 'ms-playwright'),
    process.env.HOME && path.join(process.env.HOME, '.cache', 'ms-playwright'),
    process.env.HOME && path.join(process.env.HOME, 'Library', 'Caches', 'ms-playwright'),
  ].filter(Boolean);
  for (const root of roots) {
    if (!fs.existsSync(root)) continue;
    const shells = fs.readdirSync(root)
      .filter((name) => /^chromium_headless_shell-\d+$/.test(name))
      .sort((a, b) => Number(b.split('-')[1]) - Number(a.split('-')[1]));
    for (const dir of shells) {
      for (const sub of ['chrome-headless-shell-win64', 'chrome-headless-shell-linux64', 'chrome-headless-shell-mac-arm64', 'chrome-headless-shell-mac-x64']) {
        const exe = path.join(root, dir, sub, process.platform === 'win32' ? 'chrome-headless-shell.exe' : 'chrome-headless-shell');
        if (fs.existsSync(exe)) return exe;
      }
    }
  }
  return null;
}

const COMMON = [
  '/usr/bin/google-chrome',
  '/usr/bin/google-chrome-stable',
  '/usr/bin/chromium',
  '/usr/bin/chromium-browser',
  '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe',
  'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe',
];

const LAST_RESORT = COMMON[COMMON.length - 1];

function resolveBrowser() {
  if (process.env.TESTDESK_BROWSER_PATH) return process.env.TESTDESK_BROWSER_PATH;
  // A path that does not exist is returned on purpose: the caller reports it by name.
  return playwrightShell() || COMMON.find((candidate) => fs.existsSync(candidate)) || LAST_RESORT;
}

module.exports = { resolveBrowser };