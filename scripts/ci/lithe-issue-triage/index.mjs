// Entry point for .github/workflows/lithe-issue-triage.yml.
// Handles deterministic issue form gate, form-driven label sync, and daily sweep.
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { createGitHubClient } from "../common/github-api.mjs";
import { FORM_RULE_SINCE, GATE_MARKER, gateComment, gateDecision, labelChanges, labelNames, usedForm } from "./rules.mjs";

export const TRUSTED_AUTHORS = new Set(["github-actions[bot]"]);
const LABEL_COLOR = "1D76DB";

function api(client, repo, log = console) {
  const issue = (number) => `/repos/${repo}/issues/${number}`;
  return {
    get: (number) => client.request(issue(number)),
    comments: (number) => client.paginate(`${issue(number)}/comments`),
    events: (number) => client.paginate(`${issue(number)}/events`),
    comment: (number, body) => client.request(`${issue(number)}/comments`, { method: "POST", body: { body } }),
    close: (number) => client.request(issue(number), { method: "PATCH", body: { state: "closed", state_reason: "not_planned" } }),
    addLabels: (number, labels) => client.request(`${issue(number)}/labels`, { method: "POST", body: { labels } }),
    removeLabel: (number, name) => client.request(`${issue(number)}/labels/${encodeURIComponent(name)}`, { method: "DELETE" })
      .catch((error) => {
        if (error.status !== 404) throw error;
      }),
    async ensureLabel(name) {
      try {
        await client.request(`/repos/${repo}/labels/${encodeURIComponent(name)}`);
      } catch (error) {
        if (error.status !== 404) throw error;
        await client.request(`/repos/${repo}/labels`, { method: "POST", body: { name, color: LABEL_COLOR } })
          .catch((createError) => {
            if (createError.status !== 422) throw createError;
          });
      }
    },
    // Returns true, false (404), or null when GitHub could not answer (fail open).
    async isCollaborator(login) {
      try {
        await client.request(`/repos/${repo}/collaborators/${encodeURIComponent(login)}`);
        return true;
      } catch (error) {
        if (error.status === 404) return false;
        log.warn(`[issue-triage] unable to verify collaborator status for ${login}: ${error.message}`);
        return null;
      }
    },
    openIssues: (since) => client.paginate(`/repos/${repo}/issues?state=open&sort=created&direction=desc${since ? `&since=${since}` : ""}`),
  };
}

const trusted = (comment, authors) => comment.user?.type === "Bot" && authors.has(comment.user?.login);
const findMarked = (comments, authors, marker) => comments.find((comment) => trusted(comment, authors) && (comment.body ?? "").includes(marker));

async function authorIsCollaborator(github, issue) {
  if (issue.author_association === "OWNER") return true;
  return github.isCollaborator(issue.user.login);
}

async function closeWithComment(github, issue, { repo, authors, serverUrl }) {
  if (!findMarked(await github.comments(issue.number), authors, GATE_MARKER)) {
    await github.comment(issue.number, gateComment({ login: issue.user.login, repo, serverUrl }));
  }
  await github.close(issue.number);
}

async function syncLabels(github, issue) {
  const { add, remove } = labelChanges(issue);
  for (const name of add) await github.ensureLabel(name);
  for (const name of remove) await github.removeLabel(issue.number, name);
  if (add.length) await github.addLabels(issue.number, add);
  issue.labels = [...issue.labels.filter((label) => !remove.includes(label.name)), ...add.map((name) => ({ name }))];
  return add.length || remove.length ? `labels +${add.join(",") || "-"} -${remove.join(",") || "-"}` : "labels unchanged";
}

export async function handleIssueEvent({ client, repo, payload, authors = TRUSTED_AUTHORS, serverUrl = "https://github.com", log = console }) {
  const action = payload.action;
  if (!["opened", "edited", "reopened"].includes(action)) return `ignored issues.${action}`;
  if (payload.issue?.pull_request) return "ignored pull request";

  const github = api(client, repo, log);
  // Re-read the issue: a maintainer may already have acted, and form labels
  // can be written a moment after the opened event.
  const current = await github.get(payload.issue.number);
  const labels = [...new Set([...labelNames(payload.issue.labels), ...labelNames(current.labels)])];
  const issue = { ...current, user: current.user ?? payload.issue.user, labels: labels.map((name) => ({ name })) };
  const collaborator = await authorIsCollaborator(github, issue);
  const results = [];

  if (action === "opened" || action === "reopened") {
    const decision = gateDecision({ issue, sender: payload.sender, collaborator });
    if (decision.action === "close") {
      const latest = await github.get(issue.number);
      const recheck = gateDecision({
        issue: { ...latest, user: latest.user ?? issue.user, labels: [...issue.labels, ...latest.labels] },
        sender: payload.sender,
        collaborator,
      });
      if (recheck.action === "close") {
        await closeWithComment(github, issue, { repo, authors, serverUrl });
        return "closed: not from an issue form";
      }
      results.push(`gate ${recheck.action} (${recheck.reason})`);
    } else {
      results.push(`gate ${decision.action} (${decision.reason})`);
    }
  }

  if (issue.state !== "open") return results.join("; ") || "issue not open";
  if (action !== "reopened") results.push(await syncLabels(github, issue));
  return results.join("; ");
}

// Daily: close open issues that bypassed the gate since the rule took effect,
// for example while GitHub Actions was unavailable. An issue a maintainer
// reopened is their decision and stays open; the gate comment is never posted twice.
export async function sweepIssueForms({ client, repo, authors = TRUSTED_AUTHORS, serverUrl = "https://github.com", log = console }) {
  const github = api(client, repo, log);
  const summary = { checked: 0, closed: 0, skipped: 0 };
  const collaborators = new Map();
  for (const issue of await github.openIssues(FORM_RULE_SINCE)) {
    if (issue.pull_request || new Date(issue.created_at) < new Date(FORM_RULE_SINCE)) continue;
    summary.checked += 1;
    if (issue.user?.type === "Bot" || issue.author_association === "OWNER" || usedForm(issue)) continue;
    const login = issue.user.login;
    if (!collaborators.has(login)) collaborators.set(login, await github.isCollaborator(login));
    const collaborator = collaborators.get(login);
    if (collaborator !== false) {
      if (collaborator === null) summary.skipped += 1;
      continue;
    }
    const reopenedByOther = (await github.events(issue.number))
      .some((event) => event.event === "reopened" && event.actor?.login !== login);
    if (reopenedByOther) {
      summary.skipped += 1;
      continue;
    }
    try {
      await closeWithComment(github, issue, { repo, authors, serverUrl });
      summary.closed += 1;
      log.log?.(`[issue-triage] closed #${issue.number} by ${login}: not from an issue form`);
    } catch (error) {
      summary.skipped += 1;
      log.warn(`[issue-triage] #${issue.number}: unable to close: ${error.message}`);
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
  const serverUrl = process.env.GITHUB_SERVER_URL || "https://github.com";
  if (!token || !repo) {
    console.error("GITHUB_TOKEN and GITHUB_REPOSITORY are required");
    process.exit(2);
  }
  const client = createGitHubClient({ token, apiUrl });
  if (eventName === "issues") {
    if (!eventPath) {
      console.error("GITHUB_EVENT_PATH is required for issues");
      process.exit(2);
    }
    const payload = JSON.parse(readFileSync(eventPath, "utf8"));
    const outcome = await handleIssueEvent({ client, repo, payload, serverUrl });
    console.log(`[issue-triage] ${outcome}`);
  } else {
    const summary = await sweepIssueForms({ client, repo, serverUrl });
    console.log(`[issue-triage] sweep complete: ${JSON.stringify(summary)}`);
  }
}
