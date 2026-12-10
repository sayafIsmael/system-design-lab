/** `npm run new -- 02-rate-limiter` creates the folder skeleton from the template. */
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const id = process.argv[2] ?? '';
if (!/^\d{2}-[a-z0-9-]+$/.test(id)) {
  console.error('Usage: npm run new -- NN-name   (for example 02-rate-limiter)');
  process.exit(1);
}
const root = fileURLToPath(new URL('../../', import.meta.url));
const target = `${root}systems/${id}`;
if (existsSync(target)) {
  console.error(`${target} already exists`);
  process.exit(1);
}
const readme = readFileSync(`${root}systems/_template/README.md`, 'utf8').replaceAll('NN-name', id);
const files: Record<string, string> = {
  'README.md': readme,
  'docs/requirements.md': '# Requirements\n\n## Functional\n\n## Targets\n\n## Out of scope\n',
  'docs/capacity.md': '# Capacity estimates\n\nShow the arithmetic and label every assumption.\n',
  'docs/runbook.md': '# Runbook\n\n| Symptom | Check | Action |\n| --- | --- | --- |\n',
  'docs/adr/0001-first-decision.md': '# 0001. Title\n\n## Context\n\n## Options\n\n## Decision\n\n## Cost of this decision\n',
};
for (const [path, content] of Object.entries(files)) {
  mkdirSync(dirname(`${target}/${path}`), { recursive: true });
  writeFileSync(`${target}/${path}`, content);
}
console.log(`Created systems/${id}. Follow docs/SYSTEM_GUIDE.md. Keep its status "planned" until it passes npm run check.`);
