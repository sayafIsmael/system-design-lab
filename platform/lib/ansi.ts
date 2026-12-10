/** Terminal colours, switched off by NO_COLOR or when output is not a terminal. */
const enabled = !process.env.NO_COLOR && (process.stdout.isTTY || process.env.FORCE_COLOR === '1');
const paint = (code: string) => (text: string) => (enabled ? `\x1b[${code}m${text}\x1b[0m` : text);

export const bold = paint('1');
export const dim = paint('2');
export const red = paint('31');
export const green = paint('32');
export const yellow = paint('33');
export const blue = paint('34');
export const cyan = paint('36');

export const visible = (text: string) => text.replace(/\x1b\[[0-9;]*m/g, '').length;
const pad = (text: string, width: number) => text + ' '.repeat(Math.max(0, width - visible(text)));

export function box(title: string, lines: string[], width = 74): string {
  const inner = Math.max(width, ...lines.map(visible), title.length + 4) + 2;
  const top = `╭─ ${bold(title)} ${'─'.repeat(inner - title.length - 3)}╮`;
  return [top, ...lines.map((l) => `│ ${pad(l, inner - 2)} │`), `╰${'─'.repeat(inner)}╯`].join('\n');
}

export function table(rows: string[][]): string[] {
  const widths = rows[0]!.map((_, i) => Math.max(...rows.map((r) => visible(r[i] ?? ''))));
  return rows.map((r) => r.map((cell, i) => pad(cell, widths[i]!)).join('  ').trimEnd());
}

const BLOCKS = '▁▂▃▄▅▆▇█';
export function sparkline(values: number[]): string {
  const max = Math.max(1, ...values);
  return values.map((v) => BLOCKS[Math.min(7, Math.floor((v / max) * 7.999))]).join('');
}
