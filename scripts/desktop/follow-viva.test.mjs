import assert from 'node:assert/strict';
import { chmod, copyFile, mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { runProcess } from '../../.agents/skills/write-stable-tests/scripts/test-timing-lib.mjs';

const PINNED = 'a'.repeat(40);
const LATEST = 'b'.repeat(40);
const MOD = `replace github.com/vivaui/viva => fork ${PINNED}\n`;

// Fake git and go replace the network: a module version is its commit, and each commit has a header
// directory of its own. "go mod tidy" marks go.sum, or fails on request.
async function follow(t, { headers, env = {}, branch = LATEST }) {
  const root = await mkdtemp(path.join(os.tmpdir(), 'lithe viva-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  for (const dir of ['bin', 'desktop', 'scripts/desktop']) await mkdir(path.join(root, dir), { recursive: true });
  for (const [commit, header] of Object.entries(headers)) {
    await mkdir(path.join(root, 'cache', commit, 'capi'), { recursive: true });
    await writeFile(path.join(root, 'cache', commit, 'capi/viva.h'), header);
  }
  await copyFile(new URL('./follow-viva.sh', import.meta.url), path.join(root, 'scripts/desktop/follow-viva.sh'));
  await writeFile(path.join(root, 'desktop/go.mod'), MOD);
  await writeFile(path.join(root, 'desktop/go.sum'), 'pinned sum\n');
  await writeFile(path.join(root, 'bin/git'), `#!/usr/bin/env bash
[[ -n "$FAKE_BRANCH" ]] || exit 128
printf '%s\\trefs/heads/main\\n' "$FAKE_BRANCH"
`);
  await writeFile(path.join(root, 'bin/go'), `#!/usr/bin/env bash
set -eu
cd "$2"; shift 2
case "$1 $2" in
  'mod download') ;;
  'mod edit') printf 'replace github.com/vivaui/viva => fork %s\\n' "\${3##*@}" > go.mod ;;
  'mod tidy') [[ -z "\${FAKE_TIDY_FAILS:-}" ]] || { echo broken > go.sum; exit 1; }; echo 'followed sum' > go.sum ;;
  'list -m')
    if [[ "$4" == '{{.Dir}}' ]]; then printf '%s/cache/%s\\n' "$FAKE_ROOT" "$(awk '{ print $5 }' go.mod)"
    else printf '%s\\n' "\${5##*@}"; fi ;;
  *) exit 64 ;;
esac
`);
  for (const name of ['git', 'go']) await chmod(path.join(root, 'bin', name), 0o755);
  const childEnv = { ...process.env, FAKE_ROOT: root, FAKE_BRANCH: branch, ...env };
  childEnv.PATH = `${path.join(root, 'bin')}${path.delimiter}${process.env.PATH}`;
  if (!('LITHE_VIVA_REVISION' in env)) delete childEnv.LITHE_VIVA_REVISION;
  delete childEnv.GITHUB_STEP_SUMMARY;
  const result = await runProcess({
    command: 'bash', args: ['scripts/desktop/follow-viva.sh'], cwd: root, env: childEnv, timeoutMs: 15_000,
  });
  assert.equal(result.timedOut, false, result.stderr);
  return {
    ...result,
    mod: await readFile(path.join(root, 'desktop/go.mod'), 'utf8'),
    sum: await readFile(path.join(root, 'desktop/go.sum'), 'utf8'),
  };
}

function assertPinKept(run) {
  assert.equal(run.mod, MOD);
  assert.equal(run.sum, 'pinned sum\n');
}

test('follows the latest main and updates both module files', async (t) => {
  const run = await follow(t, { headers: { [PINNED]: 'abi', [LATEST]: 'abi' } });
  assert.equal(run.code, 0, run.stderr);
  assert.equal(run.stdout.trim(), LATEST);
  assert.match(run.mod, new RegExp(LATEST));
  assert.equal(run.sum, 'followed sum\n');
});

test('an explicit commit wins over the latest main', async (t) => {
  const chosen = 'c'.repeat(40);
  const run = await follow(t, { headers: { [PINNED]: 'abi', [chosen]: 'abi' }, env: { LITHE_VIVA_REVISION: chosen } });
  assert.equal(run.code, 0, run.stderr);
  assert.equal(run.stdout.trim(), chosen);
  assert.match(run.mod, new RegExp(chosen));
});

test('a changed native header stops the run and keeps the pin', async (t) => {
  const run = await follow(t, { headers: { [PINNED]: 'abi', [LATEST]: 'new abi' } });
  assert.notEqual(run.code, 0);
  assert.equal(run.stdout, '');
  assert.match(run.stderr, /changes capi\/viva\.h/);
  assertPinKept(run);
});

test('a failed dependency update keeps the pin', async (t) => {
  const run = await follow(t, { headers: { [PINNED]: 'abi', [LATEST]: 'abi' }, env: { FAKE_TIDY_FAILS: '1' } });
  assert.notEqual(run.code, 0);
  assertPinKept(run);
});

test('pinned and an unreadable fork both keep the pin; only the latter warns', async (t) => {
  const pinned = await follow(t, { headers: {}, env: { LITHE_VIVA_REVISION: 'pinned' } });
  const offline = await follow(t, { headers: {}, branch: '' });
  for (const run of [pinned, offline]) {
    assert.equal(run.code, 0, run.stderr);
    assert.equal(run.stdout.trim(), 'pinned');
    assertPinKept(run);
  }
  assert.doesNotMatch(pinned.stderr, /::warning::/);
  assert.match(offline.stderr, /::warning::/);
});

test('a branch name is refused', async (t) => {
  const run = await follow(t, { headers: {}, env: { LITHE_VIVA_REVISION: 'main' } });
  assert.notEqual(run.code, 0);
  assertPinKept(run);
});
