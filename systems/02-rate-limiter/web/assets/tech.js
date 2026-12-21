// Technology choices shown on the Design tab. Keep in step with docs/architecture.md.
import { h } from './dom.js';

const CHOICES = [
  {
    job: 'Backend services', use: 'Go',
    why: 'One language for every service and tool, compiled to small programs with simple concurrency. The limiter itself is a few hundred lines.',
    not: [['Node.js, Java, Rust', 'Repository standard is Go for every backend (ADR 0005 of system 01).']],
    revisit: 'Not planned.',
  },
  {
    job: 'Edge and load balancing', use: 'Traefik',
    why: 'Checks the health of each API, retries the other one, and sets X-Real-Ip so a client cannot pick its own bucket (ADR 0006 of system 01).',
    not: [['nginx', 'Open source nginx has no active health checks. It still serves the page files.'], ['Envoy', 'Powerful, with far more configuration than two backends need.']],
    revisit: 'Running behind a managed cloud edge.',
  },
  {
    job: 'Algorithm', use: 'Token bucket',
    why: 'Two numbers per key give a burst up to the capacity and a steady refill rate. It is easy to explain to clients with headers (ADR 0001).',
    not: [['Fixed window', 'Allows twice the limit around a window boundary.'], ['Sliding window log', 'Exact, but stores every request time for every key.'], ['Leaky bucket', 'Smooths bursts instead of allowing them.']],
    revisit: 'Clients need an exact rolling count instead of a burst allowance.',
  },
  {
    job: 'Counters', use: 'Valkey + one Lua script',
    why: 'Refill and take run atomically on the server, in one round trip, with the server clock (ADR 0002).',
    not: [['INCR + EXPIRE', 'Two commands can be separated by a crash and leave a key that never expires. It does not fit bucket arithmetic either.'], ['Counters in each API', 'The limit would multiply by the number of instances.'], ['Redis', 'Would work the same. Valkey is the openly licensed fork.']],
    revisit: 'One node is not enough: shard buckets by key across a cluster.',
  },
  {
    job: 'Rules', use: 'PostgreSQL + memory',
    why: 'Rules are durable in the database and read into memory by every API. A check never waits for the database (ADR 0004).',
    not: [['Read the rule on every check', 'Puts the database on the hot path of every request.'], ['Push with etcd or NATS', 'A good fit at larger scale. Polling a fingerprint once a second is enough here.']],
    revisit: 'Rule changes must take effect in milliseconds, or there are thousands of instances.',
  },
  {
    job: 'When counters fail', use: 'Fail open or closed, per rule',
    why: 'Most routes should stay available. A few, such as login, must not run unlimited (ADR 0003).',
    not: [['Always closed', 'Turns a cache outage into a full outage.'], ['Always open', 'Leaves the most sensitive routes unprotected.']],
    revisit: 'A local in-memory limiter as a safety net while Valkey is away.',
  },
  {
    job: 'Running it all', use: 'Docker Compose',
    why: 'One command starts everything on one machine.',
    not: [['Kubernetes', 'Solves scheduling across many machines. There is one.']],
    revisit: 'More than one host, or rolling deployments.',
  },
  {
    job: 'Web page', use: 'Plain JavaScript and SVG',
    why: 'No build step and no third-party scripts, so a strict content security policy works. The bucket gauge and charts are small SVG drawings.',
    not: [['React, Vue', 'A few views do not need a framework or a bundler.'], ['Chart libraries', 'Two line charts are short to write.']],
    revisit: 'The page grows into a real product.',
  },
];

export function drawTech(target) {
  target.replaceChildren(...CHOICES.map((c) => h('article', { class: 'card choice' },
    h('span', { class: 'muted' }, c.job),
    h('strong', { class: 'use' }, c.use),
    h('p', {}, c.why),
    h('details', {}, h('summary', {}, 'Why not something else?'),
      h('ul', {}, c.not.map(([name, reason]) => h('li', {}, h('span', { class: 'chip' }, name), ` ${reason}`)))),
    h('p', { class: 'revisit' }, h('span', { class: 'muted' }, 'Change when: '), c.revisit))));
}
