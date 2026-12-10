/** Runs every scenario against a running stack: `lab test`. */
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { str } from '../../../platform/lib/env.ts';
import { scenarios } from '../scenarios.ts';

const CONTROL = str('CONTROL_URL', 'http://control:8474');

for (const scenario of scenarios) {
  test(scenario.title, { timeout: 60_000 }, async () => {
    const response = await fetch(`${CONTROL}/lab/scenarios/${scenario.id}/run`, { method: 'POST', headers: { 'x-lab': '1' } });
    assert.equal(response.status, 200);
    const result = (await response.json()) as { pass: boolean; steps: { title: string; expected: string; actual: string; pass: boolean }[] };
    const failed = result.steps.filter((s) => !s.pass).map((s) => `${s.title}: expected ${s.expected}, got ${s.actual}`);
    assert.ok(result.pass, failed.join('; '));
  });
}
