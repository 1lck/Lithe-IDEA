// Entry point for .github/workflows/lithe-spam-guard.yml.
// Scans untrusted issue/PR comments and issues for malicious payloads and performs tiered moderation.
import { appendFileSync, readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { createGitHubClient } from "../common/github-api.mjs";
import { classifyText, defangExcerpt, isTrustedActor } from "./rules.mjs";

const MS_PER_DAY = 86_400_000;
const NEUTRALIZED_TITLE = "[Removed: automated spam guard]";
const NEUTRALIZED_BODY = "This issue was automatically removed by the repository spam guard.";

const MINIMIZE_COMMENT_MUTATION =
  "mutation($id: ID!) { minimizeComment(input: { subjectId: $id, classifier: ABUSE }) { minimizedComment { isMinimized } } }";
const DELETE_ISSUE_MUTATION =
  "mutation($id: ID!) { deleteIssue(input: { issueId: $id }) { clientMutationId } }";

async function graphql(client, query, variables) {
  const data = await client.request("/graphql", {
    method: "POST",
    body: { query, variables },
  });
  if (data?.errors?.length) {
    throw new Error(`GitHub GraphQL error: ${JSON.stringify(data.errors)}`);
  }
  return data;
}

function defaultSummaryWriter(summaryPath) {
  if (!summaryPath) return null;
  return (markdown) => {
    appendFileSync(summaryPath, `${markdown}\n`, "utf8");
  };
}

function formatAuditBlock(entry) {
  const target = entry.htmlUrl ? `[${entry.targetLabel}](${entry.htmlUrl})` : entry.targetLabel;
  return [
    `- **Time:** ${entry.timestamp}`,
    `  - **Event:** \`${entry.event}\``,
    `  - **Target:** ${target}`,
    `  - **Actor:** \`${entry.actor || "unknown"}\` (${entry.association || "NONE"})`,
    `  - **Rule:** \`${entry.reason}\` (${entry.tier})`,
    `  - **Action:** \`${entry.action}\``,
    `  - **Excerpt:** ${entry.excerpt}`,
  ].join("\n");
}

function clampSweepDays(rawDays) {
  const parsed = Number.parseInt(String(rawDays ?? "7"), 10);
  if (!Number.isFinite(parsed) || parsed < 1) return 1;
  if (parsed > 90) return 90;
  return parsed;
}

async function moderateComment({ client, repo, kind, comment, verdict }) {
  const path =
    kind === "pull_request_review_comment"
      ? `/repos/${repo}/pulls/comments/${comment.id}`
      : `/repos/${repo}/issues/comments/${comment.id}`;

  if (verdict.tier === "high") {
    try {
      await client.request(path, { method: "DELETE" });
      return "deleted";
    } catch (error) {
      if (error.status === 404) return "already-deleted";
      throw error;
    }
  }

  await graphql(client, MINIMIZE_COMMENT_MUTATION, { id: comment.node_id });
  return "minimized";
}

async function moderateIssue({ client, adminClient, repo, issue, verdict }) {
  if (verdict.tier === "medium") {
    return "flagged";
  }

  if (adminClient) {
    await graphql(adminClient, DELETE_ISSUE_MUTATION, { id: issue.node_id });
    return "deleted";
  }

  await client.request(`/repos/${repo}/issues/${issue.number}`, {
    method: "PATCH",
    body: {
      title: NEUTRALIZED_TITLE,
      body: NEUTRALIZED_BODY,
      state: "closed",
      state_reason: "not_planned",
    },
  });
  await client.request(`/repos/${repo}/issues/${issue.number}/lock`, {
    method: "PUT",
    body: { lock_reason: "spam" },
  });
  return "neutralized";
}

export async function handleGuardEvent({
  client,
  adminClient = null,
  repo,
  repositoryOwner = "",
  eventName,
  payload,
  summaryWriter = null,
  now = () => new Date(),
}) {
  if (eventName === "issue_comment" || eventName === "pull_request_review_comment") {
    if (!["created", "edited"].includes(payload?.action)) {
      return { action: "skip", reason: `unsupported-action:${payload?.action ?? "unknown"}` };
    }
    const comment = payload?.comment;
    if (!comment) return { action: "skip", reason: "missing-comment" };

    const actor = {
      login: comment.user?.login,
      type: comment.user?.type,
      association: comment.author_association,
    };
    if (isTrustedActor(actor, repositoryOwner)) {
      return { action: "skip", reason: "trusted-actor" };
    }

    const verdict = classifyText(comment.body ?? "");
    if (!verdict.malicious) {
      return { action: "skip", reason: "clean" };
    }

    const actionTaken = await moderateComment({ client, repo, kind: eventName, comment, verdict });
    const entry = {
      timestamp: now().toISOString(),
      event: `${eventName}.${payload.action}`,
      targetLabel: `comment #${comment.id}`,
      htmlUrl: comment.html_url ?? "",
      actor: actor.login,
      association: actor.association,
      reason: verdict.reason,
      tier: verdict.tier,
      action: actionTaken,
      excerpt: defangExcerpt(comment.body ?? ""),
    };
    summaryWriter?.(`### Spam Guard Audit\n${formatAuditBlock(entry)}`);
    return {
      action: actionTaken,
      reason: verdict.reason,
      tier: verdict.tier,
      actor: actor.login,
      kind: eventName,
    };
  }

  if (eventName === "issues") {
    if (!["opened", "edited"].includes(payload?.action)) {
      return { action: "skip", reason: `unsupported-action:${payload?.action ?? "unknown"}` };
    }
    const issue = payload?.issue;
    if (!issue || issue.pull_request) {
      return { action: "skip", reason: "unsupported-issue" };
    }

    const actor = {
      login: issue.user?.login,
      type: issue.user?.type,
      association: issue.author_association,
    };
    if (isTrustedActor(actor, repositoryOwner)) {
      return { action: "skip", reason: "trusted-actor" };
    }

    const combinedText = `${issue.title ?? ""}\n${issue.body ?? ""}`;
    const verdict = classifyText(combinedText);
    if (!verdict.malicious) {
      return { action: "skip", reason: "clean" };
    }

    const actionTaken = await moderateIssue({ client, adminClient, repo, issue, verdict });
    const entry = {
      timestamp: now().toISOString(),
      event: `issues.${payload.action}`,
      targetLabel: `issue #${issue.number}`,
      htmlUrl: issue.html_url ?? "",
      actor: actor.login,
      association: actor.association,
      reason: verdict.reason,
      tier: verdict.tier,
      action: actionTaken,
      excerpt: defangExcerpt(combinedText),
    };
    summaryWriter?.(`### Spam Guard Audit\n${formatAuditBlock(entry)}`);
    return {
      action: actionTaken,
      reason: verdict.reason,
      tier: verdict.tier,
      actor: actor.login,
      kind: "issue",
    };
  }

  return { action: "skip", reason: `unsupported-event:${eventName}` };
}

export async function sweepRecent({
  client,
  adminClient = null,
  repo,
  repositoryOwner = "",
  days = 7,
  dryRun = true,
  now = () => new Date(),
  summaryWriter = null,
  log = console,
}) {
  const clampedDays = clampSweepDays(days);
  const since = new Date(now().getTime() - clampedDays * MS_PER_DAY).toISOString();
  const encodedSince = encodeURIComponent(since);

  const [issueComments, reviewComments, openIssues] = await Promise.all([
    client.paginate(`/repos/${repo}/issues/comments?since=${encodedSince}`),
    client.paginate(`/repos/${repo}/pulls/comments?since=${encodedSince}`),
    client.paginate(`/repos/${repo}/issues?state=open&since=${encodedSince}`),
  ]);

  const candidates = [
    ...issueComments.map((comment) => ({ kind: "issue_comment", item: comment, text: comment.body ?? "" })),
    ...reviewComments.map((comment) => ({ kind: "pull_request_review_comment", item: comment, text: comment.body ?? "" })),
    ...openIssues
      .filter((issue) => !issue.pull_request)
      .map((issue) => ({ kind: "issue", item: issue, text: `${issue.title ?? ""}\n${issue.body ?? ""}` })),
  ];

  let checked = 0;
  let matched = 0;
  let acted = 0;
  let errors = 0;
  const findings = [];

  for (const candidate of candidates) {
    const item = candidate.item;
    const actor = {
      login: item.user?.login,
      type: item.user?.type,
      association: item.author_association,
    };
    if (isTrustedActor(actor, repositoryOwner)) continue;
    checked += 1;

    const verdict = classifyText(candidate.text);
    if (!verdict.malicious) continue;
    matched += 1;

    let actionTaken = dryRun ? "dry-run" : "pending";
    if (!dryRun) {
      try {
        if (candidate.kind === "issue") {
          actionTaken = await moderateIssue({ client, adminClient, repo, issue: item, verdict });
        } else {
          actionTaken = await moderateComment({
            client,
            repo,
            kind: candidate.kind,
            comment: item,
            verdict,
          });
        }
        acted += 1;
      } catch (error) {
        errors += 1;
        actionTaken = "error";
        log.warn?.(`[spam-guard] failed to moderate ${candidate.kind} ${item.id ?? item.number}: ${error.message}`);
      }
    }

    findings.push({
      kind: candidate.kind,
      id: candidate.kind === "issue" ? item.number : item.id,
      actor: actor.login,
      association: actor.association ?? "NONE",
      tier: verdict.tier,
      reason: verdict.reason,
      action: actionTaken,
      htmlUrl: item.html_url ?? "",
      excerpt: defangExcerpt(candidate.text),
    });
  }

  if (summaryWriter) {
    const lines = [
      `### Spam Guard Sweep (${clampedDays}d, dry_run=${dryRun})`,
      "",
      `- Checked untrusted items: ${checked}`,
      `- Matched: ${matched}`,
      `- Acted: ${acted}`,
      `- Errors: ${errors}`,
    ];
    if (findings.length > 0) {
      lines.push("", "| Kind | Target | Actor | Rule | Tier | Action | Excerpt |", "| --- | --- | --- | --- | --- | --- | --- |");
      for (const finding of findings) {
        const target = finding.htmlUrl ? `[#${finding.id}](${finding.htmlUrl})` : `#${finding.id}`;
        lines.push(
          `| ${finding.kind} | ${target} | \`${finding.actor || "unknown"}\` | \`${finding.reason}\` | ${finding.tier} | ${finding.action} | ${finding.excerpt} |`
        );
      }
    }
    summaryWriter(lines.join("\n"));
  }

  return { checked, matched, acted, dryRun, errors, findings };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const token = process.env.GITHUB_TOKEN;
  const adminToken = process.env.SPAM_GUARD_ADMIN_TOKEN || "";
  const repo = process.env.GITHUB_REPOSITORY;
  const repositoryOwner = process.env.GITHUB_REPOSITORY_OWNER || repo?.split("/")[0] || "";
  const eventName = process.env.GITHUB_EVENT_NAME;
  const eventPath = process.env.GITHUB_EVENT_PATH;
  const apiUrl = process.env.GITHUB_API_URL || undefined;
  const summaryWriter = defaultSummaryWriter(process.env.GITHUB_STEP_SUMMARY);

  if (!token || !repo) {
    console.error("GITHUB_TOKEN and GITHUB_REPOSITORY are required");
    process.exit(2);
  }

  const client = createGitHubClient({ token, apiUrl });
  const adminClient = adminToken ? createGitHubClient({ token: adminToken, apiUrl }) : null;

  if (eventName === "workflow_dispatch" || process.env.SWEEP_MODE === "1") {
    const dryRun = String(process.env.SWEEP_DRY_RUN ?? "true").toLowerCase() !== "false";
    const result = await sweepRecent({
      client,
      adminClient,
      repo,
      repositoryOwner,
      days: process.env.SWEEP_DAYS ?? "7",
      dryRun,
      summaryWriter,
    });
    console.log(`[spam-guard] sweep: ${JSON.stringify(result)}`);
  } else {
    if (!eventPath) {
      console.error("GITHUB_EVENT_PATH is required for event runs");
      process.exit(2);
    }
    const payload = JSON.parse(readFileSync(eventPath, "utf8"));
    const result = await handleGuardEvent({
      client,
      adminClient,
      repo,
      repositoryOwner,
      eventName,
      payload,
      summaryWriter,
    });
    console.log(`[spam-guard] ${JSON.stringify(result)}`);
  }
}
