/** Moves click events from the stream into PostgreSQL, at least once. */
import { str } from '../../../platform/lib/env.ts';
import { CLICK_STREAM, createCache } from './cache.ts';
import { createPool } from './store.ts';

const GROUP = 'analytics';
const CONSUMER = str('INSTANCE', 'worker-1');
const pool = createPool();
const cache = createCache({ blocking: true });
const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

type Entry = [id: string, fields: string[]];

async function read(from: '0' | '>'): Promise<Entry[]> {
  const reply = (await cache.xreadgroup('GROUP', GROUP, CONSUMER, 'COUNT', 500, 'BLOCK', 1000, 'STREAMS', CLICK_STREAM, from)) as
    | [string, Entry[]][]
    | null;
  return reply?.[0]?.[1] ?? [];
}

async function save(entries: Entry[]) {
  const ids = entries.map(([id]) => id);
  const codes = entries.map(([, fields]) => fields[1]);
  const times = ids.map((id) => new Date(Number(id.split('-')[0])));
  await pool.query(
    `INSERT INTO clicks (event_id, code, clicked_at)
     SELECT * FROM unnest($1::text[], $2::text[], $3::timestamptz[])
     ON CONFLICT (event_id) DO NOTHING`,
    [ids, codes, times],
  );
  // Acknowledge only after the write succeeded.
  await cache.xack(CLICK_STREAM, GROUP, ...ids);
}

console.log(`[${CONSUMER}] consuming "${CLICK_STREAM}"`);
for (;;) {
  try {
    await cache.xgroup('CREATE', CLICK_STREAM, GROUP, '0', 'MKSTREAM').catch((error: Error) => {
      if (!error.message.includes('BUSYGROUP')) throw error;
    });
    // First retry anything delivered earlier but never acknowledged.
    let batch = await read('0');
    if (!batch.length) batch = await read('>');
    if (batch.length) await save(batch);
  } catch {
    await sleep(500);
  }
}
