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

async function arch() {
  const [{ manifest }, faults] = [await system(), (await call(CONTROL, '/lab/faults')).data];
  const colour = (line: string) => line.replace(/\[([\w-]+)\]/g, (_, name: string) => {
    const mode = faults[name]?.mode;
    if (mode === 'down') return c.red(`[${name} ✖]`);
    if (mode === 'slow') return c.yellow(`[${name} ▲]`);
    return c.green(`[${name}]`);
  });
  console.log(c.box(manifest.name, [c.dim(manifest.summary), '', ...manifest.architecture.map(colour)]));
}

async function flow(name = 'redirect') {
  const { manifest } = await system();
  const steps = manifest.flows[name];
  if (!steps) return console.log(c.red(`Unknown flow. Try: ${Object.keys(manifest.flows).join(', ')}`));
  console.log(c.bold(`\n  ${name} flow`));
  for (const [i, step] of steps.entries()) {
    await sleep(process.stdout.isTTY ? 350 : 0);
    console.log(`  ${c.cyan(String(i + 1).padStart(2))}  ${step}`);
  }
}

async function status() {
  const [health, faults] = await Promise.all([call(GATEWAY, '/api/health'), call(CONTROL, '/lab/faults')]);
  const h = health.data;
  const mark = (name: 'cache' | 'database') => {
    const mode = faults.data[name].mode;
    if (h[name] === 'down' || mode === 'down') return c.red('✖ down');
    return mode === 'slow' ? c.yellow(`▲ slow +${faults.data[name].latencyMs} ms`) : c.green('● up');
  };
  console.log(c.box('status', c.table([
    ['gateway', c.green('● up')], ['answered by', h.instance], ['cache', mark('cache')], ['database', mark('database')],
    ['click events in stream', String(h.queued ?? '?')], ['clicks dropped', String(h.clicksDropped)],
  ]), 40));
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
  const lines = [`client → gateway → ${data.servedBy ?? '?'}`, ...(data.trace ?? []).map((hop: any, i: number, all: any[]) =>
    `${i === all.length - 1 ? '└─' : '├─'} ${hop.node.padEnd(8)} ${hop.action}  ${c.cyan(hop.result)}  ${c.dim(`${hop.ms} ms`)}`)];
  const outcome = status === 200 ? c.green(`302 → ${data.url}`) : c.red(`${status} ${data.error ?? ''}`);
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
  for (const scenario of list) {
    console.log(`\n${c.bold(scenario.title)} ${c.dim(`[${scenario.group}] ${scenario.why}`)}`);
    const { status, data } = await call(CONTROL, `/lab/scenarios/${scenario.id}/run`, 'POST');
    if (status !== 200) { console.log(c.red(`  ${data.error}`)); continue; }
    const result = data as ScenarioResult;
    for (const step of result.steps) {
      console.log(`  ${step.pass ? c.green('✔') : c.red('✖')} ${step.title}`);
      console.log(c.dim(`      ${step.request.slice(0, 80)}\n      expected ${step.expected}  ·  got ${step.actual}`));
    }
    if (result.pass) passed++;
  }
  console.log(`\n${passed === list.length ? c.green('PASS') : c.red('FAIL')}  ${passed}/${list.length} scenarios`);
  return passed === list.length;
}

async function load(seconds = '10', users = '20') {
  const started = await call(CONTROL, '/lab/load', 'POST', { seconds: Number(seconds), concurrency: Number(users) });
  if (started.status !== 202) return console.log(c.red(started.data.error));
  console.log(c.dim(`${started.data.seconds}s with ${started.data.concurrency} users\n`));
  let shown = 0;
  let state: any;
  do {
    await sleep(500);
    state = (await call(CONTROL, '/lab/load')).data;
    for (const p of state.series.slice(shown)) {
      const bar = '█'.repeat(Math.round((p.rps / Math.max(...state.series.map((s: any) => s.rps), 1)) * 30));
      console.log(`${String(p.t).padStart(3)}s ${c.blue(bar.padEnd(30))} ${String(p.rps).padStart(6)} req/s  p50 ${p.p50} ms  p95 ${p.p95} ms  hit ${p.hitRatio}%  errors ${p.errors}`);
    }
    shown = state.series.length;
  } while (state.running);
  const series = state.series as { rps: number; p95: number }[];
  console.log(c.box('summary', [
    `requests    ${series.reduce((n, s) => n + s.rps, 0)}`,
    `throughput  ${c.blue(c.sparkline(series.map((s) => s.rps)))}`,
    `p95         ${c.yellow(c.sparkline(series.map((s) => s.p95)))}`,
  ], 40));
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
    case 'scenarios': console.log(c.box('scenarios', c.table((await system()).scenarios.map((s) => [c.cyan(s.id), c.dim(s.group), s.title])))); break;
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
