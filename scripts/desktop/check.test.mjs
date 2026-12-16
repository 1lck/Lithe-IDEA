import assert from 'node:assert/strict';
import { copyFile, mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { runProcess } from '../../.agents/skills/write-stable-tests/scripts/test-timing-lib.mjs';

test('Linux checks the entire workbench in disjoint groups and propagates a failed group', async (t) => {
  const root = await mkdtemp(path.join(os.tmpdir(), 'lithe check-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const scripts = path.join(root, 'scripts/desktop');
  await mkdir(scripts, { recursive: true });
  await mkdir(path.join(root, 'desktop'));
  await copyFile(new URL('./check.sh', import.meta.url), path.join(scripts, 'check.sh'));
  // Exercise the real package partition and command lines without building the UI.
  await writeFile(path.join(scripts, 'desktop-go.sh'), `#!/usr/bin/env bash
set -eu
case "$1" in
  list)
    shift
    if [[ "$1" == ./... ]]; then
      printf '%s\\n' ./internal/{buildinfo,aiwindow,logwindow,pluginview,settingswindow,treelist,uistyle,workbench,workbench/terminalui}
    else
      printf '%s\\n' "$@"
    fi ;;
  test)
    echo "$*"
    if [[ "$FAIL_GROUP" == yes && "$*" == *'^Test[H-P]'* ]]; then exit 17; fi ;;
  vet) ;;
  *) exit 2 ;;
esac
`, { mode: 0o755 });
  async function check(failGroup) {
    const result = await runProcess({
      command: 'bash', args: ['scripts/desktop/check.sh'], cwd: root,
      env: { ...process.env, GOOS: 'linux', FAIL_GROUP: failGroup }, timeoutMs: 15_000,
    });
    assert.equal(result.timedOut, false, result.stderr);
    assert.equal(result.terminationConfirmed, true);
    return result;
  }
  const pass = await check('no');
  assert.equal(pass.code, 0, pass.stderr);
  const tests = pass.stdout.split('\n').filter(line => line.startsWith('test '));
  assert.deepEqual(tests.filter(line => line.split(' ').includes('./internal/workbench')), [
    'test -tags dev -run ^Test[A-C] ./internal/workbench',
    'test -tags dev -run ^Test[D-G] ./internal/workbench',
    'test -tags dev -run ^Test[H-P] ./internal/workbench',
    'test -tags dev -skip ^Test[A-P] ./internal/workbench',
  ]);
  assert.equal(tests.filter(line => line.includes('./internal/workbench/terminalui')).length, 1);
  assert.equal(tests.filter(line => line.includes('./internal/buildinfo')).length, 2);
  const fail = await check('yes');
  assert.equal(fail.code, 17, fail.stderr);
});
