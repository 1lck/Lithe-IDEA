#!/usr/bin/env node
// Coordinates GitHub Actions runner priority so Desktop Release preempts competing
// workflows (Desktop CI, Desktop AutoBuild, Desktop Core cache), lower-priority
// workflows wait on ubuntu-latest before claiming macOS/Windows runners, and
// preempted CI runs are resumed automatically once release packaging finishes.

import { appendFileSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { createGitHubClient } from "./github-api.mjs";

export const ACTIVE_STATUSES = ["queued", "in_progress", "waiting", "pending", "requested"];
export const DEFAULT_PREEMPT_WORKFLOWS = [
  "desktop-ci.yml",
  "desktop-autobuild.yml",
  "desktop-core-cache.yml",
];
export const RESUMABLE_WORKFLOWS = new Set(["desktop-ci.yml", "desktop-core-cache.yml"]);
export const DEFAULT_RELEASE_WORKFLOW = "desktop-release.yml";
// Jobs in desktop-release.yml that hold no macOS/Windows runner while they run: the ones after
// packaging, and the one that starts the performance comparison. The packaging jobs still count.
export const RELEASE_POST_BUILD_JOBS = new Set([
  "Start the performance comparison",
  "Publish the release",
  "Publish the stable update feed",
  "Resume preempted CI",
]);
const MAX_PAGES = 10;
const MAX_RESUMED_RUNS = 10;
const MAX_CONSECUTIVE_WAIT_ERRORS = 3;

function encodeWorkflow(workflow) {
  return encodeURIComponent(workflow);
}

export async function listActiveWorkflowRuns(client, repository, workflow) {
  const byId = new Map();
  for (const status of ACTIVE_STATUSES) {
    for (let page = 1; page <= MAX_PAGES; page += 1) {
      const data = await client.request(
        `/repos/${repository}/actions/workflows/${encodeWorkflow(workflow)}/runs?status=${status}&per_page=100&page=${page}`,
      );
      const runs = Array.isArray(data?.workflow_runs) ? data.workflow_runs : [];
      for (const run of runs) {
        if (run && typeof run.id === "number") {
          byId.set(run.id, run);
        }
      }
      if (runs.length < 100) break;
    }
  }
  return [...byId.values()];
}

export async function isReleaseHoldingRunners(client, repository, run) {
  let data;
  try {
    data = await client.request(`/repos/${repository}/actions/runs/${run.id}/jobs?per_page=100`);
  } catch (error) {
    if (error?.status === 404) return false;
    throw error;
  }
  const jobs = Array.isArray(data?.jobs) ? data.jobs : [];
  if (jobs.length === 0) {
    // A newly queued release has not materialized its job list yet; treat as active.
    return true;
  }
  return jobs.some((job) => !RELEASE_POST_BUILD_JOBS.has(job.name) && job.status !== "completed");
}

export async function findActiveReleaseRuns(
  client,
  repository,
  { releaseWorkflow = DEFAULT_RELEASE_WORKFLOW, excludeRunId = null } = {},
) {
  const candidates = await listActiveWorkflowRuns(client, repository, releaseWorkflow);
  const holding = [];
  for (const run of candidates) {
    if (excludeRunId !== null && String(run.id) === String(excludeRunId)) continue;
    if (await isReleaseHoldingRunners(client, repository, run)) {
      holding.push(run);
    }
  }
  return holding;
}

function selectRunsToResume(cancelledRuns) {
  // Keep only the newest cancelled run per (workflow, event, head_repo, head_branch),
  // prioritizing main pushes first and bounding the total count.
  const latestByKey = new Map();
  for (const entry of cancelledRuns) {
    if (!RESUMABLE_WORKFLOWS.has(entry.workflow)) continue;
    const key = `${entry.workflow}|${entry.event}|${entry.head_repo}|${entry.head_branch}`;
    const existing = latestByKey.get(key);
    if (!existing || String(entry.created_at).localeCompare(String(existing.created_at)) > 0) {
      latestByKey.set(key, entry);
    }
  }
  const selected = [...latestByKey.values()];
  selected.sort((a, b) => {
    const aMain = a.head_branch === "main" ? 0 : 1;
    const bMain = b.head_branch === "main" ? 0 : 1;
    if (aMain !== bMain) return aMain - bMain;
    return String(b.created_at).localeCompare(String(a.created_at));
  });
  return selected.slice(0, MAX_RESUMED_RUNS).map(({ id, workflow, head_branch, head_sha, event }) => ({
    id,
    workflow,
    head_branch,
    head_sha,
    event,
  }));
}

export async function preemptCompetingRuns(
  client,
  {
    repository,
    currentRunId,
    workflows = DEFAULT_PREEMPT_WORKFLOWS,
    log = console.log,
    warn = console.warn,
  },
) {
  const cancelled = [];
  for (const workflow of workflows) {
    if (workflow === DEFAULT_RELEASE_WORKFLOW) continue;
    let runs;
    try {
      runs = await listActiveWorkflowRuns(client, repository, workflow);
    } catch (error) {
      warn(`::warning::Could not list active runs for ${workflow}: ${error.message}`);
      continue;
    }
    for (const run of runs) {
      if (String(run.id) === String(currentRunId)) continue;
      try {
        await client.request(`/repos/${repository}/actions/runs/${run.id}/force-cancel`, {
          method: "POST",
        });
        log(`Preempted ${workflow} run ${run.id} (${run.event} on ${run.head_branch})`);
        cancelled.push({
          id: run.id,
          workflow,
          head_branch: run.head_branch ?? "",
          head_sha: run.head_sha ?? "",
          head_repo: run.head_repository?.full_name ?? repository,
          event: run.event ?? "",
          created_at: run.created_at ?? "",
        });
      } catch (error) {
        try {
          const latest = await client.request(`/repos/${repository}/actions/runs/${run.id}`);
          if (latest?.status === "completed") {
            log(`Run ${run.id} (${workflow}) finished before preemption.`);
            continue;
          }
        } catch {
          // Fall through to warning so preemption issues never fail the release.
        }
        warn(`::warning::Could not preempt ${workflow} run ${run.id}: ${error.message}`);
      }
    }
  }
  const resumable = selectRunsToResume(cancelled);
  return { cancelled, resumable };
}

export async function resumePreemptedRuns(
  client,
  {
    repository,
    currentRunId,
    preemptedRuns,
    releaseWorkflow = DEFAULT_RELEASE_WORKFLOW,
    log = console.log,
    warn = console.warn,
  },
) {
  if (!Array.isArray(preemptedRuns) || preemptedRuns.length === 0) {
    log("No preempted CI runs to resume.");
    return { resumed: [], skipped: [] };
  }

  try {
    const otherReleases = await findActiveReleaseRuns(client, repository, {
      releaseWorkflow,
      excludeRunId: currentRunId,
    });
    if (otherReleases.length > 0) {
      log(
        `Skipping CI resume because another Desktop Release is active: ${otherReleases.map((r) => r.id).join(", ")}`,
      );
      return { resumed: [], skipped: preemptedRuns.map((r) => r.id) };
    }
  } catch (error) {
    warn(`::warning::Could not verify whether another release is active before resuming CI: ${error.message}`);
    return { resumed: [], skipped: preemptedRuns.map((r) => r.id) };
  }

  const resumed = [];
  const skipped = [];
  for (const entry of preemptedRuns) {
    try {
      const current = await client.request(`/repos/${repository}/actions/runs/${entry.id}`);
      if (current?.status !== "completed" || current?.conclusion !== "cancelled") {
        log(`Skip resume for run ${entry.id}: status=${current?.status} conclusion=${current?.conclusion}`);
        skipped.push(entry.id);
        continue;
      }

      if (entry.event === "pull_request" && entry.head_sha) {
        const prs = await client.request(
          `/repos/${repository}/commits/${encodeURIComponent(entry.head_sha)}/pulls?per_page=10`,
        );
        const hasOpenMatchingPR = Array.isArray(prs)
          && prs.some((pr) => pr?.state === "open" && pr?.head?.sha === entry.head_sha);
        if (!hasOpenMatchingPR) {
          log(`Skip resume for PR run ${entry.id}: PR is closed, merged, or moved past ${entry.head_sha.slice(0, 8)}`);
          skipped.push(entry.id);
          continue;
        }
      }

      if (entry.head_branch) {
        const recent = await client.request(
          `/repos/${repository}/actions/workflows/${encodeWorkflow(entry.workflow)}/runs?branch=${encodeURIComponent(entry.head_branch)}&per_page=5`,
        );
        const recentRuns = Array.isArray(recent?.workflow_runs) ? recent.workflow_runs : [];
        const superseded = recentRuns.some(
          (other) =>
            other.id !== entry.id
            && String(other.created_at).localeCompare(String(current.created_at)) > 0,
        );
        if (superseded) {
          log(`Skip resume for run ${entry.id}: a newer ${entry.workflow} run already exists on ${entry.head_branch}`);
          skipped.push(entry.id);
          continue;
        }
      }

      await client.request(`/repos/${repository}/actions/runs/${entry.id}/rerun`, {
        method: "POST",
      });
      log(`Resumed ${entry.workflow} run ${entry.id} (${entry.event} on ${entry.head_branch})`);
      resumed.push(entry.id);
    } catch (error) {
      warn(`::warning::Could not resume ${entry.workflow} run ${entry.id}: ${error.message}`);
      skipped.push(entry.id);
    }
  }
  return { resumed, skipped };
}

export async function waitForActiveRelease(
  client,
  {
    repository,
    releaseWorkflow = DEFAULT_RELEASE_WORKFLOW,
    pollIntervalMs = 20_000,
    timeoutMs = 45 * 60_000,
    now = () => Date.now(),
    sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
    log = console.log,
    warn = console.warn,
  },
) {
  const deadline = now() + timeoutMs;
  let consecutiveErrors = 0;
  let waited = false;

  while (true) {
    let active;
    try {
      active = await findActiveReleaseRuns(client, repository, { releaseWorkflow });
      consecutiveErrors = 0;
    } catch (error) {
      if (error?.status === 403 || error?.status === 404) {
        warn(`::warning::Cannot inspect ${releaseWorkflow} runs (HTTP ${error.status}); continuing without wait.`);
        return { waited, bypassed: true };
      }
      consecutiveErrors += 1;
      if (consecutiveErrors >= MAX_CONSECUTIVE_WAIT_ERRORS) {
        warn(`::warning::Failed ${consecutiveErrors} times checking ${releaseWorkflow}: ${error.message}; continuing.`);
        return { waited, bypassed: true };
      }
      warn(`::warning::Transient error checking ${releaseWorkflow} (${consecutiveErrors}/${MAX_CONSECUTIVE_WAIT_ERRORS}): ${error.message}`);
      const remaining = deadline - now();
      if (remaining <= 0) break;
      await sleep(Math.min(pollIntervalMs, remaining));
      continue;
    }

    if (active.length === 0) {
      if (waited) {
        log("Active Desktop Release packaging finished; proceeding.");
      } else {
        log("No active Desktop Release is holding build runners; proceeding.");
      }
      return { waited, bypassed: false };
    }

    const remaining = deadline - now();
    if (remaining <= 0) {
      throw new Error(
        `Timed out after ${Math.round(timeoutMs / 1000)}s waiting for active Desktop Release run(s): ${active.map((r) => `${r.id} (${r.head_branch})`).join(", ")}`,
      );
    }

    waited = true;
    const summary = active.map((r) => `${r.id} (${r.head_branch || r.status})`).join(", ");
    const waitMs = Math.min(pollIntervalMs, remaining);
    log(`Yielding build runners to active Desktop Release run(s): ${summary}; rechecking in ${Math.ceil(waitMs / 1000)}s.`);
    await sleep(waitMs);
  }

  throw new Error(`Timed out after ${Math.round(timeoutMs / 1000)}s waiting for active Desktop Release.`);
}

function writeGitHubOutput(name, value) {
  if (!process.env.GITHUB_OUTPUT) return;
  appendFileSync(process.env.GITHUB_OUTPUT, `${name}=${value}\n`, "utf8");
}

async function main() {
  const command = process.argv[2];
  if (!["preempt", "resume", "wait"].includes(command)) {
    throw new Error("Usage: release-priority.mjs <preempt|resume|wait>");
  }
  const repository = process.env.GITHUB_REPOSITORY;
  const token = process.env.GH_TOKEN || process.env.GITHUB_TOKEN;
  if (!repository) throw new Error("GITHUB_REPOSITORY is required");
  if (!token) throw new Error("GH_TOKEN or GITHUB_TOKEN is required");

  const client = createGitHubClient({
    token,
    apiUrl: process.env.GITHUB_API_URL || "https://api.github.com",
  });

  if (command === "preempt") {
    const workflows = process.env.PREEMPT_WORKFLOWS
      ? process.env.PREEMPT_WORKFLOWS.split(",").map((item) => item.trim()).filter(Boolean)
      : DEFAULT_PREEMPT_WORKFLOWS;
    const { resumable } = await preemptCompetingRuns(client, {
      repository,
      currentRunId: process.env.GITHUB_RUN_ID || "",
      workflows,
    });
    writeGitHubOutput("preempted_runs", JSON.stringify(resumable));
    return;
  }

  if (command === "resume") {
    const raw = (process.env.PREEMPTED_RUNS || "").trim();
    const preemptedRuns = raw ? JSON.parse(raw) : [];
    await resumePreemptedRuns(client, {
      repository,
      currentRunId: process.env.GITHUB_RUN_ID || "",
      preemptedRuns,
    });
    return;
  }

  const pollSeconds = Number(process.env.WAIT_POLL_SECONDS || "20");
  const timeoutSeconds = Number(process.env.WAIT_TIMEOUT_SECONDS || "2700");
  if (!Number.isFinite(pollSeconds) || pollSeconds <= 0) {
    throw new Error(`Invalid WAIT_POLL_SECONDS: ${process.env.WAIT_POLL_SECONDS}`);
  }
  if (!Number.isFinite(timeoutSeconds) || timeoutSeconds <= 0) {
    throw new Error(`Invalid WAIT_TIMEOUT_SECONDS: ${process.env.WAIT_TIMEOUT_SECONDS}`);
  }
  await waitForActiveRelease(client, {
    repository,
    releaseWorkflow: process.env.RELEASE_WORKFLOW || DEFAULT_RELEASE_WORKFLOW,
    pollIntervalMs: pollSeconds * 1000,
    timeoutMs: timeoutSeconds * 1000,
  });
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch((error) => {
    console.error(error.message);
    process.exitCode = 1;
  });
}
