import test from 'node:test';
import assert from 'node:assert/strict';
import { chmodSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { runProcess } from '../../../.agents/skills/write-stable-tests/scripts/test-timing-lib.mjs';

const source = readFileSync(new URL('../../../.github/workflows/cancel-closed-pr-runs.yml', import.meta.url), 'utf8').replaceAll('\r\n', '\n');
function extractJobShell(jobName) {
  const block = source.split(`\n  ${jobName}:\n`)[1]?.split(/\n  [\w-]+:\n/)[0];
  assert.ok(block, `missing job ${jobName}`);
  const runBody = block.split('        run: |\n')[1];
  assert.ok(runBody, `missing run script in job ${jobName}`);
  return runBody.split('\n').map((line) => (line.startsWith('          ') ? line.slice(10) : '')).join('\n');
}
const cancelShell = extractJobShell('cancel');
const pushShell = extractJobShell('cancel-closed-on-push');
const repository = fileURLToPath(new URL('../../../', import.meta.url));
const options = { timeout: 15_000 };
const closedAt = '2026-10-18T14:00:00Z';
const active = (id, extra = {}) => ({
  id, status: 'queued', event: 'pull_request', head_sha: `${id.toString(16).padStart(8, '0')}abcdef`,
  head_branch: 'feature', head_repository: { full_name: 'owner/repo' },
  created_at: '2026-10-18T13:00:00Z', pull_requests: [], ...extra,
});

async function runCleanup(t, shell, runs, { env = {}, pullsByCommit = {}, failures = {} } = {}) {
  const root = mkdtempSync(join(tmpdir(), 'lithe-closed-ci-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const executable = join(root, 'gh');
  const calls = join(root, 'calls.jsonl');
  // Only this fake executable can reach the cleanup shell. It serves multiple
  // API pages and records mutations; an unexpected request fails immediately.
  writeFileSync(executable, `#!${process.execPath}
import fs from 'node:fs';
const args = process.argv.slice(2);
fs.appendFileSync(process.env.FAKE_CALLS, JSON.stringify(args) + '\\n');
const runs = JSON.parse(process.env.FAKE_RUNS);
const pullsByCommit = JSON.parse(process.env.FAKE_PULLS);
const failures = JSON.parse(process.env.FAKE_FAILURES);
const path = args.find(arg => arg.startsWith('repos/'));
if (path === 'repos/owner/repo/actions/runs') {
  const status = args.find(arg => arg.startsWith('status=')).slice(7);
  const branchArg = args.find(arg => arg.startsWith('branch='));
  const eventArg = args.find(arg => arg.startsWith('event='));
  if (failures.listing === status) process.exit(42);
  let selected = runs.filter(run => run.status === status);
  if (branchArg) selected = selected.filter(run => run.head_branch === branchArg.slice(7));
  if (eventArg) selected = selected.filter(run => run.event === eventArg.slice(6));
  console.log(JSON.stringify({ workflow_runs: selected }));
  console.log(JSON.stringify({ workflow_runs: selected.slice(0, 1) }));
} else if (/^repos\\/owner\\/repo\\/commits\\/[^/]+\\/pulls$/.test(path ?? '')) {
  const sha = path.split('/')[4];
  if (failures.pulls === sha) process.exit(45);
  const pages = pullsByCommit[sha] ?? [[]];
  for (const page of pages) {
    console.log(JSON.stringify(page));
  }
} else {
  const match = path?.match(/actions\\/runs\\/(\\d+)(\\/force-cancel)?$/);
  if (!match) process.exit(43);
  if (match[2]) process.exit(failures.cancel ? 44 : 0);
  console.log(failures.status ?? 'completed');
}
`);
  chmodSync(executable, 0o755);
  let terminate;
  let result;
  try {
    result = await runProcess({
      command: 'bash', args: ['--noprofile', '--norc', '-e', '-o', 'pipefail', '-c', shell],
      cwd: repository, timeoutMs: 5_000,
      env: {
        PATH: `${root}${delimiter}${process.env.PATH}`, GITHUB_REPOSITORY: 'owner/repo', GITHUB_RUN_ID: '900',
        HEAD_REF: 'feature', HEAD_REPOSITORY: 'owner/repo', PR_NUMBER: '123', CLOSED_AT: closedAt,
        HEAD_COMMIT: 'deadbeef1234', PUSH_COMMITS: '[]',
        FAKE_RUNS: JSON.stringify(runs), FAKE_PULLS: JSON.stringify(pullsByCommit),
        FAKE_CALLS: calls, FAKE_FAILURES: JSON.stringify(failures),
        ...env,
      },
      onSpawn: (process) => { terminate = process.terminate; },
    });
  } finally {
    if (terminate) assert.equal(await terminate(), true, 'cleanup shell and descendants must terminate');
  }
  assert.equal(result.timedOut, false, result.stderr);
  const lines = readFileSync(calls, 'utf8').trim();
  return { ...result, calls: lines ? lines.split('\n').map(JSON.parse) : [] };
}

const cleanup = (t, runs, failures = {}) => runCleanup(t, cancelShell, runs, { failures });

test('closing a PR cancels paginated historical heads while preserving other work', options, async (t) => {
  const runs = ['queued', 'in_progress', 'waiting', 'pending', 'requested'].map((status, index) => active(101 + index, { status }));
  runs.push(
    active(201, { head_repository: { full_name: 'another/fork' } }),
    active(202, { head_branch: 'other-feature' }),
    active(203, { event: 'push' }),
    active(204, { event: 'workflow_dispatch' }),
    active(205, { created_at: '2026-10-18T14:00:01Z' }),
    active(206, { pull_requests: [{ number: 999 }] }),
    active(207, { pull_requests: [{ number: 123 }, { number: 999 }] }),
    active(106, { created_at: closedAt, pull_requests: [{ number: 123 }] }),
    active(107, { pull_requests: null }),
  );
  const result = await cleanup(t, runs);
  assert.equal(result.code, 0, result.stderr);
  assert.deepEqual(result.calls.filter(args => args.includes('POST')).map(args => args.find(arg => arg.startsWith('repos/'))),
    [101, 102, 103, 104, 105, 106, 107].map(id => `repos/owner/repo/actions/runs/${id}/force-cancel`));
  for (const args of result.calls.filter(args => args.includes('GET'))) {
    assert.ok(args.includes('--paginate'));
    assert.ok(args.includes('branch=feature'));
  }
  assert.doesNotMatch(source, /head_sha=|actions\/checkout/);
});

test('the trigger runs on public repositories without an Actions policy exception', () => {
  // GitHub rejects pull_request_target on public repositories at startup by default.
  assert.doesNotMatch(source, /^\s*pull_request_target:/m);
  assert.match(source, /^on:\n(?:\s*#.*\n)*  pull_request:\n    types: \[closed\]\n  push:\n    branches: \[main\]\n/m);
  // Fork pull requests get a read-only token on pull_request[closed], so cancel skips them
  // while cancel-closed-on-push cleans up merged/closed fork PRs with main's writable token.
  assert.match(source, /^    if: github\.event_name == 'pull_request' && github\.event\.pull_request\.head\.repo\.full_name == github\.repository\n/m);
  assert.match(source, /^    if: github\.event_name == 'push'\n/m);
});

test('the cleanup run never cancels itself', options, async (t) => {
  // The cleanup is a pull_request run of the same source, created at the closure.
  const result = await cleanup(t, [active(101), active(900, { status: 'in_progress', created_at: closedAt })]);
  assert.equal(result.code, 0, result.stderr);
  assert.deepEqual(result.calls.filter(args => args.includes('POST')).map(args => args.find(arg => arg.startsWith('repos/'))),
    ['repos/owner/repo/actions/runs/101/force-cancel']);
});

test('a cancellation race is accepted only after the run completed', options, async (t) => {
  const result = await cleanup(t, [active(101)], { cancel: true, status: 'completed' });
  assert.equal(result.code, 0, result.stderr);
  assert.match(result.stdout, /finished before it could be cancelled/);
});

test('cancellation failures for an active run fail the cleanup check', options, async (t) => {
  const result = await cleanup(t, [active(101)], { cancel: true, status: 'in_progress' });
  assert.notEqual(result.code, 0);
  assert.match(result.stderr, /Could not cancel active run 101/);
});

test('listing failures fail cleanup instead of reporting success', options, async (t) => {
  const result = await cleanup(t, [], { listing: 'queued' });
  assert.notEqual(result.code, 0);
});

test('push to main cancels historical heads of merged fork PRs and closed-without-merge fork PRs without cancelling open PRs', options, async (t) => {
  const mergeSha = 'aaaa1111bbbb2222';
  const mergedForkHead = 'cccc3333dddd4444';
  const mergedForkOldHead = 'cccc3333eeee5555';
  const closedForkSha = 'ffff6666aaaa7777';
  const openPrSha = '1111222233334444';
  const mixedPaginatedSha = '5555666677778888';

  const runs = [
    // Merged fork PR #3183: current head + older force-pushed head (both must be cancelled once).
    active(301, { status: 'in_progress', head_sha: mergedForkHead, head_branch: 'fork-feat', head_repository: { full_name: 'contrib/repo' } }),
    active(302, { status: 'queued', head_sha: mergedForkOldHead, head_branch: 'fork-feat', head_repository: { full_name: 'contrib/repo' } }),
    // Run created AFTER #3183 closed on a recreated branch: must NOT be cancelled.
    active(401, { status: 'in_progress', head_sha: '9999000011112222', head_branch: 'fork-feat', head_repository: { full_name: 'contrib/repo' }, created_at: '2026-10-18T14:00:01Z' }),
    // Fork PR #3199 closed without merging: swept by step 2.
    active(303, { status: 'in_progress', head_sha: closedForkSha, head_branch: 'abandoned-fork', head_repository: { full_name: 'other/repo' }, pull_requests: [] }),
    // Open fork PR #3200: must NOT be cancelled.
    active(402, { status: 'in_progress', head_sha: openPrSha, head_branch: 'open-fork', head_repository: { full_name: 'open/repo' }, pull_requests: [{ number: 3200 }] }),
    // Paginated commit/pulls where page 1 has a closed PR and page 2 has an open PR: must NOT be cancelled.
    active(403, { status: 'queued', head_sha: mixedPaginatedSha, head_branch: 'shared-branch', head_repository: { full_name: 'mixed/repo' } }),
    // Push event run: must never be cancelled.
    active(404, { status: 'in_progress', event: 'push', head_sha: mergeSha, head_branch: 'main' }),
  ];

  const pullsByCommit = {
    [mergeSha]: [[{
      number: 3183, state: 'closed', closed_at: closedAt,
      head: { ref: 'fork-feat', repo: { full_name: 'contrib/repo' } },
    }]],
    [mergedForkHead]: [[{
      number: 3183, state: 'closed', closed_at: closedAt,
      head: { ref: 'fork-feat', repo: { full_name: 'contrib/repo' } },
    }]],
    [closedForkSha]: [[{
      number: 3199, state: 'closed', closed_at: closedAt,
      head: { ref: 'abandoned-fork', repo: { full_name: 'other/repo' } },
    }]],
    [openPrSha]: [[{
      number: 3200, state: 'open', closed_at: null,
      head: { ref: 'open-fork', repo: { full_name: 'open/repo' } },
    }]],
    [mixedPaginatedSha]: [
      [{ number: 3198, state: 'closed', closed_at: closedAt, head: { ref: 'shared-branch', repo: { full_name: 'mixed/repo' } } }],
      [{ number: 3201, state: 'open', closed_at: null, head: { ref: 'shared-branch', repo: { full_name: 'mixed/repo' } } }],
    ],
  };

  const result = await runCleanup(t, pushShell, runs, {
    env: { HEAD_COMMIT: mergeSha, PUSH_COMMITS: JSON.stringify([mergeSha]) },
    pullsByCommit,
  });
  assert.equal(result.code, 0, result.stderr);
  assert.deepEqual(
    result.calls.filter(args => args.includes('POST')).map(args => args.find(arg => arg.startsWith('repos/'))),
    [301, 302, 303].map(id => `repos/owner/repo/actions/runs/${id}/force-cancel`),
  );
});

test('push sweep fails closed if commits/pulls or runs listing API lookup fails', options, async (t) => {
  const mergeSha = 'aaaa1111bbbb2222';
  const pullsFailure = await runCleanup(t, pushShell, [], {
    env: { HEAD_COMMIT: mergeSha, PUSH_COMMITS: JSON.stringify([mergeSha]) },
    failures: { pulls: mergeSha },
  });
  assert.notEqual(pullsFailure.code, 0);

  const listFailure = await runCleanup(t, pushShell, [], {
    env: { HEAD_COMMIT: mergeSha, PUSH_COMMITS: JSON.stringify([mergeSha]) },
    failures: { listing: 'in_progress' },
  });
  assert.notEqual(listFailure.code, 0);
});
