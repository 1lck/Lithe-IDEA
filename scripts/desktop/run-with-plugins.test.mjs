import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

test('dev rebuild refreshes bundled copies but preserves uninstall markers and manual installs', t => {
  const scripts = fileURLToPath(new URL('.', import.meta.url));
  const root = mkdtempSync(join(scripts, '.dev-injection-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const dir = path => mkdirSync(join(root, path), { recursive: true });
  const script = (path, body) => writeFileSync(join(root, path), `#!/bin/bash\nset -eu\n${body}\n`, { mode: 0o755 });
  dir('scripts/desktop');
  dir('desktop/internal/pluginservice');
  dir('bin');
  copyFileSync(join(scripts, 'run-with-plugins.sh'), join(root, 'scripts/desktop/run-with-plugins.sh'));
  script('bin/go', `case "$*" in
    'env GOOS') echo darwin ;;
    'env GOARCH') echo arm64 ;;
    'env GOEXE'|run*) : ;;
    *) exit 1 ;;
  esac`);
  script('scripts/desktop/desktop-go.sh', `if [[ $1 == run ]]; then
    [[ "$LITHE_OFFICIAL_PLUGIN_ICON_ROOT" == */module ]]
    mkdir -p "$5"
    touch "$5/index.json" "$5/0.zip"
  fi`);
  const home = 'Library/Application Support/Lithe Desktop/plugins';
  const plugins = ['removed', 'active', 'manual', 'fresh'].map(name => {
    const id = `dev.lithe.test.${name}`;
    const localArchive = `${name}/dist/package`;
    dir(`module/${localArchive}`);
    dir(`module/${name}/scripts/build`);
    script(`module/${name}/scripts/build/plugin.sh`, ':');
    if (name !== 'fresh') dir(`${home}/.bundled/${id}`);
    if (name === 'active') dir(`${home}/.bundled/${id}/native`);
    if (name === 'active' || name === 'manual') dir(`${home}/${id}/1.0.0`);
    return { id, localArchive, defaultBundled: true, target: 'darwin-arm64', version: '1.0.0' };
  });
  writeFileSync(join(root, 'module/official-plugins.json'), JSON.stringify({ schemaVersion: 1, plugins }));
  execFileSync('bash', ['scripts/desktop/run-with-plugins.sh', '--build-only'], {
    cwd: root, timeout: 10000, env: { HOME: root, PATH: `${root}/bin:${process.env.PATH}` },
  });
  const exists = path => existsSync(join(root, home, path));
  assert.ok(exists('.bundled/dev.lithe.test.removed'), 'rebuild lost the uninstall marker');
  assert.ok(!exists('dev.lithe.test.active') && !exists('.bundled/dev.lithe.test.active'));
  assert.ok(exists('dev.lithe.test.manual/1.0.0'));
  assert.ok(!exists('.bundled/dev.lithe.test.fresh'));
});
