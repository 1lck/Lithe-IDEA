import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { handleIssueEvent, sweepIssueForms } from "./index.mjs";
import { AREA_LABELS, FORMS, GATE_MARKER, PLATFORM_LABELS, gateDecision, labelChanges, usedForm } from "./rules.mjs";

const repo = "owner/project";
const silent = { warn() {}, log() {} };
const formBody = [
  "### Platform / 平台", "", "Windows", "",
  "### Area / 模块", "", "Git", "",
  "### Lithe version / Lithe 版本", "", "0.6.1", "",
  "### Priority / 优先级", "", "P1 - important", "",
  "### Steps to reproduce / 复现步骤", "", "1. edit a file",
].join("\n");

function issue(overrides = {}) {
  return {
    number: 7,
    state: "open",
    title: "[Bug] Git status is stale",
    body: formBody,
    labels: [],
    user: { login: "alice", type: "User" },
    author_association: "NONE",
    created_at: "2026-10-13T00:00:00Z",
    ...overrides,
  };
}

function httpError(status, message) {
  const error = new Error(message);
  error.status = status;
  return error;
}

function fakeGitHub({ issues, collaborators = [], collaboratorError = null, events = {}, existingLabels = [], onGet = null }) {
  const writes = [];
  const labels = new Set(existingLabels);
  let reads = 0;
  const client = {
    async request(path, { method = "GET", body } = {}) {
      if (method !== "GET") writes.push(`${method} ${path.replace(`/repos/${repo}`, "")}`);
      const collaborator = path.match(/\/collaborators\/(.+)$/);
      if (collaborator) {
        if (collaboratorError) throw collaboratorError;
        if (collaborators.includes(decodeURIComponent(collaborator[1]))) return null;
        throw httpError(404, `GitHub API GET ${path} -> 404: Not Found`);
      }
      const label = path.match(/\/labels\/([^/]+)$/);
      if (label && !path.includes("/issues/")) {
        if (labels.has(decodeURIComponent(label[1]))) return {};
        throw httpError(404, `GitHub API GET ${path} -> 404: Not Found`);
      }
      if (path === `/repos/${repo}/labels` && method === "POST") {
        labels.add(body.name);
        return {};
      }
      const match = path.match(/\/issues\/(\d+)(\/.*)?$/);
      const target = issues[Number(match?.[1])];
      const rest = match?.[2] ?? "";
      if (rest === "" && method === "GET") {
        reads += 1;
        onGet?.(target, reads);
        return structuredClone(target);
      }
      if (rest === "" && method === "PATCH") {
        Object.assign(target, body);
        return {};
      }
      if (rest === "/comments" && method === "POST") {
        target.comments.push({ id: target.comments.length + 1, user: { login: "github-actions[bot]", type: "Bot" }, body: body.body });
        return {};
      }
      if (rest === "/labels" && method === "POST") {
        for (const name of body.labels) {
          if (!target.labels.some((item) => item.name === name)) target.labels.push({ name });
        }
        return {};
      }
      const removed = rest.match(/^\/labels\/(.+)$/);
      if (removed && method === "DELETE") {
        const name = decodeURIComponent(removed[1]);
        if (!target.labels.some((item) => item.name === name)) throw httpError(404, `GitHub API DELETE ${path} -> 404: Not Found`);
        target.labels = target.labels.filter((item) => item.name !== name);
        return null;
      }
      throw new Error(`unhandled ${method} ${path}`);
    },
    async paginate(path) {
      const comments = path.match(/issues\/(\d+)\/comments$/);
      if (comments) return structuredClone(issues[Number(comments[1])].comments);
      const issueEvents = path.match(/issues\/(\d+)\/events$/);
      if (issueEvents) return events[Number(issueEvents[1])] ?? [];
      return Object.entries(issues)
        .filter(([, item]) => item.state === "open")
        .map(([number, item]) => ({ number: Number(number), ...structuredClone(item) }));
    },
  };
  return { client, writes };
}

const opened = (item, sender = item.user.login) => ({ action: "opened", issue: structuredClone(item), sender: { login: sender } });

test("form use is recognised by its label or by all required fields", () => {
  assert.equal(usedForm(issue({ body: "", labels: [{ name: "issue-form:bug" }] })), true);
  assert.equal(usedForm(issue()), true);
  assert.equal(usedForm(issue({ body: "改了文件以后左边的git状态不变" })), false);
  assert.equal(usedForm(issue({ body: "### Platform / 平台\n\nWindows" })), false);
});

test("form answers select managed labels and leave unmanaged labels alone", () => {
  const changes = labelChanges(issue({ labels: [{ name: "P2" }, { name: "claimed" }, { name: "area:other" }, { name: "issue-form:bug" }] }));
  assert.deepEqual(changes.add.sort(), ["P1", "area:git", "bug", "platform:windows"]);
  assert.deepEqual(changes.remove.sort(), ["P2", "area:other"]);
});

test("gateDecision allows owners, collaborators, bots, pre-rule and form issues, and skips uncertain states", () => {
  const blank = issue({ body: "no template" });
  assert.equal(gateDecision({ issue: blank, sender: { login: "alice" }, collaborator: false }).action, "close");
  assert.equal(gateDecision({ issue: blank, sender: { login: "alice" }, collaborator: true }).reason, "collaborator");
  assert.equal(gateDecision({ issue: { ...blank, author_association: "OWNER" }, sender: { login: "alice" }, collaborator: false }).reason, "owner");
  assert.equal(gateDecision({ issue: { ...blank, user: { login: "dependabot[bot]", type: "Bot" } }, sender: { login: "dependabot[bot]" }, collaborator: false }).reason, "bot-author");
  assert.equal(gateDecision({ issue: issue(), sender: { login: "alice" }, collaborator: false }).reason, "issue-form");
  assert.equal(gateDecision({ issue: blank, sender: { login: "maintainer" }, collaborator: false }).action, "skip");
  assert.equal(gateDecision({ issue: blank, sender: { login: "alice" }, collaborator: null }).action, "skip");
  assert.equal(gateDecision({ issue: { ...blank, created_at: "2026-09-20T00:00:00Z" }, sender: { login: "alice" }, collaborator: false }).reason, "before-form-rule");
});

test("a blank issue from an outside reporter is closed with bilingual explanation and not double-commented on reopen", async () => {
  const issues = { 7: { ...issue({ body: "改了文件以后git状态不变" }), comments: [] } };
  const { client } = fakeGitHub({ issues });
  const result = await handleIssueEvent({ client, repo, payload: opened(issues[7]), log: silent });
  assert.equal(result, "closed: not from an issue form");
  assert.equal(issues[7].state, "closed");
  assert.equal(issues[7].state_reason, "not_planned");
  assert.equal(issues[7].comments.length, 1);
  assert.match(issues[7].comments[0].body, new RegExp(`^${GATE_MARKER}\\n@alice`));

  issues[7].state = "open";
  await handleIssueEvent({ client, repo, payload: { action: "reopened", issue: structuredClone(issues[7]), sender: { login: "alice" } }, log: silent });
  assert.equal(issues[7].state, "closed");
  assert.equal(issues[7].comments.length, 1);
});

test("collaborators may open blank issues without being closed", async () => {
  const issues = { 7: { ...issue({ body: "quick note", title: "Note" }), comments: [] } };
  const { client } = fakeGitHub({ issues, collaborators: ["alice"] });
  const result = await handleIssueEvent({ client, repo, payload: opened(issues[7]), log: silent });
  assert.match(result, /^gate allow \(collaborator\)/);
  assert.equal(issues[7].state, "open");
  assert.deepEqual(issues[7].comments, []);
});

test("form issues receive managed labels on opened and update them on edited", async () => {
  const issues = { 7: { ...issue(), comments: [] } };
  const { client } = fakeGitHub({ issues, existingLabels: ["bug", "P1", "area:git", "platform:windows"] });
  const openedResult = await handleIssueEvent({ client, repo, payload: opened(issues[7]), log: silent });
  assert.match(openedResult, /gate allow \(issue-form\); labels \+/);
  assert.deepEqual(issues[7].labels.map((item) => item.name).sort(), ["P1", "area:git", "bug", "platform:windows"]);

  issues[7].body = formBody.replace("P1 - important", "P0 - urgent").replace("Windows", "macOS");
  const editedResult = await handleIssueEvent({
    client,
    repo,
    payload: { action: "edited", issue: structuredClone(issues[7]), sender: { login: "alice" } },
    log: silent,
  });
  assert.match(editedResult, /labels \+/);
  assert.deepEqual(issues[7].labels.map((item) => item.name).sort(), ["P0", "area:git", "bug", "platform:macos"]);
});

test("a form label appearing on the second read prevents closing and collaborator 403 fails open", async () => {
  const issues = {
    7: { ...issue({ body: "minimal body" }), comments: [] },
    8: { ...issue({ number: 8, body: "minimal body" }), comments: [] },
  };
  const delayed = fakeGitHub({
    issues,
    onGet(target, count) {
      if (target.number === 7 && count === 2) target.labels.push({ name: "issue-form:bug" });
    },
  });
  const delayedResult = await handleIssueEvent({ client: delayed.client, repo, payload: opened(issues[7]), log: silent });
  assert.match(delayedResult, /gate allow \(issue-form\)/);
  assert.equal(issues[7].state, "open");

  const apiError = fakeGitHub({
    issues,
    collaboratorError: httpError(403, "GitHub API GET -> 403: Resource not accessible by integration"),
  });
  const errorResult = await handleIssueEvent({ client: apiError.client, repo, payload: opened(issues[8]), log: silent });
  assert.match(errorResult, /gate skip \(permission-unknown\)/);
  assert.equal(issues[8].state, "open");
});

test("sweepIssueForms closes bypassing issues, skips maintainer reopens, collaborators, pre-rule, and 403 errors", async () => {
  const issues = {
    5: { ...issue({ number: 5, body: "blank" }), comments: [] },
    6: { ...issue({ number: 6, body: "blank", user: { login: "bob", type: "User" } }), comments: [] },
    8: { ...issue({ number: 8 }), comments: [] },
    9: { ...issue({ number: 9, body: "blank", user: { login: "carol", type: "User" } }), comments: [] },
    4: { ...issue({ number: 4, body: "blank", created_at: "2026-09-01T00:00:00Z" }), comments: [] },
  };
  const { client } = fakeGitHub({
    issues,
    collaborators: ["carol"],
    events: { 6: [{ event: "reopened", actor: { login: "maintainer" } }] },
  });
  const result = await sweepIssueForms({ client, repo, log: silent });
  assert.deepEqual(result, { checked: 4, closed: 1, skipped: 1 });
  assert.equal(issues[5].state, "closed");
  assert.equal(issues[6].state, "open");
  assert.equal(issues[8].state, "open");
  assert.equal(issues[9].state, "open");
  assert.equal(issues[4].state, "open");

  const failingIssues = { 10: { ...issue({ number: 10, body: "blank" }), comments: [] } };
  const failing = fakeGitHub({
    issues: failingIssues,
    collaboratorError: httpError(403, "Forbidden"),
  });
  assert.deepEqual(await sweepIssueForms({ client: failing.client, repo, log: silent }), { checked: 1, closed: 0, skipped: 1 });
  assert.equal(failingIssues[10].state, "open");
});

// Parse the top-level labels and body items of .github/ISSUE_TEMPLATE/*.yml
// without external YAML packages so template drift fails locally in CI.
function parseIssueTemplate(path) {
  const lines = readFileSync(path, "utf8").split(/\r?\n/);
  const labels = [];
  const items = [];
  let section = null;
  let current = null;
  let inOptions = false;
  for (const line of lines) {
    if (!line.trim() || line.trim().startsWith("#")) continue;
    if (/^labels:\s*$/.test(line)) { section = "labels"; continue; }
    if (/^body:\s*$/.test(line)) { section = "body"; continue; }
    if (/^[a-zA-Z0-9_-]+:/.test(line)) { section = null; current = null; inOptions = false; continue; }
    if (section === "labels") {
      const m = line.match(/^\s*-\s+(.+?)\s*$/);
      if (m) labels.push(m[1].replace(/^["']|["']$/g, ""));
      continue;
    }
    if (section === "body") {
      const itemStart = line.match(/^  -\s+type:\s*(\S+)/);
      if (itemStart) {
        current = { type: itemStart[1], id: null, label: null, required: false, options: [] };
        items.push(current);
        inOptions = false;
        continue;
      }
      if (!current) continue;
      const idMatch = line.match(/^    id:\s*(\S+)/);
      if (idMatch) { current.id = idMatch[1]; inOptions = false; continue; }
      if (/^    attributes:\s*$/.test(line) || /^    validations:\s*$/.test(line)) { inOptions = false; continue; }
      const labelMatch = line.match(/^      label:\s*(.+?)\s*$/);
      if (labelMatch) { current.label = labelMatch[1].replace(/^["']|["']$/g, ""); inOptions = false; continue; }
      if (/^      options:\s*$/.test(line)) { inOptions = true; continue; }
      if (inOptions) {
        const optMatch = line.match(/^        -\s+(?:label:\s*)?(.+?)\s*$/);
        if (optMatch) current.options.push(optMatch[1].replace(/^["']|["']$/g, ""));
        continue;
      }
      const reqMatch = line.match(/^      required:\s*(true|false)/);
      if (reqMatch) current.required = reqMatch[1] === "true";
    }
  }
  return { labels, items };
}

test("FORMS and label mappings stay in sync with .github/ISSUE_TEMPLATE/*.yml", () => {
  for (const form of FORMS) {
    const templateUrl = new URL(`../../../.github/ISSUE_TEMPLATE/${form.template}`, import.meta.url);
    const parsed = parseIssueTemplate(templateUrl);
    assert.ok(parsed.labels.includes(form.label), `${form.template} must declare label ${form.label}`);

    const requiredFields = parsed.items
      .filter((item) => ["dropdown", "input", "textarea"].includes(item.type) && item.required)
      .map((item) => item.label);
    assert.deepEqual(form.requiredHeadings, requiredFields, `${form.template} required headings mismatch`);

    const platformItem = parsed.items.find((item) => item.id === "platform");
    assert.ok(platformItem, `${form.template} must define platform field`);
    for (const opt of platformItem.options) {
      assert.ok(PLATFORM_LABELS[opt], `missing PLATFORM_LABELS entry for "${opt}" in ${form.template}`);
    }

    const areaItem = parsed.items.find((item) => item.id === "area");
    assert.ok(areaItem, `${form.template} must define area field`);
    for (const opt of areaItem.options) {
      assert.ok(AREA_LABELS[opt], `missing AREA_LABELS entry for "${opt}" in ${form.template}`);
    }

    const priorityItem = parsed.items.find((item) => item.id === "priority");
    assert.ok(priorityItem, `${form.template} must define priority field`);
    for (const opt of priorityItem.options) {
      assert.match(opt, /^P[012]\b/, `unexpected priority option "${opt}" in ${form.template}`);
    }
  }
});
