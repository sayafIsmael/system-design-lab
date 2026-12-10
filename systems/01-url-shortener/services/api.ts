/** URL shortener API: create, redirect, inspect. Stateless, so it scales sideways. */
import { hostname } from 'node:os';
import type { IncomingMessage } from 'node:http';
import { int, str } from '../../../platform/lib/env.ts';
import { HttpError, json, readJson, serve } from '../../../platform/lib/http.ts';
import { CLICK_STREAM, createCache, TOKEN_BUCKET } from './cache.ts';
import { encode } from './shortcode.ts';
import * as store from './store.ts';
import { CODE_PATTERN, parseNewLink } from './validate.ts';

const INSTANCE = str('INSTANCE', hostname());
const PUBLIC_URL = str('PUBLIC_URL', 'http://localhost:8080');
const CAPACITY = int('RATE_CAPACITY', 20);
const REFILL = int('RATE_REFILL', 10);
const CACHE_TTL = 3600;
const NEGATIVE_TTL = 30;

const pool = store.createPool();
const cache = createCache();
let clicksDropped = 0;

for (let attempt = 1; ; attempt++) {
  try { await store.migrate(pool); break; } catch (error) {
    if (attempt === 30) throw error;
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
}

/** One hop of a request, returned to the UI and CLI so the path can be drawn. */
interface Hop { node: 'cache' | 'database' | 'queue'; action: string; result: string; ms: number }

async function traced<T>(trace: Hop[], node: Hop['node'], action: string, job: () => Promise<T>, describe: (value: T) => string) {
  const started = performance.now();
  const ms = () => Math.round((performance.now() - started) * 10) / 10;
  try {
    const value = await job();
    trace.push({ node, action, result: describe(value), ms: ms() });
    return value;
  } catch (error) {
    trace.push({ node, action, result: 'unavailable', ms: ms() });
    throw error;
  }
}

interface Resolution { status: 200 | 404 | 410; url?: string; cache: 'HIT' | 'MISS' | 'BYPASS'; trace: Hop[] }

/** Cache-aside read path with negative caching (ADR 0003). */
async function resolve(code: string): Promise<Resolution> {
  const trace: Hop[] = [];
  const key = `link:${code}`;
  let state: Resolution['cache'] = 'MISS';
  try {
    const cached = await traced(trace, 'cache', `GET ${key}`, () => cache.get(key), (v) => (v === null ? 'miss' : 'hit'));
    if (cached === '404') return { status: 404, cache: 'HIT', trace };
    if (cached === '410') return { status: 410, cache: 'HIT', trace };
    if (cached !== null) return { status: 200, url: cached, cache: 'HIT', trace };
  } catch {
    state = 'BYPASS';
  }

  let link: store.Link | null;
  try {
    link = await traced(trace, 'database', 'SELECT link', () => store.findLink(pool, code), (v) => (v ? 'found' : 'not found'));
  } catch {
    throw new HttpError(503, 'Database unavailable and this link is not cached');
  }

  const remaining = link?.expiresAt ? Math.floor((new Date(link.expiresAt).getTime() - Date.now()) / 1000) : CACHE_TTL;
  const status = !link ? 404 : link.expiresAt && new Date(link.expiresAt).getTime() <= Date.now() ? 410 : 200;
  const value = status === 200 ? link!.url : String(status);
  // A link in its last second is not cached: it would outlive its expiry.
  const ttl = status === 200 ? Math.min(CACHE_TTL, remaining) : NEGATIVE_TTL;
  if (state !== 'BYPASS' && ttl > 0) {
    await traced(trace, 'cache', `SET ${key} EX ${ttl}`, () => cache.set(key, value, 'EX', ttl), () => 'stored').catch(() => {});
  }
  return { status, url: status === 200 ? link!.url : undefined, cache: state, trace };
}

/** Fails open: losing the limiter is better than refusing every write (ADR 0004). */
async function enforceRateLimit(req: IncomingMessage, trace: Hop[]) {
  const client = String(req.headers['x-real-ip'] ?? req.socket.remoteAddress);
  let result: [number, number];
  try {
    result = (await traced(trace, 'cache', 'token bucket',
      () => cache.eval(TOKEN_BUCKET, 1, `rate:${client}`, CAPACITY, REFILL),
      (v) => ((v as [number, number])[0] ? 'allowed' : 'limited'))) as [number, number];
  } catch {
    return;
  }
  if (!result[0]) throw new HttpError(429, 'Rate limit exceeded, retry shortly');
}

serve(int('PORT', 3000), INSTANCE, async (req, res, url) => {
  res.setHeader('x-served-by', INSTANCE);
  const path = url.pathname;

  if (req.method === 'GET' && path === '/api/health') {
    const [database, cacheUp] = await Promise.all([
      pool.query('SELECT 1').then(() => 'up', () => 'down'),
      cache.ping().then(() => 'up', () => 'down'),
    ]);
    const queued = await cache.xlen(CLICK_STREAM).catch(() => null);
    return json(res, 200, {
      status: database === 'up' && cacheUp === 'up' ? 'ok' : 'degraded',
      instance: INSTANCE, database, cache: cacheUp, queued, clicksDropped,
    });
  }

  if (req.method === 'POST' && path === '/api/links') {
    const trace: Hop[] = [];
    await enforceRateLimit(req, trace);
    const input = parseNewLink(await readJson(req));
    let link: store.Link | null = null;
    try {
      if (input.alias) {
        link = await traced(trace, 'database', 'INSERT alias', () => store.insertLink(pool, input.alias!, input.url, input.ttlSeconds), (v) => (v ? 'created' : 'conflict'));
      } else {
        // A generated code can collide with a custom alias, so take the next number.
        for (let i = 0; i < 5 && !link; i++) {
          const code = encode(await store.nextSequence(pool));
          link = await traced(trace, 'database', `INSERT ${code}`, () => store.insertLink(pool, code, input.url, input.ttlSeconds), (v) => (v ? 'created' : 'conflict'));
        }
      }
    } catch {
      throw new HttpError(503, 'Database unavailable');
    }
    if (!link) throw new HttpError(409, 'That alias is already taken');
    // Drop any cached "not found" for this code.
    await cache.del(`link:${link.code}`).catch(() => {});
    return json(res, 201, { ...link, shortUrl: `${PUBLIC_URL}/${link.code}`, servedBy: INSTANCE, trace });
  }

  if (req.method === 'GET' && path === '/api/links') {
    return json(res, 200, { links: await store.recentLinks(pool, 10).catch(() => { throw new HttpError(503, 'Database unavailable'); }) });
  }

  const stats = path.match(/^\/api\/links\/([A-Za-z0-9_-]{3,32})\/stats$/);
  if (req.method === 'GET' && stats) {
    const code = stats[1]!;
    return json(res, 200, { code, clicks: await store.clickCount(pool, code).catch(() => { throw new HttpError(503, 'Database unavailable'); }) });
  }

  // Same read path as a redirect, but returns the hops and records no click.
  const inspect = path.match(/^\/api\/resolve\/([A-Za-z0-9_-]{3,32})$/);
  if (req.method === 'GET' && inspect) {
    const found = await resolve(inspect[1]!);
    return json(res, found.status, { ...found, servedBy: INSTANCE }, { 'x-cache': found.cache });
  }

  const code = path.slice(1);
  if (req.method === 'GET' && CODE_PATTERN.test(code)) {
    const found = await resolve(code);
    if (found.status !== 200) {
      return json(res, found.status, { error: found.status === 404 ? 'Unknown short link' : 'This link has expired' }, { 'x-cache': found.cache });
    }
    // Not awaited: analytics must never slow down or break a redirect.
    cache.xadd(CLICK_STREAM, 'MAXLEN', '~', 100_000, '*', 'code', code).catch(() => { clicksDropped++; });
    res.writeHead(302, { location: found.url!, 'x-cache': found.cache, 'cache-control': 'no-store' });
    return void res.end();
  }
  throw new HttpError(404, 'Not found');
});
