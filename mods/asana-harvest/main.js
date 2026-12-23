// Ported from https://github.com/EstebanForge/ferdium-asana-harvest to Capataz's isolated bridge.

// Runs inside (function(capataz) { ... })(capataz); — secrets never enter page JS.

// Matches Harvest Chrome 4.1.40.0 / Firefox 3.1.29 selectors; keeps semantic hooks first
// with attribute fallbacks for Asana's hashed CSS-module redesign.
const SELECTORS = Object.freeze({
  CopyLinkButton:
    '.TaskPaneToolbar-copyLinkButton, .TaskPaneToolbar-controls [aria-label="Copy task link"]',
  HarvestTimer: '.harvest-timer',
  Task: '.TaskPane[role=dialog]',
  TaskWrapper: '.TaskPane-focusTrap, .TaskPane',
  Toolbar: '.TaskPaneToolbar',
  ToolbarControls: '.TaskPaneToolbar-controls',
  ProjectName: '.ProjectPageHeader h1',
});

const TASK_TITLE_FALLBACK_SELECTORS = [
  '.TitleInput textarea',
  '.TaskPane-titleRow textarea',
  '.SingleTaskTitleInput-taskName textarea',
  '[aria-label="Task Name"]',
  '[data-testid="task-name-input"]',
];

function parseTaskUrl(urlString) {
  let parsed;
  try {
    parsed = new URL(urlString);
  } catch {
    return null;
  }

  if (parsed.hostname !== 'app.asana.com') {
    return null;
  }

  const segments = parsed.pathname.split('/').filter(Boolean);

  // /1/<workspaceId>/project/<projectId>/task/<taskId>
  const taskIdx = segments.indexOf('task');
  if (segments[0] === '1' && taskIdx !== -1 && /^\d+$/.test(segments[taskIdx + 1] || '')) {
    const projectIdx = segments.indexOf('project');
    const groupId = projectIdx !== -1 && /^\d+$/.test(segments[projectIdx + 1] || '')
      ? segments[projectIdx + 1]
      : (segments[1] || '');
    const taskId = segments[taskIdx + 1];
    return {
      groupId,
      taskId,
      permalink: `https://app.asana.com/0/${groupId}/${taskId}`,
    };
  }

  if (segments[0] !== '0') {
    return null;
  }

  // /0/inbox/<inboxId>/<taskId>/...
  if (segments[1] === 'inbox' && /^\d+$/.test(segments[2] || '') && /^\d+$/.test(segments[3] || '')) {
    return {
      groupId: segments[2],
      taskId: segments[3],
      permalink: `https://app.asana.com/0/${segments[2]}/${segments[3]}`,
    };
  }

  // /0/<groupId>/<taskId>[/f]
  if (/^\d+$/.test(segments[1] || '') && /^\d+$/.test(segments[2] || '')) {
    return {
      groupId: segments[1],
      taskId: segments[2],
      permalink: `https://app.asana.com/0/${segments[1]}/${segments[2]}`,
    };
  }

  return null;
}

function buildTaskNotes(task) {
  const name = task && typeof task.name === 'string' ? task.name.trim() : '';
  const permalink = task && typeof task.permalink === 'string' ? task.permalink.trim() : '';
  if (name && permalink) {
    return `${name} (${permalink})`;
  }
  return name || permalink;
}

function findTaskPane(doc) {
  return doc.querySelector(SELECTORS.Task);
}

function findTaskToolbar(taskPane) {
  return taskPane ? taskPane.querySelector(SELECTORS.Toolbar) : null;
}

function parseTaskMetadata(taskPane) {
  if (!taskPane) {
    return { id: '', name: '' };
  }
  const id = taskPane.dataset && typeof taskPane.dataset.taskId === 'string'
    ? taskPane.dataset.taskId.trim()
    : '';
  const name = typeof taskPane.getAttribute === 'function'
    ? (taskPane.getAttribute('aria-label') || '').trim()
    : '';
  return { id, name };
}

function readProjectName(doc) {
  const node = doc.querySelector(SELECTORS.ProjectName);
  if (!node || typeof node.textContent !== 'string') {
    return '';
  }
  return node.textContent.replace(/\u00A0/g, ' ').trim();
}

function readTaskTitle(doc) {
  for (const selector of TASK_TITLE_FALLBACK_SELECTORS) {
    const node = doc.querySelector(selector);
    if (!node) {
      continue;
    }
    const text = typeof node.value === 'string' ? node.value : node.textContent;
    if (text && text.trim() !== '') {
      return text.trim();
    }
  }
  return '';
}

function getCurrentTaskContext(doc, href, taskPane = findTaskPane(doc)) {
  const meta = parseTaskMetadata(taskPane);
  const urlInfo = parseTaskUrl(href);

  const taskId = meta.id || (urlInfo ? urlInfo.taskId : '');
  if (!taskId) {
    return null;
  }

  const groupId = urlInfo ? urlInfo.groupId : '0';
  const permalink = urlInfo && urlInfo.taskId === taskId
    ? urlInfo.permalink
    : `https://app.asana.com/0/${groupId}/${taskId}`;

  return {
    taskId,
    groupId,
    permalink,
    name: meta.name || readTaskTitle(doc),
    projectName: readProjectName(doc),
  };
}

const PLATFORM_HOST = 'https://platform.harvestapp.com';
const PLATFORM_TIMER_URL = `${PLATFORM_HOST}/platform/timer?service=app.asana.com`;
const MIN_FRAME_HEIGHT = 200;
const MAX_FRAME_HEIGHT = 900;

function buildTimerUrl(taskContext) {
  const url = new URL(`${PLATFORM_HOST}/platform/timer`);
  url.searchParams.set('app_name', 'Asana Browser');
  url.searchParams.set('service', 'app.asana.com');

  if (taskContext) {
    if (taskContext.permalink) {
      url.searchParams.set('permalink', taskContext.permalink);
    }
    url.searchParams.set('external_group_id', '0');
    if (taskContext.taskId) {
      url.searchParams.set('external_item_id', String(taskContext.taskId));
    }
    if (taskContext.name) {
      url.searchParams.set('external_item_name', String(taskContext.name));
    }
    if (taskContext.projectName) {
      url.searchParams.set('default_project_name', String(taskContext.projectName));
    }
  }

  return url.toString();
}

function isTrustedHarvestEvent(event, expectedOrigin = PLATFORM_HOST) {
  return Boolean(
    event &&
    event.origin === expectedOrigin &&
    event.data &&
    typeof event.data === 'object'
  );
}

function parseAuthCredentialsMessage(event, expectedOrigin = PLATFORM_HOST) {
  if (!isTrustedHarvestEvent(event, expectedOrigin)) {
    return null;
  }
  if (event.data.type !== 'auth:credentials') {
    return null;
  }

  const value = event.data.value;
  if (!value || typeof value !== 'object') {
    return null;
  }

  const accessToken = typeof value.accessToken === 'string' ? value.accessToken.trim() : '';
  const accountId =
    value.accountId !== undefined && value.accountId !== null
      ? String(value.accountId).trim()
      : '';

  if (accessToken === '' || accountId === '') {
    return null;
  }

  return { accessToken, accountId };
}

function parseFrameResizeMessage(event, expectedOrigin = PLATFORM_HOST) {
  if (!isTrustedHarvestEvent(event, expectedOrigin)) {
    return null;
  }
  if (event.data.type !== 'frame:resize') {
    return null;
  }
  const height = Number(event.data.value);
  if (!Number.isFinite(height)) {
    return null;
  }
  return Math.max(MIN_FRAME_HEIGHT, Math.min(MAX_FRAME_HEIGHT, Math.round(height)));
}

function isFrameCloseMessage(event, expectedOrigin = PLATFORM_HOST) {
  return isTrustedHarvestEvent(event, expectedOrigin) && event.data.type === 'frame:close';
}

function parseTimerStateMessage(event, expectedOrigin = PLATFORM_HOST) {
  if (!isTrustedHarvestEvent(event, expectedOrigin)) {
    return null;
  }
  if (event.data.type === 'timer:started') {
    return true;
  }
  if (event.data.type === 'timer:stopped') {
    return false;
  }
  return null;
}

const DEFAULT_API_BASE_URL = 'https://api.harvestapp.com/v2';

async function capatazTransport(urlString, options) {
  const res = await capataz.http({
    method: options.method || 'GET',
    url: urlString,
    headers: options.headers || {},
    body: options.body || '',
  });
  return {
    statusCode: res.status || 0,
    body: res.body || '',
  };
}

function parseHoursInput(raw) {
  if (raw === null || raw === undefined) {
    return null;
  }
  const trimmed = String(raw).trim();
  if (trimmed === '') {
    return null;
  }

  if (trimmed.includes(':')) {
    const parts = trimmed.split(':');
    if (parts.length !== 2) {
      return Number.NaN;
    }
    const hoursPart = Number(parts[0]);
    const minutesPart = Number(parts[1]);
    if (!Number.isInteger(hoursPart) || !Number.isInteger(minutesPart) || hoursPart < 0 || minutesPart < 0 || minutesPart >= 60) {
      return Number.NaN;
    }
    return hoursPart + minutesPart / 60;
  }

  const normalized = Number(trimmed.replace(',', '.'));
  if (!Number.isFinite(normalized) || normalized < 0) {
    return Number.NaN;
  }
  return normalized;
}

function formatHoursInput(hours) {
  const safe = Number.isFinite(hours) && hours >= 0 ? hours : 0;
  const totalMinutes = Math.round(safe * 60);
  const h = Math.floor(totalMinutes / 60);
  const m = totalMinutes % 60;
  return `${h}:${String(m).padStart(2, '0')}`;
}

function normalizeProjectAssignments(payload) {
  const assignments = Array.isArray(payload && payload.project_assignments)
    ? payload.project_assignments
    : [];

  return assignments
    .filter(item => item && item.is_active && item.project)
    .map(item => {
      const tasks = Array.isArray(item.task_assignments)
        ? item.task_assignments
            .filter(ta => ta && ta.is_active && ta.task)
            .map(ta => ({ id: ta.task.id, name: ta.task.name }))
            .sort((a, b) => a.name.localeCompare(b.name))
        : [];

      return {
        projectId: item.project.id,
        projectName: item.project.name,
        projectCode: item.project.code || '',
        clientName: item.client ? item.client.name : '',
        tasks,
      };
    })
    .sort((a, b) => {
      const clientCmp = a.clientName.localeCompare(b.clientName);
      if (clientCmp !== 0) {
        return clientCmp;
      }
      return a.projectName.localeCompare(b.projectName);
    });
}

function extractApiError(statusCode, rawBody) {
  let detail = '';
  try {
    const parsed = JSON.parse(rawBody);
    detail = parsed.error_description || parsed.message || parsed.error || '';
  } catch {
    detail = '';
  }
  return detail ? `Harvest API ${statusCode}: ${detail}` : `Harvest API request failed (${statusCode}).`;
}

function createHarvestClient(config, options = {}) {
  const baseUrl = (config.baseUrl || DEFAULT_API_BASE_URL).replace(/\/+$/, '');
  const transport = options.transport || capatazTransport;

  async function request(method, pathname, body) {
    const headers = {
      'User-Agent': 'capataz-asana-harvest/0.1.0',
      Accept: 'application/json',
    };

    const reqOptions = { method, headers };
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json';
      reqOptions.body = JSON.stringify(body);
    }

    const res = await transport(`${baseUrl}${pathname}`, reqOptions);
    if (res.statusCode < 200 || res.statusCode >= 300) {
      throw new Error(extractApiError(res.statusCode, res.body));
    }
    if (!res.body) {
      return null;
    }
    return JSON.parse(res.body);
  }

  return {
    async getProjectAssignments() {
      const data = await request('GET', '/users/me/project_assignments?is_active=true&per_page=2000');
      return normalizeProjectAssignments(data);
    },

    async getRunningEntry() {
      const data = await request('GET', '/time_entries?is_running=true&per_page=5');
      const entries = Array.isArray(data && data.time_entries) ? data.time_entries : [];
      return entries[0] || null;
    },

    async getEntriesForExternalRef(externalRefId) {
      const query = encodeURIComponent(String(externalRefId));
      const data = await request('GET', `/time_entries?external_reference_id=${query}&per_page=20`);
      return Array.isArray(data && data.time_entries) ? data.time_entries : [];
    },

    async createTimeEntry(input) {
      const payload = {
        project_id: Number(input.projectId),
        task_id: Number(input.taskId),
        spent_date: input.spentDate || new Date().toISOString().slice(0, 10),
        notes: input.notes || '',
      };

      if (typeof input.hours === 'number' && Number.isFinite(input.hours)) {
        payload.hours = input.hours;
      }

      if (input.externalReference && input.externalReference.id) {
        payload.external_reference = {
          id: String(input.externalReference.id),
          group_id: String(input.externalReference.groupId || ''),
          permalink: String(input.externalReference.permalink || ''),
          service: 'app.asana.com',
        };
      }

      return request('POST', '/time_entries', payload);
    },

    async stopTimeEntry(id) {
      return request('PATCH', `/time_entries/${encodeURIComponent(String(id))}/stop`);
    },

    async restartTimeEntry(id) {
      return request('PATCH', `/time_entries/${encodeURIComponent(String(id))}/restart`);
    },
  };
}

async function loadConfig() {
  const [hasAccount, hasToken] = await Promise.all([
    capataz.secrets.has('harvest_account_id'),
    capataz.secrets.has('harvest_token'),
  ]);
  if (!hasAccount || !hasToken) {
    return null;
  }
  return { baseUrl: DEFAULT_API_BASE_URL };
}

async function saveConfig(raw) {
  const accountId = raw && typeof raw.accountId === 'string' ? raw.accountId.trim() : '';
  const accessToken = raw && typeof raw.accessToken === 'string' ? raw.accessToken.trim() : '';
  if (!accountId) {
    throw new Error('Harvest Account ID is required.');
  }
  if (!accessToken) {
    throw new Error('Harvest Personal Access Token is required.');
  }
  await capataz.secrets.set('harvest_account_id', accountId);
  await capataz.secrets.set('harvest_token', accessToken);
  return { baseUrl: DEFAULT_API_BASE_URL };
}

const MODAL_STATE = Object.freeze({
  IDLE: 'idle',
  LOADING: 'loading',
  READY: 'ready',
  SAVING: 'saving',
  SETTINGS: 'settings',
  SIGN_IN: 'sign_in',
  ERROR: 'error',
});

const TRANSITIONS = Object.freeze({
  [MODAL_STATE.IDLE]: Object.freeze({
    OPEN: MODAL_STATE.LOADING,
    OPEN_UNCONFIGURED: MODAL_STATE.SETTINGS,
  }),
  [MODAL_STATE.LOADING]: Object.freeze({
    LOADED: MODAL_STATE.READY,
    FAIL: MODAL_STATE.ERROR,
    OPEN_SETTINGS: MODAL_STATE.SETTINGS,
    CLOSE: MODAL_STATE.IDLE,
  }),
  [MODAL_STATE.READY]: Object.freeze({
    SUBMIT: MODAL_STATE.SAVING,
    OPEN_SETTINGS: MODAL_STATE.SETTINGS,
    CLOSE: MODAL_STATE.IDLE,
  }),
  [MODAL_STATE.SAVING]: Object.freeze({
    SAVED: MODAL_STATE.IDLE,
    FAIL: MODAL_STATE.ERROR,
    CLOSE: MODAL_STATE.IDLE,
  }),
  [MODAL_STATE.SETTINGS]: Object.freeze({
    OPEN_SIGN_IN: MODAL_STATE.SIGN_IN,
    SAVED: MODAL_STATE.LOADING,
    FAIL: MODAL_STATE.ERROR,
    CLOSE: MODAL_STATE.IDLE,
  }),
  [MODAL_STATE.SIGN_IN]: Object.freeze({
    SAVED: MODAL_STATE.LOADING,
    OPEN_SETTINGS: MODAL_STATE.SETTINGS,
    FAIL: MODAL_STATE.ERROR,
    CLOSE: MODAL_STATE.IDLE,
  }),
  [MODAL_STATE.ERROR]: Object.freeze({
    RETRY: MODAL_STATE.LOADING,
    OPEN_SETTINGS: MODAL_STATE.SETTINGS,
    CLOSE: MODAL_STATE.IDLE,
  }),
});

function transition(currentState, event) {
  const table = TRANSITIONS[currentState];
  if (!table || !event || typeof event.type !== 'string') {
    return currentState;
  }
  return Object.hasOwn(table, event.type) ? table[event.type] : currentState;
}

const SHADOW_CSS = `
  :host {
    all: initial;
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
  }
  .backdrop {
    position: fixed;
    inset: 0;
    background: rgba(17, 24, 39, 0.45);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 2147483647;
  }
  .dialog {
    width: min(660px, calc(100vw - 32px));
    background: #ffffff;
    color: #1f2937;
    border-radius: 10px;
    box-shadow: 0 20px 50px rgba(0, 0, 0, 0.25);
    overflow: hidden;
  }
  .header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 16px;
    background: #fa5d00;
    color: #ffffff;
  }
  .title {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
  }
  .header-actions {
    display: flex;
    gap: 8px;
  }
  .icon-btn {
    border: 1px solid rgba(255, 255, 255, 0.45);
    background: transparent;
    color: #ffffff;
    border-radius: 6px;
    padding: 4px 8px;
    font-size: 12px;
    cursor: pointer;
  }
  .icon-btn:hover {
    background: rgba(255, 255, 255, 0.16);
  }
  .close-btn {
    border: 0;
    background: transparent;
    color: #ffffff;
    border-radius: 6px;
    width: 28px;
    height: 28px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 20px;
    line-height: 1;
    cursor: pointer;
    padding: 0;
  }
  .close-btn:hover {
    background: rgba(255, 255, 255, 0.2);
  }
  .close-btn:focus-visible {
    outline: 2px solid #ffffff;
    outline-offset: 1px;
  }
  .link-btn {
    border: 0;
    background: transparent;
    color: #6b7280;
    font-size: 12px;
    font-weight: 500;
    text-decoration: underline;
    padding: 4px 0;
    cursor: pointer;
  }
  .link-btn:hover {
    color: #374151;
  }
  .body {
    padding: 16px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  label {
    font-size: 12px;
    font-weight: 600;
    color: #4b5563;
  }
  select, input, textarea {
    width: 100%;
    box-sizing: border-box;
    padding: 8px 10px;
    border: 1px solid #d1d5db;
    border-radius: 6px;
    font-size: 13px;
    font-family: inherit;
    color: #111827;
    background: #ffffff;
  }
  textarea {
    min-height: 68px;
    resize: vertical;
  }
  .hint {
    font-size: 12px;
    color: #6b7280;
    margin: 0;
  }
  .hint a {
    color: #c2410c;
    text-decoration: underline;
  }
  .banner {
    padding: 10px 12px;
    border-radius: 6px;
    font-size: 12px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .banner--running {
    background: #fff7ed;
    border: 1px solid #fdba74;
    color: #9a3412;
  }
  .banner--error {
    background: #fef2f2;
    border: 1px solid #fca5a5;
    color: #991b1b;
  }
  .footer {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 4px;
  }
  .footer--split {
    justify-content: space-between;
    align-items: center;
  }
  .btn {
    border: 1px solid #d1d5db;
    background: #ffffff;
    color: #374151;
    border-radius: 6px;
    padding: 8px 14px;
    font-size: 13px;
    font-weight: 600;
    cursor: pointer;
  }
  .btn:hover {
    background: #f9fafb;
  }
  .btn--primary {
    border-color: #fa5d00;
    background: #fa5d00;
    color: #ffffff;
  }
  .btn--primary:hover {
    background: #ea580c;
  }
  .btn--danger {
    border-color: #dc2626;
    background: #dc2626;
    color: #ffffff;
  }
  .btn:disabled {
    opacity: 0.6;
    cursor: default;
  }
  .auth-frame {
    width: 100%;
    height: 340px;
    border: 0;
    border-radius: 6px;
    background: #ffffff;
  }
  .divider {
    border: 0;
    border-top: 1px solid #e5e7eb;
    margin: 4px 0;
  }
`;

function createEl(doc, tag, attrs = {}, text) {
  const el = doc.createElement(tag);
  for (const [key, value] of Object.entries(attrs)) {
    if (key === 'className') {
      el.className = value;
    } else {
      el.setAttribute(key, value);
    }
  }
  if (text !== undefined) {
    el.textContent = text;
  }
  return el;
}

function createModalController(options = {}) {
  const doc = options.document || document;
  const onRunningChange = options.onRunningChange || (() => {});

  let state = MODAL_STATE.IDLE;
  let host = null;
  let shadow = null;
  let taskContext = null;
  let config = null;
  let client = null;
  let projects = [];
  let runningEntry = null;
  let taskEntry = null;
  let errorMessage = '';
  let lastProjectId = null;
  let lastTaskId = null;
  let authFrame = null;

  function ensureHost() {
    if (host) {
      return;
    }
    host = doc.createElement('div');
    host.id = 'capataz-asana-harvest-modal';
    shadow = host.attachShadow({ mode: 'open' });
    const style = doc.createElement('style');
    style.textContent = SHADOW_CSS;
    shadow.appendChild(style);
    doc.body.appendChild(host);
  }

  function clearContent() {
    if (!shadow) {
      return;
    }
    while (shadow.children.length > 1) {
      shadow.removeChild(shadow.lastChild);
    }
  }

  function close() {
    state = transition(state, { type: 'CLOSE' });
    authFrame = null;
    if (host && host.parentNode) {
      host.parentNode.removeChild(host);
    }
    host = null;
    shadow = null;
    doc.removeEventListener('keydown', handleKeydown);
    if (typeof window !== 'undefined') {
      window.removeEventListener('message', handleWindowMessage);
    }
  }

  function handleWindowMessage(event) {
    if (state !== MODAL_STATE.SIGN_IN) {
      return;
    }

    const resizedHeight = parseFrameResizeMessage(event);
    if (resizedHeight !== null && authFrame) {
      authFrame.style.height = `${resizedHeight}px`;
      return;
    }

    const timerRunning = parseTimerStateMessage(event);
    if (timerRunning !== null) {
      onRunningChange(timerRunning, null);
      return;
    }

    const creds = parseAuthCredentialsMessage(event);
    if (creds) {
      void saveConfig({ accountId: creds.accountId, accessToken: creds.accessToken }).catch(() => {});
      return;
    }

    if (isFrameCloseMessage(event)) {
      close();
    }
  }

  function handleKeydown(event) {
    if (event.key === 'Escape') {
      close();
    }
  }

  function dispatch(event) {
    state = transition(state, event);
    render();
  }

  async function loadData() {
    try {
      config = await loadConfig();
      if (!config) {
        dispatch({ type: 'OPEN_UNCONFIGURED' });
        return;
      }

      client = createHarvestClient(config);
      const [loadedProjects, activeEntry, existingEntries] = await Promise.all([
        client.getProjectAssignments(),
        client.getRunningEntry(),
        taskContext ? client.getEntriesForExternalRef(taskContext.taskId) : Promise.resolve([]),
      ]);

      projects = loadedProjects;
      runningEntry = activeEntry;
      taskEntry = existingEntries[0] || null;
      onRunningChange(Boolean(runningEntry), runningEntry);
      dispatch({ type: 'LOADED' });
    } catch (err) {
      errorMessage = err instanceof Error ? err.message : String(err);
      dispatch({ type: 'FAIL' });
    }
  }

  async function open(context) {
    taskContext = context;
    errorMessage = '';
    ensureHost();
    doc.addEventListener('keydown', handleKeydown);
    if (typeof window !== 'undefined') {
      window.addEventListener('message', handleWindowMessage);
    }

    config = await loadConfig().catch(() => null);
    if (!config) {
      state = MODAL_STATE.SIGN_IN;
      render();
      return;
    }

    state = MODAL_STATE.LOADING;
    render();
    await loadData();
  }

  async function handleStop(entryId) {
    errorMessage = '';
    state = transition(state, { type: 'SUBMIT' });
    render();
    try {
      await client.stopTimeEntry(entryId);
      runningEntry = null;
      onRunningChange(false, null);
      close();
    } catch (err) {
      errorMessage = err instanceof Error ? err.message : String(err);
      dispatch({ type: 'FAIL' });
    }
  }

  async function handleRestart(entryId) {
    errorMessage = '';
    state = transition(state, { type: 'SUBMIT' });
    render();
    try {
      const restarted = await client.restartTimeEntry(entryId);
      runningEntry = restarted;
      onRunningChange(true, restarted);
      close();
    } catch (err) {
      errorMessage = err instanceof Error ? err.message : String(err);
      dispatch({ type: 'FAIL' });
    }
  }

  async function handleStartOrLog(projectId, taskId, notes, hoursRaw) {
    const parsedHours = parseHoursInput(hoursRaw);
    if (Number.isNaN(parsedHours)) {
      errorMessage = 'Enter hours as decimal (1.5) or H:MM (1:30).';
      dispatch({ type: 'FAIL' });
      return;
    }

    lastProjectId = projectId;
    lastTaskId = taskId;
    errorMessage = '';
    state = transition(state, { type: 'SUBMIT' });
    render();

    try {
      const created = await client.createTimeEntry({
        projectId,
        taskId,
        notes,
        hours: parsedHours === null ? undefined : parsedHours,
        externalReference: taskContext
          ? {
              id: taskContext.taskId,
              groupId: taskContext.groupId,
              permalink: taskContext.permalink,
            }
          : null,
      });

      if (created && created.is_running) {
        runningEntry = created;
        onRunningChange(true, created);
      }
      state = transition(state, { type: 'SAVED' });
      close();
    } catch (err) {
      errorMessage = err instanceof Error ? err.message : String(err);
      dispatch({ type: 'FAIL' });
    }
  }

  async function handleSaveSettings(accountId, accessToken) {
    errorMessage = '';
    try {
      config = await saveConfig({ accountId, accessToken });
      dispatch({ type: 'SAVED' });
      await loadData();
    } catch (err) {
      errorMessage = err instanceof Error ? err.message : String(err);
      dispatch({ type: 'FAIL' });
    }
  }

  function renderDialog(bodyBuilder, showSettingsBtn = true) {
    clearContent();
    const backdrop = createEl(doc, 'div', { className: 'backdrop' });
    backdrop.addEventListener('click', event => {
      if (event.target === backdrop) {
        close();
      }
    });

    const dialog = createEl(doc, 'div', {
      className: 'dialog',
      role: 'dialog',
      'aria-modal': 'true',
      'aria-label': 'Track time in Harvest',
    });

    const header = createEl(doc, 'div', { className: 'header' });
    header.appendChild(createEl(doc, 'h2', { className: 'title' }, 'Harvest Time Tracker'));

    const headerActions = createEl(doc, 'div', { className: 'header-actions' });
    if (showSettingsBtn) {
      const settingsBtn = createEl(doc, 'button', { type: 'button', className: 'icon-btn' }, 'Settings');
      settingsBtn.addEventListener('click', () => dispatch({ type: 'OPEN_SETTINGS' }));
      headerActions.appendChild(settingsBtn);
    }
    const closeBtn = createEl(
      doc,
      'button',
      { type: 'button', className: 'close-btn', 'aria-label': 'Close', title: 'Close' },
      '\u00d7'
    );
    closeBtn.addEventListener('click', close);
    headerActions.appendChild(closeBtn);
    header.appendChild(headerActions);

    const body = createEl(doc, 'div', { className: 'body' });
    bodyBuilder(body);

    dialog.appendChild(header);
    dialog.appendChild(body);
    backdrop.appendChild(dialog);
    shadow.appendChild(backdrop);
  }

  function render() {
    if (state === MODAL_STATE.IDLE || !shadow) {
      return;
    }

    if (state === MODAL_STATE.LOADING || state === MODAL_STATE.SAVING) {
      const label = state === MODAL_STATE.SAVING ? 'Saving to Harvest...' : 'Loading Harvest projects...';
      renderDialog(body => {
        body.appendChild(createEl(doc, 'p', { className: 'hint' }, label));
      }, false);
      return;
    }

    if (state === MODAL_STATE.SETTINGS) {
      authFrame = null;
      renderDialog(body => {
        const signInBtn = createEl(
          doc,
          'button',
          { type: 'button', className: 'btn btn--primary' },
          'Sign in with Harvest'
        );
        signInBtn.addEventListener('click', () => dispatch({ type: 'OPEN_SIGN_IN' }));
        body.appendChild(signInBtn);

        body.appendChild(
          createEl(
            doc,
            'p',
            { className: 'hint' },
            'Uses Harvest web login (no API key needed). If Asana CSP blocks the frame, use a Personal Access Token below.'
          )
        );
        body.appendChild(createEl(doc, 'hr', { className: 'divider' }));

        const tokenHint = createEl(doc, 'p', { className: 'hint' });
        tokenHint.appendChild(doc.createTextNode('Get your Account ID and Personal Access Token at '));
        tokenHint.appendChild(
          createEl(
            doc,
            'a',
            {
              href: 'https://id.getharvest.com/developers',
              target: '_blank',
              rel: 'noopener noreferrer',
            },
            'id.getharvest.com/developers'
          )
        );
        tokenHint.appendChild(doc.createTextNode('.'));
        body.appendChild(tokenHint);

        const acctField = createEl(doc, 'div', { className: 'field' });
        acctField.appendChild(createEl(doc, 'label', { for: 'fah-account-id' }, 'Account ID'));
        const acctInput = createEl(doc, 'input', {
          id: 'fah-account-id',
          type: 'text',
          placeholder: '1234567',
          value: config ? config.accountId : '',
        });
        acctField.appendChild(acctInput);

        const tokenField = createEl(doc, 'div', { className: 'field' });
        tokenField.appendChild(createEl(doc, 'label', { for: 'fah-token' }, 'Personal Access Token'));
        const tokenInput = createEl(doc, 'input', {
          id: 'fah-token',
          type: 'password',
          placeholder: 'Paste token',
          value: config ? config.accessToken : '',
        });
        tokenField.appendChild(tokenInput);

        const footer = createEl(doc, 'div', { className: 'footer' });
        const cancelBtn = createEl(doc, 'button', { type: 'button', className: 'btn' }, 'Cancel');
        cancelBtn.addEventListener('click', close);
        const saveBtn = createEl(doc, 'button', { type: 'button', className: 'btn btn--primary' }, 'Save token');
        saveBtn.addEventListener('click', () => {
          void handleSaveSettings(acctInput.value, tokenInput.value);
        });
        footer.appendChild(cancelBtn);
        footer.appendChild(saveBtn);

        body.appendChild(acctField);
        body.appendChild(tokenField);
        body.appendChild(footer);
      }, false);
      return;
    }

    if (state === MODAL_STATE.SIGN_IN) {
      renderDialog(body => {
        const iframe = createEl(doc, 'iframe', {
          className: 'auth-frame',
          src: buildTimerUrl(taskContext),
          title: 'Harvest Time Tracker',
        });
        authFrame = iframe;
        body.appendChild(iframe);

        const footer = createEl(doc, 'div', { className: 'footer footer--split' });
        const fallbackBtn = createEl(
          doc,
          'button',
          { type: 'button', className: 'link-btn' },
          'Use API token instead'
        );
        fallbackBtn.addEventListener('click', () => {
          authFrame = null;
          dispatch({ type: 'OPEN_SETTINGS' });
        });
        const cancelBtn = createEl(doc, 'button', { type: 'button', className: 'btn' }, 'Close');
        cancelBtn.addEventListener('click', close);
        footer.appendChild(fallbackBtn);
        footer.appendChild(cancelBtn);
        body.appendChild(footer);
      }, false);
      return;
    }

    if (state === MODAL_STATE.ERROR) {
      renderDialog(body => {
        const banner = createEl(doc, 'div', { className: 'banner banner--error' });
        banner.appendChild(createEl(doc, 'span', {}, errorMessage || 'Unknown error.'));
        body.appendChild(banner);

        const footer = createEl(doc, 'div', { className: 'footer' });
        const settingsBtn = createEl(doc, 'button', { type: 'button', className: 'btn' }, 'Settings');
        settingsBtn.addEventListener('click', () => dispatch({ type: 'OPEN_SETTINGS' }));
        const retryBtn = createEl(doc, 'button', { type: 'button', className: 'btn btn--primary' }, 'Retry');
        retryBtn.addEventListener('click', () => {
          dispatch({ type: 'RETRY' });
          void loadData();
        });
        footer.appendChild(settingsBtn);
        footer.appendChild(retryBtn);
        body.appendChild(footer);
      }, false);
      return;
    }

    renderDialog(body => {
      if (runningEntry) {
        const banner = createEl(doc, 'div', { className: 'banner banner--running' });
        const projectName = runningEntry.project ? runningEntry.project.name : 'Timer';
        const text = `Running: ${projectName} (${formatHoursInput(runningEntry.hours)})`;
        banner.appendChild(createEl(doc, 'span', {}, text));
        const stopBtn = createEl(doc, 'button', { type: 'button', className: 'btn btn--danger' }, 'Stop');
        stopBtn.addEventListener('click', () => {
          void handleStop(runningEntry.id);
        });
        banner.appendChild(stopBtn);
        body.appendChild(banner);
      }

      if (taskEntry && !taskEntry.is_running) {
        const banner = createEl(doc, 'div', { className: 'banner banner--running' });
        const text = `Previous entry for this task: ${formatHoursInput(taskEntry.hours)}`;
        banner.appendChild(createEl(doc, 'span', {}, text));
        const restartBtn = createEl(doc, 'button', { type: 'button', className: 'btn btn--primary' }, 'Restart');
        restartBtn.addEventListener('click', () => {
          void handleRestart(taskEntry.id);
        });
        banner.appendChild(restartBtn);
        body.appendChild(banner);
      }

      const projectField = createEl(doc, 'div', { className: 'field' });
      projectField.appendChild(createEl(doc, 'label', { for: 'fah-project' }, 'Project'));
      const projectSelect = createEl(doc, 'select', { id: 'fah-project' });
      for (const proj of projects) {
        const label = proj.clientName ? `${proj.clientName} - ${proj.projectName}` : proj.projectName;
        const opt = createEl(doc, 'option', { value: String(proj.projectId) }, label);
        projectSelect.appendChild(opt);
      }
      if (taskEntry && taskEntry.project) {
        projectSelect.value = String(taskEntry.project.id);
      } else if (taskContext && taskContext.projectName) {
        const match = projects.find(
          p => p.projectName.toLowerCase() === taskContext.projectName.toLowerCase()
        );
        if (match) {
          projectSelect.value = String(match.projectId);
        } else if (lastProjectId) {
          projectSelect.value = String(lastProjectId);
        }
      } else if (lastProjectId) {
        projectSelect.value = String(lastProjectId);
      }
      projectField.appendChild(projectSelect);

      const taskField = createEl(doc, 'div', { className: 'field' });
      taskField.appendChild(createEl(doc, 'label', { for: 'fah-task' }, 'Task'));
      const taskSelect = createEl(doc, 'select', { id: 'fah-task' });
      taskField.appendChild(taskSelect);

      function populateTasks() {
        taskSelect.textContent = '';
        const selected = projects.find(p => String(p.projectId) === projectSelect.value) || projects[0];
        if (!selected) {
          return;
        }
        for (const task of selected.tasks) {
          taskSelect.appendChild(createEl(doc, 'option', { value: String(task.id) }, task.name));
        }
        if (taskEntry && taskEntry.task && String(selected.projectId) === String(taskEntry.project.id)) {
          taskSelect.value = String(taskEntry.task.id);
        } else if (lastTaskId && selected.tasks.some(t => String(t.id) === String(lastTaskId))) {
          taskSelect.value = String(lastTaskId);
        }
      }

      projectSelect.addEventListener('change', populateTasks);
      populateTasks();

      const notesField = createEl(doc, 'div', { className: 'field' });
      notesField.appendChild(createEl(doc, 'label', { for: 'fah-notes' }, 'Notes'));
      const notesInput = createEl(doc, 'textarea', { id: 'fah-notes' });
      notesInput.value = buildTaskNotes(taskContext);
      notesField.appendChild(notesInput);

      const hoursField = createEl(doc, 'div', { className: 'field' });
      hoursField.appendChild(createEl(doc, 'label', { for: 'fah-hours' }, 'Hours (leave blank to start timer)'));
      const hoursInput = createEl(doc, 'input', {
        id: 'fah-hours',
        type: 'text',
        placeholder: '0:00 or 1.5',
      });
      hoursField.appendChild(hoursInput);

      const footer = createEl(doc, 'div', { className: 'footer' });
      const cancelBtn = createEl(doc, 'button', { type: 'button', className: 'btn' }, 'Cancel');
      cancelBtn.addEventListener('click', close);
      const submitBtn = createEl(
        doc,
        'button',
        { type: 'button', className: 'btn btn--primary' },
        'Start / Log'
      );
      submitBtn.addEventListener('click', () => {
        if (!projectSelect.value || !taskSelect.value) {
          errorMessage = 'Select a Harvest project and task.';
          dispatch({ type: 'FAIL' });
          return;
        }
        void handleStartOrLog(projectSelect.value, taskSelect.value, notesInput.value, hoursInput.value);
      });
      footer.appendChild(cancelBtn);
      footer.appendChild(submitBtn);

      body.appendChild(projectField);
      body.appendChild(taskField);
      body.appendChild(notesField);
      body.appendChild(hoursField);
      body.appendChild(footer);
    });
  }

  return {
    open,
    close,
    getState: () => state,
  };
}

const TIMER_BUTTON_ID = 'harvest-asana-timer';
const SVG_NS = 'http://www.w3.org/2000/svg';

const CIRCLE_PATH =
  'M16 32.09C8.28 32.09 2 25.81 2 18.09C2 14.57 3.31 11.34 5.46 8.88L3.29 6.71C2.9 6.32 2.9 5.69 3.29 5.3C3.68 4.91 4.31 4.91 4.7 5.3L6.88 7.48C9.33 5.37 12.52 4.1 16 4.1C19.48 4.1 22.67 5.38 25.12 7.48L27.3 5.3C27.69 4.91 28.32 4.91 28.71 5.3C29.1 5.69 29.1 6.32 28.71 6.71L26.54 8.88C28.7 11.34 30 14.57 30 18.09C30 25.81 23.72 32.09 16 32.09ZM16 6.09C9.38 6.09 4 11.47 4 18.09C4 24.71 9.38 30.09 16 30.09C22.62 30.09 28 24.71 28 18.09C28 11.47 22.61 6.09 16 6.09ZM19 2H13C12.45 2 12 1.55 12 1C12 0.45 12.45 0 13 0H19C19.55 0 20 0.45 20 1C20 1.55 19.55 2 19 2Z';
const HAND_PATH =
  'M15 9C15 8.44771 15.4477 8 16 8V8C16.5523 8 17 8.44772 17 9V18C17 18.5523 16.5523 19 16 19V19C15.4477 19 15 18.5523 15 18V9Z';

function createClockSvg(doc) {
  const svg = doc.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('width', '16');
  svg.setAttribute('height', '16');
  svg.setAttribute('viewBox', '0 0 32 32');

  const group = doc.createElementNS(SVG_NS, 'g');

  const circle = doc.createElementNS(SVG_NS, 'path');
  circle.setAttribute('class', 'circle');
  circle.setAttribute('d', CIRCLE_PATH);

  const minuteHand = doc.createElementNS(SVG_NS, 'path');
  minuteHand.setAttribute('class', 'asana-minute-hand');
  minuteHand.setAttribute('d', HAND_PATH);

  const hourHand = doc.createElementNS(SVG_NS, 'path');
  hourHand.setAttribute('class', 'asana-hour-hand');
  hourHand.setAttribute('d', HAND_PATH);

  group.appendChild(circle);
  group.appendChild(minuteHand);
  group.appendChild(hourHand);
  svg.appendChild(group);
  return svg;
}

function updateTriggerButton(doc, isRunning) {
  const button = doc.getElementById(TIMER_BUTTON_ID);
  if (!button) {
    return;
  }
  button.classList.toggle('running', Boolean(isRunning));
  button.setAttribute('aria-pressed', String(Boolean(isRunning)));
}

function buildTimerButton(doc, taskPane, isRunning, onOpen) {
  const button = doc.createElement('div');
  button.id = TIMER_BUTTON_ID;
  button.role = 'button';
  button.tabIndex = 0;
  button.setAttribute('data-skip-styling', 'true');
  button.setAttribute('title', 'Track time in Harvest');
  button.setAttribute('aria-label', 'Track time in Harvest');
  button.setAttribute('aria-pressed', String(Boolean(isRunning)));
  button.classList.add(
    'harvest-timer',
    'SubtleIconButton',
    'SubtleIconButton--standardTheme',
    'TaskPaneToolbar-button',
    'ThemeableIconButtonPresentation',
    'ThemeableIconButtonPresentation--isEnabled',
    'ThemeableIconButtonPresentation--medium'
  );
  if (isRunning) {
    button.classList.add('running');
  }

  button.appendChild(createClockSvg(doc));

  const trigger = event => {
    event.preventDefault();
    event.stopPropagation();
    const context = getCurrentTaskContext(doc, window.location.href, taskPane);
    if (context) {
      onOpen(context);
    }
  };

  button.addEventListener('click', trigger);
  button.addEventListener('keydown', event => {
    if (event.key === 'Enter' || event.key === ' ') {
      trigger(event);
    }
  });

  return button;
}

let isRunning = false;

  const modal = createModalController({
    document,
    onRunningChange(running) {
      isRunning = Boolean(running);
      updateTriggerButton(document, isRunning);
    },
  });

  function addTimerToTask(taskPane) {
    const toolbar = findTaskToolbar(taskPane);
    if (!toolbar || toolbar.querySelector(`#${TIMER_BUTTON_ID}`)) {
      return;
    }

    const nativeButton = toolbar.querySelector(SELECTORS.HarvestTimer);
    if (nativeButton) {
      nativeButton.hidden = true;
      nativeButton.classList.remove('harvest-timer');
    }

    const timerButton = buildTimerButton(document, taskPane, isRunning, context => {
      void modal.open(context);
    });

    const copyLinkButton = toolbar.querySelector(SELECTORS.CopyLinkButton);
    if (copyLinkButton && copyLinkButton.parentNode) {
      copyLinkButton.parentNode.insertBefore(timerButton, copyLinkButton.nextSibling);
      return;
    }

    const toolbarControls = toolbar.querySelector(SELECTORS.ToolbarControls);
    if (!toolbarControls) {
      return;
    }
    toolbarControls.prepend(timerButton);
  }

  function addTimerIfOnTask() {
    const taskPane = findTaskPane(document);
    if (taskPane) {
      addTimerToTask(taskPane);
    }
  }

  const observer = new MutationObserver(mutationList => {
    for (const { addedNodes } of mutationList) {
      if (!addedNodes.length) {
        continue;
      }
      for (const addedNode of addedNodes) {
        if (addedNode.nodeType !== 1) {
          continue;
        }
        const matchesWrapper =
          addedNode.matches(SELECTORS.TaskWrapper) ||
          addedNode.querySelector(SELECTORS.TaskWrapper);
        if (!matchesWrapper) {
          continue;
        }
        const taskPane = addedNode.matches(SELECTORS.Task)
          ? addedNode
          : addedNode.querySelector(SELECTORS.Task);
        if (taskPane) {
          addTimerToTask(taskPane);
        }
      }
    }
  });

  function startObserver() {
    observer.observe(document.body, { childList: true, subtree: true });
    addTimerIfOnTask();
  }

  if (document.body) {
    startObserver();
  } else {
    document.addEventListener('DOMContentLoaded', startObserver);
  }

  const updateBadge = () => {
  const inboxLink = document.querySelector('.SidebarItemRow--inbox .SidebarItemRow-badge, [aria-label*="Inbox"] .Badge');
  const parsed = inboxLink ? Number.parseInt(String(inboxLink.textContent || '').trim(), 10) : 0;
  const count = Number.isFinite(parsed) && parsed > 0 ? parsed : 0;
  capataz.badge(count);
};

updateBadge();
setInterval(updateBadge, 5000);
