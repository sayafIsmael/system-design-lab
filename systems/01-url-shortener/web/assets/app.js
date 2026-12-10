// Plain ES modules, no build step (ADR 0001). All text goes in through textContent.
const $ = (selector) => document.querySelector(selector);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function h(tag, props = {}, ...children) {
  const el = tag.startsWith('svg:')
    ? document.createElementNS('http://www.w3.org/2000/svg', tag.slice(4))
    : document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (key.startsWith('on')) el.addEventListener(key.slice(2), value);
    else if (value !== undefined && value !== false) el.setAttribute(key, value);
  }
  el.append(...children.flat(Infinity).filter((c) => c !== null && c !== undefined));
  return el;
}

async function api(path, options = {}) {
  const response = await fetch(path, {
    ...options,
    headers: { 'content-type': 'application/json', 'x-lab': '1' },
    body: options.body && JSON.stringify(options.body),
  });
  const data = await response.json().catch(() => ({ error: `HTTP ${response.status}` }));
  return { ok: response.ok, status: response.status, data };
}

const table = (head, rows) => [
  h('tr', {}, head.map((c) => h('th', {}, c))),
  ...rows.map((r) => h('tr', {}, r.map((c) => h('td', {}, c)))),
];

/* ---------- request path diagram ---------- */
const NODES = {
  client: [10, 70, 'client'], gateway: [150, 70, 'gateway'], 'api-1': [310, 25, 'api-1'], 'api-2': [310, 115, 'api-2'],
  cache: [490, 25, 'cache'], database: [490, 115, 'database'], worker: [660, 70, 'worker'],
};
const EDGES = [['client', 'gateway'], ['gateway', 'api-1'], ['gateway', 'api-2'], ['api-1', 'cache'], ['api-1', 'database'],
  ['api-2', 'cache'], ['api-2', 'database'], ['cache', 'worker'], ['worker', 'database']];
const W = 110, H = 40;

function drawDiagram() {
  const mid = (n) => [NODES[n][0] + W / 2, NODES[n][1] + H / 2];
  $('#diagram').replaceChildren(h('svg:svg', { viewBox: '0 0 780 180', role: 'img', 'aria-label': 'Client, gateway, two API instances, cache, database and worker' },
    EDGES.map(([a, b]) => {
      const [x1, y1] = mid(a), [x2, y2] = mid(b);
      return h('svg:line', { class: 'edge', id: `e-${a}-${b}`, x1, y1, x2, y2 });
    }),
    Object.entries(NODES).map(([id, [x, y, label]]) => h('svg:g', { class: 'node', id: `n-${id}` },
      h('svg:rect', { x, y, width: W, height: H, rx: 8 }),
      h('svg:text', { x: x + W / 2, y: y + 24, 'text-anchor': 'middle' }, label))),
  ));
}

let animation = 0;
async function showTrace(instance, hops, title) {
  const run = ++animation;
  document.querySelectorAll('.on').forEach((el) => el.classList.remove('on'));
  $('#hops').replaceChildren(h('li', {}, title));
  const light = (...ids) => ids.forEach((id) => document.getElementById(id)?.classList.add('on'));
  light('n-client');
  await sleep(200);
  light('e-client-gateway', 'n-gateway');
  await sleep(200);
  light(`e-gateway-${instance}`, `n-${instance}`);
  for (const hop of hops) {
    await sleep(350);
    if (run !== animation) return;
    const node = hop.node === 'queue' ? 'cache' : hop.node;
    light(`e-${instance}-${node}`, `n-${node}`);
    $('#hops').append(h('li', {}, `${instance} → ${node}: ${hop.action} = ${hop.result} (${hop.ms} ms)`));
  }
}

/* ---------- health and faults ---------- */
let faults = { cache: { mode: 'up' }, database: { mode: 'up' } };
async function refreshHealth() {
  const [health, state] = await Promise.all([
    api('/api/health').catch(() => ({ ok: false })),
    api('/lab/faults').catch(() => ({ ok: false })),
  ]);
  if (state.ok) faults = state.data;
  const pill = (text, tone) => h('span', { class: `pill ${tone}` }, text);
  if (!health.ok) return $('#health').replaceChildren(pill('system unreachable', 'bad'));
  const d = health.data;
  $('#health').replaceChildren(
    pill(`served by ${d.instance}`, 'good'),
    ...['cache', 'database'].map((k) => {
      const mode = faults[k].mode;
      const down = d[k] === 'down' || mode === 'down';
      return pill(`${k} ${down ? 'down' : mode === 'slow' ? 'slow' : 'up'}`, down ? 'bad' : mode === 'slow' ? 'warn' : 'good');
    }),
    pill(`clicks dropped ${d.clicksDropped}`, d.clicksDropped ? 'warn' : 'good'),
  );
  for (const k of ['cache', 'database']) {
    const node = $(`#n-${k}`);
    node.classList.toggle('down', faults[k].mode === 'down');
    node.classList.toggle('slow', faults[k].mode === 'slow');
    node.querySelector('text').textContent = faults[k].mode === 'up' ? k : `${k} (${faults[k].mode})`;
  }
  drawFaults();
}

function drawFaults() {
  if (document.activeElement?.closest('#faults')) return;
  $('#faults').replaceChildren(...['cache', 'database'].map((target) => h('div', { class: 'fault' },
    h('strong', {}, target),
    ['up', 'slow', 'down'].map((mode) => h('button', {
      class: faults[target].mode === mode ? 'selected' : '',
      'aria-pressed': String(faults[target].mode === mode),
      onclick: async (event) => {
        event.target.blur();
        await api('/lab/faults', { method: 'POST', body: { target, mode, latencyMs: 400 } });
        refreshHealth();
      },
    }, mode)))));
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

function drawScenarios() {
  const done = [...results.values()].filter((r) => r.pass !== undefined);
  $('#score').textContent = done.length ? `${done.filter((r) => r.pass).length} of ${done.length} passed` : '';
  $('#run-all').disabled = running;
  $('#scenario-list').replaceChildren(...scenarios.map((s) => {
    const r = results.get(s.id);
    const badge = !r ? ['wait', 'not run'] : r.pass === undefined ? ['wait', r.error ?? 'running…'] : r.pass ? ['pass', '✔ PASS'] : ['fail', '✖ FAIL'];
    return h('div', { class: 'scenario' },
      h('div', { class: 'bar' },
        h('strong', {}, s.title),
        h('span', { class: 'pill' }, s.group),
        h('span', { class: `badge ${badge[0]}` }, badge[1]),
        h('button', { disabled: running, onclick: () => runScenarios([s]) }, 'Run')),
      h('div', { class: 'muted' }, s.why),
      r?.steps && h('details', { open: !r.pass }, h('summary', {}, `${r.steps.length} ${r.steps.length === 1 ? 'check' : 'checks'}, ${r.ms} ms`),
        h('div', { class: 'scroll' }, h('table', {}, table(['Check', 'Request', 'Expected', 'Actual', ''], r.steps.map((step) => [
          step.title, h('code', {}, step.request), step.expected, step.actual,
          h('span', { class: `badge ${step.pass ? 'pass' : 'fail'}` }, step.pass ? '✔' : '✖'),
        ]))))));
  }));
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
function lineChart(target, series, keys) {
  const width = 760, height = 180, left = 52, bottom = 22, top = 8;
  const max = Math.max(1, ...series.flatMap((p) => keys.map(([k]) => p[k])));
  const x = (i) => left + (i / Math.max(1, series.length - 1)) * (width - left - 12);
  const y = (v) => top + (1 - v / max) * (height - top - bottom);
  const tip = h('div', { class: 'tip' }, series.length ? 'Hover the chart for values.' : 'No data yet.');
  const svg = h('svg:svg', { viewBox: `0 0 ${width} ${height}`, role: 'img', 'aria-label': keys.map(([, , name]) => name).join(' and ') },
    [0, 0.5, 1].map((f) => [
      h('svg:line', { class: 'grid', x1: left, x2: width - 12, y1: y(max * f), y2: y(max * f) }),
      h('svg:text', { x: left - 8, y: y(max * f) + 4, 'text-anchor': 'end' }, String(Math.round(max * f * 10) / 10))]),
    series.length ? h('svg:text', { x: left, y: height - 6 }, '1 s') : null,
    series.length ? h('svg:text', { x: width - 12, y: height - 6, 'text-anchor': 'end' }, `${series.length} s`) : null,
    keys.map(([key, cls]) => [
      h('svg:polyline', { class: `line ${cls}`, points: series.map((p, i) => `${x(i)},${y(p[key])}`).join(' ') }),
      series.length ? h('svg:circle', { class: cls, r: 4, cx: x(series.length - 1), cy: y(series.at(-1)[key]) }) : null]));
  svg.addEventListener('mousemove', (event) => {
    if (!series.length) return;
    const box = svg.getBoundingClientRect();
    const px = ((event.clientX - box.left) / box.width) * width;
    const i = Math.max(0, Math.min(series.length - 1, Math.round(((px - left) / (width - left - 12)) * (series.length - 1))));
    tip.textContent = `second ${series[i].t}: ${keys.map(([k, , name]) => `${name} ${series[i][k]}`).join(', ')}`;
  });
  $(target).replaceChildren(svg, tip);
}

function drawLoad(state) {
  const s = state.series;
  const total = s.reduce((n, p) => n + p.rps, 0);
  const last = s.at(-1);
  const tile = (label, value) => h('div', { class: 'tile' }, h('span', { class: 'muted' }, label), h('b', {}, String(value)));
  $('#tiles').replaceChildren(
    tile('requests', total), tile('latest req/s', last?.rps ?? 0), tile('latest p95 ms', last?.p95 ?? 0),
    tile('cache hit %', last?.hitRatio ?? 0), tile('errors', s.reduce((n, p) => n + p.errors, 0)));
  lineChart('#chart-rps', s, [['rps', 's1', 'req/s']]);
  lineChart('#chart-latency', s, [['p50', 's1', 'p50'], ['p95', 's2', 'p95']]);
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

drawDiagram();
const { data: system } = await api('/lab/system');
scenarios = system.scenarios;
drawScenarios();
$('#flows').replaceChildren(...Object.entries(system.manifest.flows).flatMap(([name, lines]) => [h('h3', {}, name), h('pre', {}, lines.join('\n'))]));
$('#decisions').replaceChildren(...table(['Decision', 'Why'], system.manifest.decisions));
$('#catalog').replaceChildren(...table(['#', 'System', 'Proves', 'Status'], system.catalog.map((c) => [
  c.id.slice(0, 2), c.name, c.proves, h('span', { class: `pill ${c.status === 'built' ? 'good' : ''}` }, c.status),
])));
refreshHealth();
setInterval(refreshHealth, 3000);
loadLinks();
drawLoad({ series: [] });
pollLoad();
