import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { checkMerge } from "./check-merge.mjs";
import { classifyChange } from "../../../../scripts/ci/desktop-ci/detect-release-only.mjs";

const base = "a".repeat(40);
const head = "b".repeat(40);
const merged = "c".repeat(40);
const path = ".github/workflows/desktop-ci.yml";
const page = (...nodes) => ({ pageInfo: { hasNextPage: false }, nodes });
const success = [
  "Classify change scope", "Verify pins", "Format and script tests", "Vet and test on Linux",
  "Remote server / Build for linux amd64 and arm64", "Remote server / Test on linux amd64",
  "Remote server / Test on linux arm64", "Compare dependency performance", "Vet and test on macOS", "Vet and test on Windows", "Visual checks on Linux", "Desktop CI gate",
];

function run(number, names = success) {
  const workflowRun = { databaseId: 100 + number, runNumber: number, runAttempt: 1, event: "pull_request", file: { path } };
  return names.map((name) => ({ name, status: "COMPLETED", conclusion: "SUCCESS", checkSuite: { workflowRun } }));
}

// A renamed job or a new remote architecture must change the evidence we look for.
test("the Ready fixture follows the checked-in Desktop CI jobs and reusable workflow", () => {
  const workflow = (file) => readFileSync(new URL("../../../../" + file, import.meta.url), "utf8").replaceAll("\r\n", "\n");
  const ci = workflow(path);
  const remote = workflow(".github/workflows/desktop-remote-server.yml");
  assert.match(ci, /uses: \.\/\.github\/workflows\/desktop-remote-server\.yml\b/);
  const dependencies = ci.match(/^  gate:\n    name: .+\n    needs: \[([^\]]+)\]/m)[1].split(/,\s*/);
  const names = new Map([...ci.matchAll(/^  ([\w-]+):\n    name: (.+)$/gm)].map(([, key, name]) => [key, name]));
  assert.equal(names.get("gate"), "${{ github.event_name == 'pull_request' && github.event.pull_request.draft == true && 'Desktop CI draft' || 'Desktop CI gate' }}");
  names.set("gate", "Desktop CI gate");
  const arches = [...remote.matchAll(/^\s*- arch: (\w+)$/gm)].map(([, arch]) => arch);
  const remoteJobs = [...remote.matchAll(/^    name: (.+)$/gm)].flatMap(([, name]) =>
    name.includes("matrix.arch") ? arches.map((arch) => name.replace("${{ matrix.arch }}", arch)) : [name]);
  const jobs = [...dependencies, "gate"].flatMap((key) =>
    key === "remote-server" ? remoteJobs.map((job) => names.get(key) + " / " + job) : [names.get(key)]);
  assert.deepEqual(jobs.sort(), [...success].sort());
});

// Every PR test uses the same read-only API boundary as the CLI, with no gh or network.
function fixture() {
  const jobs = run(2);
  const rollup = { state: "SUCCESS", contexts: page(...jobs) };
  const review = { state: "APPROVED", url: "https://github.com/1lck/Lithe-IDEA/pull/42#pullrequestreview-77", author: { __typename: "User", login: "reviewer" }, commit: { oid: head } };
  const pr = {
    state: "OPEN", isDraft: false, author: { login: "author" },
    baseRefName: "main", baseRef: { target: { oid: base } }, headRefOid: head,
    mergeable: "MERGEABLE", mergeStateStatus: "CLEAN", reviewDecision: "APPROVED",
    latestOpinionatedReviews: page(review), reviewThreads: page({ isResolved: true }),
    potentialMergeCommit: { oid: merged, parents: page({ oid: base }, { oid: head }) },
    commits: page({ commit: { oid: head, statusCheckRollup: rollup } }),
  };
  const evidence = {
    id: 102, event: "pull_request", path, head_sha: head, status: "completed", conclusion: "success",
    run_number: 2, run_attempt: 1, referenced_workflows: [{
      path: "1lck/Lithe-IDEA/.github/workflows/desktop-remote-server.yml@" + merged,
      ref: "refs/pull/42/merge", sha: merged,
    }],
  };
  let reads = 0;
  const api = (route) => {
    if (route === "graphql") {
      if (++reads === 2) state.onRecheck?.();
      return { data: { repository: { pullRequest: structuredClone(pr) } } };
    }
    if (route === "repos/1lck/Lithe-IDEA/actions/runs/102/attempts/2/jobs?per_page=100") return state.retry;
    assert.equal(route, "repos/1lck/Lithe-IDEA/actions/runs/102");
    return evidence;
  };
  const state = {
    pr, review, evidence, rollup, checks: rollup.contexts.nodes,
    check(files = ["desktop/main.go"], vivaTomlDiff = "") {
      return checkMerge("42", base, head, api, (commits) => {
        assert.deepEqual(commits, { baseSha: base, headSha: head });
        return classifyChange({ changedFiles: files, vivaTomlDiff });
      });
    },
  };
  return state;
}

test("an independent approval and one complete Ready run pass even with an old Draft on the same SHA", () => {
  const f = fixture();
  f.checks.push(...run(1).map((job) => ({ ...job, conclusion: "SKIPPED" })));
  const result = f.check();
  assert.deepEqual(result.gaps, []);
  assert.equal(result.id, 102);
  assert.equal(result.attempt, 1);
  assert.equal(result.scope, "full");
  assert.deepEqual(result.approval, { reviewer: "reviewer", url: f.review.url });
});

test("a retry must prove which jobs actually ran in that attempt", () => {
  const f = fixture();
  f.evidence.run_attempt = 2;
  // A check's workflowRun describes the run, not the individual job.
  const jobs = f.checks.map((check, i) => {
    check.checkSuite.workflowRun.runAttempt = 2;
    check.detailsUrl = "https://github.com/1lck/Lithe-IDEA/actions/runs/102/job/" + (200 + i);
    return { run_id: 102, run_attempt: 2, head_sha: head, html_url: check.detailsUrl,
      name: check.name, status: "completed", conclusion: "success" };
  });
  f.retry = { jobs, total_count: jobs.length };
  assert.deepEqual(f.check().gaps, []);
  for (const bad of [{ run_id: 101 }, { run_attempt: 1 }, { head_sha: base }, { html_url: "other" },
    { name: "other" }, { status: "in_progress" }, { conclusion: "failure" }]) {
    f.retry.jobs = [{ ...jobs[0], ...bad }, ...jobs.slice(1)];
    assert.match(f.check().gaps.join(), /重试/, JSON.stringify(bad));
  }
  f.retry.jobs = jobs.slice(1);
  assert.match(f.check().gaps.join(), /重试/);
  f.retry.total_count--;
  assert.match(f.check().gaps.join(), /重试/);
});

test("a successful Draft gate cannot supply the two native lanes for Ready (#3021)", () => {
  const f = fixture();
  for (const job of f.checks.filter((job) => /macOS|Windows/.test(job.name))) job.conclusion = "SKIPPED";
  f.checks.push(...run(1));
  assert.match(f.check().gaps.join(), /macos=skipped.*windows=skipped/);
});

test("even for release-only changes, a Draft summary cannot replace the Ready gate", () => {
  const f = fixture();
  f.checks.find((job) => job.name === "Desktop CI gate").name = "Desktop CI draft";
  f.checks.push(...run(1));
  assert.match(f.check(["docs/releases/v0.8.33.md"]).gaps.join(), /Desktop CI/);
});

test("only a verified lightweight diff admits the six skipped lanes", () => {
  const f = fixture();
  f.checks.splice(3, 8, ...run(2, ["Vet and test on Linux", "Visual checks on Linux", "Remote server", "Compare dependency performance", "Vet and test on macOS", "Vet and test on Windows"])
    .map((job) => ({ ...job, conclusion: "SKIPPED" })));
  const note = "docs/releases/v0.8.33.md";
  const versionDiff = '@@ -12 +12 @@\n-version = "0.8.32"\n+version = "0.8.33"\n';
  const release = f.check([note, "desktop/viva.toml"], versionDiff);
  assert.deepEqual(release.gaps, []);
  assert.equal(release.scope, "release_only");
  assert.ok(f.check([note, "desktop/viva.toml"], versionDiff.replace("0.8.33", "0.8.34")).gaps.length);
  assert.ok(f.check([note, "desktop/main.go"]).gaps.length);
  for (const file of ["docs/ci-builds.md", "module/github/frontend/panel.zig"]) {
    assert.deepEqual(f.check([file]).gaps, []);
    assert.ok(f.check([file, "desktop/main.go"]).gaps.length);
  }
  assert.ok(f.check(["module/agent-manager/main.go"]).gaps.length);
  f.checks[1].conclusion = "FAILURE";
  assert.match(f.check([note]).gaps.join(), /pins=failure/);
});

for (const [name, change] of Object.entries({
  "a closed PR": (f) => { f.pr.state = "MERGED"; },
  "a Draft PR": (f) => { f.pr.isDraft = true; },
  "another target": (f) => { f.pr.baseRefName = "release"; },
  "base advanced": (f) => { f.pr.baseRef.target.oid = head; },
  "a stale test merge": (f) => { f.pr.potentialMergeCommit.parents.nodes[0].oid = head; },
  "a conflicting PR": (f) => { f.pr.mergeable = "CONFLICTING"; },
  "branch rules not satisfied": (f) => { f.pr.mergeStateStatus = "BLOCKED"; },
  "unknown mergeability": (f) => { f.pr.mergeStateStatus = "UNKNOWN"; },
  "an approval before the last push": (f) => { f.review.commit.oid = base; },
  "author approval": (f) => { f.review.author.login = "author"; },
  "bot approval": (f) => { f.review.author.__typename = "Bot"; },
  "dismissed approval": (f) => { f.review.state = "DISMISSED"; },
  "an additional change request": (f) => { f.pr.latestOpinionatedReviews.nodes.push({ state: "CHANGES_REQUESTED" }); },
  "GitHub review still required": (f) => { f.pr.reviewDecision = "REVIEW_REQUIRED"; },
  "a truncated review list": (f) => { f.pr.latestOpinionatedReviews.pageInfo.hasNextPage = true; },
  "an unresolved thread": (f) => { f.pr.reviewThreads.nodes[0].isResolved = false; },
  "truncated discussions": (f) => { f.pr.reviewThreads.pageInfo.hasNextPage = true; },
  "truncated checks": (f) => { f.rollup.contexts.pageInfo.hasNextPage = true; },
  "a red independent check": (f) => { f.rollup.state = "FAILURE"; },
  "a red Linux lane (#3019)": (f) => { f.checks[3].conclusion = "FAILURE"; },
  "a missing visual check": (f) => { f.checks.splice(-2, 1); },
  "a missing remote test": (f) => { f.checks.splice(5, 1); },
  "a successful label without remote builds and tests": (f) => {
    f.checks.splice(4, 3, ...run(2, ["Remote server"]));
  },
  "both a skipped remote workflow and expanded jobs": (f) => {
    const [placeholder] = run(2, ["Remote server"]);
    f.checks.push({ ...placeholder, conclusion: "SKIPPED" });
  },
  "a duplicate remote job": (f) => { f.checks.push(f.checks[4]); },
  "a different attempt for one lane": (f) => {
    const [job] = run(2, ["Verify pins"]);
    job.checkSuite.workflowRun.runAttempt = 2;
    f.checks[1] = job;
  },
  "a duplicate gate": (f) => { f.checks.push(f.checks.at(-1)); },
  "a failed gate": (f) => { f.checks.at(-1).conclusion = "FAILURE"; },
  "a pending newer run": (f) => { f.checks.push(...run(3, ["Verify pins"])); },
  "another workflow with the same name": (f) => { f.checks[0].checkSuite.workflowRun.file.path = "other.yml"; },
  "a push run": (f) => { f.evidence.event = "push"; },
  "a cancelled run": (f) => { f.evidence.conclusion = "cancelled"; },
  "a different PR for the same head": (f) => { f.evidence.referenced_workflows[0].ref = "refs/pull/43/merge"; },
  "a different merge commit": (f) => { f.evidence.referenced_workflows[0].sha = head; },
  "an unrelated reusable workflow": (f) => { f.evidence.referenced_workflows[0].path = "other.yml@" + merged; },
  "an untraceable run": (f) => { f.evidence.referenced_workflows = []; },
  "a new head during collection": (f) => { f.onRecheck = () => { f.pr.headRefOid = base; }; },
  "a new attempt during collection": (f) => { f.onRecheck = () => { f.checks[0].checkSuite.workflowRun.runAttempt++; }; },
  "approval withdrawn during collection": (f) => { f.onRecheck = () => { f.review.state = "DISMISSED"; }; },
})) {
  test("stops for " + name, () => {
    const f = fixture();
    change(f);
    assert.ok(f.check().gaps.length > 0);
  });
}

test("invalid inputs, unavailable data and API errors never produce a positive result", () => {
  for (const args of [["-1", base, head], ["1", "main", head], ["1", base, "HEAD"]]) {
    assert.throws(() => checkMerge(...args, () => assert.fail("unexpected API call")), TypeError);
  }
  assert.throws(() => checkMerge("1", base, head, () => ({ errors: [{}] })), /Incomplete/);
  assert.throws(() => checkMerge("1", base, head, () => { throw new Error("offline"); }), /offline/);
});
