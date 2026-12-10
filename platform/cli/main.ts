/** `lab>` — an interactive terminal for exploring a running system. */
import { createInterface } from 'node:readline/promises';
import * as c from '../lib/ansi.ts';
import { str } from '../lib/env.ts';
import type { ScenarioResult, SystemManifest } from '../lib/types.ts';

const GATEWAY = str('BASE_URL', 'http://localhost:8080');
const CONTROL = str('CONTROL_URL', GATEWAY);
const PUBLIC = str('PUBLIC_URL', 'http://localhost:8080');
const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

async function call(base: string, path: string, method = 'GET', body?: unknown) {
  const response = await fetch(base + path, {
    method, redirect: 'manual',
    headers: { 'content-type': 'application/json', 'x-lab': '1' },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: AbortSignal.timeout(90_000),
  });
  const data: any = await response.json().catch(() => ({}));
  return { status: response.status, headers: response.headers, data };
}

interface System {
  manifest: SystemManifest;
  scenarios: { id: string; group: string; title: string; why: string }[];
  catalog: { id: string; name: string; proves: string; status: string }[];
}
const system = async () => (await call(CONTROL, '/lab/system')).data as System;

const HELP: [string, string][] = [
  ['arch', 'architecture diagram with live health'],
  ['flow redirect|create', 'animated walk through a request'],
  ['decisions', 'why it is built this way'],
  ['systems', 'the ten-system roadmap'],
  ['status', 'health, faults and queue'],
  ['shorten <url> [alias]', 'create a short link'],
  ['trace <code>', 'every hop of a redirect, with timings'],
  ['links', 'recent links and click counts'],
  ['scenarios', 'list test scenarios'],
  ['run <id>|all', 'run scenarios and show each check'],
  ['load [seconds] [users]', 'load test with live graphs'],
  ['break cache|database [slow]', 'inject a failure'],
  ['heal', 'remove all failures'],
  ['exit', 'leave the terminal (the system keeps running)'],
];

type State = 'up' | 'slow' | 'down' | 'unknown';

const LOOK: Record<State, { glyph: string; label: string; paint: (s: string) => string }> = {
  up: { glyph: '●', label: 'up', paint: c.green },
  slow: { glyph: '▲', label: 'slow', paint: c.yellow },
  down: { glyph: '✖', label: 'down', paint: c.red },
  unknown: { glyph: '○', label: 'no probe', paint: c.dim },
};

/** Only what can be observed from outside. The worker has no health check. */
async function live() {
  const faults = (await call(CONTROL, '/lab/faults')).data;
  // The gateway alternates between instances, so ask several times to see both.
  const replies = await Promise.all(Array.from({ length: 6 }, () => call(GATEWAY, '/api/health').catch(() => null)));
  const ok = replies.filter((r) => r?.status === 200).map((r) => r!.data);
  const seen = new Set(ok.map((d) => d.instance));
  const health = ok[0];
  const dependency = (name: 'cache' | 'database'): State => {
    if (faults[name].mode === 'down' || health?.[name] === 'down') return 'down';
    if (faults[name].mode === 'slow') return 'slow';
    return health ? 'up' : 'unknown';
  };
  const state: Record<string, State> = {
    gateway: health ? 'up' : 'down',
    'api-1': seen.has('api-1') ? 'up' : 'down',
    'api-2': seen.has('api-2') ? 'up' : 'down',
    cache: dependency('cache'),
    database: dependency('database'),
    worker: 'unknown',
    control: 'up',
  };
  return { faults, health, state };
}

/** Replaces [name] with a status mark of the same width, so the boxes stay aligned. */
function diagram(lines: string[], state: Record<string, State>) {
  return lines.map((line) => line.split(/(\[[\w-]+\])/).map((part) => {
    const name = /^\[([\w-]+)\]$/.exec(part)?.[1];
    if (!name) return c.dim(part);
    const status = state[name];
    if (!status) return c.cyan(c.bold(` ${name} `));
    return LOOK[status].paint(c.bold(`${LOOK[status].glyph}${name} `));
  }).join(''));
}

function serviceRows(manifest: SystemManifest, state: Record<string, State>) {
  return c.table([
    ['', c.dim('service'), c.dim('status'), c.dim('built with'), c.dim('job')],
    ...manifest.services.map((s) => {
      const { glyph, label, paint } = LOOK[state[s.id] ?? 'unknown'];
      return [paint(glyph), c.bold(s.id), paint(label), c.cyan(s.tech), s.role];
    }),
  ]);
}

const LEGEND = `  ${c.green('●')} up   ${c.yellow('▲')} slow   ${c.red('✖')} down   ○ no health check`;

async function arch() {
  const [{ manifest }, now] = [await system(), await live()];
  console.log(c.box(manifest.name, [c.dim(manifest.summary), '', ...diagram(manifest.architecture, now.state)]));
  console.log(c.box('services', serviceRows(manifest, now.state)));
  console.log(LEGEND);
}

async function flow(name = 'redirect') {
  const { manifest } = await system();
  const steps = manifest.flows[name];
  if (!steps) return console.log(c.red(`Unknown flow. Try: ${Object.keys(manifest.flows).join(', ')}`));
  console.log(`\n  ${c.bold(`${name} flow`)}\n`);
  for (const [i, step] of steps.entries()) {
    await sleep(process.stdout.isTTY ? 350 : 0);
    const hop = /^(\S+)(\s*)->(\s*)(\S+)(.*)$/.exec(step);
    const line = hop
      ? `${c.cyan(hop[1]!)}${hop[2]}${c.dim('─▶')}${hop[3]}${c.magenta(hop[4]!)}${hop[5]}`
      : step.replace(/^\S+/, (who) => c.cyan(who));
    console.log(`  ${c.dim(i === steps.length - 1 ? '└' : '├')} ${c.bold(String(i + 1))}  ${line}`);
  }
}

async function status() {
  const [{ manifest }, now] = [await system(), await live()];
  console.log(c.box('services', serviceRows(manifest, now.state)));
  const faults = (['cache', 'database'] as const).filter((n) => now.faults[n].mode !== 'up')
    .map((n) => `${n} ${now.faults[n].mode}`);
  console.log(c.box('status', c.table([
    ['answered by', String(now.health?.instance ?? '?')],
    ['injected faults', faults.length ? c.yellow(faults.join(', ')) : c.green('none')],
    ['click events in stream', String(now.health?.queued ?? '?')],
    ['clicks dropped', String(now.health?.clicksDropped ?? '?')],
  ]), 40));
  console.log(LEGEND);
}

async function shorten(url?: string, alias?: string) {
  if (!url) return console.log('Usage: shorten <url> [alias]');
  const { status, data } = await call(GATEWAY, '/api/links', 'POST', { url, alias });
  if (status !== 201) return console.log(c.red(`${status} ${data.error}`));
  console.log(`${c.green('✔')} ${c.bold(data.shortUrl)}  ${c.dim(`by ${data.servedBy}`)}`);
}

async function trace(code?: string) {
  if (!code) return console.log('Usage: trace <code>');
  const { status, data } = await call(GATEWAY, `/api/resolve/${encodeURIComponent(code)}`);
  const hops: any[] = data.trace ?? [];
  const slowest = Math.max(...hops.map((hop) => hop.ms), 0);
  const lines = [
    `${c.cyan('client')} ${c.dim('─▶')} ${c.cyan('gateway')} ${c.dim('─▶')} ${c.cyan(data.servedBy ?? '?')}`,
    '',
    ...(hops.length ? c.table(hops.map((hop, i) => [
      c.dim(i === hops.length - 1 ? '└─' : '├─'), c.magenta(hop.node), hop.action, c.bold(hop.result),
      c.bar(hop.ms, slowest, 12, hop.result === 'unavailable' ? c.red : c.blue), c.dim(`${hop.ms} ms`),
    ])) : []),
  ];
  const outcome = status === 200 ? c.green(`✔ 302 → ${data.url}`) : c.red(`✖ ${status} ${data.error ?? ''}`);
  console.log(c.box(`GET /${code}`, [...lines, '', `${outcome}  ${c.dim(data.cache ? `cache ${data.cache}` : '')}`], 60));
}

async function links() {
  const { status, data } = await call(GATEWAY, '/api/links');
  if (status !== 200) return console.log(c.red(data.error));
  const rows = data.links.map((l: any) => [`${PUBLIC}/${l.code}`, String(l.clicks), l.url.slice(0, 50)]);
  console.log(c.box('recent links', c.table([[c.dim('short'), c.dim('clicks'), c.dim('destination')], ...rows])));
}

async function run(id?: string): Promise<boolean> {
  const { scenarios } = await system();
  const list = id === 'all' ? scenarios : scenarios.filter((s) => s.id === id);
  if (!list.length) return (console.log('Usage: run <id>|all  (see: scenarios)'), false);
  let passed = 0;
  const summary: string[][] = [];
  for (const [i, scenario] of list.entries()) {
    console.log(`\n${c.dim(`${i + 1}/${list.length}`)} ${c.bold(scenario.title)} ${c.magenta(`[${scenario.group}]`)}`);
    console.log(c.dim(`    ${scenario.why}`));
    const { status, data } = await call(CONTROL, `/lab/scenarios/${scenario.id}/run`, 'POST');
    if (status !== 200) {
      console.log(c.red(`    ${data.error}`));
      summary.push([c.red('✖'), scenario.title, c.dim(scenario.group), c.red(String(data.error))]);
      continue;
    }
    const result = data as ScenarioResult;
    for (const [j, step] of result.steps.entries()) {
      const last = j === result.steps.length - 1;
      const rail = c.dim(last ? ' ' : '│');
      console.log(`  ${c.dim(last ? '└' : '├')} ${step.pass ? c.green('✔') : c.red('✖')} ${step.title}`);
      console.log(`  ${rail}     ${c.dim(step.request.slice(0, 80))}`);
      console.log(`  ${rail}     ${c.dim(`expected ${step.expected}  ·  got ${step.actual}`)}`);
    }
    if (result.pass) passed++;
    summary.push([result.pass ? c.green('✔') : c.red('✖'), scenario.title, c.dim(scenario.group), c.dim(`${result.ms} ms`)]);
  }
  const ok = passed === list.length;
  console.log('\n' + c.box('results', [
    ...c.table(summary), '',
    `${c.bar(passed, list.length, 36, ok ? c.green : c.red)}  ${ok ? c.green('PASS') : c.red('FAIL')}  ${passed}/${list.length} scenarios`,
  ]));
  return ok;
}

async function load(seconds = '10', users = '20') {
  const started = await call(CONTROL, '/lab/load', 'POST', { seconds: Number(seconds), concurrency: Number(users) });
  if (started.status !== 202) return console.log(c.red(started.data.error));
  console.log(c.dim(`${started.data.seconds}s with ${started.data.concurrency} users\n`));
  console.log(c.dim(`  sec  ${'throughput'.padEnd(22)}  req/s  p50 ms  p95 ms  hit %  errors`));
  let shown = 0;
  let peak = 1;
  let state: any;
  do {
    await sleep(500);
    state = (await call(CONTROL, '/lab/load')).data;
    for (const p of state.series.slice(shown)) {
      peak = Math.max(peak, p.rps);
      console.log(`  ${String(p.t).padStart(3)}  ${c.bar(p.rps, peak, 22)}  ${String(p.rps).padStart(5)}  ${String(p.p50).padStart(6)}  ${String(p.p95).padStart(6)}  ${String(p.hitRatio).padStart(5)}  ${(p.errors ? c.red : c.green)(String(p.errors).padStart(6))}`);
    }
    shown = state.series.length;
  } while (state.running);
  const series = state.series as { rps: number; p95: number; errors: number }[];
  const total = series.reduce((n, s) => n + s.rps, 0);
  const errors = series.reduce((n, s) => n + s.errors, 0);
  console.log(c.box('summary', c.table([
    ['requests', c.bold(String(total))],
    ['average', `${Math.round(total / Math.max(1, series.length))} req/s`],
    ['worst p95', `${Math.max(0, ...series.map((s) => s.p95))} ms`],
    ['errors', errors ? c.red(String(errors)) : c.green('0')],
    ['throughput', c.blue(c.sparkline(series.map((s) => s.rps)))],
    ['p95 latency', c.yellow(c.sparkline(series.map((s) => s.p95)))],
  ]), 40));
}

async function execute(line: string): Promise<boolean> {
  const [command = '', a, b] = line.trim().split(/\s+/);
  switch (command) {
    case '': break;
    case 'help': console.log(c.box('commands', c.table(HELP.map(([k, v]) => [c.cyan(k), v])), 60)); break;
    case 'arch': await arch(); break;
    case 'flow': await flow(a); break;
    case 'decisions': console.log(c.box('decisions', c.table((await system()).manifest.decisions.map(([k, v]) => [c.bold(k), v])))); break;
    case 'systems': console.log(c.box('ten systems', c.table((await system()).catalog.map((s) => [s.id, s.name, c.dim(s.proves), s.status === 'built' ? c.green('● built') : c.dim('○ planned')])))); break;
    case 'status': await status(); break;
    case 'shorten': await shorten(a, b); break;
    case 'trace': await trace(a); break;
    case 'links': await links(); break;
    case 'scenarios': console.log(c.box('scenarios', c.table((await system()).scenarios.map((s) => [c.cyan(s.id), c.magenta(s.group), s.title])))); break;
    case 'run': return run(a);
    case 'load': await load(a, b); break;
    case 'break': {
      const r = await call(CONTROL, '/lab/faults', 'POST', { target: a, mode: b === 'slow' ? 'slow' : 'down', latencyMs: 400 });
      if (r.status !== 200) console.log(c.red(r.data.error));
      else await arch();
      break;
    }
    case 'heal':
      await call(CONTROL, '/lab/faults', 'POST', { target: 'cache', mode: 'up' });
      await call(CONTROL, '/lab/faults', 'POST', { target: 'database', mode: 'up' });
      console.log(c.green('✔ all faults removed'));
      break;
    default: console.log(`Unknown command "${command}". Type ${c.cyan('help')}.`);
  }
  return true;
}

const args = process.argv.slice(2);
if (args.length) {
  // One-shot mode, for scripts and CI: `main.ts run all`.
  const ok = await execute(args.join(' ')).catch((error: Error) => {
    console.log(c.red(`Cannot reach the system (${error.message}). Start it first with "lab up".`));
    return false;
  });
  process.exit(ok ? 0 : 1);
}

await arch().catch(() => console.log(c.red('Cannot reach the system. Start it first with "lab up".')));
console.log(`\n  Web page: ${c.cyan(PUBLIC)}    Type ${c.cyan('help')} for commands.\n`);
const rl = createInterface({
  input: process.stdin, output: process.stdout, prompt: c.green('lab> '),
  completer: (line: string) => {
    const hits = HELP.map(([k]) => k.split(' ')[0]!).filter((k) => k.startsWith(line));
    return [hits, line] as [string[], string];
  },
});
rl.prompt();
for await (const line of rl) {
  if (['exit', 'quit'].includes(line.trim())) break;
  await execute(line).catch((error: Error) => console.log(c.red(`Failed: ${error.message}`)));
  rl.prompt();
}
rl.close();
