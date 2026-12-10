import assert from 'node:assert/strict';
import { test } from 'node:test';
import { percentile } from '../../../platform/control/load.ts';
import { encode, LENGTH, MULTIPLIER, SPACE } from '../services/shortcode.ts';
import { parseNewLink } from '../services/validate.ts';

test('codes have a fixed length and do not collide', () => {
  const codes = new Set<string>();
  for (let i = 0n; i < 20_000n; i++) codes.add(encode(i));
  assert.equal(codes.size, 20_000);
  assert.ok([...codes].every((c) => c.length === LENGTH && /^[0-9A-Za-z]+$/.test(c)));
});

test('the multiplier is coprime with the code space', () => {
  const gcd = (a: bigint, b: bigint): bigint => (b ? gcd(b, a % b) : a);
  assert.equal(gcd(MULTIPLIER, SPACE), 1n);
});

test('input validation accepts http(s) only', () => {
  assert.equal(parseNewLink({ url: 'https://example.com' }).url, 'https://example.com/');
  for (const url of ['javascript:alert(1)', 'ftp://x', 'nope', '']) {
    assert.throws(() => parseNewLink({ url }), { status: 400 });
  }
  assert.throws(() => parseNewLink({ url: 'https://a.io', alias: 'LAB' }), { status: 400 });
});

test('percentile picks the nearest rank', () => {
  const values = Array.from({ length: 100 }, (_, i) => i + 1);
  assert.equal(percentile(values, 50), 50);
  assert.equal(percentile(values, 95), 95);
  assert.equal(percentile([], 95), 0);
});
