import { HttpError } from '../../../platform/lib/http.ts';

export const CODE_PATTERN = /^[A-Za-z0-9_-]{3,32}$/;
const RESERVED = new Set(['api', 'lab', 'assets', 'health', 'metrics', 'admin']);
const MAX_URL = 2048;
const MAX_TTL = 60 * 60 * 24 * 365;

export interface NewLink { url: string; alias: string | null; ttlSeconds: number | null }

export function parseNewLink(body: Record<string, unknown>): NewLink {
  const { url, alias = null, ttlSeconds = null } = body;
  if (typeof url !== 'string' || !url || url.length > MAX_URL) {
    throw new HttpError(400, `url is required and must be at most ${MAX_URL} characters`);
  }
  let parsed: URL;
  try { parsed = new URL(url); } catch { throw new HttpError(400, 'url must be an absolute URL'); }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    throw new HttpError(400, 'url must start with http:// or https://');
  }
  if (alias !== null && (typeof alias !== 'string' || !CODE_PATTERN.test(alias))) {
    throw new HttpError(400, 'alias must be 3 to 32 letters, digits, _ or -');
  }
  if (typeof alias === 'string' && RESERVED.has(alias.toLowerCase())) {
    throw new HttpError(400, 'alias is reserved');
  }
  if (ttlSeconds !== null && (typeof ttlSeconds !== 'number' || !Number.isInteger(ttlSeconds) || ttlSeconds < 1 || ttlSeconds > MAX_TTL)) {
    throw new HttpError(400, 'ttlSeconds must be a whole number of seconds, from 1 to one year');
  }
  return { url: parsed.href, alias, ttlSeconds };
}
