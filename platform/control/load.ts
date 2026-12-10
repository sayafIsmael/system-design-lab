/** A small closed-loop load generator with per-second latency percentiles. */
import { request, sleep } from './runner.ts';

export interface Second { t: number; rps: number; p50: number; p95: number; errors: number; hitRatio: number }
export interface LoadState { running: boolean; seconds: number; concurrency: number; series: Second[] }

export const load: LoadState = { running: false, seconds: 0, concurrency: 0, series: [] };

export function percentile(sorted: number[], p: number): number {
  if (!sorted.length) return 0;
  return sorted[Math.min(sorted.length - 1, Math.ceil((p / 100) * sorted.length) - 1)]!;
}

export async function startLoad(base: string, seconds: number, concurrency: number) {
  Object.assign(load, { running: true, seconds, concurrency, series: [] });
  try {
    const codes: string[] = [];
    for (let i = 0; i < 10; i++) {
      const reply = await request(base, 'POST', '/api/links', { url: `https://example.com/load/${i}` });
      if (reply.status === 201) codes.push(reply.body.code);
    }
    if (!codes.length) throw new Error('Could not create test links');

    let latencies: number[] = [];
    let errors = 0;
    let hits = 0;
    const end = Date.now() + seconds * 1000;
    const user = async () => {
      while (Date.now() < end) {
        // Skewed traffic: 80% of requests go to two hot links.
        const pool = Math.random() < 0.8 ? codes.slice(0, 2) : codes;
        try {
          const reply = await request(base, 'GET', `/${pool[Math.floor(Math.random() * pool.length)]}`);
          latencies.push(reply.ms);
          if (reply.status !== 302) errors++;
          if (reply.headers['x-cache'] === 'HIT') hits++;
        } catch {
          errors++;
          await sleep(50);
        }
      }
    };
    const users = Array.from({ length: concurrency }, user);
    for (let t = 1; t <= seconds; t++) {
      await sleep(1000);
      const batch = latencies.sort((a, b) => a - b);
      load.series.push({
        t, rps: batch.length, errors,
        p50: percentile(batch, 50), p95: percentile(batch, 95),
        hitRatio: batch.length ? Math.round((hits / batch.length) * 100) : 0,
      });
      latencies = [];
      errors = 0;
      hits = 0;
    }
    await Promise.all(users);
  } finally {
    load.running = false;
  }
}
