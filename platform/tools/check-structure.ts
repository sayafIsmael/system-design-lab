/** Fails when a built system does not follow docs/SYSTEM_GUIDE.md. */
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../../', import.meta.url));
export const REQUIRED = [
  'README.md', 'compose.yaml', 'system.ts', 'scenarios.ts', 'services', 'web', 'api/openapi.yaml',
  'docs/requirements.md', 'docs/capacity.md', 'docs/runbook.md', 'docs/adr', 'requests', 'tests',
];

const catalog: { id: string; status: string }[] = JSON.parse(readFileSync(`${root}systems/catalog.json`, 'utf8'));
const problems: string[] = [];
for (const { id, status } of catalog) {
  if (status === 'planned') continue;
  for (const path of REQUIRED) {
    if (!existsSync(`${root}systems/${id}/${path}`)) problems.push(`${id}: missing ${path}`);
  }
}
for (const entry of readdirSync(`${root}systems`, { withFileTypes: true })) {
  if (entry.isDirectory() && entry.name !== '_template' && !catalog.some((c) => c.id === entry.name)) {
    problems.push(`${entry.name}: not listed in systems/catalog.json`);
  }
}
if (problems.length) {
  console.error(problems.join('\n'));
  process.exit(1);
}
console.log('Structure OK');
