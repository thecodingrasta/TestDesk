const $ = (id) => document.getElementById(id);

const selected = new Set();
const expandedTests = new Set();
const collapsedProviders = new Set();
let snapshot = null;
let lastStatusUpdate = Date.now();
let statusRefreshFailed = false;
let startupState = null;
let mode = 'loading';
let lastTests = [];
let setupBusy = false;
let compactDetailsOpen = false;
let selectedRunId = '';
let lastDiagnostics = null;
let logRefreshInFlight = false;
let lastTestsRenderKey = "";
let mcpTargets = [];
let mcpInstallStatus = "";
let mcpSelectedTarget = "";
let loadingReturnMode = 'loading';
let loadingOperation = '';
const frontendLoadingOperations = new Set();
let toastTimer = null;
let refreshInFlight = false;
let startupRefreshInFlight = false;
let activeProjectsInFlight = false;
let activeProjectsRefreshFailed = false;
let lastActiveProjectsUpdate = Date.now();
let filterOptionsKey = '';
let catalogueTests = [];
// The catalogue revision the test list was last brought up to date with.
let catalogueRevision = 0;
let filteredTests = [];
let visibleTestLimit = 160;
let filterRenderFrame = 0;
let modeTransition = 0;
let runPane = 'active';
let settingsPane = 'general';
let addProjectSheetOpen = false;
let projectSwitchGeneration = 0;
let activeProjects = [];
const CATALOGUE_BATCH_SIZE = 160;
// The view that was on screen before something started loading. It stays visible
// under the loading overlay, so a project switch or refresh never blanks the window.
let lastView = '';
let overlayTimer = 0;
// A load that finishes inside this time never shows the overlay at all.
const OVERLAY_DELAY_MS = 220;

// Formats a count with its noun, singular for exactly one: "1 provider", "3 providers".
function count(value, noun) {
  const n = Number(value) || 0;
  return `${n} ${noun}${n === 1 ? '' : 's'}`;
}

const TOAST_LIMIT = 140;

function showToast(message) {
  const toast = $('toast');
  if (!toast) return;
  const text = String(message ?? '');
  toast.textContent = text.length > TOAST_LIMIT ? `${text.slice(0, TOAST_LIMIT - 1).trimEnd()}…` : text;
  toast.classList.remove('hidden');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => toast.classList.add('hidden'), 2600);
}

function confirmAction(title, message, acceptLabel = 'Continue') {
  const dialog = $('confirmDialog');
  if (!dialog) return Promise.resolve(window.confirm(message));
  $('confirmTitle').textContent = title;
  $('confirmMessage').textContent = message;
  $('confirmAcceptBtn').textContent = acceptLabel;
  return new Promise(resolve => {
    const finish = () => resolve(dialog.returnValue === 'accept');
    dialog.addEventListener('close', finish, { once: true });
    dialog.showModal();
  });
}

function requestProjectName(currentName) {
  const dialog = $('renameDialog');
  if (!dialog) return Promise.resolve(window.prompt('Project display name', currentName || ''));
  const input = $('renameProjectInput');
  const form = dialog.querySelector('form');
  input.value = currentName || '';
  return new Promise(resolve => {
    let accepted = false;
    const onSubmit = (e) => {
      e.preventDefault();
      accepted = true;
      dialog.close('accept');
    };
    const onClose = () => {
      form.removeEventListener('submit', onSubmit);
      if (accepted || dialog.returnValue === 'accept') {
        resolve(input.value.trim());
      } else {
        resolve(null);
      }
    };
    form.addEventListener('submit', onSubmit, { once: true });
    dialog.addEventListener('close', onClose, { once: true });
    dialog.showModal();
    input.focus();
    input.select();
  });
}

const bridge = () => window.go?.desktop?.App || window.go?.main?.App || null;

async function call(method, ...args) {
  const api = bridge();
  if (!api || typeof api[method] !== 'function') {
    throw new Error('TestDesk desktop connection is unavailable. Restart the application.');
  }
  return api[method](...args);
}


function applyMode(next) {
  mode = next;
  const loadingNow = next === 'loading';
  if (!loadingNow) lastView = next;
  const view = loadingNow ? lastView : next;
  document.body.classList.toggle('manager-open', view === 'manager');
  document.body.classList.toggle('compact-open', view === 'compact');
  const app = $('app');
  app.className = view || 'loading';
  app.classList.toggle('busy', loadingNow);
  app.setAttribute('aria-busy', loadingNow ? 'true' : 'false');
  setSplashShown(loadingNow, !view);
  const size = startupState?.ui?.widgetSize || 'medium';
  $('player').className = `player panel ${view === 'compact' ? '' : 'hidden'} size-${size}`;
  $('manager').classList.toggle('hidden', view !== 'manager');
  $('setup').classList.toggle('hidden', view !== 'setup');
  $('settings').classList.toggle('hidden', view !== 'settings');
  if (loadingNow) return;
  if (next === 'setup') renderSetup();
  if (next === 'settings') renderSettings().catch(console.error);
  if (next === 'compact') renderPlayer();
  finishBoot();
}

// The startup card is the only loading view with nothing behind it. Every other
// load shows a small card over the current view, and only if it takes a moment.
function setSplashShown(on, startup) {
  const splash = $('splash');
  if (!on) {
    clearTimeout(overlayTimer);
    overlayTimer = 0;
    splash.classList.add('hidden');
    splash.classList.remove('overlay');
    return;
  }
  splash.classList.toggle('overlay', !startup);
  if (startup || !splash.classList.contains('hidden') || overlayTimer) {
    if (startup) splash.classList.remove('hidden');
    return;
  }
  overlayTimer = setTimeout(() => {
    overlayTimer = 0;
    if (mode === 'loading') splash.classList.remove('hidden');
  }, OVERLAY_DELAY_MS);
}

// Once the first real view is up, the window is an ordinary opaque one.
function finishBoot() {
  const root = document.documentElement;
  if (!root.classList.contains('boot')) return;
  root.classList.remove('boot', 'handoff');
  delete root.dataset.splash;
}

// setMode switches the window to a view. A background switch shows the manager
// without taking keyboard focus, for returns the user did not request.
async function setMode(next, { background = false } = {}) {
  if (next !== 'compact') compactDetailsOpen = false;
  if (next !== 'setup' && addProjectSheetOpen) setAddProjectSheet(false);
  const transition = ++modeTransition;
  const operation = `window-${next}`;
  frontendLoadingOperations.add(operation);
  loadingReturnMode = next;
  // The startup card is a small borderless window. Hide it before the window
  // grows, so it is never seen stretched across the manager.
  if (document.documentElement.classList.contains('boot')) document.documentElement.classList.add('handoff');
  try {
    await call('SetWindowMode', background && next === 'manager' ? 'manager_background' : next);
    if (transition !== modeTransition) return;
    if (next === 'compact') await call('SetCompactExpanded', compactDetailsOpen);
    applyMode(next);
    if (next === 'manager') await refresh(catalogueTests.length === 0);
  } catch (error) {
    showToast(error.message || String(error));
    leaveLoading(startupState?.configured ? 'manager' : 'setup');
  } finally {
    frontendLoadingOperations.delete(operation);
  }
}

function presentLoading(state) {
  if (!state || typeof state !== 'object') return;
  loadingOperation = state.operation || loadingOperation;
  $('splashOperation').textContent = String(state.operation || 'Working').replace(/-/g, ' ');
  $('splashTitle').textContent = state.title || 'Working…';
  $('splashDetail').textContent = state.detail || 'Please wait while TestDesk finishes this operation.';

  const liveBadge = $('splashLiveBadge');
  const liveCount = $('splashLiveCount');
  if (liveBadge && liveCount) {
    if (typeof state.totalTests === 'number' && state.totalTests > 0) {
      liveCount.textContent = Number(state.totalTests).toLocaleString();
      liveBadge.classList.remove('hidden');
    } else {
      liveBadge.classList.add('hidden');
    }
  }

  const subtitle = $('splashSubtitle');
  if (subtitle) {
    if (state.latestTest) {
      subtitle.textContent = `Latest: ${state.latestTest}`;
    } else if (state.providerName && state.total) {
      subtitle.textContent = `Provider ${state.current || 1} of ${state.total}: ${state.providerName}`;
    } else {
      subtitle.textContent = 'Loading project state, providers and recent test history.';
    }
  }

  const progressEl = $('splashProgress');
  if (progressEl) {
    if (typeof state.percent === 'number' && state.percent > 0) {
      progressEl.style.width = `${Math.min(100, Math.max(0, state.percent))}%`;
      progressEl.style.animation = 'none';
    } else {
      progressEl.style.width = '45%';
      progressEl.style.animation = '';
    }
  }
  $('splash').classList.toggle('loading-complete', state.active === false);
  if (state.active !== false) {
    if (mode !== 'loading') {
      loadingReturnMode = mode;
      applyMode('loading');
    }
  } else {
    const completedOperation = state.operation || loadingOperation;
    setTimeout(() => {
      // Leave only when nothing in the window is still mid-operation.
      if (mode === 'loading' && loadingOperation === completedOperation && frontendLoadingOperations.size === 0) leaveLoading();
    }, 120);
  }
}

function leaveLoading(preferredMode = '') {
  const fallback = startupState?.configured ? 'manager' : 'setup';
  const next = preferredMode && preferredMode !== 'loading' ? preferredMode : (loadingReturnMode !== 'loading' ? loadingReturnMode : fallback);
  loadingOperation = '';
  $('splash').classList.remove('loading-complete');
  $('splashLiveBadge')?.classList.add('hidden');
  applyMode(next);
}
function formatMs(ms) {
  if (!ms || ms < 0) return '--';
  const total = Math.floor(ms / 1000);
  const hrs = Math.floor(total / 3600);
  const mins = Math.floor((total % 3600) / 60);
  const secs = total % 60;
  if (hrs > 0) return `${hrs}:${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
  return `${mins}:${String(secs).padStart(2, '0')}`;
}

function formatDate(value) {
  if (!value) return '--';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '--';
  return date.toLocaleString();
}

function formatStatus(value) {
  const status = String(value || '').trim().toLocaleLowerCase();
  const labels = {
    cancelled: 'Stopped',
    failed: 'Failed',
    idle: 'Idle',
    passed: 'Passed',
    paused: 'Paused',
    queued: 'Queued',
    running: 'Running',
    skipped: 'Skipped',
    stopped: 'Stopped',
    timed_out: 'Timed Out',
    unknown: 'Unknown'
  };
  return labels[status] || (status ? status.replace(/_/g, ' ').replace(/\b\w/g, letter => letter.toLocaleUpperCase()) : '—');
}

function currentItem() {
  const run = snapshot?.running;
  if (!run || run.currentIndex < 0) return null;
  return run.items?.[run.currentIndex] || null;
}

// Pause intervals on the local clock. While the queue is paused, elapsed time
// stops for every run, so the widget clock and the run details agree with the
// Paused state. Each run subtracts only the pauses that overlap its own span.
const pauseIntervals = [];
const PAUSE_INTERVAL_LIMIT = 50;
// Control responses can lag the state they change, so snapshots received shortly
// after a pause or resume request are not allowed to flip the clock back.
const CONTROL_SETTLE_MS = 2500;
let controlSettleUntil = 0;

function recordPauseState(paused, at = Date.now()) {
  const open = pauseIntervals[pauseIntervals.length - 1];
  const isOpen = Boolean(open && open.to === null);
  if (paused && !isOpen) pauseIntervals.push({ from: at, to: null });
  if (!paused && isOpen) open.to = at;
  if (pauseIntervals.length > PAUSE_INTERVAL_LIMIT) pauseIntervals.splice(0, pauseIntervals.length - PAUSE_INTERVAL_LIMIT);
}

function pausedMsWithin(start, end) {
  let total = 0;
  for (const interval of pauseIntervals) {
    const to = interval.to ?? end;
    total += Math.max(0, Math.min(to, end) - Math.max(interval.from, start));
  }
  return total;
}

function activeElapsedMs(startMs, endMs = Date.now()) {
  if (!Number.isFinite(startMs)) return 0;
  return Math.max(0, endMs - startMs - pausedMsWithin(startMs, endMs));
}

function noteQueueControl(action) {
  if (action !== 'pause' && action !== 'resume') return;
  recordPauseState(action === 'pause');
  controlSettleUntil = Date.now() + CONTROL_SETTLE_MS;
}

function currentElapsed(item) {
  if (!item?.startedAt) return item?.durationMillis || 0;
  return activeElapsedMs(new Date(item.startedAt).getTime());
}

function activeRunId() {
  return runForOutput()?.id || '';
}

let wasRunning = false;
let runInitiatedFromManager = false;

function runIsActive() {
  return Boolean(snapshot?.running) || (snapshot?.queuedCount || 0) > 0;
}

function workItemProgress(run) {
  const total = Number(run?.total);
  if (!Number.isInteger(total) || total <= 0 || !Array.isArray(run.items) || run.items.length !== total) return null;
  const terminal = new Set(['passed', 'failed', 'skipped', 'cancelled', 'timed_out']);
  const completed = run.items.filter(item => terminal.has(item.status)).length;
  return { completed, total, percent: completed * 100 / total };
}

function renderWidgetProgress(run) {
  const progress = workItemProgress(run);
  const shell = $('widgetProgress');
  const bar = $('progressBar');
  const label = $('widgetProgressText');
  if (!progress) {
    bar.style.width = '0%';
    shell.removeAttribute('aria-valuenow');
    shell.setAttribute('aria-valuetext', 'Work item progress unavailable');
    label.textContent = '';
    return;
  }
  bar.style.width = `${progress.percent}%`;
  shell.setAttribute('aria-valuenow', String(progress.completed));
  shell.setAttribute('aria-valuemax', String(progress.total));
  shell.setAttribute('aria-valuetext', `${progress.completed} of ${progress.total} work items finished`);
  label.textContent = `${progress.completed}/${progress.total} items finished`;
}

function acceptSnapshot(nextSnapshot) {
  snapshot = nextSnapshot;
  lastStatusUpdate = Date.now();
  statusRefreshFailed = false;
  // The backend is authoritative for pauses set elsewhere, such as over MCP.
  if (Date.now() >= controlSettleUntil) recordPauseState(Boolean(nextSnapshot?.paused));
}

function statusUnavailable() {
  return statusRefreshFailed || Date.now() - lastStatusUpdate > 6000;
}

// Compact heading parts that can give way, in the order they are dropped. Each class
// collapses one part with a CSS transition; the part returns when there is room again.
const COMPACT_DROP_ORDER = ['drop-clock', 'drop-state-text'];

// Adds or removes the drop classes so the compact heading fits its width. Dropping is
// monotonic per call: a part is restored only when it would still fit, which avoids
// flicker when the window is resized.
function fitCompactHeading() {
  const player = $('player');
  const heading = player?.querySelector('.widget-heading');
  if (!player || !heading || player.classList.contains('hidden')) return;
  const overflows = () => heading.scrollWidth > heading.clientWidth + 1;
  let dropped = COMPACT_DROP_ORDER.filter(cls => player.classList.contains(cls)).length;
  if (overflows()) {
    while (dropped < COMPACT_DROP_ORDER.length && overflows()) {
      player.classList.add(COMPACT_DROP_ORDER[dropped]);
      dropped += 1;
    }
    return;
  }
  while (dropped > 0) {
    const cls = COMPACT_DROP_ORDER[dropped - 1];
    player.classList.remove(cls);
    if (overflows()) {
      player.classList.add(cls);
      break;
    }
    dropped -= 1;
  }
}

function renderPlayer() {
  renderPlayerContent();
  fitCompactHeading();
}

function renderPlayerContent() {
  widgetPaused = Boolean(snapshot?.paused);
  updateWidgetActionButton();
  const run = snapshot?.running;
  const active = runIsActive();
  renderCompactStats(statusUnavailable() ? null : (run || (!active && snapshot?.recentRuns?.[0])));
  const item = currentItem();

  const size = startupState?.ui?.widgetSize || 'medium';
  $('player').className = `player panel ${mode === 'compact' ? '' : 'hidden'} size-${size}`;

  if (!startupState?.configured) {
    $('providerLabel').textContent = 'TestDesk Setup';
    setCompactState('Setup', 'state-warning');
    $('runClock').classList.add('hidden');
    $('testTitle').textContent = 'Choose a project';
    renderWidgetProgress(null);
    renderCompactDetails(null, null);
    return;
  }

  if (statusUnavailable()) {
    $('providerLabel').textContent = startupState.projectName || 'TestDesk';
    setCompactState('Status unavailable', 'state-warning');
    $('runClock').classList.add('hidden');
    $('testTitle').textContent = 'Waiting for a status update';
    $('widgetPassed').textContent = '—';
    $('widgetFailed').textContent = '—';
    renderWidgetProgress(null);
    renderCompactDetails(null, null);
    return;
  }

  if (!run || !item) {
    $('providerLabel').textContent = startupState?.projectName || 'TestDesk';
    setCompactState(active ? (widgetPaused ? 'Paused' : 'Queued') : 'Idle', 'state-warning');
    $('runClock').classList.add('hidden');
    $('testTitle').textContent = active ? 'Tests queued' : 'No active tests';
    const recent = !active ? snapshot?.recentRuns?.[0] : null;
    if (recent && ['passed', 'failed', 'skipped', 'cancelled', 'timed_out', 'unknown'].includes(recent.status)) {
      setCompactState(formatStatus(recent.status), compactStateTone(recent.status));
      $('testTitle').textContent = `Last run: ${formatStatus(recent.status)}`;
    }
    renderWidgetProgress(run || recent);
    renderCompactDetails(null, null);

    if (!active && wasRunning && runInitiatedFromManager) {
      runInitiatedFromManager = false;
      wasRunning = false;
      if (mode === 'compact' && startupState?.ui?.widgetMode === 'when_active') {
        setTimeout(() => {
          if (!runIsActive() && mode === 'compact') {
            setMode('manager', { background: true }).catch(console.error);
          }
        }, 1200);
      }
    } else if (!active) {
      wasRunning = false;
    }
    return;
  }

  wasRunning = true;
  const rawState = widgetPaused ? 'paused' : (item.status || run.status || 'running');
  setCompactState(formatStatus(rawState), compactStateTone(rawState));
  const elapsed = currentElapsed(item);

  const providerLabel = item.providerKind ? `${startupState?.projectName || 'Project'} • ${item.providerKind}` : (startupState?.projectName || 'TestDesk');
  $('providerLabel').textContent = providerLabel;
  $('providerLabel').title = providerLabel;
  $('runClock').textContent = formatMs(elapsed);
  $('runClock').classList.remove('hidden');
  const runningTitle = item.testName || (item.providerName ? `Running ${item.providerName}` : 'Running tests');
  $('testTitle').textContent = runningTitle;
  $('testTitle').title = runningTitle;
  renderWidgetProgress(run);
  renderCompactDetails(run, item);
}

function setCompactState(label, tone) {
  $('widgetStateLabel').textContent = label;
  $('widgetState').className = `widget-state ${tone}`;
}

function compactStateTone(value) {
  const status = String(value || '').toLocaleLowerCase();
  if (['failed', 'stopped', 'cancelled', 'timed_out'].includes(status)) return 'state-danger';
  if (['queued', 'paused', 'skipped', 'unknown'].includes(status)) return 'state-warning';
  return 'state-ready';
}

function updateWidgetActionButton() {
  const btn = $('widgetActionBtn');
  if (!btn) return;
  const playGlyph = btn.querySelector('.play-glyph');
  const pauseGlyph = btn.querySelector('.pause-glyph');
  const resumeGlyph = btn.querySelector('.resume-glyph');

  if (widgetPaused) {
    btn.dataset.tooltip = 'Resume Queue';
    btn.setAttribute('aria-label', 'Resume Queue');
    if (playGlyph) playGlyph.classList.add('hidden');
    if (pauseGlyph) pauseGlyph.classList.add('hidden');
    if (resumeGlyph) resumeGlyph.classList.remove('hidden');
  } else if (runIsActive()) {
    btn.dataset.tooltip = 'Pause Queue';
    btn.setAttribute('aria-label', 'Pause Queue');
    if (playGlyph) playGlyph.classList.add('hidden');
    if (pauseGlyph) pauseGlyph.classList.remove('hidden');
    if (resumeGlyph) resumeGlyph.classList.add('hidden');
  } else {
    btn.dataset.tooltip = 'Run All Tests';
    btn.setAttribute('aria-label', 'Run All Tests');
    if (playGlyph) playGlyph.classList.remove('hidden');
    if (pauseGlyph) pauseGlyph.classList.add('hidden');
    if (resumeGlyph) resumeGlyph.classList.add('hidden');
  }
}

function renderCompactStats(run) {
  $('widgetPassed').textContent = String(run?.passed || 0);
  $('widgetFailed').textContent = String(run?.failed || 0);
}
function renderCompactDetails(run, item) {
  const panel = $('compactDetails');
  panel.classList.toggle('hidden', !compactDetailsOpen);
  if (!compactDetailsOpen) return;
  if (!run || !item) {
    panel.innerHTML = '<div class="empty">No active run details.</div>';
    return;
  }
  panel.innerHTML = `
    <div><strong>${escapeHtml(item.testName || 'Running')}</strong></div>
    <div>${escapeHtml(item.commandPreview || '')}</div>
    <div>${escapeHtml(run.id)}  /  ${run.passed} passed  /  ${run.failed} failed  /  ${run.skipped} skipped</div>
  `;
}

function renderSetup() {
  if (!startupState) return;
  const root = startupState.suggestedProjectRoot || startupState.projectRoot || '';
  if (!$('projectPathInput').value) $('projectPathInput').value = root;
  const providerList = startupState.detectedPreview?.providers || startupState.providers || [];
  renderDetectedProviders(providerList);
  renderProjectList(startupState.projects || []);
  const hintParts = [];
  if (startupState.configured) hintParts.push(`Current project: ${startupState.projectName}`);
  if (startupState.configPath) hintParts.push(startupState.configPath);
  if (startupState.setupError) hintParts.push(`Warning: ${startupState.setupError}`);
  $('setupHint').textContent = hintParts.join('  /  ') || 'TestDesk will create testdesk.json in this folder.';
  $('setupBackBtn').disabled = !startupState.configured;
  $('setupBackBtn').classList.toggle('hidden', !startupState.configured);
  if (!startupState.configured && !(startupState.projects || []).length && !addProjectSheetOpen) setAddProjectSheet(true);
}

function renderProjectList(projects) {
  const list = $('projectList');
  if (!projects.length) {
    list.innerHTML = '<div class="empty">No projects added yet.</div>';
    return;
  }
  list.innerHTML = projects.map(project => {
    const state = project.configurationState || (project.configured ? 'valid' : 'missing');
    const stateLabels = { valid: 'configured', missing: 'missing config', corrupt: 'corrupt config', inaccessible: 'inaccessible' };
    const statusLabel = stateLabels[state] || 'missing config';
    const canRecover = state === 'missing' || state === 'corrupt';
    return `
    <div class="project-item ${project.active ? 'active' : ''}">
      <div>
        <strong>${escapeHtml(project.name || project.root)}</strong>
        <small>${escapeHtml(project.root)}${state === 'valid' ? '' : `  /  ${statusLabel}`}</small>
        <small>${count(project.providerCount, 'provider')} / ${count(project.testCount, 'test')} / opened ${escapeHtml(formatDate(project.lastOpened))}</small>
        ${project.configurationError ? `<small class="project-config-error">${escapeHtml(project.configurationError)}</small>` : ''}
      </div>
      <div class="project-actions">
        ${project.active ? '<span class="pill passed" aria-label="Currently active project">Active</span>' : `<button class="button" data-switch-project="${escapeAttr(project.root)}" ${state === 'valid' ? '' : 'disabled'}>Switch</button>`}
        ${canRecover ? `<button class="button primary" data-regenerate-project="${escapeAttr(project.root)}" data-config-state="${escapeAttr(state)}">Regenerate Configuration</button>` : ''}
        <button class="button ghost" data-refresh-project="${escapeAttr(project.root)}" ${state === 'valid' ? '' : 'disabled'}>Refresh</button>
        <button class="button ghost" data-rename-project="${escapeAttr(project.root)}" data-project-name="${escapeAttr(project.name || project.root)}">Rename</button>
        <button class="button ghost" data-forget-project="${escapeAttr(project.root)}">Forget</button>
      </div>
    </div>
  `;
  }).join('');
  list.querySelectorAll('[data-switch-project]').forEach(button => button.addEventListener('click', () => switchProject(button.dataset.switchProject)));
  list.querySelectorAll('[data-refresh-project]').forEach(button => button.addEventListener('click', () => refreshProject(button.dataset.refreshProject, button)));
  list.querySelectorAll('[data-regenerate-project]').forEach(button => button.addEventListener('click', () => regenerateProjectConfig(button.dataset.regenerateProject, button.dataset.configState, button)));
  list.querySelectorAll('[data-rename-project]').forEach(button => button.addEventListener('click', () => renameProject(button.dataset.renameProject, button.dataset.projectName)));
  list.querySelectorAll('[data-forget-project]').forEach(button => button.addEventListener('click', () => forgetProject(button.dataset.forgetProject)));
}

function renderDetectedProviders(providers) {
  $('detectedProviders').innerHTML = providers.length ? providers.map(provider => `
    <span class="chip"><strong>${escapeHtml(provider.name || provider.id)}</strong><small>${escapeHtml(provider.kind || '')}  /  ${escapeHtml(provider.layer || '')}</small></span>
  `).join('') : '<div class="empty">No built-in providers detected yet. You can still add custom providers in testdesk.json.</div>';
}

let lastProjectSelectKey = '';
let lastRunPanelKey = '';
let lastRunDetailsKey = '';
let lastRecentRunsKey = '';

function ensureManagerBounds() {
  if (mode === 'manager' && (window.innerHeight < 200 || window.innerWidth < 400)) {
    call('SetWindowMode', 'manager').catch(console.error);
  }
}

// Project paths are hidden by default, like a password field. Hidden paths are
// replaced with bullets, so the real text is not in the page to be read or copied.
let projectPathRevealed = false;

function pathText(path, fallback = '—') {
  if (!path) return fallback;
  if (projectPathRevealed) return path;
  return '•'.repeat(Math.min(Math.max(path.length, 8), 24));
}

function syncPathToggles() {
  const label = projectPathRevealed ? 'Hide project path' : 'Show project path';
  for (const id of ['managerPathToggle', 'settingsPathToggle']) {
    const button = $(id);
    if (!button) continue;
    button.setAttribute('aria-pressed', String(projectPathRevealed));
    button.setAttribute('aria-label', label);
    button.title = label;
  }
}

function renderProjectPaths() {
  const name = startupState?.projectName || 'TestDesk';
  const root = startupState?.projectRoot || '';
  const hasProject = Boolean(root) && name !== 'TestDesk';
  const subtitle = hasProject
    ? `${name} · ${pathText(root)}`
    : (root ? pathText(root) : 'Native Go test lifecycle manager');
  const header = $('managerSubtitle');
  if (header.textContent !== subtitle) header.textContent = subtitle;
  header.title = projectPathRevealed && root ? root : '';
  $('managerPathToggle')?.classList.toggle('hidden', !root);
  $('settingsProjectPath').textContent = pathText(root);
  $('settingsConfigPath').textContent = pathText(startupState?.configPath || '');
  $('settingsPathToggle')?.classList.toggle('hidden', !root);
  syncPathToggles();
}

function togglePathVisibility() {
  projectPathRevealed = !projectPathRevealed;
  renderProjectPaths();
}

function renderManager() {
  ensureManagerBounds();
  const unavailable = statusUnavailable();
  $('managerStatusUnavailable').classList.toggle('hidden', !unavailable);
  renderProjectPaths();
  const pCount = String(snapshot?.providerCount ?? 0);
  if ($('providerCount').textContent !== pCount) $('providerCount').textContent = pCount;
  const tCount = String(snapshot?.testCount ?? 0);
  if ($('testCount').textContent !== tCount) $('testCount').textContent = tCount;
  const qCount = unavailable ? '—' : String(snapshot?.queuedCount ?? 0);
  if ($('queueCount').textContent !== qCount) $('queueCount').textContent = qCount;
  const recent = snapshot?.recentRuns || [];
  const lastRes = unavailable ? 'Unavailable' : formatStatus(snapshot?.paused ? 'paused' : (recent[0]?.status || snapshot?.running?.status));
  if ($('lastResult').textContent !== lastRes) $('lastResult').textContent = lastRes;
  const rerunBtn = $('rerunFailedBtn');
  if (rerunBtn) {
    const selectedRecent = recent.find(r => r.id === selectedRunId) || recent[0];
    const failedCount = !runIsActive() && selectedRecent?.failed > 0 ? selectedRecent.failed : 0;
    rerunBtn.classList.toggle('hidden', failedCount <= 0);
    if (failedCount > 0) {
      rerunBtn.textContent = `Rerun Failed (${failedCount})`;
      rerunBtn.dataset.rerunRun = selectedRecent.id;
    }
  }
  if (Array.isArray(snapshot?.tests) && snapshot.tests !== catalogueTests) setCatalogue(snapshot);
  renderProjectSelect(startupState?.projects || []);
  renderRunPanel();
  renderRunDetails();
  renderDiscoveryBanner();
  renderRecent(recent);
  updateFilterOptions(catalogueTests);
  renderTests(filterCatalogue(catalogueTests));
  setRunPane(runPane);
  renderLogAttribution();
  refreshLog().catch(console.error);
}

function renderProjectSelect(projects) {
  const active = startupState?.projectRoot || '';
  const key = `${active}:${projects.map(p => `${p.root}:${p.name}`).join('|')}`;
  if (key === lastProjectSelectKey) return;
  lastProjectSelectKey = key;
  const select = $('projectSelect');
  select.innerHTML = projects.length
    ? projects.map(project => `<option value="${escapeAttr(project.root)}" ${same(project.root, active) ? 'selected' : ''}>${escapeHtml(project.name || project.root)}</option>`).join('')
    : `<option value="${escapeAttr(active)}">${escapeHtml(startupState?.projectName || 'No project')}</option>`;
}

function renderRunPanel() {
  const panel = $('runPanel');
  if (statusUnavailable()) {
    if (lastRunPanelKey !== 'unavailable') {
      lastRunPanelKey = 'unavailable';
      panel.className = 'run-panel empty';
      panel.textContent = 'Status unavailable. Waiting for a status update.';
    }
    return;
  }
  const run = snapshot?.running;
  if (!run) {
    if (lastRunPanelKey === 'empty') return;
    lastRunPanelKey = 'empty';
    panel.className = 'run-panel empty';
    panel.innerHTML = 'No active run.';
    return;
  }
  const item = currentItem();
  const testTitle = item?.testName || (item?.providerName ? `Running ${item.providerName}` : 'Running tests');
  const progress = workItemProgress(run);
  const key = `${run.id}:${run.status}:${run.currentIndex}:${run.passed}:${run.failed}:${run.skipped}:${snapshot?.paused}:${testTitle}:${progress?.completed}`;
  if (key === lastRunPanelKey) return;
  lastRunPanelKey = key;
  panel.className = 'run-panel';
  panel.innerHTML = `
    <div class="widget-heading">
      <span class="eyebrow">${escapeHtml(run.id)}</span>
      <span class="pill ${run.status}">${escapeHtml(formatStatus(run.status))}</span>
    </div>
    <h3 title="${escapeAttr(testTitle)}">${escapeHtml(testTitle)}</h3>
    <div class="compact-stats">
      <span class="pass-stat"><strong>${run.passed}</strong> passed</span>
      <span class="fail-stat"><strong>${run.failed}</strong> failed</span>
      <span class="subtle"><strong>${run.skipped}</strong> skipped</span>
    </div>
    ${progress ? `<div class="progress-shell" role="progressbar" aria-label="Work items finished" aria-valuemin="0" aria-valuemax="${progress.total}" aria-valuenow="${progress.completed}" aria-valuetext="${progress.completed} of ${progress.total} work items finished"><div class="progress" style="width:${progress.percent}%"></div></div><span class="subtle">${progress.completed}/${progress.total} items finished</span>` : '<span class="subtle">Work item progress unavailable</span>'}
    <div class="run-controls-inline">
      <button class="button" data-control="pause" ${snapshot?.paused ? 'disabled' : ''}>Pause</button>
      <button class="button" data-control="resume" ${snapshot?.paused ? '' : 'disabled'}>Resume</button>
      <button class="button ghost" data-control="skip">Skip</button>
      <button class="button danger" data-control="stop">Stop</button>
    </div>
  `;
  panel.querySelectorAll('[data-control]').forEach(button => button.addEventListener('click', async () => {
    const action = button.dataset.control;
    if (action === 'stop' && !await confirmAction('Stop active run?', 'TestDesk will request a safe stop for the active test queue. Captured output and history are retained.', 'Stop Run')) return;
    try {
      noteQueueControl(action);
      await call('Control', action);
      showToast(action === 'stop' ? 'Stop requested.' : `${action[0].toUpperCase()}${action.slice(1)} requested.`);
      await refresh(true);
    } catch (error) { showToast(error.message || String(error)); }
  }));
}

// ---- Discovery problems -------------------------------------------------
// The snapshot is the single source of truth. Problems are shown as one calm
// notice with a details dialog; raw tool output is never put in a sentence.

function discoveryIssues() {
  return Array.isArray(snapshot?.discoveryIssues) ? snapshot.discoveryIssues : [];
}

// groupIssues folds repeats of one cause into one entry, so 25 providers that
// failed for the same reason read as one problem with 25 affected providers.
function groupIssues(issues) {
  const groups = new Map();
  for (const issue of issues) {
    const key = `${issue.code}\u0000${issue.summary}`;
    if (!groups.has(key)) {
      groups.set(key, { code: issue.code, summary: issue.summary, hint: issue.hint || '', severity: issue.severity, issues: [], listed: 0, retained: 0 });
    }
    const group = groups.get(key);
    group.issues.push(issue);
    group.listed += Number(issue.listed || 0);
    group.retained += Number(issue.retained || 0);
    if (issue.severity === 'error') group.severity = 'error';
  }
  return [...groups.values()].sort((a, b) => (a.severity === b.severity ? b.issues.length - a.issues.length : a.severity === 'error' ? -1 : 1));
}

function providerLabel(issue) {
  return issue.providerName || issue.providerId || 'Provider';
}

function issuesKey(issues) {
  return `${startupState?.projectRoot || ''}|${snapshot?.discoveryState || ''}|${issues.map(issue => `${issue.providerId}:${issue.code}:${issue.summary}`).join('|')}`;
}

let dismissedIssuesKey = '';

function bannerCopy(issues) {
  const groups = groupIssues(issues);
  const hasError = groups.some(group => group.severity === 'error');
  const tests = Number(snapshot?.testCount || 0);
  let title;
  if (!hasError) title = 'Discovery finished with an issue';
  else if (tests === 0) title = 'No tests could be discovered';
  else title = 'Some tests could not be discovered';
  const first = groups[0];
  let summary = first.summary;
  if (first.issues.length > 1) summary += ` · ${count(first.issues.length, 'provider')}`;
  if (groups.length > 1) summary += `  +${groups.length - 1} more ${groups.length - 1 === 1 ? 'cause' : 'causes'}`;
  return { title, summary, tone: hasError ? 'error' : 'notice' };
}

function renderDiscoveryBanner() {
  const banner = $('discoveryBanner');
  if (!banner) return;
  const issues = discoveryIssues();
  const busy = snapshot?.discoveryState === 'running';
  if (!issues.length || busy || dismissedIssuesKey === issuesKey(issues)) {
    banner.classList.add('hidden');
    return;
  }
  const copy = bannerCopy(issues);
  banner.className = `discovery-banner ${copy.tone}`;
  $('discoveryBannerTitle').textContent = copy.title;
  $('discoveryBannerSummary').textContent = copy.summary;
  $('discoveryBannerSummary').title = copy.summary;
}

// announceDiscoveryProblems replaces the old toast that printed every provider's
// error. The notice above the list carries the detail; the toast only points to it.
function announceDiscoveryProblems(responseSnapshot) {
  const issues = Array.isArray(responseSnapshot?.discoveryIssues) ? responseSnapshot.discoveryIssues : [];
  dismissedIssuesKey = '';
  if (!issues.length) return;
  const errors = issues.filter(issue => issue.severity === 'error').length;
  showToast(errors ? 'Discovery finished with problems. Details are above the test list.' : 'Discovery finished with an issue. Details are above the test list.');
}

function issueDetailsText(issues) {
  const lines = [];
  for (const group of groupIssues(issues)) {
    lines.push(`${group.summary} (${count(group.issues.length, 'provider')})`);
    if (group.hint) lines.push(`  ${group.hint}`);
    for (const issue of group.issues) {
      lines.push(`  - ${providerLabel(issue)} [${issue.providerId}]${issue.listed ? `, ${count(issue.listed, 'test')} still listed` : ''}${issue.retained ? `, ${count(issue.retained, 'earlier result')} kept` : ''}`);
      if (issue.detail) lines.push(...issue.detail.split('\n').map(line => `      ${line}`));
    }
    lines.push('');
  }
  return lines.join('\n').trim();
}

const DIALOG_PROVIDER_LIMIT = 8;

function renderDiscoveryDialog() {
  const issues = discoveryIssues();
  const groups = groupIssues(issues);
  const providers = new Set(issues.map(issue => issue.providerId)).size;
  $('discoveryDialogLead').textContent = `${count(groups.length, 'cause')} across ${count(providers, 'provider')}.`;
  const list = $('discoveryDialogList');
  list.replaceChildren(...groups.map(group => {
    const section = document.createElement('section');
    section.className = `discovery-group ${group.severity === 'error' ? 'error' : 'notice'}`;

    const head = document.createElement('header');
    const badge = document.createElement('span');
    badge.className = `pill ${group.severity === 'error' ? 'failed' : 'skipped'}`;
    badge.textContent = count(group.issues.length, 'provider');
    const title = document.createElement('strong');
    title.textContent = group.summary;
    head.append(title, badge);
    section.append(head);

    const facts = [];
    if (group.listed) facts.push(`${count(group.listed, 'test')} still listed`);
    if (group.retained) facts.push(`${count(group.retained, 'earlier result')} kept`);
    if (facts.length) {
      const note = document.createElement('p');
      note.className = 'group-facts';
      note.textContent = facts.join(' · ');
      section.append(note);
    }
    if (group.hint) {
      const hint = document.createElement('p');
      hint.className = 'group-hint';
      hint.textContent = group.hint;
      section.append(hint);
    }

    const chips = document.createElement('div');
    chips.className = 'group-providers';
    for (const issue of group.issues.slice(0, DIALOG_PROVIDER_LIMIT)) {
      const chip = document.createElement('span');
      chip.className = 'provider-chip';
      chip.textContent = providerLabel(issue);
      chip.title = issue.providerId;
      chips.append(chip);
    }
    if (group.issues.length > DIALOG_PROVIDER_LIMIT) {
      const more = document.createElement('span');
      more.className = 'provider-chip more';
      more.textContent = `+${group.issues.length - DIALOG_PROVIDER_LIMIT} more`;
      chips.append(more);
    }
    section.append(chips);

    const withDetail = group.issues.find(issue => issue.detail);
    if (withDetail) {
      const details = document.createElement('details');
      const summary = document.createElement('summary');
      summary.textContent = 'Technical detail';
      const pre = document.createElement('pre');
      pre.textContent = withDetail.detail;
      details.append(summary, pre);
      section.append(details);
    }
    return section;
  }));
}

function openDiscoveryDialog() {
  if (!discoveryIssues().length) return;
  renderDiscoveryDialog();
  const dialog = $('discoveryDialog');
  if (dialog && !dialog.open) dialog.showModal();
}

// formatStartTime shows today's runs as a time and older runs as a short date
// and time, so the value fits a narrow tile.
function formatStartTime(value) {
  if (!value) return '--';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '--';
  const time = date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  if (date.toDateString() === new Date().toDateString()) return time;
  return `${date.toLocaleDateString([], { day: 'numeric', month: 'short' })}, ${time}`;
}

function runDetailsItem(run) {
  if (!run || !Array.isArray(run.items) || !run.items.length) return null;
  const index = Number(run.currentIndex);
  if (!Number.isInteger(index) || index < 0 || index >= run.items.length) return null;
  return run.items[index];
}

function renderRunDetails() {
  const panel = $('runDetailsPanel');
  if (!panel) return;
  const run = runForOutput();
  if (!run) {
    if (lastRunDetailsKey !== 'empty') {
      lastRunDetailsKey = 'empty';
      panel.className = 'run-details-panel empty';
      panel.textContent = 'No run details yet. Start a run to see its execution plan.';
      if ($('runDetailsContext')) $('runDetailsContext').textContent = '';
    }
    return;
  }

  const isLive = snapshot?.running?.id === run.id;
  const item = isLive ? currentItem() : runDetailsItem(run);
  const progress = workItemProgress(run);
  const completed = progress?.completed ?? (Number(run.passed || 0) + Number(run.failed || 0) + Number(run.skipped || 0) + Number(run.cancelled || 0));
  const total = Number(run.total) || (Array.isArray(run.items) ? run.items.length : 0);
  const remaining = Math.max(0, total - completed);
  const started = run.startedAt || run.createdAt;
  const startMs = started ? new Date(started).getTime() : Number.NaN;
  const finishedMs = run.finishedAt ? new Date(run.finishedAt).getTime() : Number.NaN;
  let elapsedMs = 0;
  if (Number.isFinite(startMs)) {
    elapsedMs = Number.isFinite(finishedMs) ? Math.max(0, finishedMs - startMs) : activeElapsedMs(startMs);
  }
  const currentIndex = Number(run.currentIndex);
  const upcoming = isLive && Array.isArray(run.items)
    ? run.items.slice(Number.isInteger(currentIndex) && currentIndex >= 0 ? currentIndex + 1 : 0)
      .filter(candidate => candidate.status === 'queued')
      .slice(0, 4)
    : [];
  const command = item?.commandPreview || '';
  const status = isLive && snapshot?.paused ? 'paused' : run.status;
  const latestRunId = snapshot?.recentRuns?.[0]?.id;
  const context = `${isLive ? 'Active' : run.id === latestRunId ? 'Latest' : 'Saved'} · ${run.id}`;
  const key = JSON.stringify({
    id: run.id,
    status,
    paused: snapshot?.paused,
    currentIndex,
    completed,
    total,
    started,
    finished: Boolean(run.finishedAt),
    upcoming: upcoming.map(candidate => candidate.id),
    command,
  });
  if ($('runDetailsContext')) $('runDetailsContext').textContent = context;
  if (key === lastRunDetailsKey) {
    if ($('runDetailsElapsed')) $('runDetailsElapsed').textContent = formatMs(elapsedMs);
    return;
  }
  lastRunDetailsKey = key;

  // A live run already shows its status and progress in the card above, so only
  // the facts that card lacks appear here; a finished run has no such card.
  const facts = [
    ...(isLive ? [] : [['Status', formatStatus(status), '']]),
    ['Started', formatStartTime(started), ''],
    [run.finishedAt ? 'Duration' : 'Elapsed', formatMs(elapsedMs), 'runDetailsElapsed'],
    ...(isLive ? [] : [['Completed', `${completed}/${total || '—'}`, '']]),
  ];
  panel.className = 'run-details-panel';
  panel.innerHTML = `
    <dl class="run-detail-grid">
      ${facts.map(([label, value, id]) => `<div><dt>${escapeHtml(label)}</dt><dd${id ? ` id="${id}"` : ''}>${escapeHtml(value)}</dd></div>`).join('')}
    </dl>
    ${command ? `<div class="run-command">
      <div class="run-command-head"><span>${isLive ? 'Current command' : 'Last command'}</span><button id="copyRunCommandBtn" class="button ghost" type="button" data-copy-run-command>Copy</button></div>
      <code title="${escapeAttr(command)}">${escapeHtml(command)}</code>
    </div>` : ''}
    <div class="run-up-next">
      <div class="run-up-next-head"><strong>${isLive ? 'Up next' : 'Run result'}</strong><span class="subtle">${count(remaining, 'work item')} remaining</span></div>
      ${upcoming.length
        ? `<ol>${upcoming.map(candidate => `<li><span title="${escapeAttr(candidate.testName || candidate.testId || '')}">${escapeHtml(candidate.testName || candidate.testId || 'Queued test')}</span><small>${escapeHtml(candidate.providerName || candidate.providerId || '')}</small></li>`).join('')}</ol>`
        : `<p class="subtle">${isLive ? 'No further tests are queued.' : 'All queued work for this run has finished.'}</p>`}
    </div>
  `;
}

function renderRecent(runs) {
  const key = `${selectedRunId}:${runs.map(r => `${r.id}:${r.status}:${r.passed}:${r.failed}`).join('|')}`;
  if (key === lastRecentRunsKey) return;
  lastRecentRunsKey = key;
  $('recentRuns').innerHTML = runs.length ? runs.map(run => {
    const durationMs = run.finishedAt && run.startedAt ? Math.max(0, new Date(run.finishedAt) - new Date(run.startedAt)) : 0;
    const failedCount = Number(run.failed || 0);
    return `
    <div class="recent-item ${selectedRunId === run.id ? 'active' : ''}">
      <button type="button" class="recent-item-main" data-run-id="${escapeAttr(run.id)}">
        <div class="recent-item-top">
          <span class="recent-item-title" title="${escapeAttr(run.id)}">${escapeHtml(run.id)}</span>
          <span class="pill ${run.status}">${escapeHtml(formatStatus(run.status))}</span>
        </div>
        <div class="recent-item-meta">
          <span>${run.passed || 0} passed · ${failedCount} failed · ${formatMs(durationMs)}</span>
          <span>${escapeHtml(formatStartTime(run.finishedAt || run.startedAt))}</span>
        </div>
      </button>
      ${failedCount > 0 ? `<div class="recent-item-actions"><button type="button" class="button danger recent-rerun-btn" data-rerun-run="${escapeAttr(run.id)}">Rerun Failed (${failedCount})</button></div>` : ''}
    </div>
  `;
  }).join('') : '<div class="empty">No run history yet.</div>';
  $('recentRuns').querySelectorAll('[data-run-id]').forEach(button => button.addEventListener('click', async () => {
    selectedRunId = button.dataset.runId;
    lastRecentRunsKey = '';
    renderRecent(snapshot?.recentRuns || []);
    renderLogAttribution();
    await refreshLog(true);
    setRunPane('active');
  }));
  $('recentRuns').querySelectorAll('[data-rerun-run]').forEach(button => button.addEventListener('click', async () => {
    await rerunFailed(button.dataset.rerunRun);
  }));
}

function updateFilterOptions(tests) {
  const configuredProviders = (startupState?.providers || []).map(p => [p.id, p.name || p.id]);
  const discoveredProviders = (tests || []).map(test => [test.providerId, test.providerName || test.providerId]);
  const combined = new Map([...configuredProviders, ...discoveredProviders].filter(([id]) => Boolean(id)));
  const providers = [...combined.entries()].sort((a, b) => a[1].localeCompare(b[1]));
  const modules = [...new Set((tests || []).map(test => test.module).filter(Boolean))].sort();
  const key = JSON.stringify({
    providers,
    modules
  });
  if (key === filterOptionsKey) return;
  filterOptionsKey = key;
  const providerSelect = $('providerFilter');
  const providerCurrent = providerSelect.value;
  providerSelect.innerHTML = '<option value="">All Providers</option>' + providers.map(([id, name]) => `<option value="${escapeAttr(id)}">${escapeHtml(name)}</option>`).join('');
  providerSelect.value = providers.some(([id]) => id === providerCurrent) ? providerCurrent : '';

  const moduleSelect = $('moduleFilter');
  const moduleCurrent = moduleSelect.value;
  moduleSelect.innerHTML = '<option value="">All Modules</option>' + modules.map(module => `<option value="${escapeAttr(module)}">${escapeHtml(module)}</option>`).join('');
  moduleSelect.value = modules.includes(moduleCurrent) ? moduleCurrent : '';
}

function renderTests(tests) {
  lastTests = tests;
  filteredTests = tests;
  $('filteredCount').textContent = String(tests.length);
  $('selectedCount').textContent = `${selected.size} selected`;
  $('runSelectedBtn').disabled = selected.size === 0;
  $('clearSelectionBtn').disabled = selected.size === 0;
  $('selectFilteredBtn').disabled = tests.length === 0;
  $('runFilteredBtn').disabled = tests.length === 0;
  const visibleTests = tests.slice(0, visibleTestLimit);
  liveStatus = collectLiveStatus();
  const renderKey = JSON.stringify({
    tests: visibleTests.map(test => [test.id, displayStatus(test), test.lastStatus, test.lastRunId, test.lastDurationMillis, test.lastFailure]),
    total: tests.length,
    visible: visibleTests.length,
    expanded: [...expandedTests].sort(),
    selected: [...selected].sort(),
    collapsed: [...collapsedProviders].sort()
  });
  if (renderKey === lastTestsRenderKey) return;
  lastTestsRenderKey = renderKey;
  hideTip();

  const groups = new Map();
  for (const test of visibleTests) {
    const key = test.providerId || 'unknown';
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(test);
  }
  for (const test of tests) {
    const key = test.providerId || 'unknown';
    if (!groups.has(key)) groups.set(key, []);
  }

  if (!tests.length) {
    const message = discoveryIssues().length && !catalogueTests.length
      ? 'No tests were discovered. The notice above explains why.'
      : 'No tests found. Run discovery or loosen the filters.';
    $('testGroups').innerHTML = `<div class="empty">${escapeHtml(message)}</div>`;
    return;
  }
  const providerTotals = new Map();
  for (const test of tests) providerTotals.set(test.providerId || 'unknown', (providerTotals.get(test.providerId || 'unknown') || 0) + 1);

  const providerEntries = [...groups.entries()].sort((a, b) => {
    const nameA = a[1][0]?.providerName || (startupState?.providers || []).find(p => p.id === a[0])?.name || a[0];
    const nameB = b[1][0]?.providerName || (startupState?.providers || []).find(p => p.id === b[0])?.name || b[0];
    return nameA.localeCompare(nameB);
  });

  $('testGroups').innerHTML = providerEntries.map(([provider, items]) => {
    const isCollapsed = collapsedProviders.has(provider);
    const providerName = items[0]?.providerName || (startupState?.providers || []).find(p => p.id === provider)?.name || provider;
    const totalCount = providerTotals.get(provider) || items.length;
    return `
      <section class="provider-group ${isCollapsed ? 'collapsed' : ''}" data-provider-id="${escapeAttr(provider)}">
        <div class="provider-title">
          <button type="button" class="provider-toggle" data-provider-header="${escapeAttr(provider)}" aria-expanded="${String(!isCollapsed)}" aria-controls="provider-group-${escapeAttr(provider)}">
            <span class="provider-toggle-icon" aria-hidden="true">▼</span>
            <strong>${escapeHtml(providerName)}</strong>
            <span class="subtle">${totalCount} test${totalCount === 1 ? '' : 's'}</span>
          </button>
          <button type="button" class="button ghost" data-run-provider="${escapeAttr(provider)}">Run Provider</button>
        </div>
        <div id="provider-group-${escapeAttr(provider)}">
          ${items.map(testRow).join('')}
        </div>
      </section>
    `;
  }).join('') + (visibleTests.length < tests.length ? `
    <div class="catalogue-more">
      <span>Showing ${visibleTests.length} of ${tests.length} matching tests</span>
      <button class="button ghost" data-load-more-tests>Show ${Math.min(CATALOGUE_BATCH_SIZE, tests.length - visibleTests.length)} More</button>
      <button class="button" data-show-all-tests>Show All</button>
    </div>` : '');

  $('testGroups').querySelectorAll('[data-provider-header]').forEach(header => {
    header.addEventListener('click', () => {
      const provider = header.dataset.providerHeader;
      const restoreFocus = document.activeElement === header;
      if (collapsedProviders.has(provider)) {
        collapsedProviders.delete(provider);
      } else {
        collapsedProviders.add(provider);
      }
      lastTestsRenderKey = '';
      renderTests(filteredTests);
      if (restoreFocus) {
        const nextBtn = [...$('testGroups').querySelectorAll('[data-provider-header]')].find(el => el.dataset.providerHeader === provider);
        nextBtn?.focus();
      }
    });
  });

  const toggleAllBtn = $('toggleAllProvidersBtn');
  if (toggleAllBtn) {
    const allProviders = providerEntries.map(e => e[0]);
    const allCollapsed = allProviders.length > 0 && allProviders.every(p => collapsedProviders.has(p));
    toggleAllBtn.textContent = allCollapsed ? 'Expand All' : 'Collapse All';
  }

  // A click handler, not change: only click events carry the Shift modifier.
  document.querySelectorAll('[data-test-check]').forEach(input => {
    input.addEventListener('click', (event) => {
      const target = event.currentTarget;
      const id = target.dataset.testCheck;
      const rangeApplied = event.shiftKey && selectionAnchorId
        ? setRangeSelected(selectionAnchorId, id, target.checked)
        : false;
      if (!rangeApplied) target.checked ? selected.add(id) : selected.delete(id);
      selectionAnchorId = id;
      updateSelectionControls();
    });
  });
  document.querySelectorAll('[data-test-row]').forEach(row => {
    row.addEventListener('click', (event) => {
      if (event.target.closest('button,input,a,label,select')) return;
      toggleTestDetails(event.currentTarget.dataset.testRow);
    });
  });
  document.querySelectorAll('[data-test-toggle]').forEach(button => {
    button.addEventListener('click', (event) => {
      toggleTestDetails(event.currentTarget.dataset.testToggle);
    });
  });
  document.querySelectorAll('[data-run-test]').forEach(button => {
    button.addEventListener('click', async (event) => {
      await runRequest({ testIds: [event.currentTarget.dataset.runTest] });
    });
  });
  document.querySelectorAll('[data-copy-test]').forEach(button => {
    button.addEventListener('click', async (event) => {
      const test = lastTests.find(t => t.id === event.currentTarget.dataset.copyTest);
      await copyText(JSON.stringify(test, null, 2));
    });
  });
  document.querySelectorAll('[data-run-provider]').forEach(button => {
    button.addEventListener('click', async (event) => {
      await runRequest({ providerIds: [event.currentTarget.dataset.runProvider] });
    });
  });
  $('testGroups').querySelectorAll('[data-run-id]').forEach(button => {
    button.addEventListener('click', async (event) => {
      selectedRunId = event.currentTarget.dataset.runId;
      lastRecentRunsKey = '';
      renderRecent(snapshot?.recentRuns || []);
      await refreshLog(true);
    });
  });
  $('testGroups').querySelector('[data-load-more-tests]')?.addEventListener('click', () => {
    visibleTestLimit += CATALOGUE_BATCH_SIZE;
    lastTestsRenderKey = '';
    renderTests(filteredTests);
  });
  $('testGroups').querySelector('[data-show-all-tests]')?.addEventListener('click', () => {
    visibleTestLimit = filteredTests.length;
    lastTestsRenderKey = '';
    renderTests(filteredTests);
  });
}

let selectionAnchorId = '';

// setRangeSelected sets every visible row between two checkboxes, inclusive, to
// one state. Rows in collapsed provider groups are not on screen, so they are
// skipped. It returns false when either end is not a visible row.
function setRangeSelected(fromId, toId, checked) {
  const rows = [...document.querySelectorAll('[data-test-check]')]
    .filter(input => !input.closest('.provider-group.collapsed'));
  const from = rows.findIndex(input => input.dataset.testCheck === fromId);
  const to = rows.findIndex(input => input.dataset.testCheck === toId);
  if (from < 0 || to < 0) return false;
  const [start, end] = from <= to ? [from, to] : [to, from];
  for (const input of rows.slice(start, end + 1)) {
    input.checked = checked;
    if (checked) selected.add(input.dataset.testCheck);
    else selected.delete(input.dataset.testCheck);
  }
  return true;
}

function updateSelectionControls() {
  $('selectedCount').textContent = `${selected.size} selected`;
  $('runSelectedBtn').disabled = selected.size === 0;
  $('clearSelectionBtn').disabled = selected.size === 0;
}

function setRunPane(next) {
  runPane = next === 'recent' ? 'recent' : 'active';
  const active = runPane === 'active';
  $('activeRunTabBtn').classList.toggle('active', active);
  $('activeRunTabBtn').setAttribute('aria-selected', String(active));
  $('recentRunsTabBtn').classList.toggle('active', !active);
  $('recentRunsTabBtn').setAttribute('aria-selected', String(!active));
  $('activeRunPane').classList.toggle('hidden', !active);
  $('activeRunPane').classList.toggle('active', active);
  $('recentRunsPane').classList.toggle('hidden', active);
  $('recentRunsPane').classList.toggle('active', !active);
}

function filterCatalogue(tests) {
  const criteria = filter();
  const query = criteria.query.trim().toLocaleLowerCase();
  const tags = criteria.tags.map(tag => tag.toLocaleLowerCase());
  return tests.filter(test => {
    if (criteria.providerIds.length && !criteria.providerIds.includes(test.providerId)) return false;
    if (criteria.layers.length && !criteria.layers.includes(test.layer)) return false;
    if (criteria.modules.length && !criteria.modules.includes(test.module)) return false;
    if (criteria.statuses.length && !criteria.statuses.includes(test.lastStatus || 'unknown')) return false;
    const testTags = (test.tags || []).map(tag => String(tag).toLocaleLowerCase());
    if (tags.length && !tags.every(tag => testTags.includes(tag))) return false;
    if (!query) return true;
    return [test.name, test.fullName, test.selector, test.providerName, test.module, test.layer, ...(test.tags || [])]
      .some(value => String(value || '').toLocaleLowerCase().includes(query));
  });
}

function showCatalogueLoader(label) {
  $('catalogLoaderLabel').textContent = label || 'Loading tests…';
  $('catalogLoader').classList.remove('hidden');
  $('testGroups').setAttribute('aria-busy', 'true');
}

function hideCatalogueLoader() {
  $('catalogLoader').classList.add('hidden');
  $('testGroups').setAttribute('aria-busy', 'false');
}

function scheduleFilterRender() {
  showCatalogueLoader('Filtering tests…');
  visibleTestLimit = CATALOGUE_BATCH_SIZE;
  if (filterRenderFrame) cancelAnimationFrame(filterRenderFrame);
  filterRenderFrame = requestAnimationFrame(() => {
    filterRenderFrame = requestAnimationFrame(() => {
      filterRenderFrame = 0;
      lastTestsRenderKey = '';
      renderTests(filterCatalogue(catalogueTests));
      hideCatalogueLoader();
    });
  });
}

function toggleTestDetails(id) {
  if (!id) return;
  expandedTests.has(id) ? expandedTests.delete(id) : expandedTests.add(id);
  renderTests(lastTests);
}

// What each recorded status looks like in the list: an icon (shape carries the
// meaning, so it does not rely on colour) and the words used for its tooltip.
const STATUS_ICONS = {
  unknown: 'i-notrun', passed: 'i-pass', failed: 'i-fail', timed_out: 'i-timeout',
  skipped: 'i-skip', cancelled: 'i-stop', running: 'i-running', queued: 'i-queued'
};
const STATUS_PHRASES = {
  unknown: 'Not run yet', passed: 'Passed', failed: 'Failed', timed_out: 'Timed out',
  skipped: 'Skipped', cancelled: 'Stopped', running: 'Running now', queued: 'Queued to run'
};

// Tests that the active run has queued or started, so the list shows them in
// flight before their result is recorded. A provider-level item covers every test
// of that provider.
let liveStatus = { tests: new Map(), providers: new Map() };

function collectLiveStatus() {
  const live = { tests: new Map(), providers: new Map() };
  const run = snapshot?.running;
  if (!run || !runIsActive()) return live;
  for (const item of run.items || []) {
    if (item.status !== 'running' && item.status !== 'queued') continue;
    if (item.testId) live.tests.set(item.testId, item.status);
    else if (item.providerId) live.providers.set(item.providerId, item.status);
  }
  return live;
}

function displayStatus(test) {
  return liveStatus.tests.get(test.id) || liveStatus.providers.get(test.providerId) || test.lastStatus || 'unknown';
}

function statusPhrase(test, status) {
  const phrase = STATUS_PHRASES[status] || formatStatus(status);
  const duration = test.lastDurationMillis > 0 && status === test.lastStatus ? ` in ${formatMs(test.lastDurationMillis)}` : '';
  return status === 'passed' || status === 'failed' || status === 'timed_out' ? `${phrase}${duration}` : phrase;
}

function statusIcon(status) {
  const id = STATUS_ICONS[status] || STATUS_ICONS.unknown;
  return `<svg class="status-glyph" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><use href="#${id}"/></svg>`;
}

function testRow(test) {
  const tags = (test.tags || []).slice(0, 4).join(', ');
  const expanded = expandedTests.has(test.id);
  const status = displayStatus(test);
  const phrase = statusPhrase(test, status);
  const name = test.name || test.fullName || test.id;
  const path = test.fullName || test.selector || '';
  const layer = test.layer || '--';
  const module = test.module || 'general';
  const extra = tags || formatMs(test.lastDurationMillis);
  const nameTip = [name, path && path !== name ? path : '', test.file ? `${test.file}${test.line ? ':' + test.line : ''}` : ''].filter(Boolean).join('\n');
  return `
    <article class="test-card status-${escapeAttr(status)} ${expanded ? 'expanded' : ''}">
      <div class="test-row" data-test-row="${escapeAttr(test.id)}">
        <input class="check" type="checkbox" data-test-check="${escapeAttr(test.id)}" aria-label="Select ${escapeAttr(name)}" ${selected.has(test.id) ? 'checked' : ''}/>
        <button type="button" class="status-icon ${escapeAttr(status)}" data-test-toggle="${escapeAttr(test.id)}" data-tip="${escapeAttr(phrase)}" aria-label="${escapeAttr(phrase)}. ${expanded ? 'Hide' : 'Show'} details" aria-expanded="${expanded}">${statusIcon(status)}</button>
        <span class="meta meta-layer" data-tip-overflow>${escapeHtml(layer)}</span>
        <button type="button" class="name-cell" data-test-toggle="${escapeAttr(test.id)}" data-tip-overflow data-tip-text="${escapeAttr(nameTip)}" aria-expanded="${expanded}"><strong>${escapeHtml(name)}</strong><small>${escapeHtml(path)}</small></button>
        <span class="meta meta-module" data-tip-overflow>${escapeHtml(module)}</span>
        <span class="meta meta-extra" data-tip-overflow>${escapeHtml(extra)}</span>
      </div>
      ${expanded ? testDetails(test) : ''}
    </article>`;
}
function testDetails(test) {
  return `
    <div class="test-details">
      <div class="detail-grid">
        <div><span>Provider</span><strong>${escapeHtml(test.providerName || test.providerId)}</strong></div>
        <div><span>Kind</span><strong>${escapeHtml(test.providerKind || 'custom')}</strong></div>
        <div><span>Module</span><strong>${escapeHtml(test.module || 'general')}</strong></div>
        <div><span>Last duration</span><strong>${formatMs(test.lastDurationMillis)}</strong></div>
        <div><span>Selector</span><code>${escapeHtml(test.selector || '--')}</code></div>
        <div><span>File</span><code>${escapeHtml(test.file || '--')}${test.line ? ':' + test.line : ''}</code></div>
      </div>
      ${test.lastFailure ? `<pre class="failure">${escapeHtml(test.lastFailure)}</pre>` : ''}
      <div class="detail-actions">
        <button class="button primary" data-run-test="${escapeAttr(test.id)}">Run This Test</button>
        <button class="button" data-copy-test="${escapeAttr(test.id)}">Copy Test Metadata</button>
        ${test.lastRunId ? `<button class="button" data-run-id="${escapeAttr(test.lastRunId)}">View Last Output</button>` : ''}
      </div>
    </div>`;
}

async function renderSettings() {
  const ui = startupState?.ui || {};
  if ($('widgetSizeSelect')) $('widgetSizeSelect').value = ui.widgetSize || 'medium';
  $('widgetModeSelect').value = ui.widgetMode || 'when_active';
  $('topmostModeSelect').value = ui.topmostMode || (ui.alwaysOnTop === false ? 'off' : 'always');
  if ($('logRetentionSelect')) $('logRetentionSelect').value = String(ui.logRetentionDays ?? 7);
  if ($('minimiseToTrayToggle')) $('minimiseToTrayToggle').checked = ui.minimiseToTray !== false;
  if ($('colourOutputToggle')) $('colourOutputToggle').checked = ui.colourFormattedOutput !== false;
  $('settingsProjectName').textContent = startupState?.projectName || 'No active project';
  renderProjectPaths();
  $('manualTargetSelect').innerHTML = '<option value="">Loading...</option>';
  $('mcpTargets').innerHTML = '<div class="empty">Detecting local agent workspaces...</div>';
  try {
    mcpTargets = await call('MCPWorkspaces');
  } catch (error) {
    $('mcpTargets').innerHTML = `<div class="empty">${escapeHtml(error.message || String(error))}</div>`;
    return;
  }
  if (!mcpSelectedTarget && mcpTargets.length) mcpSelectedTarget = String(mcpTargets[0].id || '');
  renderMCPTargets();
  renderManualMCP();
}

function setSettingsPane(next) {
  settingsPane = next === 'agents' ? 'agents' : 'general';
  const generalActive = settingsPane === 'general';
  $('generalSettingsPane').classList.toggle('active', generalActive);
  $('agentSettingsPane').classList.toggle('active', !generalActive);
  $('generalSettingsTabBtn').classList.toggle('active', generalActive);
  $('agentSettingsTabBtn').classList.toggle('active', !generalActive);
  $('generalSettingsTabBtn').setAttribute('aria-selected', String(generalActive));
  $('agentSettingsTabBtn').setAttribute('aria-selected', String(!generalActive));
}

// What each state of an agent's TestDesk entry looks like. The glyph differs by
// shape as well as colour, so the state does not rely on colour alone.
const MCP_HEALTH = {
  active: { label: 'Active', icon: 'i-pass' },
  misconfigured: { label: 'Misconfigured', icon: 'i-warn' },
  broken: { label: 'Broken', icon: 'i-fail' },
  detected: { label: 'Detected', icon: 'i-queued' },
  available: { label: 'Available', icon: 'i-notrun' }
};

function mcpHealth(target) {
  if (MCP_HEALTH[target.health]) return target.health;
  return target.installed ? 'active' : (target.detected ? 'detected' : 'available');
}

function mcpCountsText(targets) {
  const health = targets.map(mcpHealth);
  const active = health.filter(state => state === 'active').length;
  const attention = health.filter(state => state === 'misconfigured' || state === 'broken').length;
  const detected = targets.filter(target => target.detected).length;
  const parts = [`${active} active configuration${active === 1 ? '' : 's'}`];
  if (attention) parts.push(`${attention} ${attention === 1 ? 'needs' : 'need'} attention`);
  parts.push(`${detected} detected CLI/workspace${detected === 1 ? '' : 's'}`);
  return parts.join(' · ');
}

function mcpActionLabel(state) {
  if (state === 'active') return 'Reinstall / Update';
  if (state === 'misconfigured' || state === 'broken') return 'Repair';
  return 'One-Click Install';
}

function renderMCPTargets() {
  const workspaceTargets = mcpTargets.filter(target => !target.manualOnly && target.id !== 'universal' && target.id !== 'cli');
  if ($('mcpCounts')) $('mcpCounts').textContent = mcpCountsText(workspaceTargets);
  if ($('mcpActiveProject')) {
    $('mcpActiveProject').textContent = `Active project: ${startupState?.projectName || 'none'} • Runtime usage remains controlled by each agent client.`;
  }
  $('mcpInstallStatus').textContent = mcpInstallStatus;
  $('mcpTargets').innerHTML = workspaceTargets.length ? workspaceTargets.map(target => {
    const state = mcpHealth(target);
    const info = MCP_HEALTH[state];
    const detail = target.healthDetail || '';
    const showDetail = detail && state !== 'detected' && state !== 'available';
    return `
    <article class="mcp-target health-${state}" role="listitem">
      <div class="mcp-main">
        <div>
          <strong>${escapeHtml(target.name)}</strong>
          <small>${escapeHtml(target.description)}</small>
        </div>
        <span class="pill health health-${state}" data-tip="${escapeAttr(detail || info.label)}"><svg class="health-glyph" viewBox="0 0 24 24" aria-hidden="true" focusable="false"><use href="#${info.icon}"/></svg>${info.label}</span>
      </div>
      <div class="mcp-meta"><span>${escapeHtml(target.scope)}</span><code data-tip-overflow>${escapeHtml(target.configPath)}</code></div>
      ${showDetail ? `<p class="mcp-health-note health-${state}">${escapeHtml(detail)}</p>` : ''}
      ${(target.notes || []).length ? `<div class="hint">${escapeHtml(target.notes.join('  /  '))}</div>` : ''}
      <div class="detail-actions">
        <button class="button ${state === 'active' ? '' : 'primary'}" data-install-mcp="${escapeAttr(target.id)}">${mcpActionLabel(state)}</button>
        <button class="button" data-manual-mcp="${escapeAttr(target.id)}">Manual Config</button>
      </div>
    </article>`;
  }).join('') : '<div class="empty">No MCP targets are available yet.</div>';
  fitMCPTargetList();
  $('manualTargetSelect').innerHTML = mcpTargets.map(target => `<option value="${escapeAttr(target.id)}" ${target.id === mcpSelectedTarget ? 'selected' : ''}>${escapeHtml(target.name)}</option>`).join('');
  $('mcpTargets').querySelectorAll('[data-install-mcp]').forEach(button => button.addEventListener('click', async () => {
    const original = button.textContent;
    button.textContent = 'Installing...';
    button.disabled = true;
    try {
      const updated = await call('InstallMCP', button.dataset.installMcp);
      mcpTargets = mcpTargets.map(target => target.id === updated.id ? updated : target);
      mcpSelectedTarget = updated.id;
      mcpInstallStatus = updated.backupPath ? `Installed ${updated.name}. Backup created: ${updated.backupPath}` : `Installed ${updated.name}. No prior config needed a backup.`;
      renderMCPTargets();
      renderManualMCP();
    } catch (error) {
      const msg = error.message || String(error) || 'Failed to install MCP configuration.';
      mcpInstallStatus = `Install failed for ${button.dataset.installMcp}: ${msg}`;
      if ($('mcpInstallStatus')) $('mcpInstallStatus').textContent = mcpInstallStatus;
      showToast(msg);
      button.textContent = 'Failed';
      setTimeout(() => { button.textContent = original; button.disabled = false; }, 1800);
    }
  }));
  $('mcpTargets').querySelectorAll('[data-manual-mcp]').forEach(button => button.addEventListener('click', () => {
    mcpSelectedTarget = button.dataset.manualMcp;
    renderManualMCP();
  }));
}

// The list of installs shows two entries and a quarter of the third, so a cut-off
// edge tells the reader there is more to scroll to. Entry heights vary with the
// width, so the cap is measured from the entries rather than fixed.
const MCP_LIST_VISIBLE_ENTRIES = 2;
const MCP_LIST_PEEK = 0.25;
let mcpListObserver = null;
let mcpListWidth = 0;

function fitMCPTargetList() {
  const list = $('mcpTargets');
  if (!list) return;
  if (!mcpListObserver && window.ResizeObserver) {
    mcpListObserver = new ResizeObserver(entries => {
      const width = Math.round(entries[0].contentRect.width);
      if (width !== mcpListWidth) fitMCPTargetList();
    });
    mcpListObserver.observe(list);
  }
  list.style.removeProperty('--mcp-list-cap');
  const items = list.querySelectorAll('.mcp-target');
  mcpListWidth = Math.round(list.clientWidth);
  if (items.length <= MCP_LIST_VISIBLE_ENTRIES) return;
  const next = items[MCP_LIST_VISIBLE_ENTRIES];
  const cap = Math.round(next.offsetTop + next.offsetHeight * MCP_LIST_PEEK);
  if (cap > 0) list.style.setProperty('--mcp-list-cap', `${cap}px`);
}
function renderManualMCP() {
  const target = mcpTargets.find(item => item.id === mcpSelectedTarget) || mcpTargets[0];
  if (!target) {
    $('mcpManualConfig').textContent = 'No MCP target selected.';
    return;
  }
  mcpSelectedTarget = target.id;
  $('manualTargetSelect').value = target.id;
  $('mcpManualConfig').textContent = target.manual || '';
}

function selectedMCPCommand() {
  const target = mcpTargets.find(item => item.id === mcpSelectedTarget) || mcpTargets[0];
  return target?.commandPreview?.length ? target.commandPreview.map(part => /\s/.test(part) ? `"${part}"` : part).join(' ') : '';
}

function filter() {
  const statuses = $('statusFilter').value ? [$('statusFilter').value] : [];
  return {
    providerIds: $('providerFilter').value ? [$('providerFilter').value] : [],
    layers: $('layerFilter').value ? [$('layerFilter').value] : [],
    modules: $('moduleFilter').value ? [$('moduleFilter').value] : [],
    statuses,
    tags: splitCSV($('tagInput').value),
    query: $('queryInput').value || '',
    limit: 10000
  };
}

function splitCSV(value) {
  return String(value || '').split(',').map(part => part.trim()).filter(Boolean);
}

function logEntryTone(text, providerKind = '') {
  const value = String(text || '').trim();
  if (!value) return '';
  const kind = String(providerKind || '').toLowerCase();
  const hasFailureCount = /\b([1-9]\d*)\s+failed\b/i.test(value);
  const hasFailure = /^(?:---\s*)?(?:\[?FAIL(?:ED)?\]?|FAIL(?:ED)?\b|✗|×|✕|✖|not ok\b|Error:|ERROR\b|Failed\b|Failed!)/.test(value);
  if (hasFailure || hasFailureCount) return 'fail';
  if (/^(?:---\s*)?(?:\[?PASS(?:ED)?\]?|PASS(?:ED)?\b|✓|✔|√|ok\b|Passed\b|Passed!)/.test(value)) return 'pass';
  if (/^(?:---\s*)?(?:\[?SKIP(?:PED)?\]?|SKIP(?:PED)?\b|Skipped\b|↷)/.test(value)) return 'skip';
  if (kind === 'go-test' && /^ok\s/.test(value)) return 'pass';
  return '';
}

function logEntries(raw) {
  if (!raw || typeof raw !== 'string') return [{ text: 'No captured output yet.', tone: '' }];
  const entries = [];
  for (const line of raw.split('\n')) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    if (trimmed.startsWith('{') && trimmed.endsWith('}')) {
      try {
        const obj = JSON.parse(trimmed);
        if (obj.Output !== undefined) {
          const out = String(obj.Output).replace(/\r?\n$/, '');
          if (out.trim()) entries.push({ text: out, tone: logEntryTone(out, 'go-test') });
          continue;
        }
        if (obj.Action && obj.Test) {
          if (obj.Action === 'pass' || obj.Action === 'fail' || obj.Action === 'skip') {
            const label = obj.Action.toUpperCase();
            entries.push({ text: `[${label}] ${obj.Test}`, tone: obj.Action === 'pass' ? 'pass' : obj.Action === 'fail' ? 'fail' : 'skip' });
            continue;
          }
        }
      } catch (_) {
        // Non-JSON output is rendered verbatim; raw diagnostics are retained.
      }
    }
    entries.push({ text: line, tone: logEntryTone(line, snapshot?.running?.items?.[snapshot?.running?.currentIndex]?.providerKind) });
  }
  return entries.length ? entries : [{ text: 'No captured output yet.', tone: '' }];
}

function formatLog(raw) {
  return logEntries(raw).map(entry => entry.text).join('\n') || 'No captured output yet.';
}

async function refresh(includeTests = false) {
  if (refreshInFlight || frontendLoadingOperations.has('switch-project')) return;
  refreshInFlight = true;
  const generation = projectSwitchGeneration;
  const shouldFetchTests = includeTests && catalogueTests.length === 0;
  if (shouldFetchTests && mode === 'manager') showCatalogueLoader('Fetching tests…');
  try {
    if (!startupState?.configured) {
      renderPlayer();
      return;
    }
    if (mode === 'manager' && includeTests) void refreshStartup(generation, startupState);
    void refreshActiveProjects(generation);
    // Every poll is the lean Overview. Only the manager shows the test list, so only
    // the manager fetches it, and only when the count shows the held list is stale.
    // The widget, setup and settings views never ask for it: a large catalogue sent
    // across the bridge every poll and never kept grows the WebView by gigabytes.
    const nextSnapshot = await call('Overview');
    if (generation !== projectSwitchGeneration) return;
    if (includeTests || mode === 'manager') {
      await syncCatalogue(nextSnapshot, generation);
      if (generation !== projectSwitchGeneration) return;
    }
    nextSnapshot.tests = catalogueTests;
    acceptSnapshot(nextSnapshot);
    renderCompactProjects();
    renderPlayer();
    if (mode === 'manager') renderManager();
  } catch (error) {
    console.error(error);
    if (generation === projectSwitchGeneration) {
      statusRefreshFailed = true;
      renderPlayer();
    }
  } finally {
    refreshInFlight = false;
    if (shouldFetchTests && mode === 'manager') hideCatalogueLoader();
  }
}

function setCatalogue(source) {
  catalogueTests = Array.isArray(source?.tests) ? source.tests : [];
  catalogueRevision = Number(source?.catalogRevision) || 0;
}

// Brings the held test list up to date with the backend. A changed count means
// tests were added or removed, so the list is fetched again. Otherwise only the
// recorded results are fetched, and only when their revision moved.
async function syncCatalogue(overview, generation) {
  const revision = Number(overview?.catalogRevision) || 0;
  if (Number(overview?.testCount) !== catalogueTests.length) {
    const full = await call('Snapshot', { limit: 0 });
    if (generation !== projectSwitchGeneration) return;
    setCatalogue(full);
    lastTestsRenderKey = '';
    return;
  }
  if (revision === catalogueRevision) return;
  const response = await call('TestStatuses');
  if (generation !== projectSwitchGeneration) return;
  applyStatuses(response?.statuses || []);
  catalogueRevision = Number(response?.revision) || revision;
}

function applyStatuses(statuses) {
  const byId = new Map(statuses.map(status => [status.id, status]));
  for (const test of catalogueTests) {
    const status = byId.get(test.id);
    if (status) {
      test.lastStatus = status.lastStatus;
      test.lastDurationMillis = status.lastDurationMillis;
      test.lastRunId = status.lastRunId;
      test.lastFailure = status.lastFailure;
    } else if (test.lastStatus && test.lastStatus !== 'unknown') {
      test.lastStatus = 'unknown';
      test.lastDurationMillis = 0;
      test.lastRunId = '';
      test.lastFailure = '';
    }
  }
}

async function refreshStartup(generation, previousState) {
  if (startupRefreshInFlight) return;
  startupRefreshInFlight = true;
  try {
    const nextStartup = await call('Startup');
    if (generation !== projectSwitchGeneration || startupState !== previousState || !nextStartup) return;
    startupState = nextStartup;
    renderCompactProjects();
    renderPlayer();
    if (mode === 'manager') renderManager();
  } catch (error) {
    console.error(error);
  } finally {
    startupRefreshInFlight = false;
  }
}

async function refreshActiveProjects(generation) {
  if (activeProjectsInFlight) return;
  activeProjectsInFlight = true;
  try {
    const projects = await call('ActiveProjects');
    if (generation !== projectSwitchGeneration) return;
    if (!Array.isArray(projects)) throw new Error('Invalid active-project response');
    activeProjects = projects;
    lastActiveProjectsUpdate = Date.now();
    activeProjectsRefreshFailed = false;
    renderCompactProjects();
  } catch (error) {
    console.error(error);
    if (generation === projectSwitchGeneration) {
      activeProjectsRefreshFailed = true;
      renderCompactProjects();
    }
  } finally {
    activeProjectsInFlight = false;
  }
}

function renderCompactProjects() {
  const select = $('compactProjectSelect');
  const unavailable = Boolean(startupState?.configured) && (activeProjectsRefreshFailed || Date.now() - lastActiveProjectsUpdate > 6000);
  $('widgetProjectsStatus').classList.toggle('hidden', !unavailable);
  const runningProjects = activeProjects.filter(project => project.active);
  const multiple = runningProjects.length > 1;
  select.classList.toggle('hidden', !multiple);
  $('providerLabel').classList.toggle('hidden', multiple);
  if (!multiple) return;
  const current = startupState?.projectRoot || '';
  const key = JSON.stringify([current, runningProjects, unavailable]);
  if (select.dataset.projectsKey !== key) {
    select.dataset.projectsKey = key;
    select.innerHTML = runningProjects.map(project =>
      `<option value="${escapeAttr(project.root)}" ${same(project.root, current) ? 'selected' : ''}>${escapeHtml(project.name || project.root)}${unavailable ? ' • unknown' : (project.active ? ' • active' : ' • idle')}</option>`
    ).join('');
  }
}

function debounce(fn, ms) {
  let timeout;
  return (...args) => { clearTimeout(timeout); timeout = setTimeout(() => fn(...args), ms); };
}

function renderLogAttribution() {
  const meta = $('liveOutputMeta');
  const returnBtn = $('returnLiveOutputBtn');
  if (!meta || !returnBtn) return;
  updateLiveOutputPresentation();
  const run = runForOutput();
  const liveId = snapshot?.running?.id || '';
  const latestId = snapshot?.recentRuns?.[0]?.id || '';
  if (!run) {
    meta.textContent = 'No run output';
    if ($('liveOutputTitle')) $('liveOutputTitle').textContent = 'Run output';
    returnBtn.classList.add('hidden');
    return;
  }
  const viewingLive = Boolean(liveId && run.id === liveId);
  if ($('liveOutputTitle')) $('liveOutputTitle').textContent = viewingLive ? 'Live output' : 'Run output';
  if (viewingLive) {
    meta.textContent = `Live · ${run.id}`;
    returnBtn.classList.add('hidden');
    return;
  }
  const statusText = run.status ? ` (${formatStatus(run.status)})` : '';
  const label = !liveId && run.id === latestId ? 'Latest' : 'Saved';
  meta.textContent = `${label} · ${run.id}${statusText}`;
  returnBtn.textContent = liveId ? 'View Active Run' : 'View Latest Run';
  returnBtn.classList.toggle('hidden', !liveId && run.id === latestId);
}

let lastRenderedLogKey = '';
let logFollowTail = true;
let liveOutputRunId = '';
let lastRenderedRaw = '';
let lastRenderedRun = '';
let lastRenderedColour = true;

function runForOutput() {
  const live = snapshot?.running || null;
  if (live?.id && live.id !== liveOutputRunId) {
    liveOutputRunId = live.id;
    if (selectedRunId && selectedRunId !== live.id) selectedRunId = live.id;
  }
  const recent = Array.isArray(snapshot?.recentRuns) ? snapshot.recentRuns : [];
  if (selectedRunId) {
    const selected = [live, ...recent].find(run => run?.id === selectedRunId);
    if (selected) return selected;
  }
  return live || recent[0] || null;
}

function liveOutputPinned() {
  const run = runForOutput();
  if (!run || !snapshot?.running || run.id !== snapshot.running.id) return false;
  return !['passed', 'failed', 'skipped', 'cancelled', 'timed_out', 'unknown'].includes(run.status);
}

function clampLiveOutputHeight(value) {
  const preferred = Number(value) || 220;
  const panel = document.querySelector('.tests.panel');
  const available = Math.max(140, (panel?.clientHeight || 600) - 180);
  return Math.max(140, Math.min(720, available, preferred));
}

function applyLiveOutputLayout() {
  const panel = $('liveOutputPanel');
  if (!panel) return;
  const ui = startupState?.ui || {};
  const height = clampLiveOutputHeight(ui.liveOutputHeight);
  const collapsed = Boolean(ui.liveOutputCollapsed);
  document.documentElement.style.setProperty('--live-output-height', `${height}px`);
  panel.classList.toggle('collapsed', collapsed);
  $('liveOutputToggle')?.setAttribute('aria-expanded', String(!collapsed));
  if ($('liveOutputToggleIcon')) $('liveOutputToggleIcon').textContent = collapsed ? '▶' : '▼';
  if ($('liveOutputResizer')) $('liveOutputResizer').setAttribute('aria-valuenow', String(height));
}

function updateLiveOutputPresentation() {
  const panel = $('liveOutputPanel');
  if (!panel) return;
  panel.classList.toggle('hidden', !runForOutput());
  applyLiveOutputLayout();
}

function appendLogEntries(entries) {
  const output = $('logOutput');
  if (!output || !entries.length) return;
  const fragment = document.createDocumentFragment();
  for (const entry of entries) {
    const line = document.createElement('span');
    line.className = entry.tone ? `log-line ${entry.tone}` : 'log-line';
    line.textContent = entry.text;
    fragment.appendChild(line);
  }
  output.appendChild(fragment);
}

function renderLog(force = false) {
  const output = $('logOutput');
  if (!output) return;
  const raw = lastDiagnostics?.log || '';
  const runId = activeRunId();
  const colour = startupState?.ui?.colourFormattedOutput !== false;
  const key = `${runId}|${raw.length}|${raw.slice(-96)}|${colour}|${liveOutputPinned()}`;
  if (!force && key === lastRenderedLogKey) return;
  const runChanged = runId !== lastRenderedRun;
  if (runChanged) logFollowTail = true;
  const previousTop = output.scrollTop;
  lastRenderedLogKey = key;

  // Append-only updates avoid rebuilding thousands of DOM nodes for the common
  // case where a live log grows by complete lines.
  const appendOnly = runId === lastRenderedRun
    && colour === lastRenderedColour
    && lastRenderedRaw.endsWith('\n')
    && raw.startsWith(lastRenderedRaw);
  if (appendOnly) {
    const suffix = raw.slice(lastRenderedRaw.length);
    appendLogEntries(colour ? logEntries(suffix) : [{ text: formatLog(suffix), tone: '' }]);
  } else {
    const entries = colour ? logEntries(raw) : [{ text: formatLog(raw), tone: '' }];
    const fragment = document.createDocumentFragment();
    for (const entry of entries) {
      const line = document.createElement('span');
      line.className = entry.tone ? `log-line ${entry.tone}` : 'log-line';
      line.textContent = entry.text;
      fragment.appendChild(line);
    }
    output.replaceChildren(fragment);
  }
  lastRenderedRaw = raw;
  lastRenderedRun = runId;
  lastRenderedColour = colour;
  output.scrollTop = logFollowTail ? output.scrollHeight : output.scrollTop;
}

async function refreshLog(force = false) {
  if (logRefreshInFlight) return;
  if (mode !== 'manager' && !force) return;
  renderLogAttribution();
  updateLiveOutputPresentation();
  const runId = activeRunId();
  if (!runId) {
    lastDiagnostics = null;
    lastRenderedLogKey = '';
    $('logOutput').textContent = 'No output yet.';
    return;
  }
  logRefreshInFlight = true;
  try {
    lastDiagnostics = await call('Diagnostics', runId, 48000);
    renderLog(force);
  } catch (error) {
    lastRenderedLogKey = `error|${error.message || error}`;
    $('logOutput').textContent = error.message || String(error);
  } finally {
    logRefreshInFlight = false;
  }
}

async function copyDiagnostics() {
  const runId = activeRunId();
  const diag = await call('Diagnostics', runId, 64000);
  const text = JSON.stringify(diag, null, 2);
  await copyText(text);
  flashButton('copyDiagBtn', 'Copied');
  showToast('Diagnostics copied to the clipboard.');
}

async function copyOutput() {
  if (!lastDiagnostics) await refreshLog(true);
  await copyText(lastDiagnostics?.log || $('logOutput').textContent || '');
  flashButton('copyLiveOutputBtn', 'Copied');
  showToast('Output copied to the clipboard.');
}

async function copyText(text) {
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text);
    return;
  }
  const area = document.createElement('textarea');
  area.value = text;
  document.body.appendChild(area);
  area.select();
  document.execCommand('copy');
  area.remove();
}

function flashButton(id, label) {
  const button = $(id);
  const original = button.textContent;
  button.textContent = label;
  setTimeout(() => { button.textContent = original; }, 1100);
}

async function previewProject() {
  const root = $('projectPathInput').value.trim();
  if (!root) return;
  const btn = $('previewProjectBtn');
  const original = btn ? btn.textContent : '';
  if (btn) {
    btn.disabled = true;
    btn.textContent = 'Scanning...';
  }
  $('setupHint').textContent = 'Scanning repository for test frameworks…';
  $('detectedProviders').innerHTML = '<div class="chip"><strong>Scanning…</strong><small>Checking frameworks</small></div>';
  try {
    const cfg = await call('PreviewProject', root);
    startupState = { ...(startupState || {}), suggestedProjectRoot: root, detectedPreview: cfg, ui: cfg.ui || startupState?.ui };
    renderSetup();
    $('setupHint').textContent = (cfg.providers || []).length
      ? `Found ${cfg.providers.length} test framework${cfg.providers.length === 1 ? '' : 's'}. Ready to add project.`
      : 'No common test frameworks detected automatically. You can still add the project and configure custom providers.';
  } catch (error) {
    $('setupHint').textContent = error.message || String(error);
    $('detectedProviders').innerHTML = '';
  } finally {
    if (btn) {
      btn.disabled = false;
      btn.textContent = original || 'Preview Detection';
    }
  }
}

async function chooseProject() {
  const button = $('chooseProjectBtn');
  const original = button?.textContent || 'Choose…';
  if (button) {
    button.disabled = true;
    button.textContent = 'Opening…';
  }
  try {
    const chosen = await call('ChooseProject');
    if (!chosen) return;
    $('projectPathInput').value = chosen;
    await previewProject();
  } catch (error) {
    showToast(error.message || String(error));
  } finally {
    if (button) {
      button.disabled = false;
      button.textContent = original;
    }
  }
}

async function setupProject() {
	if (setupBusy) return;
	setupBusy = true;
	const returnMode = mode;
	frontendLoadingOperations.add('setup-project');
	$('setupProjectBtn').textContent = 'Setting Up...';
	try {
    const projectRoot = $('projectPathInput').value.trim();
    const response = await call('SetupProject', {
      projectRoot,
      force: false,
      autoDiscover: $('setupAutoDiscover').checked,
      widgetMode: startupState?.ui?.widgetMode || 'when_active',
      topmostMode: startupState?.ui?.topmostMode || 'always'
    });
    const nextStartup = await call('Startup');
    const activated = same(nextStartup.projectRoot || '', response.projectRoot || projectRoot);
    if (activated) {
      startupState = nextStartup;
      acceptSnapshot(response.snapshot);
      setCatalogue(response.snapshot);
    }
    if (response.discoverWarning) {
      $('setupHint').textContent = `Setup complete with warning: ${response.discoverWarning}`;
      showToast('Project added. Discovery reported problems; open Details above the test list.');
    } else if (!activated) {
      showToast('Project added. The active project was not changed.');
    }
    if (activated && mode === 'loading') {
      leaveLoading('manager');
      await call('SetWindowMode', 'manager');
      setAddProjectSheet(false);
      renderManager();
    } else if (mode === 'loading') {
      leaveLoading(returnMode);
      if (returnMode === 'setup') renderSetup();
    }
  } catch (error) {
		leaveLoading(returnMode);
		$('setupHint').textContent = error.message || String(error);
  } finally {
	frontendLoadingOperations.delete('setup-project');
    setupBusy = false;
    $('setupProjectBtn').textContent = 'Add Project';
  }
}

async function switchProject(root) {
	if (!root || same(root, startupState?.projectRoot)) return;
	const generation = ++projectSwitchGeneration;
	const returnMode = mode;
	let nextMode = returnMode;
	frontendLoadingOperations.add('switch-project');
	presentLoading({
		active: true,
		operation: 'switch-project',
		title: 'Loading project workspace',
		detail: 'Reading providers, recent run history and catalog status…'
	});
	applyMode('loading');
	let switched = false;
	try {
		const response = await call('SwitchProject', root, false);
		if (generation !== projectSwitchGeneration) return;
		if (response.projectRoot && !same(response.projectRoot, root)) return;
		startupState = response.startup;
		acceptSnapshot(response.snapshot);
		setCatalogue(null);
		collapsedProviders.clear();
		filterOptionsKey = '';
		selected.clear();
		expandedTests.clear();
		selectedRunId = '';
		lastTestsRenderKey = '';
		switched = true;
		// Settings is a page to leave, not a place to stay after a switch.
		nextMode = returnMode === 'settings' ? 'manager' : returnMode;
		if (nextMode !== returnMode) await call('SetWindowMode', nextMode);
		leaveLoading(nextMode);
		if (nextMode === 'setup') renderSetup();
		if (nextMode === 'manager') renderManager();
		renderPlayer();
		renderCompactProjects();
	} catch (error) {
		leaveLoading(returnMode);
		throw error;
	} finally {
		frontendLoadingOperations.delete('switch-project');
		if (switched && nextMode === 'manager') {
			// The shell and saved counts are ready immediately; hydrate the test
			// inventory without blocking the project switch.
			void refresh(true);
		}
	}
}

async function refreshProject(root, button) {
	const returnMode = mode;
	frontendLoadingOperations.add('refresh-project');
	const original = button.textContent;
  button.disabled = true;
  button.textContent = 'Refreshing...';
	presentLoading({
		active: true,
		operation: 'refresh-project',
		title: 'Refreshing project workspace',
		detail: 'Scanning workspace files and test definitions…'
	});
	applyMode('loading');
	try {
		const response = await call('RefreshProject', root, returnMode === 'manager');
		if (response.warning) announceDiscoveryProblems(response.snapshot);
		if (response.projectRoot && startupState?.projectRoot && same(response.projectRoot, startupState.projectRoot)) {
			startupState = response.startup;
			acceptSnapshot(response.snapshot);
			setCatalogue(response.snapshot);
			collapsedProviders.clear();
			filterOptionsKey = '';
			lastTestsRenderKey = '';
			leaveLoading(returnMode);
			renderSetup(startupState.detectedPreview?.providers || startupState.providers || []);
			if (returnMode === 'manager') renderManager();
		} else {
			await refreshProjects();
			leaveLoading(returnMode);
			if (returnMode === 'setup') renderSetup();
		}
	} finally {
		frontendLoadingOperations.delete('refresh-project');
		if (mode === 'loading') leaveLoading(returnMode);
    button.disabled = false;
    button.textContent = original;
  }
}
async function regenerateProjectConfig(root, state, button) {
	const corrupt = state === 'corrupt';
	const message = corrupt
		? 'Replace the corrupt testdesk.json with a freshly detected configuration? The existing file will be preserved as a timestamped backup.'
		: 'Generate testdesk.json for this project using the test providers detected in its folder? Existing test history is preserved.';
	if (!await confirmAction('Regenerate configuration?', message, 'Regenerate')) return;
	const original = button?.textContent || 'Regenerate Configuration';
	if (button) {
		button.disabled = true;
		button.textContent = 'Regenerating…';
	}
	try {
		const response = await call('RegenerateProjectConfig', root, corrupt);
		startupState = response.startup;
		const detail = (response.warnings || []).join(' ');
		showToast(detail || 'Project configuration regenerated.');
		await refreshProjects();
		if (startupState?.projectRoot && same(startupState.projectRoot, root) && startupState.configured) {
			await refresh(true);
		}
	} catch (error) {
		showToast(error.message || String(error));
		await refreshProjects();
	} finally {
		if (button) {
			button.disabled = false;
			button.textContent = original;
		}
	}
}

async function renameProject(root, currentName) {
  const name = await requestProjectName(currentName);
  if (name === null || !name.trim()) return;
  const trimmed = name.trim();

  // Optimistic UI update: instantly reflect name across setup, manager, player & dropdown
  if (startupState) {
    if (same(startupState.projectRoot, root)) {
      startupState.projectName = trimmed;
    }
    if (Array.isArray(startupState.projects)) {
      for (const project of startupState.projects) {
        if (same(project.root, root)) {
          project.name = trimmed;
        }
      }
    }
    renderSetup();
    renderProjectSelect(startupState.projects || []);
    renderManager();
    renderPlayer();
  }

  try {
    const updated = await call('RenameProject', root, trimmed);
    if (updated) {
      startupState = updated;
      renderSetup();
      renderProjectSelect(startupState.projects || []);
      renderManager();
      renderPlayer();
    }
    showToast('Project name saved.');
  } catch (error) {
    showToast(error.message || String(error));
  }
}
async function forgetProject(root) {
  const project = (startupState?.projects || []).find(item => same(item.root, root));
  if (!await confirmAction('Forget project?', `Remove ${project?.name || root} from TestDesk’s known projects? This does not delete repository files or testdesk.json.`, 'Forget Project')) return;

  // Optimistic UI update: remove from local state immediately (0ms visual latency)
  if (startupState?.projects) {
    startupState.projects = startupState.projects.filter(item => !same(item.root, root));
    renderSetup();
    if (mode === 'manager') renderProjectSelect(startupState.projects);
  }

  try {
    startupState = await call('ForgetProject', root);
    selected.clear();
    expandedTests.clear();
    selectedRunId = '';
    lastTestsRenderKey = '';
    renderSetup();
    if (mode === 'manager') renderProjectSelect(startupState.projects || []);
    showToast('Project removed from TestDesk. Repository files were unchanged.');
  } catch (error) {
    showToast(error.message || String(error));
    await refreshProjects();
  }
}

async function refreshProjects() {
  startupState = await call('Startup');
  renderSetup();
  if (mode === 'manager') renderProjectSelect(startupState.projects || []);
}

async function saveUI() {
  const retentionDays = Number.parseInt($('logRetentionSelect')?.value || '7', 10);
  const widgetSize = $('widgetSizeSelect')?.value || 'medium';
  const minimiseToTray = $('minimiseToTrayToggle')?.checked !== false;
  const colourFormattedOutput = $('colourOutputToggle')?.checked !== false;
  const ui = await call('SavePreferences', $('widgetModeSelect').value, $('topmostModeSelect').value, retentionDays, widgetSize, minimiseToTray, colourFormattedOutput);
  startupState = { ...(startupState || {}), ui };
  await call('ApplyWidgetVisibility', runIsActive()).catch(() => {});
  applyMode(mode);
  renderLog(true);
  $('widgetSettingsStatus').textContent = 'Preferences saved.';
  showToast('Preferences saved.');
}

async function resetWidgetPosition() {
  await call('ResetWidgetPosition');
  $('widgetSettingsStatus').textContent = 'Compact controller reset to the bottom-left of the current display.';
  showToast('Compact controller position reset.');
}

let lastSheetTrigger = null;

function setAddProjectSheet(open) {
  const next = Boolean(open);
  if (next && !addProjectSheetOpen) {
    lastSheetTrigger = document.activeElement instanceof HTMLElement ? document.activeElement : $('openAddProjectBtn');
  }
  addProjectSheetOpen = next;
  $('addProjectSheet').classList.toggle('hidden', !addProjectSheetOpen);
  $('addProjectBackdrop').classList.toggle('hidden', !addProjectSheetOpen);
  document.body.classList.toggle('sheet-open', addProjectSheetOpen);
  document.querySelectorAll('#setup > .app-header, #setup > .page-scroll').forEach(el => {
    el.inert = addProjectSheetOpen;
  });
  if (addProjectSheetOpen) {
    requestAnimationFrame(() => $('projectPathInput').focus());
  } else {
    const target = lastSheetTrigger && lastSheetTrigger.isConnected ? lastSheetTrigger : $('openAddProjectBtn');
    target?.focus();
    lastSheetTrigger = null;
  }
}

async function runRequest(request) {
  if (mode === 'manager') {
    runInitiatedFromManager = true;
  }
  const run = await call('RunTests', request);
  selectedRunId = run.id || '';
  selected.clear();
  await refresh(false);
  await refreshLog(true);
  if (startupState?.ui?.widgetMode !== 'off') setMode('compact');
}

async function rerunFailed(runID = '') {
  try {
    if (mode === 'manager') {
      runInitiatedFromManager = true;
    }
    const run = await call('RerunFailed', runID || '');
    selectedRunId = run.id || '';
    selected.clear();
    setRunPane('active');
    await refresh(false);
    await refreshLog(true);
    if (startupState?.ui?.widgetMode !== 'off') setMode('compact');
  } catch (error) {
    showToast(error.message || String(error));
  }
}

async function discover() {
	const returnMode = mode;
	frontendLoadingOperations.add('discover');
	$('discoverBtn').textContent = 'Refreshing...';
	presentLoading({
		active: true,
		operation: 'discover',
		title: 'Discovering test catalog',
		detail: 'Enumerating test cases across configured providers…'
	});
	applyMode('loading');
	try {
		const response = await call('Discover', true);
		if (response.projectRoot && startupState?.projectRoot && !same(response.projectRoot, startupState.projectRoot)) {
			await refreshProjects();
			return;
		}
		startupState = response.startup;
		acceptSnapshot(response.snapshot);
		setCatalogue(response.snapshot);
		visibleTestLimit = CATALOGUE_BATCH_SIZE;
		lastTestsRenderKey = '';
		leaveLoading(returnMode);
		renderManager();
		if (response.warning) announceDiscoveryProblems(response.snapshot);
	} finally {
		frontendLoadingOperations.delete('discover');
		if (mode === 'loading') leaveLoading(returnMode);
	$('discoverBtn').textContent = 'Refresh Discovery';
  }
}

function selectAllFiltered() {
  lastTests.forEach(test => selected.add(test.id));
  renderTests(lastTests);
}

function clearSelection() {
  selected.clear();
  selectionAnchorId = '';
  renderTests(lastTests);
}

function same(a, b) {
  return String(a || '').toLowerCase() === String(b || '').toLowerCase();
}

function escapeHtml(value) {
  return String(value ?? '').replace(/[&<>'"]/g, ch => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', "'": '&#39;', '"': '&quot;' }[ch]));
}

function escapeAttr(value) {
  return escapeHtml(value).replace(/`/g, '&#96;');
}

async function init() {
	frontendLoadingOperations.add('startup');
	try {
		const style = await call('SplashStyle');
		if (style) document.documentElement.dataset.splash = style;
	} catch (error) {
		console.error(error);
	}
	if (window.ResizeObserver && $('player')) {
		new ResizeObserver(() => fitCompactHeading()).observe($('player'));
	}
	if (window.runtime?.EventsOn) {
		window.runtime.EventsOn('testdesk:loading', presentLoading);
		window.runtime.EventsOn('testdesk:window-mode', (next) => {
			if (typeof next === 'string' && next) applyMode(next);
		});
	}
	try {
		const currentLoading = await call('LoadingState');
		if (currentLoading?.active) presentLoading(currentLoading);
		const response = await call('Initialise', true);
		startupState = response.startup;
		acceptSnapshot(response.snapshot);
	} catch (error) {
		startupState = await call('Startup');
		presentLoading({ active: false, operation: 'startup', title: 'TestDesk needs attention', detail: error.message || String(error) });
	} finally {
		frontendLoadingOperations.delete('startup');
	}
	$('projectPathInput').value = startupState.suggestedProjectRoot || startupState.projectRoot || '';
	initInspectorResizer();
	initLiveOutputResizer();
	$('logOutput')?.addEventListener('scroll', () => {
		const output = $('logOutput');
		if (output) logFollowTail = output.scrollTop + output.clientHeight >= output.scrollHeight - 12;
	});
	if (!startupState.configured) {
		await setMode('setup');
	} else {
		renderManager();
		renderPlayer();
		if (startupState.ui?.startMinimized) {
			await call('SetWindowMode', 'manager_hidden');
			applyMode('manager');
		} else {
			await setMode('manager');
		}
	}
}

function initLiveOutputResizer() {
  const resizer = $('liveOutputResizer');
  if (!resizer) return;
  let drag = null;

  const setHeight = (height, persist) => {
    const clamped = clampLiveOutputHeight(height);
    document.documentElement.style.setProperty('--live-output-height', `${clamped}px`);
    resizer.setAttribute('aria-valuenow', String(clamped));
    if (startupState) {
      startupState = { ...startupState, ui: { ...(startupState.ui || {}), liveOutputHeight: clamped } };
    }
    if (persist) {
      call('SetLiveOutputLayout', clamped, Boolean(startupState?.ui?.liveOutputCollapsed))
        .then(ui => { startupState = { ...(startupState || {}), ui }; })
        .catch(error => showToast(error.message || String(error)));
    }
  };

  resizer.addEventListener('pointerdown', event => {
    const current = Number.parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--live-output-height')) || 220;
    drag = { pointerId: event.pointerId, startY: event.clientY, startHeight: current };
    resizer.setPointerCapture(event.pointerId);
    resizer.classList.add('dragging');
    event.preventDefault();
  });
  resizer.addEventListener('pointermove', event => {
    if (!drag || drag.pointerId !== event.pointerId) return;
    setHeight(drag.startHeight + drag.startY - event.clientY, false);
  });
  const finishDrag = event => {
    if (!drag || (event.pointerId !== undefined && drag.pointerId !== event.pointerId)) return;
    drag = null;
    resizer.classList.remove('dragging');
    const current = Number.parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--live-output-height')) || 220;
    setHeight(current, true);
  };
  resizer.addEventListener('pointerup', finishDrag);
  resizer.addEventListener('pointercancel', finishDrag);
  resizer.addEventListener('keydown', event => {
    if (!['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End'].includes(event.key)) return;
    event.preventDefault();
    const current = Number.parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--live-output-height')) || 220;
    const step = event.shiftKey ? 48 : 16;
    let next = current;
    if (event.key === 'ArrowUp' || event.key === 'PageUp') next += event.key === 'PageUp' ? step * 2 : step;
    if (event.key === 'ArrowDown' || event.key === 'PageDown') next -= event.key === 'PageDown' ? step * 2 : step;
    if (event.key === 'Home') next = 140;
    if (event.key === 'End') next = 720;
    setHeight(next, true);
  });

  $('liveOutputToggle')?.addEventListener('click', () => {
    const collapsed = !startupState?.ui?.liveOutputCollapsed;
    startupState = { ...(startupState || {}), ui: { ...(startupState?.ui || {}), liveOutputCollapsed: collapsed } };
    applyLiveOutputLayout();
    const height = Number(startupState?.ui?.liveOutputHeight) || 220;
    call('SetLiveOutputLayout', height, collapsed)
      .then(ui => { startupState = { ...(startupState || {}), ui }; })
      .catch(error => showToast(error.message || String(error)));
  });
  $('copyLiveOutputBtn')?.addEventListener('click', copyOutput);
  window.addEventListener('resize', () => applyLiveOutputLayout());
}

const RUNS_MIN_WIDTH = 240;

function initInspectorResizer() {
  const resizer = $('inspectorResizer');
  if (!resizer) return;
  const applyRunsWidth = (width) => {
    const clamped = Math.max(RUNS_MIN_WIDTH, Math.min(700, width));
    document.documentElement.style.setProperty('--runs-width', `${clamped}px`);
    resizer.setAttribute('aria-valuenow', String(Math.round(clamped)));
    return clamped;
  };
  const savedWidth = localStorage.getItem('testdesk_runs_width');
  if (savedWidth) {
    const parsed = Number.parseInt(savedWidth, 10);
    if (!Number.isNaN(parsed) && parsed >= RUNS_MIN_WIDTH) {
      applyRunsWidth(parsed);
    }
  }

  let isDragging = false;
  let startX = 0;
  let startWidth = 0;

  resizer.addEventListener('mousedown', (e) => {
    isDragging = true;
    startX = e.clientX;
    const runsEl = document.querySelector('.runs');
    startWidth = runsEl ? runsEl.getBoundingClientRect().width : 360;
    resizer.classList.add('dragging');
    document.body.style.cursor = 'col-resize';
    document.body.style.userSelect = 'none';
  });

  resizer.addEventListener('keydown', (e) => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    const runsEl = document.querySelector('.runs');
    const current = runsEl ? runsEl.getBoundingClientRect().width : 360;
    const step = e.shiftKey ? 40 : 16;
    const next = applyRunsWidth(current + (e.key === 'ArrowRight' ? step : -step));
    localStorage.setItem('testdesk_runs_width', String(Math.round(next)));
  });

  document.addEventListener('mousemove', (e) => {
    if (!isDragging) return;
    const delta = e.clientX - startX;
    applyRunsWidth(startWidth + delta);
  });

  document.addEventListener('mouseup', () => {
    if (!isDragging) return;
    isDragging = false;
    resizer.classList.remove('dragging');
    document.body.style.cursor = '';
    document.body.style.userSelect = '';
    const currentWidth = getComputedStyle(document.documentElement).getPropertyValue('--runs-width');
    if (currentWidth) {
      localStorage.setItem('testdesk_runs_width', String(Number.parseInt(currentWidth, 10)));
    }
  });
}

let widgetPaused = false;
$('widgetActionBtn')?.addEventListener('click', async () => {
  if (widgetPaused) {
    const action = 'resume';
    try {
      noteQueueControl(action);
      await call('Control', action);
      widgetPaused = false;
      await refresh(false);
    } catch (error) { showToast(error.message || String(error)); }
  } else if (runIsActive()) {
    const action = 'pause';
    try {
      noteQueueControl(action);
      await call('Control', action);
      widgetPaused = true;
      showToast('Queue paused.');
      await refresh(false);
    } catch (error) { showToast(error.message || String(error)); }
  } else {
    await runRequest({});
  }
  updateWidgetActionButton();
});

$('closeWidgetBtn')?.addEventListener('click', async () => { await call('CloseWidget'); });
$('openBtn')?.addEventListener('click', () => setMode(startupState?.configured ? 'manager' : 'setup'));
$('collapseBtn')?.addEventListener('click', () => setMode('compact'));
$('projectsBtn')?.addEventListener('click', () => setMode('setup'));
$('settingsBtn')?.addEventListener('click', () => setMode('settings'));
$('setupBackBtn')?.addEventListener('click', () => setMode(startupState?.configured ? 'manager' : 'compact'));
$('settingsBackBtn')?.addEventListener('click', () => setMode(startupState?.configured ? 'manager' : 'compact'));
$('skipBtn')?.addEventListener('click', async () => { try { await call('Control', 'skip'); showToast('Skip requested.'); } catch (error) { showToast(error.message || String(error)); } });
$('stopBtn')?.addEventListener('click', async () => { if (!await confirmAction('Stop active run?', 'TestDesk will request a safe stop for the active test queue. Captured output and history are retained.', 'Stop Run')) return; try { await call('Control', 'stop'); showToast('Stop requested.'); } catch (error) { showToast(error.message || String(error)); } });
$('testTitle')?.addEventListener('click', () => { compactDetailsOpen = !compactDetailsOpen; renderPlayer(); call('SetCompactExpanded', compactDetailsOpen).catch(console.error); });
$('discoverBtn')?.addEventListener('click', discover);
$('discoveryDetailsBtn')?.addEventListener('click', openDiscoveryDialog);
$('discoveryRetryBtn')?.addEventListener('click', discover);
$('discoveryDismissBtn')?.addEventListener('click', () => {
  dismissedIssuesKey = issuesKey(discoveryIssues());
  renderDiscoveryBanner();
});
$('discoveryCopyBtn')?.addEventListener('click', async () => {
  await copyText(issueDetailsText(discoveryIssues()));
  flashButton('discoveryCopyBtn', 'Copied');
});
$('runSelectedBtn')?.addEventListener('click', async () => {
  if (!selected.size) return;
  await runRequest({ testIds: [...selected] });
});
$('runFilteredBtn')?.addEventListener('click', async () => { await runRequest({ filter: filter() }); });
$('rerunFailedBtn')?.addEventListener('click', async (event) => { await rerunFailed(event.currentTarget.dataset.rerunRun || ''); });
$('returnLiveOutputBtn')?.addEventListener('click', async () => {
  selectedRunId = '';
  lastRecentRunsKey = '';
  renderRecent(snapshot?.recentRuns || []);
  await refreshLog(true);
  $('logOutput')?.focus();
});
$('runDetailsPanel')?.addEventListener('click', async event => {
  if (!event.target.closest('[data-copy-run-command]')) return;
  const run = runForOutput();
  const item = run?.id === snapshot?.running?.id ? currentItem() : runDetailsItem(run);
  if (!item?.commandPreview) return;
  await copyText(item.commandPreview);
  flashButton('copyRunCommandBtn', 'Copied');
  showToast('Command copied to the clipboard.');
});
$('selectFilteredBtn')?.addEventListener('click', selectAllFiltered);
$('clearSelectionBtn')?.addEventListener('click', clearSelection);
$('toggleAllProvidersBtn')?.addEventListener('click', () => {
  const currentProviders = [...new Set(filteredTests.map(t => t.providerId || 'unknown'))];
  if (collapsedProviders.size >= currentProviders.length) {
    collapsedProviders.clear();
    const btn = $('toggleAllProvidersBtn');
    if (btn) btn.textContent = 'Collapse All';
  } else {
    for (const p of currentProviders) collapsedProviders.add(p);
    const btn = $('toggleAllProvidersBtn');
    if (btn) btn.textContent = 'Expand All';
  }
  lastTestsRenderKey = '';
  renderTests(filteredTests);
});
$('copyDiagBtn')?.addEventListener('click', copyDiagnostics);
$('chooseProjectBtn')?.addEventListener('click', chooseProject);
$('chooseFolderBtn')?.addEventListener('click', chooseProject);
$('previewProjectBtn')?.addEventListener('click', previewProject);
$('setupProjectBtn')?.addEventListener('click', setupProject);
$('refreshProjectsBtn')?.addEventListener('click', refreshProjects);
$('openAddProjectBtn')?.addEventListener('click', () => setAddProjectSheet(true));
$('closeAddProjectBtn')?.addEventListener('click', () => setAddProjectSheet(false));
$('addProjectBackdrop')?.addEventListener('click', () => setAddProjectSheet(false));
$('activeRunTabBtn')?.addEventListener('click', () => setRunPane('active'));
$('recentRunsTabBtn')?.addEventListener('click', () => setRunPane('recent'));
$('generalSettingsTabBtn')?.addEventListener('click', () => setSettingsPane('general'));
$('agentSettingsTabBtn')?.addEventListener('click', () => setSettingsPane('agents'));
$('projectSelect')?.addEventListener('change', (event) => switchProject(event.target.value).catch(console.error));
$('compactProjectSelect')?.addEventListener('change', (event) => switchProject(event.target.value).catch(error => {
  showToast(error.message || String(error));
  const selected = activeProjects.find(project => same(project.root, startupState?.projectRoot));
  if (selected) event.target.value = selected.root;
}));
$('widgetSizeSelect')?.addEventListener('change', () => saveUI().catch(console.error));
$('widgetModeSelect')?.addEventListener('change', () => saveUI().catch(console.error));
$('topmostModeSelect')?.addEventListener('change', () => saveUI().catch(console.error));
$('logRetentionSelect')?.addEventListener('change', () => saveUI().catch(console.error));
$('minimiseToTrayToggle')?.addEventListener('change', () => saveUI().catch(console.error));
$('colourOutputToggle')?.addEventListener('change', () => saveUI().catch(console.error));
['providerFilter', 'layerFilter', 'moduleFilter', 'statusFilter'].forEach(id => $(id)?.addEventListener('change', scheduleFilterRender));
['queryInput', 'tagInput'].forEach(id => $(id)?.addEventListener('input', debounce(scheduleFilterRender, 60)));
$('projectPathInput')?.addEventListener('change', previewProject);
$('mcpRefreshBtn')?.addEventListener('click', () => renderSettings().catch(console.error));
$('manualTargetSelect')?.addEventListener('change', (event) => { mcpSelectedTarget = event.target.value; renderManualMCP(); });
$('copyMcpManualBtn')?.addEventListener('click', async () => { await copyText($('mcpManualConfig')?.textContent || ''); flashButton('copyMcpManualBtn', 'Copied'); });
$('copyMcpCommandBtn')?.addEventListener('click', async () => { await copyText(selectedMCPCommand()); flashButton('copyMcpCommandBtn', 'Copied'); });
$('resetWidgetBtn')?.addEventListener('click', () => resetWidgetPosition().catch(error => showToast(error.message || String(error))));
$('openProjectsFromSettingsBtn')?.addEventListener('click', () => setMode('setup'));
$('managerPathToggle')?.addEventListener('click', togglePathVisibility);
$('settingsPathToggle')?.addEventListener('click', togglePathVisibility);
if ($('installSkillsBtn')) {
  $('installSkillsBtn').addEventListener('click', async () => {
    const btn = $('installSkillsBtn');
    const original = btn.textContent;
    btn.textContent = 'Installing Skills...';
    btn.disabled = true;
    try {
      const result = await call('InstallSkills');
      if ($('skillsInstallStatus')) $('skillsInstallStatus').textContent = result.message || 'Skills installed successfully.';
      btn.textContent = 'Skills Installed ✓';
      showToast(result.message || 'TestDesk skills and instructions installed.');
      setTimeout(() => { btn.textContent = 'Reinstall / Refresh Skills'; btn.disabled = false; }, 2200);
    } catch (error) {
      if ($('skillsInstallStatus')) $('skillsInstallStatus').textContent = error.message || 'Failed to install skills.';
      btn.textContent = 'Install Failed';
      showToast(error.message || 'Failed to install skills');
      setTimeout(() => { btn.textContent = original; btn.disabled = false; }, 2200);
    }
  });
}
document.addEventListener('keydown', (event) => {
  if (event.key === 'Escape' && addProjectSheetOpen) setAddProjectSheet(false);
  if (event.altKey && (event.key === 'm' || event.key === 'M') && startupState?.configured) {
    setMode('manager').catch(console.error);
  }
});
document.querySelectorAll('.brand-lockup').forEach(el => {
  el.addEventListener('dblclick', () => {
    setMode('manager').catch(console.error);
  });
});

// ---- Tooltips -----------------------------------------------------------------
// One tooltip for the whole window. An element names its own text with data-tip
// (or data-tooltip). Any other text the layout cuts off with an ellipsis explains
// itself on hover and on keyboard focus, so nothing is cut off without a way to
// read it. data-tip-text on an ancestor supplies a fuller text for its children.
const TIP_DELAY_MS = 260;
const TIP_GAP = 8;
const tipState = { target: null, timer: 0 };

function isTruncated(el) {
  return el.scrollWidth > el.clientWidth + 1;
}

function tipFor(start) {
  let el = start instanceof Element ? start : null;
  for (let depth = 0; el && el !== document.body && depth < 4; depth += 1, el = el.parentElement) {
    const explicit = el.getAttribute('data-tip') ?? el.getAttribute('data-tooltip');
    if (explicit) return { el, text: explicit };
    if (getComputedStyle(el).textOverflow === 'ellipsis' && isTruncated(el)) {
      const rich = el.closest('[data-tip-text]');
      const text = rich?.getAttribute('data-tip-text') || (el.value ?? el.textContent ?? '').trim();
      return text ? { el, text } : null;
    }
  }
  return null;
}

function hideTip() {
  clearTimeout(tipState.timer);
  tipState.timer = 0;
  const tip = $('tip');
  if (tipState.target) tipState.target.removeAttribute('aria-describedby');
  tipState.target = null;
  if (tip) tip.hidden = true;
}

function showTip(found) {
  const tip = $('tip');
  if (!tip || !found || !found.el.isConnected || mode === 'compact') return;
  tip.textContent = found.text;
  tip.style.visibility = 'hidden';
  tip.hidden = false;
  const anchor = found.el.getBoundingClientRect();
  const box = tip.getBoundingClientRect();
  const room = { above: anchor.top - TIP_GAP, below: window.innerHeight - anchor.bottom - TIP_GAP };
  const below = room.below >= box.height || room.below >= room.above;
  const top = below ? anchor.bottom + TIP_GAP : anchor.top - TIP_GAP - box.height;
  const left = Math.min(Math.max(8, anchor.left), Math.max(8, window.innerWidth - box.width - 8));
  tip.style.top = `${Math.max(8, top)}px`;
  tip.style.left = `${left}px`;
  tip.style.visibility = '';
  tipState.target = found.el;
  found.el.setAttribute('aria-describedby', 'tip');
}

function scheduleTip(start, delay) {
  const found = tipFor(start);
  if (!found) {
    hideTip();
    return;
  }
  if (found.el === tipState.target) return;
  hideTip();
  if (delay <= 0) {
    showTip(found);
    return;
  }
  tipState.timer = setTimeout(() => {
    tipState.timer = 0;
    showTip(tipFor(found.el));
  }, delay);
}

document.addEventListener('pointerover', event => scheduleTip(event.target, TIP_DELAY_MS));
document.addEventListener('pointerdown', hideTip);
document.addEventListener('focusin', event => {
  if (event.target instanceof Element && event.target.matches(':focus-visible')) scheduleTip(event.target, 0);
});
document.addEventListener('focusout', hideTip);
document.addEventListener('keydown', event => { if (event.key === 'Escape') hideTip(); });
document.addEventListener('scroll', hideTip, { capture: true, passive: true });
window.addEventListener('blur', hideTip);
window.addEventListener('resize', hideTip);

// ---- Scrollbars ---------------------------------------------------------------
// A scrollbar thumb is drawn from --sb-hue (see style.css). The hue moves with
// the distance scrolled, so a list that is scrolled changes colour. People who ask
// for reduced motion keep the plain accent colour.
const SCROLL_HUE_START = 212;
const SCROLL_HUE_PER_PIXEL = 0.32;
const scrollHues = new WeakMap();
const scrolledElements = new Set();
let scrollHueFrame = 0;

function applyScrollHues() {
  scrollHueFrame = 0;
  for (const el of scrolledElements) {
    const previous = scrollHues.get(el) || { top: el.scrollTop, hue: SCROLL_HUE_START };
    const hue = (previous.hue + Math.abs(el.scrollTop - previous.top) * SCROLL_HUE_PER_PIXEL) % 360;
    scrollHues.set(el, { top: el.scrollTop, hue });
    el.style.setProperty('--sb-hue', hue.toFixed(1));
  }
  scrolledElements.clear();
}

if (!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) {
  document.addEventListener('scroll', event => {
    const el = event.target === document ? document.documentElement : event.target;
    if (!(el instanceof Element)) return;
    scrolledElements.add(el);
    if (!scrollHueFrame) scrollHueFrame = requestAnimationFrame(applyScrollHues);
  }, { capture: true, passive: true });
}
if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', () => init().catch(console.error));
} else {
  init().catch(console.error);
}
setInterval(() => refresh(false), 1200);
setInterval(() => refreshLog(), 900);
setInterval(() => {
  if (mode === 'compact') {
    if (runIsActive() || statusUnavailable()) renderPlayer();
    renderCompactProjects();
  } else if (mode === 'manager' && $('managerStatusUnavailable').classList.contains('hidden') === statusUnavailable()) {
    renderManager();
  }
}, 250);
