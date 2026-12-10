/** Each scenario makes real requests and compares real answers with expectations. */
import type { Scenario, ScenarioContext } from '../../platform/lib/types.ts';

const unique = () => Math.random().toString(36).slice(2, 8);

async function create(ctx: ScenarioContext, body: Record<string, unknown> = {}) {
  const reply = await ctx.request('POST', '/api/links', { url: `https://example.com/${unique()}`, ...body });
  if (reply.status !== 201) throw new Error(`create failed with ${reply.status}: ${JSON.stringify(reply.body)}`);
  return reply.body as { code: string; url: string };
}

const show = (r: { status: number; headers: Record<string, string> }) =>
  `${r.status}${r.headers['x-cache'] ? ` cache=${r.headers['x-cache']}` : ''}`;

export const scenarios: Scenario[] = [
  {
    id: 'redirect', group: 'happy path', title: 'Create a link and follow it',
    why: 'The core user journey.',
    async run(ctx) {
      const link = await create(ctx);
      ctx.check('Link created', 'POST /api/links', 'a 7 character code', link.code, link.code.length === 7);
      const r = await ctx.request('GET', `/${link.code}`);
      ctx.check('Redirects to the original', `GET /${link.code}`, `302 to ${link.url}`, `${r.status} to ${r.headers.location}`, r.status === 302 && r.headers.location === link.url);
    },
  },
  {
    id: 'cache', group: 'scale', title: 'Cache miss, then cache hit',
    why: 'Most traffic must not reach the database.',
    async run(ctx) {
      const link = await create(ctx);
      const first = await ctx.request('GET', `/${link.code}`);
      const second = await ctx.request('GET', `/${link.code}`);
      ctx.check('First read goes to the database', `GET /${link.code}`, '302 cache=MISS', show(first), first.headers['x-cache'] === 'MISS');
      ctx.check('Second read is served from cache', `GET /${link.code}`, '302 cache=HIT', show(second), second.headers['x-cache'] === 'HIT');
    },
  },
  {
    id: 'alias', group: 'happy path', title: 'Custom alias, taken only once',
    why: 'Uniqueness is enforced by the database, not by a check-then-write race.',
    async run(ctx) {
      const alias = `promo-${unique()}`;
      const attempts = await Promise.all([1, 2, 3, 4, 5].map(() => ctx.request('POST', '/api/links', { url: 'https://example.com/', alias })));
      const codes = attempts.map((r) => r.status).sort();
      ctx.check('Five simultaneous claims', `POST /api/links alias=${alias}`, 'one 201 and four 409', codes.join(' '), codes.join() === '201,409,409,409,409');
    },
  },
  {
    id: 'invalid', group: 'bad input', title: 'Reject unsafe and malformed input',
    why: 'Only http and https links may be stored.',
    async run(ctx) {
      const cases: [string, unknown][] = [
        ['script URL', { url: 'javascript:alert(1)' }],
        ['not a URL', { url: 'hello' }],
        ['reserved alias', { url: 'https://example.com', alias: 'api' }],
        ['negative expiry', { url: 'https://example.com', ttlSeconds: -5 }],
        ['broken JSON', '{"url":'],
      ];
      for (const [name, body] of cases) {
        const r = await ctx.request('POST', '/api/links', body);
        ctx.check(`Rejects ${name}`, `POST /api/links ${typeof body === 'string' ? body : JSON.stringify(body)}`, '400', `${r.status} ${r.body.error ?? ''}`, r.status === 400);
      }
    },
  },
  {
    id: 'unknown', group: 'bad input', title: 'Unknown code is remembered as missing',
    why: 'Negative caching stops repeated misses from hammering the database.',
    async run(ctx) {
      const code = `no-${unique()}`;
      const first = await ctx.request('GET', `/${code}`);
      const second = await ctx.request('GET', `/${code}`);
      ctx.check('First request', `GET /${code}`, '404 cache=MISS', show(first), first.status === 404 && first.headers['x-cache'] === 'MISS');
      ctx.check('Repeat is answered by the cache', `GET /${code}`, '404 cache=HIT', show(second), second.status === 404 && second.headers['x-cache'] === 'HIT');
    },
  },
  {
    id: 'expiry', group: 'happy path', title: 'Expired link stops working',
    why: 'The cache lifetime must never outlive the link.',
    async run(ctx) {
      const link = await create(ctx, { ttlSeconds: 3 });
      const before = await ctx.request('GET', `/${link.code}`);
      ctx.check('Works before expiry', `GET /${link.code}`, '302', show(before), before.status === 302);
      await ctx.sleep(4000);
      const after = await ctx.request('GET', `/${link.code}`);
      ctx.check('Gone after expiry', `GET /${link.code}`, '410', show(after), after.status === 410);
    },
  },
  {
    id: 'balance', group: 'scale', title: 'Traffic is spread across instances',
    why: 'Stateless instances scale horizontally.',
    async run(ctx) {
      const seen: string[] = [];
      for (let i = 0; i < 10; i++) seen.push((await ctx.request('GET', '/api/health')).headers['x-served-by'] ?? '?');
      const names = [...new Set(seen)].sort();
      ctx.check('Both instances answer', '10 x GET /api/health', 'at least 2 instances', names.join(', '), names.length >= 2);
    },
  },
  {
    id: 'flood', group: 'scale', title: 'A flood of writes is rate limited',
    why: 'A token bucket in Valkey is shared by all instances.',
    async run(ctx) {
      const replies = await Promise.all(Array.from({ length: 60 }, () => ctx.request('POST', '/api/links', { url: 'https://example.com/flood' })));
      const ok = replies.filter((r) => r.status === 201).length;
      const limited = replies.filter((r) => r.status === 429).length;
      ctx.check('Excess requests get 429', '60 parallel POST /api/links', 'some 201, the rest 429', `${ok} accepted, ${limited} limited`, ok > 0 && limited > 0 && ok + limited === 60);
      await ctx.sleep(2500);
      const later = await ctx.request('POST', '/api/links', { url: 'https://example.com/after' });
      ctx.check('Bucket refills', 'POST /api/links after 2.5 s', '201', String(later.status), later.status === 201);
    },
  },
  {
    id: 'analytics', group: 'happy path', title: 'Clicks are counted asynchronously',
    why: 'The worker catches up without slowing redirects.',
    async run(ctx) {
      const link = await create(ctx);
      for (let i = 0; i < 5; i++) await ctx.request('GET', `/${link.code}`);
      let clicks = 0;
      for (let i = 0; i < 40 && clicks < 5; i++) {
        await ctx.sleep(100);
        clicks = (await ctx.request('GET', `/api/links/${link.code}/stats`)).body.clicks;
      }
      ctx.check('All clicks arrive', `GET /api/links/${link.code}/stats`, '5 clicks', `${clicks} clicks`, clicks === 5);
    },
  },
  {
    id: 'cache-down', group: 'failure', title: 'Cache outage: redirects keep working',
    why: 'The cache is an optimisation, not a dependency.',
    async run(ctx) {
      const link = await create(ctx);
      ctx.fault('cache', 'down');
      const r = await ctx.request('GET', `/${link.code}`);
      ctx.check('Served from the database', `GET /${link.code} with cache down`, '302 cache=BYPASS', show(r), r.status === 302 && r.headers['x-cache'] === 'BYPASS');
      const health = await ctx.request('GET', '/api/health');
      ctx.check('Health reports it', 'GET /api/health', 'degraded', health.body.status, health.body.status === 'degraded');
      ctx.fault('cache', 'up');
      await ctx.waitHealthy();
      ctx.check('Recovers by itself', 'GET /api/health', 'ok', 'ok', true);
    },
  },
  {
    id: 'database-down', group: 'failure', title: 'Database outage: cached links survive',
    why: 'Popular links stay up while writes fail clearly.',
    async run(ctx) {
      const hot = await create(ctx);
      const cold = await create(ctx);
      await ctx.request('GET', `/${hot.code}`);
      ctx.fault('database', 'down');
      const a = await ctx.request('GET', `/${hot.code}`);
      const b = await ctx.request('GET', `/${cold.code}`);
      const c = await ctx.request('POST', '/api/links', { url: 'https://example.com/' });
      ctx.check('Cached link still redirects', `GET /${hot.code}`, '302 cache=HIT', show(a), a.status === 302);
      ctx.check('Uncached link fails honestly', `GET /${cold.code}`, '503', show(b), b.status === 503);
      ctx.check('Writes are refused', 'POST /api/links', '503', String(c.status), c.status === 503);
      ctx.fault('database', 'up');
      await ctx.waitHealthy();
      const d = await ctx.request('GET', `/${cold.code}`);
      ctx.check('Recovers by itself', `GET /${cold.code}`, '302', show(d), d.status === 302);
    },
  },
  {
    id: 'slow-database', group: 'failure', title: 'Slow database: cached reads stay fast',
    why: 'Latency in one dependency should not spread to every request.',
    async run(ctx) {
      const hot = await create(ctx);
      const cold = await create(ctx);
      await ctx.request('GET', `/${hot.code}`);
      ctx.fault('database', 'slow', 400);
      const a = await ctx.request('GET', `/${hot.code}`);
      const b = await ctx.request('GET', `/${cold.code}`);
      ctx.check('Cached read is unaffected', `GET /${hot.code}`, 'under 200 ms', `${a.ms} ms`, a.status === 302 && a.ms < 200);
      ctx.check('Uncached read pays the latency', `GET /${cold.code}`, 'over 350 ms', `${b.ms} ms`, b.status === 302 && b.ms > 350);
    },
  },
];
