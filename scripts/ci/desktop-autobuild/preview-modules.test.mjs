import { strict as assert } from 'node:assert';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { select, resolveBash } from './preview-modules.mjs';

test('preview selects only native bundled sources without a release lock', () => {
  const p = { id: 'dev.lithe.test.preview', version: '1.0.0', defaultBundled: true, target: 'darwin-arm64', localArchive: 'fixture/dist/package' };
  const optional = { ...p, id: 'dev.lithe.test.optional', defaultBundled: false, optional: true, localArchive: 'extra/dist/package' };
  const catalog = { schemaVersion: 1, plugins: [p, optional, { ...optional, target: 'darwin-amd64' }, { ...p, target: 'darwin-amd64' }, { ...p, updateOnly: true, defaultBundled: false }] };
  assert.deepEqual(select(catalog, p.target).plugins, [p, optional]);
  assert.throws(() => select(catalog, 'linux-amd64'), /Missing bundled/);
  assert.throws(() => select({ schemaVersion: 1, plugins: [{ ...p, localArchive: '../dist/package' }] }, p.target), /Invalid/);
});

test('resolveBash prefers BASH_EXE and rejects Windows WSL bash', () => {
  assert.equal(resolveBash({}, 'darwin'), 'bash');
  assert.equal(resolveBash({ BASH_EXE: '/opt/bash' }, 'linux'), '/opt/bash');

  const gitBash = 'C:\\Program Files\\Git\\usr\\bin\\bash.exe';
  assert.equal(resolveBash({ BASH_EXE: gitBash }, 'win32', (p) => p === gitBash), gitBash);
  assert.equal(
    resolveBash(
      { BASH_EXE: 'C:\\Windows\\System32\\bash.exe' },
      'win32',
      (p) => p === 'C:\\Program Files\\Git\\bin\\bash.exe',
    ),
    'C:\\Program Files\\Git\\bin\\bash.exe',
  );
  assert.throws(
    () => resolveBash({ BASH_EXE: 'C:\\Windows\\System32\\bash.exe' }, 'win32', () => false),
    /WSL bash/,
  );
});

test('AutoBuild uses local packaging without release download or publisher credentials', () => {
  const workflow = readFileSync(new URL('../../../.github/workflows/desktop-autobuild.yml', import.meta.url), 'utf8');
  assert.match(workflow, /preview-modules\.mjs/);
  assert.doesNotMatch(workflow, /official-plugins|LITHE_DISTRIBUTION|LITHE_PLUGIN_PACKAGE_PRIVATE_KEY|vars\.LITHE_PLUGIN_PUBLISHER_KEYS/);
  const buildSection = workflow.slice(workflow.indexOf('\n  build:\n'));
  const checkoutStep = buildSection.slice(
    buildSection.indexOf('Check out the pinned source'),
    buildSection.indexOf('Download the remote server builds'),
  );
  assert.match(checkoutStep, /fetch-depth:\s*0/);
  assert.match(buildSection, /export BASH_EXE=/);
});

test('native-modules workflow does not invoke bare bash via Python subprocess', () => {
  const workflow = readFileSync(new URL('../../../.github/workflows/native-modules.yml', import.meta.url), 'utf8');
  assert.doesNotMatch(workflow, /subprocess\.run\(\s*\[\s*'bash'/);
  assert.match(workflow, /uses: \.\/\.github\/actions\/setup-module-build/);
  const setup = readFileSync(new URL('../../../.github/actions/setup-module-build/action.yml', import.meta.url), 'utf8');
  assert.match(setup, /BASH_EXE="\$\(cygpath -w "\$BASH"\)"/);
});

test('.gitattributes keeps module Zig and shell scripts LF on Windows checkouts', () => {
  const attrs = readFileSync(new URL('../../../.gitattributes', import.meta.url), 'utf8');
  assert.match(attrs, /^module\/\*\*\/\*\.zig\s+text\s+eol=lf$/m);
  assert.match(attrs, /^module\/\*\*\/\*\.sh\s+text\s+eol=lf$/m);
});
