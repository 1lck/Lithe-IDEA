// Decides whether a scheduled run of the Pages workflow should rebuild the engineering board.
//
//   node scripts/ci/deploy-agent-notes-board/board-changed.mjs
//
// The last successful run of the workflow is the baseline: a run that rebuilt published the
// board as it was then, and a scheduled run that skipped had confirmed nothing changed since
// the run before it. A run whose jobs were all skipped (a failed Desktop Release) ends as
// "skipped", not "success", so it never becomes the baseline.
//
// The board needs rebuilding when main moved (Notes, the feature matrix and the page come from
// the checkout) or when a PR or Issue of a followed repository was updated after the baseline
// started. GitHub search indexes updates with a delay, so the search starts MARGIN_MINUTES
// before the baseline. Changes that leave updatedAt alone, such as a new CI result on an open
// PR or a new empty repository, wait for the next rebuild. When GitHub cannot be read the
// answer is "changed": an extra build costs a few minutes, a stale board costs trust.
//
// Writes changed=true|false to GITHUB_OUTPUT and one line to GITHUB_STEP_SUMMARY.
import { appendFileSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { BOARD_CONFIG } from "../../agent-notes/engineering-board-model.mjs";

export const MARGIN_MINUTES = 30;
const REQUEST_TIMEOUT_MS = 30_000;

export function searchQuery(config, since) {
  const scope = [...config.orgs.map((org) => `org:${org}`), `repo:${config.primaryRepo}`];
  return `${scope.join(" ")} updated:>=${since}`;
}

async function request(fetchImpl, url, init) {
  const response = await fetchImpl(url, { ...init, signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS) });
  if (!response.ok) throw new Error(`${url} 返回 HTTP ${response.status}`);
  return response.json();
}

// Returns { changed, reason, warning? }. Never throws: an error means changed.
export async function decideBoardRefresh({
  fetchImpl = fetch,
  token,
  sha,
  config = BOARD_CONFIG,
  apiUrl = "https://api.github.com",
  graphqlUrl = `${apiUrl}/graphql`,
}) {
  const headers = {
    accept: "application/vnd.github+json",
    authorization: `Bearer ${token}`,
    "x-github-api-version": "2022-11-28",
  };
  try {
    const runsUrl = `${apiUrl}/repos/${config.primaryRepo}/actions/workflows/${config.pagesWorkflow}/runs` +
      "?status=success&per_page=1&exclude_pull_requests=true";
    const [last] = (await request(fetchImpl, runsUrl, { headers })).workflow_runs ?? [];
    if (!last) return { changed: true, reason: "没有成功运行过，需要生成" };
    if (last.head_sha !== sha) {
      return { changed: true, reason: `main 从 ${last.head_sha.slice(0, 9)} 变为 ${sha.slice(0, 9)}` };
    }
    const since = new Date(Date.parse(last.created_at) - MARGIN_MINUTES * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z");
    const body = {
      query: "query($q: String!) { search(type: ISSUE, query: $q, first: 1) { issueCount } }",
      variables: { q: searchQuery(config, since) },
    };
    const result = await request(fetchImpl, graphqlUrl, { method: "POST", headers, body: JSON.stringify(body) });
    if (result.errors?.length) throw new Error(result.errors.map((error) => error.message).join("; "));
    const count = result.data?.search?.issueCount;
    if (!Number.isInteger(count)) throw new Error("搜索结果里没有 issueCount");
    if (count > 0) return { changed: true, reason: `${since} 以来有 ${count} 个 PR 或 Issue 更新` };
    return { changed: false, reason: `main 仍是 ${sha.slice(0, 9)}，${since} 以来没有 PR 或 Issue 更新` };
  } catch (error) {
    return { changed: true, reason: "读取 GitHub 失败，按有变化处理", warning: error.message };
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const token = process.env.GITHUB_TOKEN;
  const sha = process.env.GITHUB_SHA;
  if (!token || !sha) {
    console.error("需要 GITHUB_TOKEN 和 GITHUB_SHA");
    process.exit(2);
  }
  const decision = await decideBoardRefresh({
    token,
    sha,
    apiUrl: process.env.GITHUB_API_URL || undefined,
    graphqlUrl: process.env.GITHUB_GRAPHQL_URL || undefined,
  });
  if (decision.warning) console.log(`::warning::${decision.warning}`);
  const line = `${decision.changed ? "重新生成看板" : "跳过生成"}：${decision.reason}`;
  console.log(line);
  if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `changed=${decision.changed}\n`);
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, `${line}\n`);
}
