// Entry point for .github/workflows/lithe-issue-claim.yml.
// Handles /assign and /unassign issue comments plus the daily stale-claim sweep.
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { createGitHubClient } from "../common/github-api.mjs";
import * as logic from "./logic.mjs";

export const TRUSTED_AUTHORS = new Set(["github-actions[bot]"]);

const LEADING_STATE_MARKER_RE = /^\s*<!-- lithe-claim(?:|-warning|-release):/;

export function isTrustedStateComment(comment, authors = TRUSTED_AUTHORS) {
  if (comment?.user?.type === "Bot" && authors.has(comment.user?.login)) {
    return true;
  }
  // Maintainers can write an explicit state marker at the start of a comment
  // (e.g., manual backfill when GitHub rejects assigning a non-collaborator),
  // while quoted replies ("> <!-- ...") and non-maintainer comments stay untrusted.
  return logic.isMaintainer(comment?.author_association) && LEADING_STATE_MARKER_RE.test(comment?.body ?? "");
}

function issuePath(repo, number) {
  return `/repos/${repo}/issues/${number}`;
}

function latestMarker(comments, authors, prefix, accept = Boolean) {
  return [...comments].reverse()
    .filter((comment) => isTrustedStateComment(comment, authors))
    .map((comment) => logic.parseMarker(comment.body, prefix))
    .find(accept) ?? null;
}

function claimState(comments, authors) {
  const claim = latestMarker(comments, authors, logic.CLAIM_MARKER);
  const release = latestMarker(comments, authors, logic.RELEASE_MARKER, (candidate) => logic.releaseMatchesClaim(candidate, claim));
  return { claim, release, active: logic.isActiveClaim(claim, release) ? claim : null };
}

function issueApi(client, repo, number, log = console) {
  const base = issuePath(repo, number);
  return {
    get: () => client.request(base),
    comments: () => client.paginate(`${base}/comments`),
    comment: (body) => client.request(`${base}/comments`, { method: "POST", body: { body } }),
    addAssignee: (login) => client.request(`${base}/assignees`, { method: "POST", body: { assignees: [login] } }),
    removeAssignee: (login) => client.request(`${base}/assignees`, { method: "DELETE", body: { assignees: [login] } }),
    addLabel: (name) => client.request(`${base}/labels`, { method: "POST", body: { labels: [name] } }),
    removeLabel: (name) => client.request(`${base}/labels/${encodeURIComponent(name)}`, { method: "DELETE" })
      .catch((error) => {
        if (error.status !== 404) {
          log.warn(`[issue-claim] #${number}: unable to remove label ${name}: ${error.message}`);
        }
      }),
  };
}

export async function handleClaimComment({ client, repo, payload, authors = TRUSTED_AUTHORS, now = () => new Date(), log = console }) {
  if (logic.isPullRequestIssue(payload.issue)) return "ignored pull request comment";
  if (payload.comment?.user?.type === "Bot") return "ignored bot comment";
  const command = logic.parseCommand(payload.comment?.body);
  if (!command) return "ignored comment";

  const issue = issueApi(client, repo, payload.issue.number, log);
  const login = payload.comment.user.login;
  let assignee = (await issue.get()).assignees?.[0]?.login;
  const { claim: recordedClaim, active: activeClaim } = claimState(await issue.comments(), authors);
  const maintainer = logic.isMaintainer(payload.comment.author_association);

  if (command === "/assign") {
    if (assignee === login) return issue.comment(`@${login} 已经认领了这个 Issue。`).then(() => "already claimed");
    if (assignee && recordedClaim?.login === assignee && !activeClaim) {
      try {
        await issue.removeAssignee(assignee);
        assignee = null;
        await issue.removeLabel(logic.STALE_LABEL);
      } catch (error) {
        log.warn(`[issue-claim] unable to clear released assignee ${assignee}: ${error.message}`);
        await issue.comment("认领没有完成：当前 Issue 的旧负责人状态尚未清理，请稍后重试或联系维护者。");
        return "stale assignee not cleared";
      }
    }
    if (assignee) return issue.comment(`这个 Issue 当前由 @${assignee} 负责，不能抢占。`).then(() => "owned by assignee");
    if (activeClaim?.login === login) return issue.comment(`@${login} 已经登记认领了这个 Issue。`).then(() => "already recorded");
    if (activeClaim) return issue.comment(`这个 Issue 当前由 @${activeClaim.login} 负责，不能抢占。`).then(() => "owned by recorded claim");

    let official = false;
    try {
      await issue.addAssignee(login);
      official = (await issue.get()).assignees?.[0]?.login === login;
    } catch (error) {
      log.warn(`[issue-claim] unable to set assignee ${login}; recording the claim instead: ${error.message}`);
    }
    try {
      await issue.removeLabel(logic.STALE_LABEL);
      await issue.addLabel(logic.CLAIM_LABEL);
      const marker = logic.claimMarker(login, now().toISOString());
      await issue.comment(`${marker}\n@${login} ${official ? "已认领这个 Issue。" : "已登记认领这个 Issue，等待维护者确认 GitHub 负责人字段。"}`);
    } catch (error) {
      if (official) await issue.removeAssignee(login).catch(() => {});
      await issue.removeLabel(logic.CLAIM_LABEL);
      log.warn(`[issue-claim] unable to complete claim for ${login}: ${error.message}`);
      await issue.comment("认领没有完成：机器人无法写入完整状态，请稍后重试或联系维护者。");
      return "claim failed";
    }
    return official ? "claimed" : "claim recorded";
  }

  const effectiveOwner = assignee || activeClaim?.login;
  if (!effectiveOwner) return issue.comment("这个 Issue 当前没有负责人。").then(() => "nothing to release");
  if (effectiveOwner !== login && !maintainer) {
    await issue.comment(`只有当前负责人 @${effectiveOwner} 或维护者可以释放认领。`);
    return "release refused";
  }
  try {
    await issue.comment(`${logic.releaseMarker(effectiveOwner, now().toISOString())}\n@${effectiveOwner} 已释放这个 Issue，其他贡献者可以继续认领。`);
  } catch (error) {
    log.warn(`[issue-claim] unable to record release for ${effectiveOwner}: ${error.message}`);
    await issue.comment("释放没有完成：机器人无法记录释放状态，请稍后重试或联系维护者。");
    return "release failed";
  }
  if (assignee) {
    await issue.removeAssignee(assignee).catch((error) => log.warn(`[issue-claim] unable to remove assignee: ${error.message}`));
  }
  await issue.removeLabel(logic.CLAIM_LABEL);
  await issue.removeLabel(logic.STALE_LABEL);
  return "released";
}

// Daily: warn claims without progress for 30 days, release them 7 days after
// the warning, and clear orphaned labels whose claim was already released.
export async function sweepClaims({ client, repo, authors = TRUSTED_AUTHORS, now = () => new Date(), log = console }) {
  const open = await client.paginate(`/repos/${repo}/issues?state=open&labels=${encodeURIComponent(logic.CLAIM_LABEL)}`);
  const summary = { checked: 0, warned: 0, released: 0, cleared: 0 };
  for (const item of open.filter((candidate) => !logic.isPullRequestIssue(candidate))) {
    summary.checked += 1;
    const issue = issueApi(client, repo, item.number, log);
    const comments = await issue.comments();
    const { claim, release } = claimState(comments, authors);
    if (!claim) {
      // Preserve claimed label when the issue still has an official assignee
      // (for example, historical claims whose deleted App now shows as @ghost).
      if (item.assignees?.length > 0) continue;
      const current = await issue.get();
      if (current.assignees?.length > 0) continue;
      await issue.removeLabel(logic.CLAIM_LABEL);
      await issue.removeLabel(logic.STALE_LABEL);
      summary.cleared += 1;
      continue;
    }
    if (!logic.isActiveClaim(claim, release)) {
      const current = await issue.get();
      const assignees = current.assignees?.map((assignee) => assignee.login) ?? [];
      let stillOwned = assignees.includes(claim.login);
      if (logic.needsReleaseRecovery(claim, release, assignees)) {
        try {
          await issue.removeAssignee(claim.login);
          stillOwned = false;
        } catch (error) {
          log.warn(`[issue-claim] #${item.number}: unable to recover released assignee: ${error.message}`);
          continue;
        }
      }
      if (!stillOwned) {
        await issue.removeLabel(logic.CLAIM_LABEL);
        await issue.removeLabel(logic.STALE_LABEL);
        summary.cleared += 1;
      }
      continue;
    }

    const progressDate = logic.latestProgressDate(comments, claim.login, claim.isoDate);
    const activityDate = progressDate || claim.isoDate;
    const current = now();
    const warning = latestMarker(comments, authors, logic.WARNING_MARKER, (marker) =>
      marker?.login === claim.login && new Date(marker.isoDate) > new Date(activityDate) && new Date(marker.isoDate) <= current);
    if (progressDate && !warning) await issue.removeLabel(logic.STALE_LABEL);
    const status = logic.claimStatus({ ...claim, isoDate: activityDate }, warning, current);
    if (status === "warn") {
      await issue.addLabel(logic.STALE_LABEL);
      await issue.comment(`${logic.warningMarker(claim.login, current.toISOString())}\n@${claim.login} 已认领此 Issue 30 天，但暂未看到进展。请在 7 天内更新进度或使用 /unassign 释放。`);
      summary.warned += 1;
    } else if (status === "release") {
      const latest = await issue.comments();
      const latestClaim = latestMarker(latest, authors, logic.CLAIM_MARKER);
      if (latestClaim?.login !== claim.login || latestClaim?.isoDate !== claim.isoDate) continue;
      const alreadyReleased = latest
        .filter((comment) => isTrustedStateComment(comment, authors))
        .some((comment) => logic.releaseMatchesClaim(logic.parseMarker(comment.body, logic.RELEASE_MARKER), claim));
      if (!alreadyReleased) {
        await issue.comment(`${logic.releaseMarker(claim.login, current.toISOString())}\n@${claim.login} 已连续 7 天未更新进度，认领已自动释放，其他贡献者可以继续申请。`);
      }
      if ((await issue.get()).assignees?.some((assignee) => assignee.login === claim.login)) {
        try {
          await issue.removeAssignee(claim.login);
        } catch (error) {
          log.warn(`[issue-claim] #${item.number}: unable to remove stale assignee: ${error.message}`);
          continue;
        }
      }
      await issue.removeLabel(logic.CLAIM_LABEL);
      await issue.removeLabel(logic.STALE_LABEL);
      summary.released += 1;
    }
  }
  return summary;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const token = process.env.GITHUB_TOKEN;
  const repo = process.env.GITHUB_REPOSITORY;
  const eventName = process.env.GITHUB_EVENT_NAME;
  const eventPath = process.env.GITHUB_EVENT_PATH;
  const apiUrl = process.env.GITHUB_API_URL || undefined;
  if (!token || !repo) {
    console.error("GITHUB_TOKEN and GITHUB_REPOSITORY are required");
    process.exit(2);
  }
  const client = createGitHubClient({ token, apiUrl });
  if (eventName === "issue_comment") {
    if (!eventPath) {
      console.error("GITHUB_EVENT_PATH is required for issue_comment");
      process.exit(2);
    }
    const payload = JSON.parse(readFileSync(eventPath, "utf8"));
    const outcome = await handleClaimComment({ client, repo, payload });
    console.log(`[issue-claim] ${outcome}`);
  } else {
    const summary = await sweepClaims({ client, repo });
    console.log(`[issue-claim] sweep complete: ${JSON.stringify(summary)}`);
  }
}
