/** PostgreSQL access: the system of record. */
import { readFileSync } from 'node:fs';
import pg from 'pg';
import { str } from '../../../platform/lib/env.ts';

export interface Link { code: string; url: string; expiresAt: string | null; createdAt: string }

export function createPool() {
  const pool = new pg.Pool({
    connectionString: str('DATABASE_URL', 'postgres://lab:lab@localhost:5432/lab'),
    max: 10,
    connectionTimeoutMillis: 800,
    query_timeout: 3000,
  });
  pool.on('error', () => { /* the next query reports the problem */ });
  return pool;
}

export async function migrate(pool: pg.Pool) {
  const sql = readFileSync(new URL('../db/001_init.sql', import.meta.url), 'utf8');
  const client = await pool.connect();
  try {
    // Several instances start together; the advisory lock lets one migrate at a time.
    await client.query('SELECT pg_advisory_lock(1001)');
    await client.query(sql);
    await client.query('SELECT pg_advisory_unlock(1001)');
  } finally {
    client.release();
  }
}

const COLUMNS = 'code, url, expires_at AS "expiresAt", created_at AS "createdAt"';

export async function nextSequence(pool: pg.Pool): Promise<bigint> {
  const { rows } = await pool.query("SELECT nextval('link_seq') AS n");
  return BigInt(rows[0].n);
}

/** Returns null when the code is already taken. */
export async function insertLink(pool: pg.Pool, code: string, url: string, ttlSeconds: number | null): Promise<Link | null> {
  const { rows } = await pool.query(
    `INSERT INTO links (code, url, expires_at)
     VALUES ($1, $2, now() + make_interval(secs => $3))
     ON CONFLICT (code) DO NOTHING RETURNING ${COLUMNS}`,
    [code, url, ttlSeconds],
  );
  return rows[0] ?? null;
}

export async function findLink(pool: pg.Pool, code: string): Promise<Link | null> {
  const { rows } = await pool.query(`SELECT ${COLUMNS} FROM links WHERE code = $1`, [code]);
  return rows[0] ?? null;
}

export async function recentLinks(pool: pg.Pool, limit: number) {
  const { rows } = await pool.query(
    `SELECT l.code, l.url, l.expires_at AS "expiresAt", count(c.event_id)::int AS clicks
     FROM links l LEFT JOIN clicks c USING (code)
     GROUP BY l.code ORDER BY l.created_at DESC LIMIT $1`,
    [limit],
  );
  return rows;
}

export async function clickCount(pool: pg.Pool, code: string): Promise<number> {
  const { rows } = await pool.query('SELECT count(*)::int AS n FROM clicks WHERE code = $1', [code]);
  return rows[0].n;
}
