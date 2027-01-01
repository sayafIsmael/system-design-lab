// Plain ES modules, no build step. All text goes in through textContent.
import { lineChart } from './charts.js';
import { animateTrace, drawDiagram, select, setStates, setTraffic } from './diagram.js';
import { $, h, table } from './dom.js';

async function api(path, options = {}) {
  const started = performance.now();
  const response = await fetch(path, {
    ...options,
    headers: { 'content-type': 'application/json', 'x-lab': '1', ...options.headers },
    body: options.body && JSON.stringify(options.body),
  });
  const text = await response.text();
  let data = {};
  try { data = text ? JSON.parse(text) : {}; } catch { data = { error: `HTTP ${response.status}` }; }
  return { ok: response.ok, status: response.status, data, headers: response.headers, ms: performance.now() - started };
}

/* ---------- services, health and faults ---------- */
let faults = { cache: { mode: 'up' }, database: { mode: 'up' } };
let services = [];
let states = {};
let health = null;
let picked = 'gateway';
const seen = { 'chat-1': 0, 'chat-2': 0 };
const WORDS = { up: '● up', slow: '▲ slow', down: '✖ down', unknown: '○ no health check' };

function showTrace(instance, hops, title) {
  $('#hops').replaceChildren(h('li', { class: 'head' }, title));
  animateTrace(instance, hops, (hop) => $('#hops').append(h('li', {},
    h('span', { class: 'chip' }, instance), ' → ', h('span', { class: 'chip' }, hop.node),
    h('span', {}, ` ${hop.action} `), h('b', { class: hop.result === 'unavailable' ? 'error' : '' }, hop.result),
    hop.ms === undefined ? null : h('span', { class: 'muted' }, ` ${hop.ms} ms`))));
}

function pick(id) {
  picked = id;
  drawServices();
}

function drawServices() {
  select(picked);
  $('#services').replaceChildren(...services.map((s) => h('button', {
    class: `service ${states[s.id] ?? 'unknown'}${s.id === picked ? ' picked' : ''}`,
    'data-service': s.id, 'aria-pressed': String(s.id === picked), onclick: () => pick(s.id),
  },
    h('span', { class: 'name' }, s.id),
    h('span', { class: 'status' }, WORDS[states[s.id] ?? 'unknown']),
    h('span', { class: 'tech' }, s.tech),
    h('span', { class: 'role' }, s.role))));
  const s = services.find((x) => x.id === picked);
  if (s) $('#detail').replaceChildren(h('strong', {}, s.id), ` · ${s.tech}. ${s.role}. `, h('span', { class: 'muted' }, 'If it fails: '), s.onFailure);
}

async function refreshHealth() {
  const ask = () => api('/api/health').catch(() => ({ ok: false }));
  const [replies, state, page] = await Promise.all([
    Promise.all([ask(), ask(), ask()]),
    api('/lab/faults').catch(() => ({ ok: false })),
    fetch('/', { method: 'HEAD', cache: 'no-store' }).then((r) => r.ok, () => false),
  ]);
  if (state.ok) faults = state.data;
  const now = Date.now();
  for (const r of replies) if (r.ok) seen[r.data.instance] = now;
  health = replies.find((r) => r.ok)?.data ?? null;
  const dependency = (name) => faults[name]?.mode === 'down' || health?.[name] === 'down' ? 'down'
    : faults[name]?.mode === 'slow' ? 'slow' : health ? 'up' : 'unknown';
  states = {
    gateway: health || page ? 'up' : 'down',
    web: page ? 'up' : 'down',
    'chat-1': now - seen['chat-1'] < 10_000 ? 'up' : 'down',
    'chat-2': now - seen['chat-2'] < 10_000 ? 'up' : 'down',
    cache: dependency('cache'),
    database: dependency('database'),
    control: state.ok ? 'up' : 'down',
  };
  setStates(states);
  drawServices();
  $('#health').replaceChildren(
    h('span', { class: `pill ${states.database === 'up' ? 'ok' : 'down'}` }, `database: ${states.database}`),
    h('span', { class: `pill ${states.cache === 'up' ? 'ok' : 'down'}` }, `cache: ${states.cache}`),
    h('span', { class: 'pill' }, `ws: ${health?.connections ?? 0}`),
  );
  $('#faults-status').textContent = `cache: ${faults.cache?.mode ?? 'unknown'} · database: ${faults.database?.mode ?? 'unknown'}`;
}

/* ---------- two-pane WebSocket playground ---------- */
const CONV_ID = 'conv_alice_bob';
const sockets = {};
const seenSeqs = { alice: new Set(), bob: new Set() };

function appendMessage(user, msg) {
  const set = seenSeqs[user];
  if (set.has(msg.seq)) return;
  set.add(msg.seq);
  const feed = $(`#${user}-feed`);
  const mine = msg.senderId === user;
  feed.append(h('div', { style: `margin:4px 0;text-align:${mine ? 'right' : 'left'}` },
    h('span', { class: 'chip' }, `#${msg.seq} ${msg.senderId}`), ' ',
    h('span', {}, msg.body)));
  feed.scrollTop = feed.scrollHeight;
}

function connectSocket(user) {
  if (sockets[user]) {
    sockets[user].close();
  }
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  const ws = new WebSocket(`${proto}//${location.host}/ws?user=${encodeURIComponent(user)}`);
  sockets[user] = ws;
  $(`#${user}-status`).textContent = 'connecting…';

  ws.onmessage = (event) => {
    let data = {};
    try { data = JSON.parse(event.data); } catch { return; }
    if (data.type === 'connected') {
      $(`#${user}-status`).textContent = `online on ${data.instance}`;
    } else if (data.type === 'message' && data.message?.conversationId === CONV_ID) {
      appendMessage(user, data.message);
    }
  };
  ws.onclose = () => {
    $(`#${user}-status`).textContent = 'disconnected';
  };
}

async function catchUp() {
  const res = await api(`/api/conversations/${CONV_ID}/messages?user=alice&limit=100`);
  if (!res.ok) return;
  for (const m of res.data.messages ?? []) {
    appendMessage('alice', m);
    appendMessage('bob', m);
  }
}

async function sendFrom(user, body) {
  const res = await api('/api/messages', {
    method: 'POST',
    body: {
      conversationId: CONV_ID,
      sender: user,
      body,
      clientMsgId: `${user}-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
    },
  });
  const inst = health?.instance ?? 'chat-1';
  showTrace(inst, [
    { node: 'database', action: 'tx seq + insert', result: res.ok ? 'persisted' : 'unavailable', ms: Math.round(res.ms) },
    { node: 'cache', action: 'PUBLISH chat:events', result: states.cache === 'up' ? 'fanned out' : 'unavailable' },
  ], `Send message as ${user}`);
  if (res.ok) {
    appendMessage('alice', res.data);
    appendMessage('bob', res.data);
  }
}

/* ---------- tabs, scenarios, load ---------- */
function setupTabs() {
  for (const btn of document.querySelectorAll('#tabs button')) {
    btn.onclick = () => {
      for (const b of document.querySelectorAll('#tabs button')) b.classList.toggle('active', b === btn);
      for (const view of document.querySelectorAll('[data-view]')) view.hidden = view.dataset.view !== btn.dataset.tab;
    };
  }
}

async function runScenario(id, card) {
  card.querySelector('.sc-status').textContent = 'running…';
  const res = await api(`/lab/scenarios/${id}/run`, { method: 'POST' });
  const pass = res.ok && res.data.pass;
  card.querySelector('.sc-status').textContent = pass ? `PASS (${res.data.ms} ms)` : 'FAIL';
  const stepsEl = card.querySelector('.sc-steps');
  stepsEl.replaceChildren(...(res.data.steps ?? []).map((s) => h('li', {},
    h('b', { class: s.pass ? '' : 'error' }, s.pass ? '✓ ' : '✗ '),
    s.title, ' — ', h('span', { class: 'muted' }, `${s.expected} (got ${s.actual})`))));
}

function drawScenarios(scenarios) {
  const list = $('#scenarios-list');
  const cards = [];
  for (const sc of scenarios) {
    const btn = h('button', {}, 'Run');
    const card = h('div', { class: 'panel', style: 'margin:8px 0' },
      h('div', { class: 'bar' },
        h('div', {}, h('span', { class: 'chip' }, sc.group), ' ', h('strong', {}, sc.title)),
        h('div', {}, h('span', { class: 'sc-status muted', style: 'margin-right:8px' }, ''), btn)),
      h('p', { class: 'muted' }, sc.why),
      h('ul', { class: 'sc-steps' }));
    btn.onclick = () => runScenario(sc.id, card);
    cards.push({ id: sc.id, card });
    list.append(card);
  }
  $('#run-all').onclick = async () => {
    for (const c of cards) await runScenario(c.id, c.card);
  };
}

async function init() {
  setupTabs();
  const sys = await api('/lab/system');
  if (sys.ok) {
    const m = sys.data.manifest;
    services = m.services;
    $('#summary').textContent = m.summary;
    drawDiagram($('#diagram'), m.architecture);
    drawServices();
    drawScenarios(sys.data.scenarios ?? []);
    $('#decisions').replaceChildren(...(m.decisions ?? []).map(([k, v]) => h('p', {}, h('strong', {}, k), ': ', v)));
    $('#flows').replaceChildren(...Object.entries(m.flows ?? {}).map(([name, steps]) =>
      h('div', { style: 'margin-bottom:12px' }, h('strong', {}, name), h('pre', {}, steps.join('\n')))));
    table($('#catalog-table'), ['ID', 'Name', 'Proves', 'Status'],
      (sys.data.catalog ?? []).map((c) => [c.id, c.name, c.proves, c.status]));
  }

  $('#alice-form').onsubmit = async (e) => {
    e.preventDefault();
    const input = e.target.elements.body;
    const text = input.value.trim();
    if (!text) return;
    input.value = '';
    await sendFrom('alice', text);
  };
  $('#bob-form').onsubmit = async (e) => {
    e.preventDefault();
    const input = e.target.elements.body;
    const text = input.value.trim();
    if (!text) return;
    input.value = '';
    await sendFrom('bob', text);
  };
  $('#btn-reconnect').onclick = () => { connectSocket('alice'); connectSocket('bob'); };
  $('#btn-refresh').onclick = catchUp;

  $('#presence-form').onsubmit = async (e) => {
    e.preventDefault();
    const user = e.target.elements.user.value.trim();
    const res = await api(`/api/presence/${encodeURIComponent(user)}`);
    $('#presence-result').textContent = res.ok
      ? `${res.data.user}: ${res.data.online ? `online (${res.data.instance})` : 'offline'}`
      : `Error ${res.status}: ${res.data.error}`;
  };

  for (const btn of document.querySelectorAll('[data-fault]')) {
    btn.onclick = async () => {
      const [target, mode] = btn.dataset.fault.split(':');
      await api('/lab/faults', { method: 'POST', body: { target, mode, latencyMs: 400 } });
      await refreshHealth();
    };
  }

  let loadTimer = null;
  $('#load-form').onsubmit = async (e) => {
    e.preventDefault();
    const rps = Number(e.target.elements.rps.value);
    const seconds = Number(e.target.elements.seconds.value);
    await api('/lab/load/start', { method: 'POST', body: { rps, seconds } });
    setTraffic(true);
    clearInterval(loadTimer);
    loadTimer = setInterval(async () => {
      const st = await api('/lab/load/status');
      if (!st.ok) return;
      const d = st.data;
      $('#load-stats').textContent = `sent=${d.sent ?? 0} · rps=${Math.round(d.rps ?? 0)} · p95=${Math.round(d.p95Ms ?? 0)}ms · errors=${d.errors ?? 0}`;
      if (Array.isArray(d.series)) lineChart($('#load-chart'), d.series);
      if (!d.running) { clearInterval(loadTimer); setTraffic(false); }
    }, 500);
  };
  $('#load-stop').onclick = async () => {
    await api('/lab/load/stop', { method: 'POST' });
    setTraffic(false);
  };

  await refreshHealth();
  await catchUp();
  connectSocket('alice');
  connectSocket('bob');
  setInterval(refreshHealth, 3000);
}

init();
