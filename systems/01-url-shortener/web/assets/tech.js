// Technology choices shown on the Design tab. Keep in step with docs/architecture.md.
import { h } from './dom.js';

const CHOICES = [
  {
    job: 'Backend services', use: 'Go',
    why: 'One language for every service and tool, compiled to small programs with simple concurrency.',
    not: [['Node.js', 'The first version used it. Replaced by project decision (ADR 0005).'], ['Java, .NET', 'Would work; a heavier runtime for services this small.'], ['Rust', 'Fast, but slower to write and read for this teaching code.']],
    revisit: 'Not planned.',
  },
  {
    job: 'Edge and load balancing', use: 'Traefik',
    why: 'Checks the health of each API, retries the other one, and is configured from two short files. Chosen by project decision (ADR 0006).',
    not: [['nginx', 'Open source nginx has no active health checks. It still serves the page files.'], ['Envoy', 'Powerful, with far more configuration than two backends need.'], ['Cloud load balancer', 'The lab must run on one PC.']],
    revisit: 'Running behind a managed cloud edge. Today it costs about twice the CPU of nginx.',
  },
  {
    job: 'Cache, rate limit, click queue', use: 'Valkey',
    why: 'One server covers three jobs: key lookups, atomic scripts and streams.',
    not: [['Redis', 'Would work the same. Valkey is the openly licensed fork.'], ['Memcached', 'No streams or scripts.'], ['In-process cache', 'Not shared, so each API would limit and cache on its own.']],
    revisit: 'One node is no longer enough: add replicas.',
  },
  {
    job: 'Source of truth', use: 'PostgreSQL',
    why: 'A unique constraint settles alias races, and a sequence gives codes that never collide.',
    not: [['MySQL', 'Would work too.'], ['Cassandra, DynamoDB', 'Built for scale this lab does not have, and uniqueness takes more care.'], ['MongoDB', 'The data is two simple tables.']],
    revisit: 'Storage approaches the estimated 3 TB: partition or shard.',
  },
  {
    job: 'Click events', use: 'Valkey Streams',
    why: 'Consumer groups with acknowledgement, and no extra system to run.',
    not: [['Kafka', 'A durable log for many consumers. Here there is one.'], ['RabbitMQ', 'Another server for the same single queue.'], ['Write during redirect', 'Every redirect would wait for the database.']],
    revisit: 'Clicks must never be lost, need replay, or gain more consumers.',
  },
  {
    job: 'Running it all', use: 'Docker Compose',
    why: 'One command starts everything on one machine.',
    not: [['Kubernetes', 'Solves scheduling across many machines. There is one.'], ['Installing by hand', 'Different on every computer.']],
    revisit: 'More than one host, or rolling deployments.',
  },
  {
    job: 'Web page', use: 'Plain JavaScript and SVG',
    why: 'No build step and no third-party scripts, so a strict content security policy works.',
    not: [['React, Vue', 'A few views do not need a framework or a bundler.'], ['Chart libraries', 'Two line charts are short to write.']],
    revisit: 'The page grows into a real product.',
  },
  {
    job: 'Failures and load', use: 'Own control service',
    why: 'Faults, scenarios and load share one place, so the page and terminal always agree.',
    not: [['Toxiproxy', 'A good fault proxy, but scenarios would live elsewhere.'], ['k6', 'A stronger load tester. Use it for real capacity tests.']],
    revisit: 'Measuring limits: generate load from another machine.',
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
