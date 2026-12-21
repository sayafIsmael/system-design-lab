// Small DOM helpers. All text goes in through textContent.
export const $ = (selector) => document.querySelector(selector);
export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

export function h(tag, props = {}, ...children) {
  const el = tag.startsWith('svg:')
    ? document.createElementNS('http://www.w3.org/2000/svg', tag.slice(4))
    : document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (key.startsWith('on')) el.addEventListener(key.slice(2), value);
    else if (value !== undefined && value !== false) el.setAttribute(key, value);
  }
  el.append(...children.flat(Infinity).filter((c) => c !== null && c !== undefined));
  return el;
}

export const table = (head, rows) => [
  h('tr', {}, head.map((c) => h('th', {}, c))),
  ...rows.map((r) => h('tr', {}, r.map((c) => h('td', {}, c)))),
];
