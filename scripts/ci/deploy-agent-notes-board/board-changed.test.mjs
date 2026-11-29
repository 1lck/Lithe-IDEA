// Tests for board-changed.mjs. The decision is tested against a fake fetch; the command line
// runs against a local HTTP server standing in for the GitHub API. Nothing touches the network.
//
//   node --test scripts/ci/deploy-agent-notes-board/board-changed.test.mjs
import assert from 'node:assert/strict';
import { once } from 'node:events';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { runProcess } from '../../../.agents/skills/write-stable-tests/scripts/test-timing-lib.mjs';
import { MARGIN_MINUTES, decideBoardRefresh, searchQuery } from './board-changed.mjs';

const SCRIPT = fileURLToPath(new URL('./board-changed.mjs', import.meta.url));
const SCRIPT_TIMEOUT_MS = 15_000;
const CONFIG = {
  primaryRepo: 'owner/app',
  pagesWorkflow: 'board.yml',
  orgs: ['org-a', 'org-b'],
};
const SHA = 'a'.repeat(40);
const OTHER_SHA = 'b'.repeat(40);
const BASELINE = '2026-11-28T12:23:40Z';
const SINCE = '2026-11-28T11:53:40Z';

const json = (status, body) => ({ ok: status >= 200 && status < 300, status, json: async () => body });

// Answers the runs request with `runs` and the search with `search`; records every request.
function fakeGitHub({ runs = [], search = { data: { search: { issueCount: 0 } } }, runsStatus = 200, searchStatus = 200 } = {}) {
  const calls = [];
  const fetchImpl = async (url, init) => {
    calls.push({ url, init });
    if (url.includes('/actions/workflows/')) return json(runsStatus, { workflow_runs: runs });
    if (url.endsWith('/graphql')) return json(searchStatus, search);
    throw new Error(`unexpected request ${url}`);
  };
  return { calls, fetchImpl };
}

const decide = (github, sha = SHA) => decideBoardRefresh({ fetchImpl: github.fetchImpl, token: 'test-token', sha, config: CONFIG });
const searched = (call) => JSON.parse(call.init.body).variables.q;

test('a workflow that never succeeded rebuilds without searching', async () => {
  const github = fakeGitHub();
  const decision = await decide(github);
  assert.equal(decision.changed, true);
  assert.equal(github.calls.length, 1);
  const url = new URL(github.calls[0].url);
  assert.equal(url.pathname, '/repos/owner/app/actions/workflows/board.yml/runs');
  assert.equal(url.searchParams.get('status'), 'success');
  assert.equal(url.searchParams.get('per_page'), '1');
  assert.equal(github.calls[0].init.headers.authorization, 'Bearer test-token');
});

test('a new commit on main rebuilds without searching', async () => {
  const github = fakeGitHub({ runs: [{ head_sha: OTHER_SHA, created_at: BASELINE }] });
  const decision = await decide(github);
  assert.equal(decision.changed, true);
  assert.match(decision.reason, /bbbbbbbbb/);
  assert.equal(github.calls.length, 1);
});

test('no update since the baseline skips the build', async () => {
  const github = fakeGitHub({ runs: [{ head_sha: SHA, created_at: BASELINE }] });
  const decision = await decide(github);
  assert.deepEqual({ changed: decision.changed, warning: decision.warning }, { changed: false, warning: undefined });
  assert.equal(github.calls.length, 2);
  assert.equal(github.calls[1].init.method, 'POST');
  assert.equal(searched(github.calls[1]), `org:org-a org:org-b repo:owner/app updated:>=${SINCE}`);
});

test('the search starts the margin before the baseline run', () => {
  assert.equal(MARGIN_MINUTES, 30);
  assert.equal(searchQuery({ primaryRepo: 'o/r', orgs: [] }, SINCE), `repo:o/r updated:>=${SINCE}`);
});

test('an updated PR or Issue rebuilds', async () => {
  const github = fakeGitHub({
    runs: [{ head_sha: SHA, created_at: BASELINE }],
    search: { data: { search: { issueCount: 3 } } },
  });
  const decision = await decide(github);
  assert.equal(decision.changed, true);
  assert.match(decision.reason, /3 个/);
});

test('an unreadable GitHub counts as changed and reports why', async (t) => {
  const baseline = { runs: [{ head_sha: SHA, created_at: BASELINE }] };
  const cases = {
    'runs request fails': { runsStatus: 500 },
    'search request fails': { ...baseline, searchStatus: 403 },
    'search returns errors': { ...baseline, search: { errors: [{ message: 'rate limited' }] } },
    'search has no count': { ...baseline, search: { data: { search: {} } } },
  };
  for (const [name, options] of Object.entries(cases)) {
    await t.test(name, async () => {
      const decision = await decide(fakeGitHub(options));
      assert.equal(decision.changed, true);
      assert.ok(decision.warning, 'the failure must be reported');
    });
  }
  const thrown = await decideBoardRefresh({
    fetchImpl: async () => { throw new Error('connection reset'); },
    token: 'test-token',
    sha: SHA,
    config: CONFIG,
  });
  assert.deepEqual({ changed: thrown.changed, warning: thrown.warning }, { changed: true, warning: 'connection reset' });
});

// Serves the runs list and the search from `answers`, and records the search queries.
async function fakeApiServer(t, answers) {
  const queries = [];
  const server = http.createServer(async (req, res) => {
    let body = '';
    for await (const chunk of req) body += chunk;
    res.setHeader('content-type', 'application/json');
    if (req.url.startsWith('/repos/')) {
      res.end(JSON.stringify({ workflow_runs: answers.runs }));
    } else if (req.url === '/graphql') {
      queries.push(JSON.parse(body).variables.q);
      res.end(JSON.stringify({ data: { search: { issueCount: answers.count } } }));
    } else {
      res.statusCode = 404;
      res.end('{}');
    }
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => server.close());
  return { url: `http://127.0.0.1:${server.address().port}`, queries };
}

async function runScript(t, api, sha) {
  const dir = mkdtempSync(path.join(os.tmpdir(), 'lithe-board-changed-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const output = path.join(dir, 'output');
  const summary = path.join(dir, 'summary');
  writeFileSync(output, '');
  const env = { ...process.env, GITHUB_TOKEN: 'test-token', GITHUB_SHA: sha, GITHUB_API_URL: api.url,
    GITHUB_GRAPHQL_URL: `${api.url}/graphql`, GITHUB_OUTPUT: output, GITHUB_STEP_SUMMARY: summary };
  const result = await runProcess({ command: process.execPath, args: [SCRIPT], env,
    timeoutMs: SCRIPT_TIMEOUT_MS, maxCapturedBytes: 65536 });
  assert.equal(result.timedOut, false, 'board-changed.mjs timed out');
  assert.equal(result.terminationConfirmed, true);
  assert.equal(result.code, 0, result.stderr);
  return { output: readFileSync(output, 'utf8'), summary: readFileSync(summary, 'utf8') };
}

test('the command writes the decision to the step output and summary', async (t) => {
  const api = await fakeApiServer(t, { runs: [{ head_sha: SHA, created_at: BASELINE }], count: 0 });
  const quiet = await runScript(t, api, SHA);
  assert.equal(quiet.output, 'changed=false\n');
  assert.match(quiet.summary, /^跳过生成：/);
  assert.equal(api.queries.length, 1);
  assert.match(api.queries[0], new RegExp(`updated:>=${SINCE}$`));

  const moved = await runScript(t, api, OTHER_SHA);
  assert.equal(moved.output, 'changed=true\n');
  assert.match(moved.summary, /^重新生成看板：main 从/);
  assert.equal(api.queries.length, 1, 'a moved main needs no search');
});
