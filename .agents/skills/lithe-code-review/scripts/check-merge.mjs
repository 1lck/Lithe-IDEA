// Read GitHub evidence from a trusted checkout. Never approve, resolve, rerun or merge.
import { execFileSync } from "node:child_process";
import { pathToFileURL } from "node:url";
import { detectChangeScopeInRepo } from "../../../../scripts/ci/desktop-ci/detect-release-only.mjs";
import { verifyCIGate } from "../../../../scripts/ci/desktop-ci/verify-ci-gate.mjs";

const repo = "1lck/Lithe-IDEA";
const workflow = ".github/workflows/desktop-ci.yml";
const reusable = repo + "/.github/workflows/desktop-remote-server.yml@";
const sha = /^[a-f0-9]{40}$/;
const query = `query($number: Int!) {
  repository(owner: "1lck", name: "Lithe-IDEA") {
    pullRequest(number: $number) {
      state isDraft author { login } baseRefName baseRef { target { oid } } headRefOid
      mergeable mergeStateStatus reviewDecision
      potentialMergeCommit { oid parents(first: 3) { nodes { oid } } }
      latestOpinionatedReviews(first: 100) {
        pageInfo { hasNextPage }
        nodes { author { __typename login } state url commit { oid } }
      }
      reviewThreads(first: 100) { pageInfo { hasNextPage } nodes { isResolved } }
      commits(last: 1) { nodes { commit {
        oid statusCheckRollup {
          state contexts(first: 100) {
            pageInfo { hasNextPage }
            nodes { ... on CheckRun {
              name status conclusion detailsUrl
              checkSuite { workflowRun { databaseId runNumber runAttempt event file { path } } }
            } }
          }
        }
      } } }
    }
  }
}`;

function valid(number, base, head) {
  return /^[1-9]\d{0,9}$/.test(number) && Number(number) <= 2147483647 && sha.test(base) && sha.test(head);
}

function github(...args) {
  const output = execFileSync("gh", ["api", "--hostname", "github.com", ...args], {
    encoding: "utf8", timeout: 20_000, maxBuffer: 4 * 1024 * 1024, stdio: ["ignore", "pipe", "pipe"],
    env: { ...process.env, GH_PROMPT_DISABLED: "1" },
  });
  return JSON.parse(output);
}

function snapshot(api, number) {
  const response = api("graphql", "-f", "query=" + query, "-F", "number=" + number);
  const pr = response.data?.repository?.pullRequest;
  if (response.errors?.length || !pr) throw new Error("Incomplete GitHub response");
  const commit = pr.commits?.nodes?.[0]?.commit;
  const rollup = commit?.statusCheckRollup;
  const checks = rollup?.contexts?.nodes?.filter((job) => {
    const run = job?.checkSuite?.workflowRun;
    return run?.event === "pull_request" && run.file?.path === workflow;
  }) ?? [];
  // Draft and Ready can both survive on the same commit. Never fall back to
  // the older green gate while the newer run is pending or has failed.
  const latest = Math.max(...checks.map((job) => job.checkSuite.workflowRun.runNumber));
  const gates = checks.filter((job) => job.name === "Desktop CI gate" &&
    job.checkSuite.workflowRun.runNumber === latest);
  const run = gates.length === 1 ? gates[0].checkSuite.workflowRun : null;
  return { pr, commit, rollup, checks, run };
}

function complete(connection) {
  return connection?.pageInfo?.hasNextPage === false && Array.isArray(connection.nodes);
}

// GitHub can expose the fork-point as baseRefOid. Compare the live target and both
// parents of the tested merge instead. Fork runs can also have empty pull_requests.
export function checkMerge(number, base, head, api = github, classify = detectChangeScopeInRepo) {
  if (!valid(number, base, head)) {
    throw new TypeError("Expected PR number and two full lowercase commit IDs");
  }
  const first = snapshot(api, number);
  const id = first.run?.databaseId;
  const evidence = Number.isSafeInteger(id) ? api("repos/" + repo + "/actions/runs/" + id) : null;
  // A workflowRun is shared by many CheckRuns. On a retry its attempt
  // number alone cannot identify which jobs were rerun (or retained).
  const attempt = evidence?.run_attempt;
  const retry = Number.isSafeInteger(attempt) && attempt > 1 && evidence.id === id
    ? api("repos/" + repo + "/actions/runs/" + id + "/attempts/" + attempt + "/jobs?per_page=100") : null;
  const { pr, commit, rollup, checks, run } = evidence ? snapshot(api, number) : first;
  const gaps = [];
  if (pr.state !== "OPEN" || pr.isDraft !== false) gaps.push("PR 未开放或仍为 Draft");
  if (pr.baseRefName !== "main" || pr.baseRef?.target?.oid !== base) gaps.push("目标不是已审的 main 提交");
  if (pr.headRefOid !== head || commit?.oid !== head) gaps.push("PR head 与已审提交不一致");
  if (pr.mergeable !== "MERGEABLE" || pr.mergeStateStatus !== "CLEAN") {
    gaps.push("GitHub 合并状态 " + pr.mergeable + " / " + pr.mergeStateStatus);
  }
  const merge = pr.potentialMergeCommit;
  const parents = merge?.parents?.nodes;
  if (!merge?.oid || parents?.length !== 2 || parents[0].oid !== base || parents[1].oid !== head) {
    gaps.push("无法证明试合并使用已审的目标和 head");
  }
  const reviews = pr.latestOpinionatedReviews;
  const review = reviews?.nodes?.find((r) => r.state === "APPROVED" && r.commit?.oid === head &&
    r.author?.__typename === "User" && r.author.login && r.author.login !== pr.author?.login);
  let approval;
  if (pr.reviewDecision !== "APPROVED" || !complete(reviews) || !pr.author?.login || !review ||
      reviews.nodes.some((r) => r.state === "CHANGES_REQUESTED")) {
    gaps.push("缺少当前 head 的有效独立批准，或评审记录不完整");
  } else {
    approval = { reviewer: review.author.login, url: review.url };
  }
  if (!complete(pr.reviewThreads) || pr.reviewThreads.nodes.some((t) => t.isResolved !== true)) {
    gaps.push("评审线程未全部解决或记录不完整");
  }
  if (rollup?.state !== "SUCCESS" || !complete(rollup.contexts)) gaps.push("检查汇总未通过或记录不完整");

  if (!evidence || !run || !Number.isSafeInteger(run.runAttempt) || run.runAttempt < 1 || id !== run.databaseId || evidence.id !== id ||
      evidence.run_number !== run.runNumber || evidence.run_attempt !== run.runAttempt || first.run.runAttempt !== run.runAttempt ||
      evidence.event !== "pull_request" || evidence.path !== workflow || evidence.head_sha !== head ||
      evidence.status !== "completed" || evidence.conclusion !== "success" ||
      !evidence.referenced_workflows?.some((ref) => ref.ref === "refs/pull/" + number + "/merge" &&
        ref.sha && ref.sha === merge?.oid && ref.path === reusable + ref.sha)) {
    gaps.push("缺少当前 PR 试合并对应的、已成功完成的 Desktop CI 运行");
    return { gaps, id };
  }

  const jobs = checks.filter((job) => job.checkSuite.workflowRun.databaseId === id);
  if (jobs.some((job) => job.checkSuite.workflowRun.runAttempt !== run.runAttempt)) {
    gaps.push("Desktop CI 任务来自不同重试轮次");
  }
  if (run.runAttempt > 1) {
    const matched = Array.isArray(retry?.jobs) && retry.total_count === retry.jobs.length &&
      jobs.every((check) => check.detailsUrl && retry.jobs.some((job) =>
        job.run_id === id && job.run_attempt === run.runAttempt && job.head_sha === head &&
        job.html_url === check.detailsUrl && job.name === check.name && job.status === "completed" &&
        job.conclusion === check.conclusion?.toLowerCase()));
    if (!matched) gaps.push("重试任务清单不完整或与汇总不一致，请核对各轮原始记录");
  }
  const result = (name) => {
    const matches = jobs.filter((job) => job.name === name);
    if (matches.length !== 1 || matches[0].status !== "COMPLETED") return "missing";
    return matches[0].conclusion?.toLowerCase();
  };
  if (result("Desktop CI gate") !== "success") gaps.push("Desktop CI gate 未通过");
  // A selected reusable workflow expands into several jobs. A skipped one
  // appears as a single “Remote server” check.
  const expanded = jobs.filter((job) => job.name.startsWith("Remote server / "));
  const remote = ["Build for linux amd64 and arm64", "Test on linux amd64", "Test on linux arm64"];
  const remotePassed = !jobs.some((job) => job.name === "Remote server") &&
    expanded.length === remote.length && remote.every((name) => result("Remote server / " + name) === "success");
  const remoteSkipped = expanded.length === 0 && result("Remote server") === "skipped";
  const lanes = {
    prepare: result("Classify change scope"), pins: result("Verify pins"),
    linux: result("Format and script tests"), "linux-test": result("Vet and test on Linux"),
    "linux-visual": result("Visual checks on Linux"),
    "dependency-perf": result("Compare dependency performance"),
    macos: result("Vet and test on macOS"), windows: result("Vet and test on Windows"),
    "remote-server": remotePassed ? "success" : remoteSkipped ? "skipped" : "failure",
  };
  const skipped = Object.values(lanes).includes("skipped");
  const change = skipped ? classify({ baseSha: base, headSha: head }) : null;
  const scope = change?.scope ?? "full";
  const needs = Object.fromEntries(Object.entries(lanes).map(([key, result]) => [key, { result }]));
  try {
    verifyCIGate(needs, false, scope);
  } catch (error) {
    gaps.push(error.message);
    if (change && scope === "full") gaps.push("未证明可以跳过桌面检查。请核对本地提交对象和差异。" + change.reason);
  }
  return { gaps, id, scope, approval, attempt: run.runAttempt };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [number, base, head] = process.argv.slice(2);
  if (process.argv.length !== 5 || !valid(number, base, head)) {
    console.error("用法 node check-merge.mjs <PR编号> <已审目标40位SHA> <已审head40位SHA>");
    process.exitCode = 2;
  } else {
    try {
      const { gaps, id, scope, approval, attempt } = checkMerge(number, base, head);
      console.log(repo + " #" + number, base, head);
      if (approval) console.log("当前 head 的批准记录", "@" + approval.reviewer, approval.url);
      if (id) console.log("https://github.com/" + repo + "/actions/runs/" + id + (attempt ? "/attempts/" + attempt : ""));
      if (scope && scope !== "full") console.log("已核对差异范围，允许对应任务跳过", scope);
      for (const gap of gaps) console.log("- " + gap);
      if (gaps.length) process.exitCode = 1;
      else console.log("自动核对项通过。仍须人工核对行为、讨论、分支规则和合入授权。");
    } catch {
      console.error("无法完整读取证据。检查 gh 登录、读取权限、网络和查询结果。");
      process.exitCode = 2;
    }
  }
}
