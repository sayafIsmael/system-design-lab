/**
 * The control service: one place that knows about scenarios, load and faults.
 * The web page and the terminal both call it, so they can never disagree.
 */
import { readFileSync } from 'node:fs';
import { int, str } from '../lib/env.ts';
import { HttpError, json, readJson, serve } from '../lib/http.ts';
import type { FaultMode, FaultTarget, Scenario, SystemManifest } from '../lib/types.ts';
import { FaultProxy } from './faults.ts';
import { load, startLoad } from './load.ts';
import { runScenario } from './runner.ts';

const SYSTEM = str('SYSTEM', '01-url-shortener');
const BASE = str('BASE_URL', 'http://gateway');
const root = new URL('../../', import.meta.url);
const { manifest } = (await import(new URL(`systems/${SYSTEM}/system.ts`, root).href)) as { manifest: SystemManifest };
const { scenarios } = (await import(new URL(`systems/${SYSTEM}/scenarios.ts`, root).href)) as { scenarios: Scenario[] };
const catalog = JSON.parse(readFileSync(new URL('systems/catalog.json', root), 'utf8'));

const faults = new FaultProxy({
  cache: { listen: int('CACHE_PROXY_PORT', 6390), host: str('CACHE_HOST', 'valkey'), port: int('CACHE_PORT', 6379) },
  database: { listen: int('DB_PROXY_PORT', 5440), host: str('DB_HOST', 'postgres'), port: int('DB_PORT', 5432) },
});
faults.start();

// Scenarios and load change shared state, so only one of them runs at a time.
let busy = false;
async function exclusive<T>(job: () => Promise<T>): Promise<T> {
  if (busy) throw new HttpError(409, 'Another scenario or load test is running');
  busy = true;
  try { return await job(); } finally { busy = false; }
}

serve(int('PORT', 8474), 'control', async (req, res, url) => {
  const path = url.pathname;
  // A custom header forces a CORS preflight, so other web pages cannot trigger actions.
  if (req.method === 'POST' && req.headers['x-lab'] !== '1') throw new HttpError(403, 'Missing X-Lab header');

  if (path === '/lab/health') return json(res, 200, { status: 'ok' });
  if (path === '/lab/system') {
    return json(res, 200, {
      manifest, catalog,
      scenarios: scenarios.map(({ id, group, title, why }) => ({ id, group, title, why })),
    });
  }
  if (path === '/lab/faults' && req.method === 'GET') return json(res, 200, faults.state());
  if (path === '/lab/faults' && req.method === 'POST') {
    if (busy) throw new HttpError(409, 'A scenario is controlling the faults right now');
    const body = await readJson(req);
    const target = body.target as FaultTarget;
    const mode = body.mode as FaultMode;
    if (!['cache', 'database'].includes(target) || !['up', 'down', 'slow'].includes(mode)) {
      throw new HttpError(400, 'target must be cache|database and mode must be up|down|slow');
    }
    const latency = Math.min(Math.max(Number(body.latencyMs) || 300, 1), 2000);
    faults.set(target, mode, latency);
    return json(res, 200, faults.state());
  }
  const run = path.match(/^\/lab\/scenarios\/([\w-]+)\/run$/);
  if (run && req.method === 'POST') {
    const scenario = scenarios.find((s) => s.id === run[1]);
    if (!scenario) throw new HttpError(404, 'Unknown scenario');
    return json(res, 200, await exclusive(() => runScenario(BASE, faults, scenario)));
  }
  if (path === '/lab/load' && req.method === 'GET') return json(res, 200, load);
  if (path === '/lab/load' && req.method === 'POST') {
    if (busy) throw new HttpError(409, 'Another scenario or load test is running');
    const body = await readJson(req);
    const seconds = Math.min(Math.max(Math.trunc(Number(body.seconds)) || 10, 1), 60);
    const concurrency = Math.min(Math.max(Math.trunc(Number(body.concurrency)) || 20, 1), 100);
    load.running = true;
    exclusive(() => startLoad(BASE, seconds, concurrency)).catch((error) => console.error('[load]', error));
    return json(res, 202, { seconds, concurrency });
  }
  throw new HttpError(404, 'Not found');
});
