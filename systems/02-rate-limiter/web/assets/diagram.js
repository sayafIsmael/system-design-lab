// The architecture map: service nodes, the connections between them and moving requests.
import { h, sleep } from './dom.js';

const W = 150, H = 64;

// Simple 24x24 line icons.
const ICONS = {
  client: 'M3 5h18v11H3z M8 20h8 M12 16v4',
  web: 'M6 3h8l4 4v14H6z M14 3v4h4 M9 12h6 M9 16h6',
  gateway: 'M12 3v6 M12 9l-7 7v5 M12 9l7 7v5 M12 9v12',
  api: 'M8 7l-5 5 5 5 M16 7l5 5-5 5',
  cache: 'M13 3L5 13h6l-1 8 8-10h-6z',
  database: 'M5 6c0-4 14-4 14 0s-14 4-14 0 M5 6v12c0 4 14 4 14 0V6 M5 12c0 4 14 4 14 0',
  upstream: 'M4 5h16v5H4z M4 14h16v5H4z M8 7.5h.01 M8 16.5h.01',
};

const NODES = {
  client: { x: 16, y: 158, title: 'client', sub: 'browser · CLI', icon: 'client' },
  gateway: { x: 208, y: 158, title: 'gateway', sub: 'Traefik', icon: 'gateway' },
  web: { x: 208, y: 296, title: 'web', sub: 'nginx', icon: 'web' },
  'api-1': { x: 400, y: 70, title: 'api-1', sub: 'Go', icon: 'api' },
  'api-2': { x: 400, y: 246, title: 'api-2', sub: 'Go', icon: 'api' },
  cache: { x: 682, y: 70, title: 'cache', sub: 'Valkey', icon: 'cache' },
  database: { x: 682, y: 246, title: 'database', sub: 'PostgreSQL', icon: 'database' },
  upstream: { x: 880, y: 158, title: 'upstream', sub: 'Go · target', icon: 'upstream' },
};

const right = (n) => [NODES[n].x + W, NODES[n].y + H / 2];
const left = (n) => [NODES[n].x, NODES[n].y + H / 2];
const curve = ([x1, y1], [x2, y2]) => {
  const mid = (x1 + x2) / 2;
  return `M${x1} ${y1} C${mid} ${y1} ${mid} ${y2} ${x2} ${y2}`;
};

const EDGES = {
  'client-gateway': curve(right('client'), left('gateway')),
  'gateway-web': `M${NODES.gateway.x + W / 2} ${NODES.gateway.y + H} L${NODES.web.x + W / 2} ${NODES.web.y}`,
  'gateway-api-1': curve(right('gateway'), left('api-1')),
  'gateway-api-2': curve(right('gateway'), left('api-2')),
  'api-1-cache': curve(right('api-1'), left('cache')),
  'api-1-database': curve(right('api-1'), left('database')),
  'api-2-cache': curve(right('api-2'), left('cache')),
  'api-2-database': curve(right('api-2'), left('database')),
  // Guarded requests leave over the top and bottom, clear of the fault proxy and the data stores.
  'api-1-upstream': `M${NODES['api-1'].x + W / 2} ${NODES['api-1'].y} L${NODES['api-1'].x + W / 2} 34 Q${NODES['api-1'].x + W / 2} 14 ${NODES['api-1'].x + W / 2 + 20} 14 L${NODES.upstream.x + W / 2 - 20} 14 Q${NODES.upstream.x + W / 2} 14 ${NODES.upstream.x + W / 2} 34 L${NODES.upstream.x + W / 2} ${NODES.upstream.y}`,
  'api-2-upstream': `M${NODES['api-2'].x + W / 2} ${NODES['api-2'].y + H} L${NODES['api-2'].x + W / 2} 346 Q${NODES['api-2'].x + W / 2} 366 ${NODES['api-2'].x + W / 2 + 20} 366 L${NODES.upstream.x + W / 2 - 20} 366 Q${NODES.upstream.x + W / 2} 366 ${NODES.upstream.x + W / 2} 346 L${NODES.upstream.x + W / 2} ${NODES.upstream.y + H}`,
};

const GLYPH = { up: '●', slow: '▲', down: '✖', unknown: '○' };

export function drawDiagram(target, onSelect) {
  const nodes = Object.entries(NODES).map(([id, n]) => h('svg:g', {
    class: `node ${n.icon}`, id: `n-${id}`, transform: `translate(${n.x} ${n.y})`,
    tabindex: id === 'client' ? undefined : 0, role: id === 'client' ? undefined : 'button',
    onclick: () => id !== 'client' && onSelect(id),
    onkeydown: (e) => { if (id !== 'client' && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); onSelect(id); } },
  },
    h('svg:rect', { class: 'card', width: W, height: H, rx: 12 }),
    h('svg:circle', { class: 'halo', cx: 28, cy: H / 2, r: 18 }),
    h('svg:path', { class: 'icon', d: ICONS[n.icon], transform: `translate(16 ${H / 2 - 12})` }),
    h('svg:text', { class: 'title', x: 54, y: 28 }, n.title),
    h('svg:text', { class: 'sub', x: 54, y: 46 }, n.sub),
    id === 'client' ? null : h('svg:text', { class: 'state', x: W - 10, y: 18, 'text-anchor': 'end' }, GLYPH.unknown)));

  target.replaceChildren(h('svg:svg', {
    viewBox: '0 0 1046 380', class: 'map', role: 'group',
    'aria-label': 'Client, gateway, web file server, two API instances, control fault proxy, cache, database and the upstream service',
  },
    h('svg:g', { class: 'node proxy', id: 'n-control', tabindex: 0, role: 'button', onclick: () => onSelect('control'),
      onkeydown: (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onSelect('control'); } } },
      h('svg:rect', { class: 'card', x: 584, y: 24, width: 64, height: 332, rx: 14 }),
      h('svg:text', { class: 'title', x: 616, y: 46, 'text-anchor': 'middle' }, 'control'),
      h('svg:text', { class: 'sub', x: 616, y: 322, 'text-anchor': 'middle' }, 'fault'),
      h('svg:text', { class: 'sub', x: 616, y: 338, 'text-anchor': 'middle' }, 'proxy')),
    Object.entries(EDGES).map(([id, d]) => h('svg:path', { class: 'edge', id: `e-${id}`, d })),
    nodes,
    h('svg:g', { id: 'packets' })));
}

export function setStates(states) {
  for (const [id, state] of Object.entries(states)) {
    const node = document.getElementById(`n-${id}`);
    if (!node) continue;
    for (const name of Object.keys(GLYPH)) node.classList.toggle(name, name === state);
    const mark = node.querySelector('.state');
    if (mark) mark.textContent = GLYPH[state];
    node.setAttribute('aria-label', `${id}: ${state === 'unknown' ? 'no health check' : state}`);
  }
  // Connections into a dependency show its fault.
  for (const name of ['cache', 'database', 'upstream']) {
    document.querySelectorAll('.edge').forEach((edge) => {
      if (!edge.id.includes(name)) return;
      edge.classList.toggle('broken', states[name] === 'down');
      edge.classList.toggle('lagging', states[name] === 'slow');
    });
  }
}

export function select(id) {
  document.querySelectorAll('.map .node').forEach((n) => n.classList.toggle('picked', n.id === `n-${id}`));
}

const still = matchMedia('(prefers-reduced-motion: reduce)');

/** Moves a dot along one connection. */
export function packet(edge, duration = 450, tone = '') {
  const path = document.getElementById(`e-${edge}`);
  const layer = document.getElementById('packets');
  if (!path || !layer || still.matches || document.hidden || !path.getClientRects().length) return Promise.resolve();
  const dot = h('svg:circle', { class: `packet ${tone}`, r: 5 });
  const length = path.getTotalLength();
  layer.append(dot);
  return new Promise((resolve) => {
    const start = performance.now();
    const frame = (now) => {
      const progress = Math.max(0, Math.min(1, (now - start) / duration));
      const point = path.getPointAtLength(progress * length);
      dot.setAttribute('cx', point.x);
      dot.setAttribute('cy', point.y);
      if (progress < 1 && dot.isConnected) return requestAnimationFrame(frame);
      dot.remove();
      resolve();
    };
    requestAnimationFrame(frame);
  });
}

const light = (...ids) => ids.forEach((id) => id && document.getElementById(id)?.classList.add('on'));

let animation = 0;
/** Replays one request: lights the path and sends a dot over every hop. */
export async function animateTrace(instance, hops, onHop) {
  const run = ++animation;
  document.querySelectorAll('.map .on').forEach((el) => el.classList.remove('on'));
  light('n-client');
  for (const [edge, node] of [['client-gateway', 'gateway'], [`gateway-${instance}`, instance]]) {
    light(`e-${edge}`);
    await Promise.all([packet(edge), sleep(200)]);
    if (run !== animation) return;
    light(`n-${node}`);
  }
  for (const hop of hops) {
    // Work done inside the API, such as matching a rule, has no connection to draw.
    if (!document.getElementById(`e-${instance}-${hop.node}`)) {
      await sleep(120);
      if (run !== animation) return;
      onHop(hop);
      continue;
    }
    // Only the cache and database sit behind the fault proxy.
    const proxied = hop.node === 'cache' || hop.node === 'database';
    light(`e-${instance}-${hop.node}`, proxied ? 'n-control' : null);
    await Promise.all([packet(`${instance}-${hop.node}`, 550, hop.result === 'unavailable' || /^(5\d\d|limited)/.test(hop.result) ? 'failed' : ''), sleep(300)]);
    if (run !== animation) return;
    light(`n-${hop.node}`);
    onHop(hop);
  }
}

/** Illustrative traffic while a load test runs: more requests per second, more dots. */
let ambient = 0;
let turn = 0;
export function setTraffic(rps) {
  clearInterval(ambient);
  ambient = 0;
  if (!rps) return;
  ambient = setInterval(async () => {
    const api = turn++ % 2 ? 'api-2' : 'api-1';
    await packet('client-gateway', 350, 'load');
    await packet(`gateway-${api}`, 350, 'load');
    await packet(`${api}-cache`, 450, 'load');
  }, Math.max(90, Math.min(600, 400_000 / rps)));
}
