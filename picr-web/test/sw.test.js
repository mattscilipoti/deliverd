// Every file the page loads must be in the service worker's list, or it will not work offline.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

const root = new URL('..', import.meta.url).pathname;
const walk = (dir) => readdirSync(join(root, dir), { withFileTypes: true })
  .flatMap((d) => (d.isDirectory() ? walk(join(dir, d.name)) : [join(dir, d.name)]));

test('sw.js lists every script, the page, the styles and the icon', () => {
  const sw = readFileSync(join(root, 'sw.js'), 'utf8');
  const listed = new Set([...sw.matchAll(/"([^"]+)"/g)].map((m) => m[1]));
  for (const f of [...walk('js'), 'index.html', 'styles.css', 'manifest.webmanifest', 'icons/icon.svg']) {
    assert.ok(listed.has(f), `${f} is not in sw.js`);
  }
});
