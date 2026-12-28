import assert from 'node:assert/strict';
import { copyFile, mkdir, mkdtemp, readdir, realpath, rm, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { runProcess } from '../../.agents/skills/write-stable-tests/scripts/test-timing-lib.mjs';

async function setupCheckFixture(t) {
  const root = await mkdtemp(path.join(os.tmpdir(), 'lithe check-'));
  const tmpDir = path.join(root, 'tmp space');
  t.after(() => rm(root, { recursive: true, force: true }));
  const scripts = path.join(root, 'scripts/desktop');
  await mkdir(scripts, { recursive: true });
  await mkdir(path.join(root, 'desktop/internal/workbench'), { recursive: true });
  await mkdir(tmpDir, { recursive: true });
  await copyFile(new URL('./check.sh', import.meta.url), path.join(scripts, 'check.sh'));
  // Exercise the real package partition, single workbench test-binary link, --exec runner, and
  // temp-dir cleanup without building the UI or Core. Simulate desktop-go.sh's cd into desktop/.
  await writeFile(path.join(scripts, 'desktop-go.sh'), `#!/usr/bin/env bash
set -eu
ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd -P)"
case "$1" in
  list)
    shift
    if [[ "$1" == ./... ]]; then
      printf '%s\\n' ./cmd/lithe ./internal/{buildinfo,core,logwindow,pluginview,pluginwindow,processguesttest,settingswindow,treelist,uistyle,workbench,workbench/terminalui}
    else
      printf '%s\\n' "$@"
    fi ;;
  vet)
    echo "$*" ;;
  test)
    cd "$ROOT_DIR/desktop"
    echo "$*"
    if [[ "$2" == "-c" ]]; then
      out=""
      shift
      while [[ $# -gt 0 ]]; do
        if [[ "$1" == "-o" ]]; then
          out="$2"
          shift 2
        else
          shift
        fi
      done
      # Mirror a cygpath -m output path when the cygpath stub prefixes mixed paths.
      write_target="$out"
      if [[ "$write_target" == CYGPATH_M:* ]]; then
        write_target="\${write_target#CYGPATH_M:}"
      fi
      cat > "$write_target" <<'BIN'
#!/usr/bin/env bash
set -eu
# Git Bash can spell the native temp directory as /tmp.
echo "bin-run cwd=${process.platform === 'win32' ? '$(pwd -W)' : '$PWD'} args=$*"
if [[ "\${FAIL_GROUP:-no}" == yes && "$*" == *'^Test[R-S]'* ]]; then
  exit 17
fi
BIN
      chmod +x "$write_target"
    fi ;;
  --exec)
    shift
    cd "$ROOT_DIR/desktop"
    echo "exec-bridge"
    exec "$@" ;;
  *) exit 2 ;;
esac
`, { mode: 0o755 });
  return { root, tmpDir };
}

test('check.sh partitions vet/test once per build tag, links workbench once, runs disjoint groups, and cleans up', async (t) => {
  const { root, tmpDir } = await setupCheckFixture(t);
  async function check(failGroup, extraEnv = {}) {
    const result = await runProcess({
      command: 'bash', args: ['scripts/desktop/check.sh'], cwd: root,
      env: { ...process.env, GOOS: 'linux', TMPDIR: tmpDir, FAIL_GROUP: failGroup, ...extraEnv },
      timeoutMs: 15_000,
    });
    assert.equal(result.timedOut, false, result.stderr);
    assert.equal(result.terminationConfirmed, true);
    return result;
  }

  const pass = await check('no');
  assert.equal(pass.code, 0, pass.stderr);
  const lines = pass.stdout.split('\n');
  const vets = lines.filter(line => line.startsWith('vet '));
  const tests = lines.filter(line => line.startsWith('test '));
  const binRuns = lines.filter(line => line.startsWith('bin-run '));

  // Non-UI packages (including buildinfo) vet untagged; UI packages + cmd/lithe + buildinfo vet with -tags dev.
  assert.equal(vets.length, 3, `expected 3 vet invocations: ${vets.join('; ')}`);
  assert.ok(!vets[0].includes('./internal/workbench'), 'untagged vet must not vet workbench');
  assert.ok(!vets[0].includes('./cmd/lithe'), 'untagged vet must not pull in workbench via cmd/lithe');
  assert.ok(vets[0].includes('./internal/buildinfo') && vets[0].includes('./internal/core'));
  assert.ok(vets[1].startsWith('vet -tags dev ./internal/buildinfo '));
  assert.ok(vets[1].includes('./cmd/lithe') && vets[1].includes('./internal/workbench'));

  // The Agent Manager module's packages are checked against this checkout's desktop packages.
  assert.equal(vets[2], 'vet -C ../module/agent-manager -tags dev ./internal/...');
  assert.ok(tests.includes('test -C ../module/agent-manager -tags dev ./internal/...'));

  // workbench is compiled/linked once with -c -tags dev, and executed in groups via a single --exec bridge.
  const workbenchBuilds = tests.filter(line => line.split(' ').includes('./internal/workbench'));
  assert.equal(workbenchBuilds.length, 1, `expected 1 workbench build: ${workbenchBuilds.join('; ')}`);
  const expectedBinPattern = process.platform === 'win32'
    ? /^test -c -tags dev -o [A-Za-z]:\/[^\\]+\/workbench\.test\.exe \.\/internal\/workbench$/
    : /^test -c -tags dev -o .+workbench\.test \.\/internal\/workbench$/;
  assert.match(workbenchBuilds[0], expectedBinPattern);
  assert.equal(lines.filter(line => line === 'exec-bridge').length, 1);

  const expectedCwd = (await realpath(path.join(root, 'desktop/internal/workbench'))).split(path.sep).join('/');
  const prefix = `bin-run cwd=${expectedCwd} args=-test.paniconexit0 -test.timeout=10m -test.`;
  const groups = ['A-C', 'D-G', 'H-N', 'O-Q', 'R-S', 'T-U', 'V'];
  assert.deepEqual(binRuns, [
    ...groups.map(group => `${prefix}run ^Test[${group}]`),
    `${prefix}skip ^Test[${groups.join('')}]`,
  ]);
  // Check the actual filters, including cases outside the named groups.
  const filters = binRuns.map(line => {
    const [mode, pattern] = line.slice(prefix.length).split(' ');
    return name => new RegExp(pattern).test(name) === (mode === 'run');
  });
  for (const name of [...Array.from('ABCDEFGHIJKLMNOPQRSTUVWXYZ', c => `Test${c}ase`),
    'Test', 'Test_Extra', 'Test9', 'Test界面', 'ExampleView', 'FuzzEdit']) {
    assert.equal(filters.filter(matches => matches(name)).length, 1, name);
  }
  assert.equal(tests.filter(line => line.includes('./internal/workbench/terminalui')).length, 1);
  assert.equal(tests.filter(line => line.includes('./cmd/lithe')).length, 1);
  assert.equal(tests.filter(line => line.includes('./internal/buildinfo')).length, 2);
  assert.deepEqual(await readdir(tmpDir), [], 'temp workbench binary directory must be removed after pass');

  // A failing workbench group propagates its exact exit code and still removes the temp directory.
  const fail = await check('yes');
  assert.equal(fail.code, 17, fail.stderr);
  assert.deepEqual(fail.stdout.split('\n').filter(line => line.startsWith('bin-run ')),
    binRuns.slice(0, groups.indexOf('R-S') + 1), 'stop at the first failed group');
  assert.deepEqual(await readdir(tmpDir), [], 'temp workbench binary directory must be removed after failure');

  // Relative TMPDIR is canonicalized before desktop-go.sh changes directory into desktop/.
  const relTmp = path.join(root, 'reltmp');
  await mkdir(relTmp, { recursive: true });
  const rel = await check('no', { TMPDIR: './reltmp' });
  assert.equal(rel.code, 0, rel.stderr);
  assert.deepEqual(await readdir(relTmp), [], 'relative TMPDIR temp directory must be removed');

  // Git Bash already exercised the real cygpath above and can put it ahead
  // of PATH overrides. Simulate the Windows conversion on other hosts only.
  if (process.platform === 'win32') return;
  const stubBin = path.join(root, 'stub-bin');
  await mkdir(stubBin, { recursive: true });
  await writeFile(path.join(stubBin, 'cygpath'), `#!/usr/bin/env bash
set -eu
if [[ "$1" != "-m" ]]; then exit 2; fi
printf 'CYGPATH_M:%s\\n' "$2"
`, { mode: 0o755 });
  const win = await check('no', { GOOS: 'windows', PATH: `${stubBin}${path.delimiter}${process.env.PATH ?? ''}` });
  assert.equal(win.code, 0, win.stderr);
  const winBuild = win.stdout.split('\n').find(line => line.startsWith('test -c '));
  assert.match(winBuild ?? '', /-o CYGPATH_M:.+workbench\.test\.exe \.\/internal\/workbench$/);
  assert.deepEqual(await readdir(tmpDir), []);
});
