// Plain ES modules, no build step (ADR 0001). All text goes in through textContent.
import { lineChart, sparkline } from './charts.js';
import { animateTrace, drawDiagram, select, setStates, setTraffic } from './diagram.js';
import { $, h, sleep, table } from './dom.js';
import { drawTech } from './tech.js';

async function api(path, options = {}) {
  const response = await fetch(path, {
    ...options,
    headers: { 'content-type': 'application/json', 'x-lab': '1' },
    body: options.body && JSON.stringify(options.body),
  });
  const data = await response.json().catch(() => ({ error: `HTTP ${response.status}` }));
  return { ok: response.ok, status: response.status, data };
}

/* ---------- services, health and faults ---------- */
let faults = { cache: { mode: 'up' }, database: { mode: 'up' } };
let services = [];
let states = {};
let health = null;
let picked = 'gateway';
const seen = { 'api-1': 0, 'api-2': 0 };
const WORDS = { up: '● up', slow: '▲ slow', down: '✖ down', unknown: '○ no health check' };

function showTrace(instance, hops, title) {
  $('#hops').replaceChildren(h('li', { class: 'head' }, title));
  animateTrace(instance, hops, (hop) => $('#hops').append(h('li', {},
    h('span', { class: 'chip' }, instance), ' → ', h('span', { class: 'chip' }, hop.node),
    h('span', {}, ` ${hop.action} `), h('b', { class: hop.result === 'unavailable' ? 'error' : '' }, hop.result),
    h('span', { class: 'muted' }, ` ${hop.ms} ms`))));
}

function pick(id) {
  picked = id;
  drawServices();
}

function drawServices() {
  select(picked);
  const focused = document.activeElement?.dataset?.service;
  $('#services').replaceChildren(...services.map((s) => h('button', {
    class: `service ${states[s.id] ?? 'unknown'}${s.id === picked ? ' picked' : ''}`,
    'data-service': s.id, 'aria-pressed': String(s.id === picked), onclick: () => pick(s.id),
  },
    h('span', { class: 'name' }, s.id),
    h('span', { class: 'status' }, WORDS[states[s.id] ?? 'unknown']),
    h('span', { class: 'tech' }, s.tech),
    h('span', { class: 'role' }, s.role))));
  if (focused) $(`[data-service="${focused}"]`)?.focus();
  const s = services.find((x) => x.id === picked);
  if (s) $('#detail').replaceChildren(h('strong', {}, s.id), ` · ${s.tech}. ${s.role}. `, h('span', { class: 'muted' }, 'If it fails: '), s.onFailure);
}

async function refreshHealth() {
  const ask = () => api('/api/health').catch(() => ({ ok: false }));
  // The gateway alternates between instances, so ask more than once to hear from both.
  const [replies, state, page] = await Promise.all([
    Promise.all([ask(), ask(), ask()]),
    api('/lab/faults').catch(() => ({ ok: false })),
    fetch('/', { method: 'HEAD', cache: 'no-store' }).then((r) => r.ok, () => false),
  ]);
  if (state.ok) faults = state.data;
  const now = Date.now();
  for (const r of replies) if (r.ok) seen[r.data.instance] = now;
  health = replies.find((r) => r.ok)?.data ?? null;
  const dependency = (name) => faults[name].mode === 'down' || health?.[name] === 'down' ? 'down'
    : faults[name].mode === 'slow' ? 'slow' : health ? 'up' : 'unknown';
  states = {
    gateway: health || page ? 'up' : 'down',
    web: page ? 'up' : 'down',
    'api-1': now - seen['api-1'] < 10_000 ? 'up' : 'down',
    'api-2': now - seen['api-2'] < 10_000 ? 'up' : 'down',
    cache: dependency('cache'),
    database: dependency('database'),
    worker: 'unknown',
    control: state.ok ? 'up' : 'down',
  };
  setStates(states);
  drawServices();

  const pill = (text, tone) => h('span', { class: `pill ${tone}` }, text);
  const broken = Object.values(states).filter((s) => s === 'down' || s === 'slow').length;
  $('#health').replaceChildren(!health ? pill('system unreachable', 'bad') : broken
    ? pill(`${broken} ${broken === 1 ? 'service' : 'services'} degraded`, 'warn') : pill('all checked services up', 'good'),
    health ? pill(`clicks dropped ${health.clicksDropped}`, health.clicksDropped ? 'warn' : '') : '');
  drawFaults();
}

function drawFaults() {
  if (document.activeElement?.closest('#faults')) return;
  $('#faults').replaceChildren(...['cache', 'database'].map((target) => h('div', { class: 'fault' },
    h('strong', {}, target),
    h('div', { class: 'segmented' }, ['up', 'slow', 'down'].map((mode) => h('button', {
      class: faults[target].mode === mode ? `selected ${mode}` : '',
      'aria-pressed': String(faults[target].mode === mode),
      onclick: async (event) => {
        event.target.blur();
        await api('/lab/faults', { method: 'POST', body: { target, mode, latencyMs: 400 } });
        refreshHealth();
      },
    }, WORDS[mode]))))));
}

/* ---------- playground ---------- */
async function trace(code) {
  const { status, data } = await api(`/api/resolve/${encodeURIComponent(code)}`);
  const title = `GET /${code} → ${status}${data.cache ? ` (cache ${data.cache})` : ''}${data.error ? ` ${data.error}` : ''}`;
  showTrace(data.servedBy ?? 'api-1', data.trace ?? [], title);
}

async function loadLinks() {
  const { ok, data } = await api('/api/links');
  if (!ok) return $('#links').replaceChildren(h('tr', {}, h('td', { class: 'error' }, data.error ?? 'Unavailable')));
  $('#links').replaceChildren(...table(['Short', 'Destination', 'Clicks', ''], data.links.map((l) => [
    h('a', { href: `/${l.code}`, target: '_blank', rel: 'noopener', class: 'mono' }, `/${l.code}`),
    h('span', { class: 'mono' }, l.url),
    String(l.clicks),
    h('button', { onclick: () => trace(l.code) }, 'Trace'),
  ])));
}

$('#create').addEventListener('submit', async (event) => {
  event.preventDefault();
  const form = new FormData(event.target);
  const body = { url: form.get('url') };
  if (form.get('alias')) body.alias = form.get('alias');
  if (form.get('ttl')) body.ttlSeconds = Number(form.get('ttl'));
  const { ok, status, data } = await api('/api/links', { method: 'POST', body });
  if (!ok) return $('#result').replaceChildren(h('p', { class: 'result error' }, `${status}: ${data.error}`));
  $('#result').replaceChildren(h('div', { class: 'result' },
    h('a', { href: `/${data.code}`, target: '_blank', rel: 'noopener', class: 'mono' }, data.shortUrl),
    h('button', { onclick: () => navigator.clipboard.writeText(data.shortUrl) }, 'Copy'),
    h('button', { onclick: () => trace(data.code) }, 'Trace a redirect')));
  showTrace(data.servedBy, data.trace, 'POST /api/links → 201');
  loadLinks();
});

/* ---------- scenarios ---------- */
let scenarios = [];
const results = new Map();
let running = false;

function scenarioCard(s) {
  const r = results.get(s.id);
  const tone = !r ? 'wait' : r.pass === undefined ? 'running' : r.pass ? 'pass' : 'fail';
  const badge = !r ? '○ not run' : r.pass === undefined ? r.error ?? '… running' : r.pass ? '✔ PASS' : '✖ FAIL';
  return h('div', { class: `scenario ${tone}` },
    h('div', { class: 'bar' },
      h('strong', {}, s.title),
      h('span', { class: `badge ${tone}` }, badge),
      h('button', { disabled: running, onclick: () => runScenarios([s]) }, 'Run')),
    h('div', { class: 'muted' }, s.why),
    r?.steps && h('details', { open: !r.pass }, h('summary', {}, `${r.steps.length} ${r.steps.length === 1 ? 'check' : 'checks'}, ${r.ms} ms`),
      h('div', { class: 'scroll' }, h('table', {}, table(['Check', 'Request', 'Expected', 'Actual', ''], r.steps.map((step) => [
        step.title, h('code', {}, step.request), step.expected, step.actual,
        h('span', { class: `badge ${step.pass ? 'pass' : 'fail'}` }, step.pass ? '✔' : '✖'),
      ]))))));
}

function drawScenarios() {
  const done = [...results.values()].filter((r) => r.pass !== undefined);
  const passed = done.filter((r) => r.pass).length;
  $('#score').textContent = done.length ? `${passed} of ${done.length} run passed` : '';
  $('#progress').setAttribute('max', String(scenarios.length || 1));
  $('#progress').setAttribute('value', String(passed));
  $('#run-all').disabled = running;
  $('#scenario-list').replaceChildren(...[...new Set(scenarios.map((s) => s.group))].map((group) => h('div', {},
    h('h3', { class: 'group' }, group),
    h('div', { class: 'cards' }, scenarios.filter((s) => s.group === group).map(scenarioCard)))));
}

async function runScenarios(list) {
  running = true;
  for (const s of list) {
    results.set(s.id, {});
    drawScenarios();
    const { ok, data } = await api(`/lab/scenarios/${s.id}/run`, { method: 'POST' }).catch((e) => ({ ok: false, data: { error: e.message } }));
    results.set(s.id, ok ? data : { error: data.error });
    refreshHealth();
  }
  running = false;
  drawScenarios();
  loadLinks();
}
$('#run-all').addEventListener('click', () => runScenarios(scenarios));

/* ---------- load test ---------- */
function drawLoad(state) {
  const s = state.series;
  const total = s.reduce((n, p) => n + p.rps, 0);
  const errors = s.reduce((n, p) => n + p.errors, 0);
  const last = s.at(-1);
  const tile = (label, value, history, tone = '') => h('div', { class: `tile ${tone}` },
    h('span', { class: 'muted' }, label), h('b', {}, value.toLocaleString('en-US')), history ? sparkline(history) : null);
  $('#tiles').replaceChildren(
    tile('requests', total, s.map((p) => p.rps)),
    tile('latest req/s', last?.rps ?? 0, s.map((p) => p.rps)),
    tile('latest p95 ms', last?.p95 ?? 0, s.map((p) => p.p95)),
    tile('cache hit %', last?.hitRatio ?? 0, s.map((p) => p.hitRatio)),
    tile(errors ? '✖ errors' : 'errors', errors, s.map((p) => p.errors), errors ? 'bad' : ''));
  lineChart('#chart-rps', s, [['rps', 's1', 'req/s']], 'req/s');
  lineChart('#chart-latency', s, [['p50', 's1', 'p50'], ['p95', 's2', 'p95']], 'ms');
  $('#load-table').replaceChildren(...table(['Second', 'Req/s', 'p50 ms', 'p95 ms', 'Errors', 'Cache hit %'],
    s.map((p) => [p.t, p.rps, p.p50, p.p95, p.errors, p.hitRatio].map(String))));
}

let polling = false;
async function pollLoad() {
  if (polling) return;
  polling = true;
  let state;
  do {
    await sleep(700);
    state = (await api('/lab/load')).data;
    drawLoad(state);
    setTraffic(state.running ? state.series.at(-1)?.rps ?? 100 : 0);
    $('#traffic').hidden = !state.running;
    $('#load-form button').disabled = state.running;
  } while (state.running);
  polling = false;
  loadLinks();
}
$('#load-form').addEventListener('submit', async (event) => {
  event.preventDefault();
  const form = new FormData(event.target);
  const { ok, data } = await api('/lab/load', { method: 'POST', body: { seconds: Number(form.get('seconds')), concurrency: Number(form.get('concurrency')) } });
  if (!ok) return alert(data.error);
  pollLoad();
});

/* ---------- start ---------- */
$('#tabs').addEventListener('click', (event) => {
  const tab = event.target.dataset.tab;
  if (!tab) return;
  document.querySelectorAll('#tabs button').forEach((b) => b.classList.toggle('active', b === event.target));
  document.querySelectorAll('[data-view]').forEach((v) => (v.hidden = v.dataset.view !== tab));
  $('.diagram-panel').hidden = !['play', 'load', 'design'].includes(tab);
});

/** "client -> gateway GET /x" becomes a timeline step with its two ends as chips. */
function flowStep(text) {
  const hop = /^(\S+)\s*->\s*(\S+)\s+(.*)$/.exec(text);
  if (hop) return h('li', {}, h('span', { class: 'chip' }, hop[1]), ' → ', h('span', { class: 'chip' }, hop[2]), h('span', {}, ` ${hop[3]}`));
  const [, who, what] = /^(\S+)\s+(.*)$/.exec(text) ?? [null, '', text];
  return h('li', {}, h('span', { class: 'chip' }, who), h('span', {}, ` ${what}`));
}

drawDiagram($('#diagram'), pick);
drawTech($('#tech'));
const { data: system } = await api('/lab/system');
scenarios = system.scenarios;
services = system.manifest.services;
drawServices();
drawScenarios();
$('#summary').textContent = system.manifest.summary;
$('#flows').replaceChildren(...Object.entries(system.manifest.flows).map(([name, lines]) =>
  h('div', {}, h('h3', { class: 'group' }, name), h('ol', { class: 'timeline' }, lines.map(flowStep)))));
$('#decisions').replaceChildren(...system.manifest.decisions.map(([what, why]) => h('div', { class: 'card' }, h('strong', {}, what), h('p', { class: 'muted' }, why))));
$('#catalog').replaceChildren(...system.catalog.map((c) => h('div', { class: `card ${c.status === 'built' ? 'built' : 'planned'}` },
  h('span', { class: 'number' }, c.id.slice(0, 2)), h('strong', {}, c.name), h('p', { class: 'muted' }, c.proves),
  h('span', { class: `pill ${c.status === 'built' ? 'good' : ''}` }, c.status))));
refreshHealth();
setInterval(refreshHealth, 3000);
loadLinks();
drawLoad({ series: [] });
pollLoad();
