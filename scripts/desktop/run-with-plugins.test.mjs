import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

test('dev rebuild injects every registered module, refreshes bundled copies and preserves uninstall markers and manual installs', t => {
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
    cp "$3" selected.json
    mkdir -p "$5"
    touch "$5/index.json" "$5/0.zip"
  fi`);
  const home = 'Library/Application Support/Lithe Desktop/plugins';
  const plugins = ['removed', 'active', 'manual', 'fresh', 'unreleased', 'update'].map(name => {
    const id = `dev.lithe.test.${name}`;
    const localArchive = `${name}/dist/package`;
    dir(`module/${localArchive}`);
    dir(`module/${name}/scripts/build`);
    script(`module/${name}/scripts/build/plugin.sh`, ':');
    if (['removed', 'active', 'manual'].includes(name)) dir(`${home}/.bundled/${id}`);
    if (name === 'active') dir(`${home}/.bundled/${id}/native`);
    if (name === 'active' || name === 'manual') dir(`${home}/${id}/1.0.0`);
    const release = name === 'update' ? { updateOnly: true } : { defaultBundled: name !== 'unreleased' };
    return { id, localArchive, ...release, target: 'darwin-arm64', version: '1.0.0' };
  });
  const catalog = JSON.stringify({ schemaVersion: 1, plugins });
  writeFileSync(join(root, 'module/official-plugins.json'), catalog);
  execFileSync('bash', ['scripts/desktop/run-with-plugins.sh', '--build-only'], {
    cwd: root, timeout: 10000, env: { HOME: root, PATH: `${root}/bin:${process.env.PATH}` },
  });
  const selected = JSON.parse(readFileSync(join(root, 'selected.json'), 'utf8')).plugins;
  assert.deepEqual(selected.map(p => p.id.split('.').at(-1)), ['removed', 'active', 'manual', 'fresh', 'unreleased']);
  assert.ok(selected.every(p => p.defaultBundled), 'bundle-plugins skips entries that are not default');
  assert.equal(readFileSync(join(root, 'module/official-plugins.json'), 'utf8'), catalog);
  const exists = path => existsSync(join(root, home, path));
  assert.ok(exists('.bundled/dev.lithe.test.removed'), 'rebuild lost the uninstall marker');
  assert.ok(!exists('dev.lithe.test.active') && !exists('.bundled/dev.lithe.test.active'));
  assert.ok(exists('dev.lithe.test.manual/1.0.0'));
  assert.ok(!exists('.bundled/dev.lithe.test.fresh'));
});

test('split acceptance requires a matching package, embeds it as a default and never edits user data', t => {
  const scripts = fileURLToPath(new URL('.', import.meta.url));
  const root = mkdtempSync(join(scripts, '.split-injection-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const id = 'dev.lithe.test.preview';
  const home = 'Library/Application Support/Lithe Desktop/plugins';
  for (const dir of ['bin', 'desktop/internal/pluginservice', 'scripts/desktop', 'module/preview/scripts/build',
    'core/rust/crates/core', `${home}/${id}`, `${home}/.bundled/${id}/native`]) {
    mkdirSync(join(root, dir), { recursive: true });
  }
  const script = (name, body) => writeFileSync(join(root, name), `#!/bin/bash\nset -eu\n${body}\n`, { mode: 0o755 });
  copyFileSync(join(scripts, 'run-with-plugins.sh'), join(root, 'scripts/desktop/run-with-plugins.sh'));
  writeFileSync(join(root, 'core/rust/crates/core/Cargo.toml'), '[features]\nbuiltin-ai = []\n');
  script('bin/go', `case "$*" in
    'env GOOS') echo darwin ;;
    'env GOARCH') echo arm64 ;;
    'env GOEXE') : ;;
    run*)
      case "$MODE" in
        fail) echo 'signing failed' >&2; exit 1 ;;
        no-key) : ;;
        *) echo fixture-key ;;
      esac ;;
    *) exit 1 ;;
  esac`);
  script('scripts/desktop/desktop-go.sh', `[[ $LITHE_DESKTOP_NO_BUILTIN_AI == 1 ]]
    if [[ $1 == run ]]; then
      python3 -c 'import json,sys; p, = json.load(open(sys.argv[1]))["plugins"]; assert p["defaultBundled"] and p["target"] == sys.argv[2]' "$3" "$4"
      mkdir -p "$5"
      echo '[{"id":"${id}","archive":"0.zip"}]' > "$5/index.json"
      if [[ $MODE == empty-index ]]; then echo '[]' > "$5/index.json"; fi
      echo zip > "$5/0.zip"
    else
      [[ $* == *lithe_bundled_plugins* ]]
      touch built
    fi`);
  const env = { HOME: root, PATH: `${root}/bin:${process.env.PATH}`, LITHE_CORE_RUST_DIR: 'core', LITHE_DESKTOP_NO_BUILTIN_AI: '1' };
  const run = () => execFileSync('bash', ['scripts/desktop/run-with-plugins.sh', '--build-only', '--plugin', 'preview'], {
    cwd: root, timeout: 10000, env, stdio: 'pipe',
  });
  assert.throws(run, /catalog/i);
  const catalog = join(root, 'module/official-plugins.json');
  const entry = { id, version: '1.0.0', localArchive: 'preview/dist/package', defaultBundled: false };
  const register = target => writeFileSync(catalog, JSON.stringify({ schemaVersion: 1, plugins: [{ ...entry, target }] }));
  register('linux-arm64');
  assert.throws(run, /No matching/);
  register('darwin-arm64');
  const build = 'module/preview/scripts/build/plugin.sh';
  script(build, 'exit 1');
  assert.throws(run, /failed package/);
  script(build, ':');
  assert.throws(run, /Expected packaged/);
  assert.ok(!existsSync(join(root, 'built')));
  script(build, 'mkdir -p "$HOME/module/preview/dist/package"');
  for (const [mode, message] of [['fail', /signing failed/], ['no-key', /publisher key/], ['empty-index', /reviewed development bundle/]]) {
    env.MODE = mode;
    assert.throws(run, message);
    assert.ok(!existsSync(join(root, 'built')));
    assert.ok(!existsSync(join(root, 'desktop/internal/pluginservice/bundled')));
  }
  env.MODE = 'success';
  run();
  assert.ok(existsSync(join(root, 'built')));
  assert.ok(existsSync(join(root, home, id)));
  assert.ok(existsSync(join(root, home, '.bundled', id, 'native')));
  assert.ok(!existsSync(join(root, 'desktop/internal/pluginservice/bundled')));
});
