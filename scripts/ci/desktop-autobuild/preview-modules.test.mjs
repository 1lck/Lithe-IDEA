import { strict as assert } from 'node:assert';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { select } from './preview-modules.mjs';

test('preview selects only native bundled sources without a release lock', () => {
  const p = { id: 'dev.lithe.test.preview', version: '1.0.0', defaultBundled: true, target: 'darwin-arm64', localArchive: 'fixture/dist/package' };
  const catalog = { schemaVersion: 1, plugins: [p, { ...p, target: 'darwin-amd64' }, { ...p, updateOnly: true, defaultBundled: false }] };
  assert.deepEqual(select(catalog, p.target).plugins, [p]);
  assert.throws(() => select(catalog, 'linux-amd64'), /Missing bundled/);
  assert.throws(() => select({ schemaVersion: 1, plugins: [{ ...p, localArchive: '../dist/package' }] }, p.target), /Invalid/);
});

test('AutoBuild uses local packaging without release download or publisher credentials', () => {
  const workflow = readFileSync(new URL('../../../.github/workflows/desktop-autobuild.yml', import.meta.url), 'utf8');
  assert.match(workflow, /preview-modules\.mjs/);
  assert.doesNotMatch(workflow, /official-plugins|LITHE_DISTRIBUTION|LITHE_PLUGIN_PACKAGE_PRIVATE_KEY|vars\.LITHE_PLUGIN_PUBLISHER_KEYS/);
});
