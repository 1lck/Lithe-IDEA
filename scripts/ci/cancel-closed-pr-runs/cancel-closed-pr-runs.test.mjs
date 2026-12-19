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
  id, status: 'queued', event: 'pull_request', path: '.github/workflows/desktop-ci.yml',
  head_sha: `${id.toString(16).padStart(8, '0')}abcdef`,
  head_branch: 'feature', head_repository: { full_name: 'owner/repo' },
  created_at: '2026-10-18T13:00:00Z', pull_requests: [], ...extra,
});

async function runCleanup(t, shell, runs, { env = {}, pullsByCommit = {}, pullsByHead = {}, failures = {} } = {}) {
  const root = mkdtempSync(join(tmpdir(), 'lithe-closed-ci-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const executable = join(root, 'gh');
  const calls = join(root, 'calls.jsonl');
  // Only this fake executable can reach the cleanup shell. It mirrors GitHub's
  // actual REST semantics (commits/{sha}/pulls only serves merged commits;
  // pulls?state=all&head=owner:branch serves both open and unmerged closed PRs).
  writeFileSync(executable, `#!${process.execPath}
import fs from 'node:fs';
const args = process.argv.slice(2);
fs.appendFileSync(process.env.FAKE_CALLS, JSON.stringify(args) + '\\n');
const runs = JSON.parse(process.env.FAKE_RUNS);
const pullsByCommit = JSON.parse(process.env.FAKE_PULLS_BY_COMMIT);
const pullsByHead = JSON.parse(process.env.FAKE_PULLS_BY_HEAD);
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
  if (failures.commitPulls === sha) process.exit(45);
  const pages = pullsByCommit[sha] ?? [[]];
  for (const page of pages) {
    console.log(JSON.stringify(page));
  }
} else if (path === 'repos/owner/repo/pulls') {
  const state = args.find(arg => arg.startsWith('state='))?.slice(6);
  const head = args.find(arg => arg.startsWith('head='))?.slice(5);
  if (state !== 'all' || !head) process.exit(46);
  if (failures.headPulls === head) process.exit(47);
  const pages = pullsByHead[head] ?? [[]];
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
        FAKE_RUNS: JSON.stringify(runs),
        FAKE_PULLS_BY_COMMIT: JSON.stringify(pullsByCommit),
        FAKE_PULLS_BY_HEAD: JSON.stringify(pullsByHead),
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
    active(208, { path: '.github/workflows/cancel-closed-pr-runs.yml', created_at: closedAt }),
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

test('the trigger runs on public repositories with minimal per-job permissions', () => {
  // GitHub rejects pull_request_target on public repositories at startup by default.
  assert.doesNotMatch(source, /^\s*pull_request_target:/m);
  assert.match(source, /^on:\n(?:\s*#.*\n)*  pull_request:\n    types: \[closed\]\n  push:\n    branches: \[main\]\n/m);
  assert.match(source, /^permissions: \{\}\n/m);
  // Fork pull requests get a read-only token on pull_request[closed], so cancel handles same-repo PRs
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

test('push to main cancels merged and unmerged closed fork PRs while preserving open PRs, same-repo runs, and cleanup runs', options, async (t) => {
  const mergeSha = 'ffff9999eeee8888';
  const fillerCommits = Array.from({ length: 22 }, (_, i) => `${i.toString(16).padStart(4, '0')}000011112222`);

  const runs = [
    // Merged fork PR #3183: current head + older force-pushed head (both must be cancelled once).
    active(301, { status: 'in_progress', head_sha: 'cccc3333dddd4444', head_branch: 'fork/feat', head_repository: { full_name: 'contrib/repo' } }),
    active(302, { status: 'queued', head_sha: '0000000000000000', head_branch: 'fork/feat', head_repository: { full_name: 'contrib/repo' } }),
    // Run created AFTER #3183 closed on a recreated branch: must NOT be cancelled.
    active(401, { status: 'in_progress', head_branch: 'fork/feat', head_repository: { full_name: 'contrib/repo' }, created_at: '2026-10-18T14:00:01Z' }),
    // Unmerged closed fork PR #3199 (slash branch + unreachable/orphan SHA): swept by Step 2 via pulls?state=all&head=.
    active(303, { status: 'in_progress', head_sha: 'dead0000dead0000', head_branch: 'fix/abandoned-fork', head_repository: { full_name: 'other/repo' }, pull_requests: [] }),
    // Closed fork PR whose branch contains a backslash: JSON line decoding must preserve it without escaping.
    active(304, { status: 'queued', head_branch: 'feat\\win', head_repository: { full_name: 'winfork/repo' }, pull_requests: [] }),
    // Concurrent same-repo cleanup workflow run created at closed_at: must NEVER be cancelled.
    active(402, { status: 'in_progress', path: '.github/workflows/cancel-closed-pr-runs.yml', head_branch: 'same-repo-pr', head_repository: { full_name: 'owner/repo' }, created_at: closedAt }),
    // Same-repo PR run: owned by pull_request[closed] job, untouched by push job to avoid concurrent force-cancel races.
    active(403, { status: 'in_progress', head_branch: 'same-repo-pr', head_repository: { full_name: 'owner/repo' } }),
    // Fork PR run with empty head_branch: must be ignored cleanly without shifting fields.
    active(404, { status: 'queued', head_branch: '', head_repository: { full_name: 'empty/repo' } }),
    // Open fork PR #3200: must NOT be cancelled.
    active(405, { status: 'in_progress', head_branch: 'open-fork', head_repository: { full_name: 'open/repo' }, pull_requests: [{ number: 3200 }] }),
    // Paginated pulls?state=all&head= where page 1 has a closed PR and page 2 has an open PR on the same fork branch: must NOT be cancelled.
    active(406, { status: 'queued', head_branch: 'reused-branch', head_repository: { full_name: 'mixed/repo' } }),
    // Concurrent cleanup workflow run from a fork (defense-in-depth path exclusion): must NEVER be cancelled.
    active(407, { status: 'in_progress', path: '.github/workflows/cancel-closed-pr-runs.yml', head_branch: 'fork/feat', head_repository: { full_name: 'contrib/repo' }, created_at: closedAt }),
    // Push event run: must never be cancelled.
    active(408, { status: 'in_progress', event: 'push', head_sha: mergeSha, head_branch: 'main' }),
  ];

  // commits/{sha}/pulls returns ONLY merged PRs (never unmerged closed PRs like #3199).
  const pullsByCommit = {
    [mergeSha]: [[
      { number: 3183, state: 'closed', closed_at: closedAt, head: { ref: 'fork/feat', repo: { full_name: 'contrib/repo' } } },
      { number: 3184, state: 'closed', closed_at: closedAt, head: { ref: 'same-repo-pr', repo: { full_name: 'owner/repo' } } },
    ]],
  };

  // pulls?state=all&head=<owner>:<branch> serves unmerged closed, merged, and open PRs.
  const pullsByHead = {
    'contrib:fork/feat': [[
      { number: 3183, state: 'closed', closed_at: closedAt, head: { ref: 'fork/feat', repo: { full_name: 'contrib/repo' } } },
    ]],
    'other:fix/abandoned-fork': [[
      { number: 3199, state: 'closed', closed_at: closedAt, head: { ref: 'fix/abandoned-fork', repo: { full_name: 'other/repo' } } },
    ]],
    'winfork:feat\\win': [[
      { number: 3205, state: 'closed', closed_at: closedAt, head: { ref: 'feat\\win', repo: { full_name: 'winfork/repo' } } },
    ]],
    'open:open-fork': [[
      { number: 3200, state: 'open', closed_at: null, head: { ref: 'open-fork', repo: { full_name: 'open/repo' } } },
    ]],
    'mixed:reused-branch': [
      [{ number: 3198, state: 'closed', closed_at: closedAt, head: { ref: 'reused-branch', repo: { full_name: 'mixed/repo' } } }],
      [{ number: 3201, state: 'open', closed_at: null, head: { ref: 'reused-branch', repo: { full_name: 'mixed/repo' } } }],
    ],
  };

  const result = await runCleanup(t, pushShell, runs, {
    env: { HEAD_COMMIT: mergeSha, PUSH_COMMITS: JSON.stringify(fillerCommits) },
    pullsByCommit,
    pullsByHead,
  });
  assert.equal(result.code, 0, result.stderr);
  assert.deepEqual(
    result.calls.filter(args => args.includes('POST')).map(args => args.find(arg => arg.startsWith('repos/'))),
    [301, 302, 303, 304].map(id => `repos/owner/repo/actions/runs/${id}/force-cancel`),
  );
  // Step 2 must never query commits/{sha}/pulls on orphan/unmerged fork SHAs (which would 422 on GitHub).
  const commitPullCalls = result.calls.filter(args => args.some(arg => /\/commits\/[^/]+\/pulls$/.test(arg)));
  assert.ok(commitPullCalls.some(args => args.includes(`repos/owner/repo/commits/${mergeSha}/pulls`)), 'HEAD_COMMIT must not be truncated by 20-commit cap');
  assert.ok(!commitPullCalls.some(args => args.includes('repos/owner/repo/commits/dead0000dead0000/pulls')), 'Step 2 must use pulls?state=all&head=, not commits/{sha}/pulls');
});

test('push sweep fails closed if commits/pulls, pulls?head=, or runs listing API lookup fails', options, async (t) => {
  const mergeSha = 'aaaa1111bbbb2222';
  const commitPullsFailure = await runCleanup(t, pushShell, [], {
    env: { HEAD_COMMIT: mergeSha, PUSH_COMMITS: JSON.stringify([mergeSha]) },
    failures: { commitPulls: mergeSha },
  });
  assert.notEqual(commitPullsFailure.code, 0);

  const listFailure = await runCleanup(t, pushShell, [], {
    env: { HEAD_COMMIT: mergeSha, PUSH_COMMITS: JSON.stringify([mergeSha]) },
    failures: { listing: 'in_progress' },
  });
  assert.notEqual(listFailure.code, 0);

  const headPullsFailure = await runCleanup(t, pushShell, [
    active(303, { status: 'in_progress', head_branch: 'fix/abandoned-fork', head_repository: { full_name: 'other/repo' } }),
  ], {
    env: { HEAD_COMMIT: mergeSha, PUSH_COMMITS: JSON.stringify([mergeSha]) },
    failures: { headPulls: 'other:fix/abandoned-fork' },
  });
  assert.notEqual(headPullsFailure.code, 0);
});
