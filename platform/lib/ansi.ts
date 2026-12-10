/** Terminal colours, switched off by NO_COLOR or when output is not a terminal. */
const enabled = !process.env.NO_COLOR && (process.stdout.isTTY || process.env.FORCE_COLOR === '1');
const paint = (code: string) => (text: string) => (enabled ? `\x1b[${code}m${text}\x1b[0m` : text);

export const bold = paint('1');
export const dim = paint('2');
export const red = paint('31');
export const green = paint('32');
export const yellow = paint('33');
export const blue = paint('34');
export const magenta = paint('35');
export const cyan = paint('36');

export const visible = (text: string) => text.replace(/\x1b\[[0-9;]*m/g, '').length;
const pad = (text: string, width: number) => text + ' '.repeat(Math.max(0, width - visible(text)));

export function box(title: string, lines: string[], width = 74): string {
  const inner = Math.max(width, ...lines.map(visible), visible(title) + 4) + 2;
  const top = `${dim('╭─')} ${bold(title)} ${dim(`${'─'.repeat(inner - visible(title) - 3)}╮`)}`;
  const side = dim('│');
  return [top, ...lines.map((l) => `${side} ${pad(l, inner - 2)} ${side}`), dim(`╰${'─'.repeat(inner)}╯`)].join('\n');
}

export function table(rows: string[][]): string[] {
  const widths = rows[0]!.map((_, i) => Math.max(...rows.map((r) => visible(r[i] ?? ''))));
  return rows.map((r) => r.map((cell, i) => pad(cell, widths[i]!)).join('  ').trimEnd());
}

/** A horizontal bar `width` cells wide; any value above zero shows at least one cell. */
export function bar(value: number, max: number, width: number, colour = blue): string {
  const filled = value > 0 ? Math.max(1, Math.min(width, Math.round((value / Math.max(max, 1e-9)) * width))) : 0;
  return colour('█'.repeat(filled)) + dim('░'.repeat(width - filled));
}

const BLOCKS = '▁▂▃▄▅▆▇█';
export function sparkline(values: number[]): string {
  const max = Math.max(1, ...values);
  return values.map((v) => BLOCKS[Math.min(7, Math.floor((v / max) * 7.999))]).join('');
}
