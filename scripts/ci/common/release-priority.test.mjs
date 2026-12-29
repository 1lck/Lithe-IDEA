import assert from "node:assert/strict";
import test from "node:test";
import {
  preemptCompetingRuns,
  resumePreemptedRuns,
  waitForActiveRelease,
} from "./release-priority.mjs";

const options = { timeout: 5_000 };

function makeClient(routes) {
  const calls = [];
  return {
    calls,
    async request(path, init = {}) {
      const method = init.method ?? "GET";
      calls.push({ method, path });
      const key = `${method} ${path}`;
      const hasExact = Object.hasOwn(routes, key);
      const hasPath = Object.hasOwn(routes, path);
      if (hasExact || hasPath) {
        const handler = hasExact ? routes[key] : routes[path];
        if (typeof handler === "function") return handler({ method, path, calls });
        return handler;
      }
      if (method === "GET" && path.includes("/actions/workflows/") && path.includes("/runs?")) {
        return { workflow_runs: [] };
      }
      const error = new Error(`Unexpected API call: ${method} ${path}`);
      error.status = 404;
      throw error;
    },
  };
}

test("preempt force-cancels competing workflows, skips current run, and deduplicates resumable CI runs", options, async () => {
  const client = makeClient({
    "GET /repos/owner/repo/actions/workflows/desktop-ci.yml/runs?status=in_progress&per_page=100&page=1": {
      workflow_runs: [
        {
          id: 101,
          event: "push",
          head_branch: "main",
          head_sha: "aaaa1111",
          head_repository: { full_name: "owner/repo" },
          created_at: "2026-12-08T09:00:00Z",
        },
        {
          id: 102,
          event: "push",
          head_branch: "main",
          head_sha: "bbbb2222",
          head_repository: { full_name: "owner/repo" },
          created_at: "2026-12-08T09:05:00Z",
        },
        {
          id: 103,
          event: "pull_request",
          head_branch: "feat/foo",
          head_sha: "cccc3333",
          head_repository: { full_name: "owner/repo" },
          created_at: "2026-12-08T09:03:00Z",
        },
      ],
    },
    "GET /repos/owner/repo/actions/workflows/desktop-autobuild.yml/runs?status=queued&per_page=100&page=1": {
      workflow_runs: [
        {
          id: 201,
          event: "schedule",
          head_branch: "main",
          head_sha: "bbbb2222",
          head_repository: { full_name: "owner/repo" },
          created_at: "2026-12-08T09:01:00Z",
        },
      ],
    },
    "GET /repos/owner/repo/actions/workflows/desktop-core-cache.yml/runs?status=in_progress&per_page=100&page=1": {
      workflow_runs: [
        {
          id: 301,
          event: "push",
          head_branch: "main",
          head_sha: "bbbb2222",
          head_repository: { full_name: "owner/repo" },
          created_at: "2026-12-08T09:02:00Z",
        },
        {
          id: 999,
          event: "push",
          head_branch: "desktop-v0.8.30",
          head_sha: "dddd4444",
          head_repository: { full_name: "owner/repo" },
          created_at: "2026-12-08T09:06:00Z",
        },
      ],
    },
    "POST /repos/owner/repo/actions/runs/101/force-cancel": null,
    "POST /repos/owner/repo/actions/runs/102/force-cancel": null,
    "POST /repos/owner/repo/actions/runs/103/force-cancel": null,
    "POST /repos/owner/repo/actions/runs/201/force-cancel": null,
    "POST /repos/owner/repo/actions/runs/301/force-cancel": null,
  });

  const logs = [];
  const warnings = [];
  const { cancelled, resumable } = await preemptCompetingRuns(client, {
    repository: "owner/repo",
    currentRunId: "999",
    log: (line) => logs.push(line),
    warn: (line) => warnings.push(line),
  });

  assert.equal(warnings.length, 0);
  assert.deepEqual(cancelled.map((r) => r.id), [101, 102, 103, 201, 301]);
  // Run 101 is superseded by 102 on main; 201 (autobuild) is not auto-resumed; main runs come first.
  assert.deepEqual(resumable.map((r) => r.id), [102, 301, 103]);
  assert.ok(client.calls.every((call) => !call.path.includes("/runs/999/")));
});

test("preempt tolerates runs that finish before cancellation and warns without failing release", options, async () => {
  const client = makeClient({
    "GET /repos/owner/repo/actions/workflows/desktop-ci.yml/runs?status=in_progress&per_page=100&page=1": {
      workflow_runs: [
        { id: 101, event: "push", head_branch: "main", head_sha: "aaaa", created_at: "2026-12-08T09:00:00Z" },
        { id: 102, event: "push", head_branch: "main", head_sha: "bbbb", created_at: "2026-12-08T09:01:00Z" },
      ],
    },
    "POST /repos/owner/repo/actions/runs/101/force-cancel": () => {
      const error = new Error("Conflict");
      error.status = 409;
      throw error;
    },
    "GET /repos/owner/repo/actions/runs/101": { id: 101, status: "completed" },
    "POST /repos/owner/repo/actions/runs/102/force-cancel": () => {
      const error = new Error("Internal Error");
      error.status = 500;
      throw error;
    },
    "GET /repos/owner/repo/actions/runs/102": { id: 102, status: "in_progress" },
  });

  const warnings = [];
  const { cancelled, resumable } = await preemptCompetingRuns(client, {
    repository: "owner/repo",
    currentRunId: "999",
    workflows: ["desktop-ci.yml"],
    log: () => {},
    warn: (line) => warnings.push(line),
  });

  assert.deepEqual(cancelled, []);
  assert.deepEqual(resumable, []);
  assert.equal(warnings.length, 1);
  assert.match(warnings[0], /Could not preempt desktop-ci\.yml run 102/);
});

test("wait proceeds immediately when no Desktop Release is holding build runners", options, async () => {
  const client = makeClient({
    "GET /repos/owner/repo/actions/workflows/desktop-release.yml/runs?status=in_progress&per_page=100&page=1": {
      workflow_runs: [{ id: 500, head_branch: "desktop-v0.8.30", status: "in_progress" }],
    },
    // Packaging already finished; only ubuntu-only feed publishing remains.
    "GET /repos/owner/repo/actions/runs/500/jobs?per_page=100": {
      jobs: [
        { name: "Resolve release version", status: "completed" },
        { name: "Package darwin arm64", status: "completed" },
        { name: "Publish the release", status: "completed" },
        { name: "Publish the stable update feed", status: "in_progress" },
      ],
    },
  });

  const sleeps = [];
  const result = await waitForActiveRelease(client, {
    repository: "owner/repo",
    now: () => 0,
    sleep: async (ms) => { sleeps.push(ms); },
    log: () => {},
    warn: () => {},
  });

  assert.deepEqual(result, { waited: false, bypassed: false });
  assert.deepEqual(sleeps, []);
});

test("wait polls with injected clock until Desktop Release finishes packaging", options, async () => {
  let clockMs = 0;
  let pollCount = 0;
  const client = makeClient({
    "GET /repos/owner/repo/actions/workflows/desktop-release.yml/runs?status=in_progress&per_page=100&page=1": () => {
      pollCount += 1;
      if (pollCount <= 2) {
        return { workflow_runs: [{ id: 501, head_branch: "desktop-v0.8.30", status: "in_progress" }] };
      }
      return { workflow_runs: [] };
    },
    "GET /repos/owner/repo/actions/runs/501/jobs?per_page=100": () => (
      pollCount === 1
        ? { jobs: [{ name: "Package darwin amd64", status: "in_progress" }] }
        : { jobs: [{ name: "Package darwin amd64", status: "completed" }, { name: "Publish the release", status: "in_progress" }] }
    ),
  });

  const sleeps = [];
  const result = await waitForActiveRelease(client, {
    repository: "owner/repo",
    pollIntervalMs: 15_000,
    timeoutMs: 60_000,
    now: () => clockMs,
    sleep: async (ms) => {
      sleeps.push(ms);
      clockMs += ms;
    },
    log: () => {},
    warn: () => {},
  });

  assert.deepEqual(result, { waited: true, bypassed: false });
  assert.deepEqual(sleeps, [15_000]);
});

test("wait enforces bounded deadline when a release remains active past timeout", options, async () => {
  let clockMs = 0;
  const client = makeClient({
    "GET /repos/owner/repo/actions/workflows/desktop-release.yml/runs?status=queued&per_page=100&page=1": {
      workflow_runs: [{ id: 502, head_branch: "desktop-v0.8.30", status: "queued" }],
    },
    "GET /repos/owner/repo/actions/runs/502/jobs?per_page=100": { jobs: [] },
  });

  await assert.rejects(
    () => waitForActiveRelease(client, {
      repository: "owner/repo",
      pollIntervalMs: 10_000,
      timeoutMs: 25_000,
      now: () => clockMs,
      sleep: async (ms) => { clockMs += ms; },
      log: () => {},
      warn: () => {},
    }),
    /Timed out after 25s.*502/,
  );
  assert.equal(clockMs, 25_000);
});

test("wait gracefully bypasses when GitHub returns 403 on restricted token", options, async () => {
  const client = makeClient({
    "GET /repos/owner/repo/actions/workflows/desktop-release.yml/runs?status=queued&per_page=100&page=1": () => {
      const error = new Error("Forbidden");
      error.status = 403;
      throw error;
    },
  });
  const warnings = [];
  const result = await waitForActiveRelease(client, {
    repository: "owner/repo",
    log: () => {},
    warn: (line) => warnings.push(line),
  });
  assert.deepEqual(result, { waited: false, bypassed: true });
  assert.equal(warnings.length, 1);
});

test("resume reruns still-relevant cancelled CI runs and skips closed PRs or superseded branches", options, async () => {
  const client = makeClient({
    "GET /repos/owner/repo/actions/runs/102": {
      id: 102,
      status: "completed",
      conclusion: "cancelled",
      created_at: "2026-12-08T09:05:00Z",
    },
    "GET /repos/owner/repo/actions/workflows/desktop-ci.yml/runs?branch=main&per_page=5": {
      workflow_runs: [{ id: 102, created_at: "2026-12-08T09:05:00Z" }],
    },
    "POST /repos/owner/repo/actions/runs/102/rerun": null,

    "GET /repos/owner/repo/actions/runs/103": {
      id: 103,
      status: "completed",
      conclusion: "cancelled",
      created_at: "2026-12-08T09:03:00Z",
    },
    "GET /repos/owner/repo/commits/cccc3333/pulls?per_page=10": [
      { state: "closed", head: { sha: "cccc3333" } },
    ],

    "GET /repos/owner/repo/actions/runs/104": {
      id: 104,
      status: "completed",
      conclusion: "cancelled",
      created_at: "2026-12-08T09:04:00Z",
    },
    "GET /repos/owner/repo/commits/dddd4444/pulls?per_page=10": [
      { state: "open", head: { sha: "dddd4444" } },
    ],
    "GET /repos/owner/repo/actions/workflows/desktop-ci.yml/runs?branch=feat%2Fopen&per_page=5": {
      workflow_runs: [
        { id: 105, created_at: "2026-12-08T09:10:00Z" },
        { id: 104, created_at: "2026-12-08T09:04:00Z" },
      ],
    },
  });

  const result = await resumePreemptedRuns(client, {
    repository: "owner/repo",
    currentRunId: "999",
    preemptedRuns: [
      { id: 102, workflow: "desktop-ci.yml", head_branch: "main", head_sha: "bbbb2222", event: "push" },
      { id: 103, workflow: "desktop-ci.yml", head_branch: "feat/closed", head_sha: "cccc3333", event: "pull_request" },
      { id: 104, workflow: "desktop-ci.yml", head_branch: "feat/open", head_sha: "dddd4444", event: "pull_request" },
    ],
    log: () => {},
    warn: () => {},
  });

  assert.deepEqual(result, { resumed: [102], skipped: [103, 104] });
});

test("resume skips when another Desktop Release is still active", options, async () => {
  const client = makeClient({
    "GET /repos/owner/repo/actions/workflows/desktop-release.yml/runs?status=in_progress&per_page=100&page=1": {
      workflow_runs: [{ id: 1000, head_branch: "desktop-v0.8.31", status: "in_progress" }],
    },
    "GET /repos/owner/repo/actions/runs/1000/jobs?per_page=100": {
      jobs: [{ name: "Package darwin arm64", status: "in_progress" }],
    },
  });

  const result = await resumePreemptedRuns(client, {
    repository: "owner/repo",
    currentRunId: "999",
    preemptedRuns: [
      { id: 102, workflow: "desktop-ci.yml", head_branch: "main", head_sha: "bbbb2222", event: "push" },
    ],
    log: () => {},
    warn: () => {},
  });

  assert.deepEqual(result, { resumed: [], skipped: [102] });
});
