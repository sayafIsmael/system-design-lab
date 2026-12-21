// Line charts and sparklines, drawn as plain SVG.
import { h } from './dom.js';

/** A round number at or above the largest value, so the axis reads cleanly. */
function ceiling(value) {
  const step = 10 ** Math.floor(Math.log10(value));
  return [1, 2, 4, 5, 10].map((m) => m * step).find((limit) => limit >= value);
}
const format = (n) => n.toLocaleString('en-US', { maximumFractionDigits: 1 });

export function sparkline(values) {
  const width = 100, height = 26;
  const max = Math.max(1, ...values);
  const points = values.map((v, i) => `${(i / Math.max(1, values.length - 1)) * width},${height - 2 - (v / max) * (height - 4)}`);
  return h('svg:svg', { viewBox: `0 0 ${width} ${height}`, class: 'spark', preserveAspectRatio: 'none', 'aria-hidden': 'true' },
    h('svg:polyline', { points: points.join(' ') }));
}

// The pointer position survives redraws, so the readout does not vanish while data arrives.
const hovered = new Map();

export function lineChart(target, series, keys, unit) {
  const box = document.querySelector(target);
  const width = 760, height = 200, left = 52, right = 64, bottom = 24, top = 12;
  const max = ceiling(Math.max(1, ...series.flatMap((p) => keys.map(([k]) => p[k]))));
  const x = (i) => left + (i / Math.max(1, series.length - 1)) * (width - left - right);
  const y = (v) => top + (1 - v / max) * (height - top - bottom);
  const line = (key) => series.map((p, i) => `${x(i)},${y(p[key])}`).join(' ');

  const svg = h('svg:svg', { viewBox: `0 0 ${width} ${height}`, role: 'img', 'aria-label': keys.map(([, , name]) => name).join(' and ') },
    [0, 0.25, 0.5, 0.75, 1].map((f) => [
      h('svg:line', { class: f ? 'grid' : 'axis', x1: left, x2: width - right, y1: y(max * f), y2: y(max * f) }),
      h('svg:text', { class: 'tick', x: left - 8, y: y(max * f) + 4, 'text-anchor': 'end' }, format(max * f))]),
    series.length ? [
      h('svg:text', { class: 'tick', x: left, y: height - 6 }, `${series[0].t} s`),
      h('svg:text', { class: 'tick', x: width - right, y: height - 6, 'text-anchor': 'end' }, `${series.at(-1).t} s`),
    ] : h('svg:text', { class: 'tick', x: (left + width - right) / 2, y: height / 2, 'text-anchor': 'middle' }, 'Start a load test to see data'),
    keys.map(([key, cls]) => series.length ? [
      keys.length === 1 ? h('svg:polygon', { class: `area ${cls}`, points: `${x(0)},${y(0)} ${line(key)} ${x(series.length - 1)},${y(0)}` }) : null,
      h('svg:polyline', { class: `line ${cls}`, points: line(key) }),
      h('svg:circle', { class: `dot ${cls}`, r: 4, cx: x(series.length - 1), cy: y(series.at(-1)[key]) }),
    ] : null),
    // Direct labels at the line ends, pushed apart when the lines end close together.
    series.length ? keys.map(([key, , name], i) => {
      let ly = y(series.at(-1)[key]) + 4;
      const other = keys[1 - i];
      if (other && Math.abs(y(series.at(-1)[other[0]]) + 4 - ly) < 14) ly += i ? -7 : 7;
      return h('svg:text', { class: 'end', x: width - right + 10, y: ly }, name);
    }) : null);

  const cross = h('svg:line', { class: 'cross', y1: top, y2: height - bottom, visibility: 'hidden' });
  const tip = h('div', { class: 'tip', hidden: '' });
  svg.append(cross);

  const show = (fraction) => {
    if (!series.length) return;
    const px = fraction * width;
    const i = Math.max(0, Math.min(series.length - 1, Math.round(((px - left) / (width - left - right)) * (series.length - 1))));
    cross.setAttribute('x1', x(i));
    cross.setAttribute('x2', x(i));
    cross.setAttribute('visibility', 'visible');
    tip.replaceChildren(h('span', { class: 'muted' }, `second ${series[i].t}`),
      ...keys.map(([key, cls, name]) => h('span', {}, h('i', { class: `key ${cls}` }), h('b', {}, format(series[i][key])), ` ${name === unit ? unit : `${unit} ${name}`}`)));
    tip.hidden = false;
    tip.classList.toggle('flip', x(i) > width / 2);
    tip.style.left = `${(x(i) / width) * 100}%`;
  };
  svg.addEventListener('pointermove', (event) => {
    const bounds = svg.getBoundingClientRect();
    const fraction = (event.clientX - bounds.left) / bounds.width;
    hovered.set(target, fraction);
    show(fraction);
  });
  svg.addEventListener('pointerleave', () => {
    hovered.delete(target);
    tip.hidden = true;
    cross.setAttribute('visibility', 'hidden');
  });
  box.replaceChildren(svg, tip);
  if (hovered.has(target)) show(hovered.get(target));
}
