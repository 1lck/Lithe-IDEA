import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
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
  const plugins = ['removed', 'active', 'manual', 'fresh', 'unreleased', 'optional', 'update'].map(name => {
    const id = `dev.lithe.test.${name}`;
    const localArchive = `${name}/dist/package`;
    dir(`module/${localArchive}`);
    dir(`module/${name}/scripts/build`);
    script(`module/${name}/scripts/build/plugin.sh`, ':');
    if (['removed', 'active', 'manual'].includes(name)) dir(`${home}/.bundled/${id}`);
    if (name === 'active') dir(`${home}/.bundled/${id}/native`);
    if (name === 'active' || name === 'manual') dir(`${home}/${id}/1.0.0`);
    const release = name === 'update' ? { updateOnly: true } : { defaultBundled: name !== 'unreleased' };
    if (name === 'optional') return { id, localArchive, target: 'darwin-arm64', version: '1.0.0', optional: true, defaultBundled: false };
    return { id, localArchive, ...release, target: 'darwin-arm64', version: '1.0.0' };
  });
  const catalog = JSON.stringify({ schemaVersion: 1, plugins });
  writeFileSync(join(root, 'module/official-plugins.json'), catalog);
  execFileSync('bash', ['scripts/desktop/run-with-plugins.sh', '--build-only'], {
    cwd: root, timeout: 10000, env: { HOME: root, PATH: `${root}/bin:${process.env.PATH}`, PLUGIN_JOBS: '1' },
  });
  const selected = JSON.parse(readFileSync(join(root, 'selected.json'), 'utf8')).plugins;
  assert.deepEqual(selected.map(p => p.id.split('.').at(-1)), ['removed', 'active', 'manual', 'fresh', 'unreleased', 'optional']);
  assert.ok(selected.slice(0, -1).every(p => p.defaultBundled));
  assert.deepEqual(selected.at(-1), plugins.find(p => p.optional));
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
  const entry = { id, version: '1.0.0', localArchive: 'preview/dist/package', defaultBundled: true };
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

test('local runs build modules side by side by default and only run module tests with --test', t => {
  const scripts = fileURLToPath(new URL('.', import.meta.url));
  const root = mkdtempSync(join(scripts, '.module-report-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  for (const dir of ['bin', 'desktop/internal/pluginservice', 'scripts/desktop']) mkdirSync(join(root, dir), { recursive: true });
  const script = (name, body) => writeFileSync(join(root, name), `#!/bin/bash\nset -eu\n${body}\n`, { mode: 0o755 });
  copyFileSync(join(scripts, 'run-with-plugins.sh'), join(root, 'scripts/desktop/run-with-plugins.sh'));
  script('bin/go', `case "$*" in
    'env GOOS') echo darwin ;;
    'env GOARCH') echo arm64 ;;
    *) : ;;
  esac`);
  script('scripts/desktop/build-desktop-core.sh', `[[ $1 == --checkout-only ]] || exit 1
    [[ ! -e "$HOME/module/left/dist" ]] || exit 1
    mkdir -p "$HOME/.artifacts/desktop/lithe-core-rust/source/.git"
    touch "$HOME/core.ready"`);
  script('scripts/desktop/desktop-go.sh', `if [[ $1 == run ]]; then
    mkdir -p "$5"
    touch "$5/index.json" "$5/0.zip"
  else
    out=$5
    printf '#!/bin/bash\\necho client started\\n' > "$out"
    chmod +x "$out"
  fi`);
  // The first two only pass together: each step waits until the other module is at it as well.
  const meet = (step, other) => `touch "$HOME/$name.${step}"
    for _ in {1..200}; do [[ ! -e "$HOME/${other}.${step}" ]] || break; sleep 0.05; done
    [[ -e "$HOME/${other}.${step}" ]]`;
  const packs = {
    left: meet('build', 'right'),
    right: meet('build', 'left'),
    broken: 'echo "no compiler"; exit 1',
  };
  const tests = {
    left: meet('test', 'right'),
    right: meet('test', 'left'),
    flawed: 'echo "expected blue"; exit 3',
    unavailable: 'echo compiling; echo "needs a display"; exit 77',
    broken: 'touch "$HOME/broken.started"',
  };
  const plugins = Object.entries(tests).map(([name, body]) => {
    mkdirSync(join(root, `module/${name}/scripts/build`), { recursive: true });
    script(`module/${name}/scripts/build/plugin.sh`, `name=${name}
      if [[ $1 == test ]]; then
        ${body}
        exit 0
      fi
      [[ $1 == package && -e "$HOME/core.ready" ]]
      ${packs[name] ?? ':'}
      mkdir -p "$HOME/module/${name}/dist/package"`);
    return { id: `dev.lithe.test.${name}`, version: '1.2.0', localArchive: `${name}/dist/package`, defaultBundled: true, target: 'darwin-arm64' };
  });
  writeFileSync(join(root, 'module/official-plugins.json'), JSON.stringify({ schemaVersion: 1, plugins }));
  const run = (...args) => {
    const { status, stdout, stderr } = spawnSync('bash', ['scripts/desktop/run-with-plugins.sh', ...args], {
      cwd: root, timeout: 30000, encoding: 'utf8', env: { HOME: root, PATH: `${root}/bin:${process.env.PATH}`, PLUGIN_JOBS: '2' },
    });
    assert.equal(status, 0, stdout + stderr);
    return { stdout, stderr };
  };

  const defaultRun = run();
  assert.equal(defaultRun.stdout.split('\n')[0], `==> Bundling 5 plugin(s): ${plugins.map(p => p.id).join(', ')}`);
  assert.match(defaultRun.stdout, /Building the plugins, 2 at a time/);
  assert.doesNotMatch(defaultRun.stdout, /tests/);
  for (const name of ['left', 'right']) {
    assert.match(defaultRun.stdout, new RegExp(`test\\.${name} 1\\.2\\.0 +built in \\d+s`));
    assert.ok(!existsSync(join(root, `${name}.test`)), `ran ${name} tests without --test`);
  }
  assert.match(defaultRun.stdout, /test\.broken 1\.2\.0 +build FAILED after \d+s[^]*test\.broken failed to build:\n +\| no compiler\n/);
  assert.match(defaultRun.stdout, /4 of 5 plugin\(s\) built, in \d+s/);
  assert.ok(!existsSync(join(root, 'broken.started')), 'tested a module without --test');
  assert.match(defaultRun.stdout, /Built Lithe in \d+s[^]*client started\n$/);
  assert.match(defaultRun.stderr, /without dev\.lithe\.test\.broken/);
  assert.doesNotMatch(defaultRun.stderr, /tests failed/);

  const { stdout, stderr } = run('--test');
  assert.equal(stdout.split('\n')[0], `==> Bundling 5 plugin(s): ${plugins.map(p => p.id).join(', ')}`);
  assert.match(stdout, /Building and testing the plugins, 2 at a time/);
  for (const name of ['left', 'right']) {
    assert.match(stdout, new RegExp(`test\\.${name} 1\\.2\\.0 +built in \\d+s[^]*test\\.${name} 1\\.2\\.0 +tests passed in \\d+s`));
  }
  assert.match(stdout, /test\.broken 1\.2\.0 +build FAILED after \d+s[^]*test\.broken failed to build:\n +\| no compiler\n/);
  assert.match(stdout, /test\.flawed 1\.2\.0 +tests FAILED after \d+s[^]*test\.flawed failed its tests:\n +\| expected blue\n/);
  assert.match(stdout, /test\.unavailable 1\.2\.0 +tests skipped: needs a display\n/);
  assert.match(stdout, /4 of 5 plugin\(s\) built; tests: 2 passed, 1 failed, 1 skipped, in \d+s/);
  assert.ok(!existsSync(join(root, 'broken.started')), 'tested a module that has no package');
  assert.match(stdout, /Built Lithe in \d+s[^]*client started\n$/);
  assert.match(stderr, /without dev\.lithe\.test\.broken/);
  assert.match(stderr, /tests failed for dev\.lithe\.test\.flawed/);

  const subset = run('--plugin', 'flawed,dev.lithe.test.unavailable,flawed');
  assert.equal(
    subset.stdout.split('\n')[0],
    '==> Bundling 2 plugin(s): dev.lithe.test.flawed, dev.lithe.test.unavailable',
  );
  assert.match(subset.stdout, /2 of 2 plugin\(s\) built, in \d+s/);
  assert.doesNotMatch(subset.stdout, /tests/);
  assert.match(subset.stdout, /client started\n$/);

  const missingFilter = spawnSync('bash', ['scripts/desktop/run-with-plugins.sh', '--plugin', 'flawed,nonexistent'], {
    cwd: root, timeout: 10000, encoding: 'utf8', env: { HOME: root, PATH: `${root}/bin:${process.env.PATH}`, PLUGIN_JOBS: '1' },
  });
  assert.notEqual(missingFilter.status, 0);
  assert.match(missingFilter.stderr, /No matching registered module.*nonexistent/);
});

test('Makefile passes --test only when make run-like goals are paired with test, keeping make test intact', t => {
  const scripts = fileURLToPath(new URL('.', import.meta.url));
  const repoRoot = fileURLToPath(new URL('../..', import.meta.url));
  const root = mkdtempSync(join(scripts, '.makefile-dispatch-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  for (const dir of ['bin', 'desktop', 'scripts/desktop']) mkdirSync(join(root, dir), { recursive: true });
  const script = (name, body) => writeFileSync(join(root, name), `#!/bin/bash\nset -eu\n${body}\n`, { mode: 0o755 });
  copyFileSync(join(repoRoot, 'Makefile'), join(root, 'Makefile'));
  copyFileSync(join(repoRoot, 'desktop/Makefile'), join(root, 'desktop/Makefile'));
  writeFileSync(join(root, 'desktop/viva.toml'), 'version = "0.0.1"\n');
  script('bin/go', `case "$*" in
    'env GOEXE') : ;;
    'env GOARCH') echo arm64 ;;
    'env GOOS') echo darwin ;;
    *) exit 1 ;;
  esac`);
  const logFile = join(root, 'calls.log');
  script('scripts/desktop/run-with-plugins.sh', `printf 'run-with-plugins%s\\n' "\${*:+ $*}" >> "${logFile}"`);
  script('scripts/desktop/desktop-go.sh', `printf 'desktop-go%s\\n' "\${*:+ $*}" >> "${logFile}"`);

  const invoke = (...args) => {
    rmSync(logFile, { force: true });
    const { status, stdout, stderr } = spawnSync('make', args, {
      cwd: root, timeout: 10000, encoding: 'utf8', env: { HOME: root, PATH: `${root}/bin:${process.env.PATH}` },
    });
    assert.equal(status, 0, stdout + stderr);
    return existsSync(logFile) ? readFileSync(logFile, 'utf8').trim().split('\n') : [];
  };

  assert.deepEqual(invoke('run'), ['run-with-plugins']);
  assert.deepEqual(invoke('dev'), ['run-with-plugins']);
  assert.deepEqual(invoke('run', 'test'), ['run-with-plugins --test']);
  assert.deepEqual(invoke('test', 'run'), ['run-with-plugins --test']);
  assert.deepEqual(invoke('dev', 'test'), ['run-with-plugins --test']);
  assert.deepEqual(invoke('run-plugin', 'test'), ['run-with-plugins --test']);
  assert.deepEqual(invoke('run', 'plugin=sample', 'test'), ['run-with-plugins --test --plugin sample']);
  assert.deepEqual(invoke('run', 'test', 'plugin=sample'), ['run-with-plugins --test --plugin sample']);
  assert.deepEqual(invoke('run', 'plugin=alpha,beta'), ['run-with-plugins --plugin alpha,beta']);
  assert.deepEqual(invoke('run', 'plugin=alpha,beta', 'test'), ['run-with-plugins --test --plugin alpha,beta']);
  assert.deepEqual(invoke('build-plugin'), ['run-with-plugins --build-only']);
  assert.deepEqual(invoke('build-plugin', 'test'), ['run-with-plugins --build-only --test']);

  const testCalls = invoke('test');
  assert.equal(testCalls.length, 2);
  assert.equal(testCalls[0], 'desktop-go test ./...');
  assert.match(testCalls[1], /^desktop-go test -tags dev /);

  const buildTestCalls = invoke('build', 'test');
  assert.equal(buildTestCalls.length, 3);
  assert.match(buildTestCalls[0], /^desktop-go build -tags dev /);
  assert.equal(buildTestCalls[1], 'desktop-go test ./...');
});
