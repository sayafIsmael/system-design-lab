/** Typed access to environment variables, so a bad value fails at start-up. */
export function str(name: string, fallback: string): string {
  return process.env[name] || fallback;
}

export function int(name: string, fallback: number): number {
  const raw = process.env[name];
  if (!raw) return fallback;
  const value = Number(raw);
  if (!Number.isInteger(value)) throw new Error(`${name} must be an integer, got "${raw}"`);
  return value;
}
