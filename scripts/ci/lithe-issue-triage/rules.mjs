// Note: 决策记录见 .agents/notes/implemented/process/2026-10-01-issue-form-enforcement.md
// Deterministic issue form gate and auto-labeling rules. Keep FORMS in sync
// with .github/ISSUE_TEMPLATE/*.yml: the label is the form's `issue-form:*`
// label and requiredHeadings are its required fields' labels.

export const FORMS = Object.freeze([
  Object.freeze({
    label: "issue-form:bug",
    template: "bug_report.yml",
    title: "Bug 报告 / Bug report",
    requiredHeadings: ["Platform / 平台", "Area / 模块", "Lithe version / Lithe 版本", "Priority / 优先级"],
  }),
  Object.freeze({
    label: "issue-form:feature",
    template: "feature_request.yml",
    title: "功能建议 / Feature request",
    requiredHeadings: ["Problem to solve / 要解决的问题", "Proposed solution / 建议方案", "Target platform / 目标平台", "Area / 模块", "Priority / 优先级"],
  }),
]);

// Issues created before the form rule took effect are not judged retroactively.
export const FORM_RULE_SINCE = "2026-10-01T00:00:00Z";
export const GATE_MARKER = "<!-- lithe-issue-form-gate -->";

export const PLATFORM_LABELS = Object.freeze({
  "macOS": "platform:macos",
  "Windows": "platform:windows",
  "Linux": "platform:linux",
  "Cross-platform / 跨平台": "platform:cross-platform",
  "Other / 其他": "platform:other",
});

export const AREA_LABELS = Object.freeze({
  "Editor / 编辑器": "area:editor",
  "Language support / 语言服务": "area:language",
  "Maven": "area:maven",
  "Run / 运行": "area:run",
  "Debug / 调试": "area:debug",
  "Test / 测试": "area:test",
  "Terminal / 终端": "area:terminal",
  "Git": "area:git",
  "GitHub": "area:github",
  "Project and workspace / 项目与工作区": "area:project",
  "Search / 搜索": "area:search",
  "Extensions / 扩展": "area:extensions",
  "Settings / 设置": "area:settings",
  "Database / 数据库": "area:database",
  "Docker": "area:docker",
  "Remote and WSL / 远程与 WSL": "area:remote",
  "AI": "area:ai",
  "UI / 界面": "area:ui",
  "UX / 用户体验": "area:ux",
  "Other / 其他": "area:other",
});

export const MANAGED_LABELS = Object.freeze([
  "bug", "enhancement", "P0", "P1", "P2",
  ...Object.values(PLATFORM_LABELS),
  ...Object.values(AREA_LABELS),
]);

export function labelNames(labels = []) {
  return labels.map((label) => (typeof label === "string" ? label : label?.name)).filter(Boolean);
}

function escapeRegExp(text) {
  return text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

// Issue form bodies render each field as "### <label>" followed by the answer.
export function formField(body, heading) {
  const match = (body ?? "").match(new RegExp(`###\\s+${escapeRegExp(heading)}\\s*\\r?\\n+([^\\r\\n]+)`, "i"));
  return match?.[1]?.trim() || "";
}

// An issue used a form when GitHub applied its label, or when the body carries
// every required field of one form.
export function usedForm(issue) {
  const labels = labelNames(issue.labels);
  if (FORMS.some((form) => labels.includes(form.label))) return true;
  const body = issue.body ?? "";
  return FORMS.some((form) => form.requiredHeadings.every((heading) =>
    new RegExp(`^###\\s+${escapeRegExp(heading)}\\s*$`, "im").test(body)));
}

export function selectedLabels(issue) {
  const body = issue.body ?? "";
  const priority = formField(body, "Priority / 优先级").match(/^(P[012])\b/i)?.[1]?.toUpperCase() ?? null;
  const platform = PLATFORM_LABELS[formField(body, "Platform / 平台") || formField(body, "Target platform / 目标平台")] ?? null;
  const area = AREA_LABELS[formField(body, "Area / 模块")] ?? null;
  const type = /^\[(Bug|Feature)\]\s*/i.exec(issue.title ?? "")?.[1]?.toLowerCase();
  return [type === "bug" ? "bug" : type === "feature" ? "enhancement" : null, platform, area, priority].filter(Boolean);
}

// Only labels owned by these rules change; replacing the whole list could
// erase labels GitHub or maintainers applied after the snapshot was read.
export function labelChanges(issue) {
  const current = labelNames(issue.labels);
  const selected = selectedLabels(issue);
  return {
    add: selected.filter((label) => !current.includes(label)),
    remove: current.filter((label) => MANAGED_LABELS.includes(label) && !selected.includes(label)),
  };
}

// { action: 'allow' | 'close' | 'skip', reason }. Uncertain inputs skip, so a
// legitimate issue is never closed because of an API failure; the daily sweep
// retries skipped issues.
export function gateDecision({ issue, sender, collaborator }) {
  if (!issue || issue.pull_request) return { action: "skip", reason: "not-an-issue" };
  if (issue.state && issue.state !== "open") return { action: "skip", reason: "not-open" };
  const author = issue.user?.login;
  if (!author) return { action: "skip", reason: "missing-author" };
  if (issue.user.type === "Bot") return { action: "allow", reason: "bot-author" };
  if (issue.author_association === "OWNER") return { action: "allow", reason: "owner" };
  if (new Date(issue.created_at) < new Date(FORM_RULE_SINCE)) return { action: "allow", reason: "before-form-rule" };
  // Another actor (a maintainer) reopening or transferring the issue decides
  // for it; the author reopening is checked again.
  if (sender?.login && sender.login !== author) return { action: "skip", reason: "opened-by-another-actor" };
  if (collaborator === null || collaborator === undefined) return { action: "skip", reason: "permission-unknown" };
  if (collaborator) return { action: "allow", reason: "collaborator" };
  if (usedForm(issue)) return { action: "allow", reason: "issue-form" };
  return { action: "close", reason: "not-from-issue-form" };
}

export function gateComment({ login, repo, serverUrl = "https://github.com" }) {
  const base = `${serverUrl.replace(/\/+$/, "")}/${repo}/issues/new`;
  const formLines = FORMS.map((form) => `- ${form.title}：${base}?template=${encodeURIComponent(form.template)}`).join("\n");
  return [
    GATE_MARKER,
    `@${login} 感谢反馈。本仓库只接受通过 Issue 表单提交的 Issue（仓库 owner 和协作者除外）。这个 Issue 没有使用表单（例如空白 Issue，或通过 API、CLI、第三方客户端直接创建），因此已自动关闭。请通过下面的入口重新提交：`,
    "",
    formLines,
    `- 全部模板 / All templates：${base}/choose`,
    "",
    "Thanks for the report. This repository only accepts issues created from its issue forms, except from the repository owner and collaborators. This issue was not created from a form (for example a blank issue, or one created through the API, CLI, or a third-party client), so it was closed automatically. Please resubmit it using one of the links above.",
  ].join("\n");
}
