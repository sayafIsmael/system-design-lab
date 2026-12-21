// Plain ES modules, no build step (ADR 0001 of system 01). All text goes in through textContent.
import { lineChart, sparkline } from './charts.js';
import { animateTrace, drawDiagram, select, setStates, setTraffic } from './diagram.js';
import { $, h, sleep, table } from './dom.js';
import { drawTech } from './tech.js';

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
const seen = { 'api-1': 0, 'api-2': 0 };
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
  const dependency = (name) => faults[name]?.mode === 'down' || health?.[name] === 'down' ? 'down'
    : faults[name]?.mode === 'slow' ? 'slow' : health ? 'up' : 'unknown';
  states = {
    gateway: health || page ? 'up' : 'down',
    web: page ? 'up' : 'down',
    'api-1': now - seen['api-1'] < 10_000 ? 'up' : 'down',
    'api-2': now - seen['api-2'] < 10_000 ? 'up' : 'down',
    cache: dependency('cache'),
    database: dependency('database'),
    upstream: dependency('upstream'),
    control: state.ok ? 'up' : 'down',
  };
  setStates(states);
  drawServices();

  const pill = (text, tone) => h('span', { class: `pill ${tone}` }, text);
  const broken = Object.values(states).filter((s) => s === 'down' || s === 'slow').length;
  const rules = health?.rules;
  $('#health').replaceChildren(!health ? pill('system unreachable', 'bad') : broken
    ? pill(`${broken} ${broken === 1 ? 'service' : 'services'} degraded`, 'warn') : pill('all checked services up', 'good'),
    rules ? pill(rules.stale ? `${rules.count} rules, may be out of date` : `${rules.count} rules loaded`, rules.stale ? 'warn' : '') : '');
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

/* ---------- the token bucket gauge ---------- */
// After a decision the gauge keeps refilling at the rule's own rate, so the bucket is seen to recover.
let bucket = null;

function drawGauge() {
  if (!bucket) {
    return $('#gauge').replaceChildren(h('p', { class: 'muted' }, 'The bucket of the last key you check appears here.'));
  }
  const elapsed = (performance.now() - bucket.at) / 1000;
  const tokens = Math.min(bucket.capacity, bucket.tokens + elapsed * bucket.refill);
  const fill = tokens / bucket.capacity;
  const tone = bucket.bypass ? 'bypass' : tokens < 1 ? 'bad' : fill <= 0.3 ? 'warn' : 'good';
  const top = 18, bottom = 118, level = bottom - (bottom - top) * fill;
  const outline = 'M20 14 L100 14 L90 122 L30 122 Z';
  $('#gauge').replaceChildren(
    h('svg:svg', { viewBox: '0 0 120 136', class: 'bucket', role: 'img', 'aria-label': `${Math.floor(tokens)} of ${bucket.capacity} tokens` },
      h('svg:defs', {}, h('svg:clipPath', { id: 'bucket-clip' }, h('svg:path', { d: outline }))),
      h('svg:rect', { class: `water ${tone}`, x: 0, y: level, width: 120, height: 136 - level, 'clip-path': 'url(#bucket-clip)' }),
      h('svg:path', { class: 'rim', d: outline }),
      h('svg:text', { class: 'count', x: 60, y: 76, 'text-anchor': 'middle' }, bucket.bypass ? '?' : String(Math.floor(tokens)))),
    h('figcaption', {}, bucket.bypass ? 'counters unavailable' : `${Math.floor(tokens)} of ${bucket.capacity} tokens`,
      h('span', { class: 'muted' }, ` · ${bucket.key} · refills ${bucket.refill}/s`)));
}
setInterval(() => bucket && drawGauge(), 200);

/* ---------- result strips and decisions ---------- */
function cell(kind, title) {
  return h('span', { class: `cell ${kind}`, title, role: 'img', 'aria-label': title });
}

const kindOf = (status, bypass) => status === 429 ? 'limited' : status === 200 ? (bypass ? 'bypass' : 'ok') : 'failed';

function verdict(status, data, headers) {
  if (status === 200 && (data.bypass || headers.get('x-ratelimit-bypass'))) return h('b', { class: 'warn' }, '▲ 200 let through: the counter store is unavailable and this rule fails open');
  if (status === 200) return h('b', { class: 'good' }, '✔ 200 allowed');
  if (status === 429) return h('b', { class: 'error' }, `✖ 429 limited, retry in ${headers.get('retry-after') ?? '?'} s`);
  return h('b', { class: 'error' }, `✖ ${status} ${data.error ?? ''}`);
}

function headerTable(headers) {
  const names = ['X-RateLimit-Rule', 'X-RateLimit-Limit', 'X-RateLimit-Remaining', 'X-RateLimit-Reset', 'Retry-After', 'X-RateLimit-Bypass', 'X-Served-By'];
  const rows = names.filter((n) => headers.get(n) !== null).map((n) => [h('code', {}, n), h('code', {}, headers.get(n))]);
  return rows.length ? h('div', { class: 'scroll' }, h('table', { class: 'kv' }, table(['Header', 'Value'], rows))) : null;
}

let busy = false;
function lock(form, on) {
  busy = on;
  form.querySelectorAll('button').forEach((b) => (b.disabled = on));
}

/* ---------- ask the limiter ---------- */
function applyDecision(r, key) {
  const d = r.data;
  if (d.rule) {
    bucket = {
      key, capacity: d.rule.capacity, refill: d.rule.refillPerSec, at: performance.now(),
      tokens: d.bypass ? 0 : d.remaining ?? 0, bypass: !!d.bypass,
    };
    drawGauge();
  }
}

async function askOnce(key, route, tokens, { trace = true } = {}) {
  const r = await api('/api/check', { method: 'POST', body: { key, route, tokens } });
  applyDecision(r, key);
  if (trace && r.data.trace) showTrace(r.data.servedBy ?? 'api-1', r.data.trace, `POST /api/check ${route} → ${r.status}`);
  return r;
}

function showDecision(r) {
  $('#check-result').replaceChildren(h('div', { class: 'result' }, verdict(r.status, r.data, r.headers),
    h('span', { class: 'muted' }, `${r.ms.toFixed(0)} ms through the gateway`)), headerTable(r.headers) ?? '');
}

$('#check-form').addEventListener('submit', async (event) => {
  event.preventDefault();
  const form = event.target;
  const data = new FormData(form);
  const [key, route, tokens] = [data.get('key'), data.get('route'), Number(data.get('tokens'))];
  lock(form, true);
  try {
    if (event.submitter?.dataset.action === 'burst') {
      const count = Math.max(2, Math.min(100, Number(data.get('count'))));
      $('#check-strip').replaceChildren();
      let allowed = 0, limited = 0, last;
      for (let i = 0; i < count; i++) {
        const r = await askOnce(key, route, tokens, { trace: i === 0 });
        last = r;
        if (r.status === 200) allowed++;
        if (r.status === 429) limited++;
        $('#check-strip').append(cell(kindOf(r.status, r.data.bypass), `#${i + 1}: ${r.status}`));
        await sleep(35);
      }
      showDecision(last);
      $('#check-result').prepend(h('p', {}, `${count} requests: `, h('b', { class: 'good' }, `${allowed} allowed`), ', ', h('b', { class: 'error' }, `${limited} limited`),
        '. The last answer:'));
    } else {
      $('#check-strip').replaceChildren();
      const r = await askOnce(key, route, tokens);
      $('#check-strip').append(cell(kindOf(r.status, r.data.bypass), `${r.status}`));
      showDecision(r);
    }
  } finally {
    lock(form, false);
  }
});

/* ---------- guard a service ---------- */
async function guardOnce(path, apiKey) {
  const headers = apiKey ? { 'x-api-key': apiKey } : {};
  const r = await api(path, { headers });
  // The answer comes from the upstream, so the hops are rebuilt from what the headers say.
  const instance = r.headers.get('x-served-by') ?? 'api-1';
  const rule = r.headers.get('x-ratelimit-rule');
  const bypass = r.headers.get('x-ratelimit-bypass');
  const hops = [{ node: 'api', action: 'match rule', result: rule ?? 'none' }];
  if (rule && r.status !== 400 && r.status !== 503) {
    hops.push({
      node: 'cache', action: 'EVALSHA token_bucket',
      result: bypass ? 'unavailable' : r.status === 429 ? `limited, retry in ${r.headers.get('retry-after')}s` : `allowed, ${r.headers.get('x-ratelimit-remaining')} left`,
    });
  } else if (r.status === 503) hops.push({ node: 'cache', action: 'EVALSHA token_bucket', result: 'unavailable' });
  if (r.status !== 429 && r.status !== 400 && r.status !== 503) hops.push({ node: 'upstream', action: `GET ${path.replace(/^\/gw/, '') || '/'}`, result: String(r.status) });
  return { r, instance, hops };
}

function showGuard({ r, instance, hops }, path) {
  showTrace(instance, hops, `GET ${path} → ${r.status}`);
  $('#guard-result').replaceChildren(h('div', { class: 'result' }, verdict(r.status, r.data, r.headers),
    h('span', { class: 'muted' }, r.status === 200 ? 'answered by the upstream service' : r.status === 429 ? 'the upstream was never called' : '')),
  headerTable(r.headers) ?? '', h('h3', {}, 'Body'), h('pre', {}, JSON.stringify(r.data, null, 2)));
}

$('#guard-form').addEventListener('submit', async (event) => {
  event.preventDefault();
  const form = event.target;
  const data = new FormData(form);
  const path = data.get('path');
  if (!path.startsWith('/gw')) return $('#guard-result').replaceChildren(h('p', { class: 'error' }, 'The path must start with /gw'));
  lock(form, true);
  try {
    $('#guard-strip').replaceChildren();
    const times = event.submitter?.dataset.action === 'burst' ? 25 : 1;
    let last;
    for (let i = 0; i < times; i++) {
      last = await guardOnce(path, data.get('apiKey'));
      $('#guard-strip').append(cell(kindOf(last.r.status, last.r.headers.get('x-ratelimit-bypass')), `#${i + 1}: ${last.r.status}`));
      if (times > 1) await sleep(35);
    }
    showGuard(last, path);
  } finally {
    lock(form, false);
  }
});

/* ---------- rules ---------- */
async function loadRules() {
  const { ok, data } = await api('/api/rules');
  if (!ok) return $('#rules-table').replaceChildren(h('tr', {}, h('td', { class: 'error' }, data.error ?? 'Unavailable')));
  const form = $('#rule-form');
  $('#rules-table').replaceChildren(...table(['Name', 'Route', 'Per', 'Burst', 'Refill / s', 'If counters fail', ''], data.rules.map((rule) => [
    h('strong', {}, rule.name),
    h('code', {}, rule.routePattern),
    rule.keyType,
    String(rule.capacity),
    String(rule.refillPerSec),
    rule.failMode,
    h('span', { class: 'actions' },
      h('button', { onclick: () => { for (const [k, v] of Object.entries(rule)) if (form.elements[k]) form.elements[k].value = v; form.scrollIntoView({ block: 'center' }); } }, 'Edit'),
      h('button', {
        disabled: rule.name === 'default', title: rule.name === 'default' ? 'The default rule cannot be deleted' : '',
        onclick: async () => {
          const r = await api(`/api/rules/${rule.id}`, { method: 'DELETE' });
          $('#rule-result').replaceChildren(h('p', { class: r.ok ? 'good' : 'error' }, r.ok ? `Deleted ${rule.name}` : `${r.status}: ${r.data.error}`));
          loadRules();
        },
      }, 'Delete')),
  ])));
}

$('#rule-form').addEventListener('submit', async (event) => {
  event.preventDefault();
  const data = new FormData(event.target);
  const body = {
    name: data.get('name'), keyType: data.get('keyType'), routePattern: data.get('routePattern'),
    capacity: Number(data.get('capacity')), refillPerSec: Number(data.get('refillPerSec')), failMode: data.get('failMode'),
  };
  const r = await api('/api/rules', { method: 'POST', body });
  $('#rule-result').replaceChildren(r.ok
    ? h('p', { class: 'good' }, r.status === 201 ? `Created ${body.name}. Both instances use it within a second.` : `Updated ${body.name}.`)
    : h('p', { class: 'error' }, `${r.status}: ${r.data.error}`));
  loadRules();
  refreshHealth();
});
$('#rules-refresh').addEventListener('click', loadRules);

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
  loadRules();
}
$('#run-all').addEventListener('click', () => runScenarios(scenarios));

/* ---------- load test ---------- */
let hitLabel = 'limited %';
function drawLoad(state) {
  hitLabel = state.hitLabel || hitLabel;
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
    tile(hitLabel, last?.hitRatio ?? 0, s.map((p) => p.hitRatio)),
    tile(errors ? '✖ errors' : 'errors', errors, s.map((p) => p.errors), errors ? 'bad' : ''));
  lineChart('#chart-rps', s, [['rps', 's1', 'req/s']], 'req/s');
  lineChart('#chart-latency', s, [['p50', 's1', 'p50'], ['p95', 's2', 'p95']], 'ms');
  $('#load-table').replaceChildren(...table(['Second', 'Req/s', 'p50 ms', 'p95 ms', 'Errors', hitLabel],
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
  loadRules();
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
  if (tab === 'rules') loadRules();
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
drawGauge();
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
drawLoad({ series: [] });
pollLoad();
