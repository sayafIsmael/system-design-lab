/** Runs a system's scenarios against the real gateway and records every check. */
import type { FaultMode, FaultTarget, Reply, Scenario, ScenarioContext, ScenarioResult, Step } from '../lib/types.ts';
import type { FaultProxy } from './faults.ts';

export const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

export async function request(base: string, method: string, path: string, body?: unknown): Promise<Reply> {
  const started = performance.now();
  const response = await fetch(base + path, {
    method,
    redirect: 'manual',
    headers: body === undefined ? {} : { 'content-type': 'application/json' },
    body: body === undefined ? undefined : typeof body === 'string' ? body : JSON.stringify(body),
    signal: AbortSignal.timeout(10_000),
  });
  const text = await response.text();
  let parsed: unknown = text;
  try { parsed = JSON.parse(text); } catch { /* not JSON, keep the text */ }
  return {
    status: response.status,
    headers: Object.fromEntries(response.headers),
    body: parsed,
    ms: Math.round((performance.now() - started) * 10) / 10,
  };
}

async function healthy(base: string): Promise<boolean> {
  try {
    const reply = await request(base, 'GET', '/api/health');
    return reply.status === 200 && reply.body.status === 'ok';
  } catch {
    return false;
  }
}

export async function runScenario(base: string, faults: FaultProxy, scenario: Scenario): Promise<ScenarioResult> {
  const steps: Step[] = [];
  const started = Date.now();
  const ctx: ScenarioContext = {
    request: (method, path, body) => request(base, method, path, body),
    check: (title, req, expected, actual, pass) => steps.push({ title, request: req, expected, actual, pass }),
    fault: (target: FaultTarget, mode: FaultMode, latencyMs?: number) => faults.set(target, mode, latencyMs),
    sleep,
    // Several consecutive successes, because the gateway alternates between instances.
    waitHealthy: async () => {
      let streak = 0;
      for (let i = 0; i < 60 && streak < 4; i++) {
        streak = (await healthy(base)) ? streak + 1 : 0;
        if (streak < 4) await sleep(streak ? 20 : 200);
      }
      if (streak < 4) throw new Error('System did not become healthy');
    },
  };
  try {
    faults.reset();
    await ctx.waitHealthy();
    await scenario.run(ctx);
  } catch (error) {
    ctx.check('Scenario finished', '-', 'no error', (error as Error).message, false);
  } finally {
    faults.reset();
  }
  const { id, title, group, why } = scenario;
  return { id, title, group, why, steps, pass: steps.length > 0 && steps.every((s) => s.pass), ms: Date.now() - started };
}
