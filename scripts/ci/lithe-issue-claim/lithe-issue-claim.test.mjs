import assert from "node:assert/strict";
import { test } from "node:test";
import { handleClaimComment, isTrustedStateComment, sweepClaims } from "./index.mjs";
import {
  claimMarker,
  claimStatus,
  hasProgressSince,
  isActiveClaim,
  isMaintainer,
  isPullRequestIssue,
  latestProgressDate,
  needsReleaseRecovery,
  parseCommand,
  parseMarker,
  releaseMarker,
  releaseMatchesClaim,
  warningMarker,
} from "./logic.mjs";

const repo = "owner/project";
const silent = { warn() {} };
const bot = (login) => ({ login, type: "Bot" });
const user = (login) => ({ login, type: "User" });

function fakeGitHub(issues) {
  const writes = [];
  const issue = (number) => issues[number];
  const client = {
    async request(path, { method = "GET", body } = {}) {
      const match = path.match(/^\/repos\/owner\/project\/issues\/(\d+)(\/.*)?$/);
      assert.ok(match, `unexpected path ${path}`);
      const target = issue(Number(match[1]));
      const rest = match[2] ?? "";
      if (method !== "GET") writes.push(`${method} ${rest || "/"} ${JSON.stringify(body ?? null)}`);
      if (rest === "" && method === "GET") return structuredClone(target);
      if (rest === "/comments" && method === "POST") {
        target.comments.push({ user: bot("github-actions[bot]"), body: body.body, created_at: "2026-09-01T00:00:00.000Z" });
        return {};
      }
      if (rest === "/assignees" && method === "POST") {
        if (target.rejectAssignees) {
          const error = new Error("422 assignee rejected");
          error.status = 422;
          throw error;
        }
        target.assignees = body.assignees.map((login) => ({ login }));
        return {};
      }
      if (rest === "/assignees" && method === "DELETE") {
        target.assignees = target.assignees.filter((assignee) => !body.assignees.includes(assignee.login));
        return {};
      }
      if (rest === "/labels" && method === "POST") {
        target.labels = [...new Set([...target.labels, ...body.labels])];
        return {};
      }
      const label = rest.match(/^\/labels\/(.+)$/);
      if (label && method === "DELETE") {
        const name = decodeURIComponent(label[1]);
        if (!target.labels.includes(name)) {
          const error = new Error(`404 label ${name}`);
          error.status = 404;
          throw error;
        }
        target.labels = target.labels.filter((item) => item !== name);
        return null;
      }
      throw new Error(`unhandled ${method} ${path}`);
    },
    async paginate(path) {
      const comments = path.match(/issues\/(\d+)\/comments$/);
      if (comments) return structuredClone(issue(Number(comments[1])).comments);
      assert.match(path, /issues\?state=open&labels=claimed$/);
      return Object.entries(issues)
        .filter(([, item]) => item.labels.includes("claimed"))
        .map(([number, item]) => ({ number: Number(number), ...structuredClone(item) }));
    },
  };
  return { client, writes };
}

function newIssue(overrides = {}) {
  return { assignees: [], labels: [], comments: [], ...overrides };
}

function commentPayload(number, login, body, association = "CONTRIBUTOR") {
  return { issue: { number }, comment: { body, user: user(login), author_association: association } };
}

const run = (client, payload, now = () => new Date("2026-09-01T00:00:00Z")) =>
  handleClaimComment({ client, repo, payload, now, log: silent });

test("only exact claim commands are accepted", () => {
  assert.equal(parseCommand("/assign"), "/assign");
  assert.equal(parseCommand(" /unassign\n"), "/unassign");
  assert.equal(parseCommand("/assign please"), null);
  assert.equal(parseCommand("progress update"), null);
});

test("pull requests are excluded and maintainer associations are explicit", () => {
  assert.equal(isPullRequestIssue({ pull_request: { url: "x" } }), true);
  assert.equal(isPullRequestIssue({}), false);
  assert.equal(isMaintainer("OWNER"), true);
  assert.equal(isMaintainer("MEMBER"), true);
  assert.equal(isMaintainer("COLLABORATOR"), true);
  assert.equal(isMaintainer("CONTRIBUTOR"), false);
});

test("claim lifecycle rules handle warning, release, progress, and tombstones", () => {
  const now = new Date("2026-09-01T00:00:00Z");
  const claim = parseMarker(claimMarker("alice", "2026-08-01T00:00:00Z"), "<!-- lithe-claim:");
  assert.deepEqual(claim, { login: "alice", isoDate: "2026-08-01T00:00:00Z" });
  assert.equal(claimStatus(claim, null, now), "warn");
  const warning = { login: "alice", isoDate: "2026-08-25T00:00:00Z" };
  assert.equal(claimStatus(claim, warning, now), "release");

  assert.equal(hasProgressSince([
    { user: { login: "alice" }, created_at: "2026-08-20T00:00:00Z", body: "PR is in progress" },
  ], "alice", "2026-08-01T00:00:00Z"), true);
  assert.equal(hasProgressSince([
    { user: { login: "alice" }, created_at: "2026-08-20T00:00:00Z", body: "/assign" },
  ], "alice", "2026-08-01T00:00:00Z"), false);
  assert.equal(latestProgressDate([
    { user: { login: "alice" }, created_at: "2026-08-20T00:00:00Z", body: "first update" },
    { user: { login: "alice" }, created_at: "2026-08-25T00:00:00Z", body: "latest update" },
  ], "alice", "2026-08-01T00:00:00Z"), "2026-08-25T00:00:00Z");

  const release = parseMarker(releaseMarker("alice", "2026-08-10T00:00:00Z"), "<!-- lithe-claim-release:");
  assert.equal(isActiveClaim(claim, release), false);
  assert.equal(isActiveClaim(claim, { login: "bob", isoDate: "2026-08-10T00:00:00Z" }), true);
  assert.equal(isActiveClaim(claim, null), true);

  const bobClaim = parseMarker(claimMarker("bob", "2026-08-20T00:00:00Z"), "<!-- lithe-claim:");
  assert.equal(releaseMatchesClaim(release, bobClaim), false);
  assert.equal(isActiveClaim(bobClaim, release), true);
  const bobRelease = parseMarker(releaseMarker("bob", "2026-08-28T00:00:00Z"), "<!-- lithe-claim-release:");
  assert.equal(releaseMatchesClaim(bobRelease, bobClaim), true);
  assert.equal(isActiveClaim(bobClaim, bobRelease), false);
  assert.equal(needsReleaseRecovery(bobClaim, bobRelease, ["bob"]), true);
  assert.equal(needsReleaseRecovery(bobClaim, bobRelease, []), false);
});

test("/assign assigns the commenter, labels the issue and records a marker", async () => {
  const issues = { 1: newIssue() };
  const { client } = fakeGitHub(issues);
  assert.equal(await run(client, commentPayload(1, "alice", "/assign")), "claimed");
  assert.deepEqual(issues[1].assignees, [{ login: "alice" }]);
  assert.deepEqual(issues[1].labels, ["claimed"]);
  assert.equal(issues[1].comments.at(-1).body, "<!-- lithe-claim:alice:2026-09-01T00:00:00.000Z -->\n@alice 已认领这个 Issue。");
});

test("a rejected assignee falls back to a recorded claim", async () => {
  const issues = { 1: newIssue({ rejectAssignees: true }) };
  const { client } = fakeGitHub(issues);
  assert.equal(await run(client, commentPayload(1, "alice", "/assign")), "claim recorded");
  assert.deepEqual(issues[1].labels, ["claimed"]);
  assert.match(issues[1].comments.at(-1).body, /等待维护者确认/);
});

test("an existing owner or recorded claim cannot be displaced", async () => {
  const issues = {
    1: newIssue({ assignees: [{ login: "alice" }] }),
    2: newIssue({ labels: ["claimed"], comments: [
      { user: bot("github-actions[bot]"), body: `${claimMarker("alice", "2026-08-01T00:00:00Z")}\n@alice 已登记认领`, created_at: "2026-08-01T00:00:00Z" },
    ] }),
  };
  const { client } = fakeGitHub(issues);
  assert.equal(await run(client, commentPayload(1, "bob", "/assign")), "owned by assignee");
  assert.equal(await run(client, commentPayload(2, "bob", "/assign")), "owned by recorded claim");
});

test("maintainer backfill markers are trusted, while quoted replies and human forgeries are not", async () => {
  assert.equal(isTrustedStateComment({ user: bot("github-actions[bot]"), body: claimMarker("alice", "2026-10-01T00:00:00Z") }), true);
  assert.equal(isTrustedStateComment({ user: user("owner1"), author_association: "OWNER", body: `${claimMarker("Jellybiu", "2026-12-05T04:18:32Z")}\n@Jellybiu 已补登记` }), true);
  assert.equal(isTrustedStateComment({ user: user("owner1"), author_association: "OWNER", body: `> ${claimMarker("alice", "2026-10-01T00:00:00Z")}\nquoted` }), false);
  assert.equal(isTrustedStateComment({ user: user("mallory"), author_association: "CONTRIBUTOR", body: claimMarker("mallory", "2026-10-01T00:00:00Z") }), false);

  const issues = {
    1: newIssue({ comments: [
      { user: user("mallory"), author_association: "CONTRIBUTOR", body: claimMarker("mallory", "2026-10-01T00:00:00Z"), created_at: "2026-10-01T00:00:00Z" },
    ] }),
    2: newIssue({ labels: ["claimed"], comments: [
      { user: user("owner1"), author_association: "OWNER", body: `${claimMarker("Jellybiu", "2026-12-05T04:18:32Z")}\n@Jellybiu 已补登记`, created_at: "2026-12-06T00:00:00Z" },
    ] }),
  };
  const { client } = fakeGitHub(issues);
  assert.equal(await run(client, commentPayload(1, "bob", "/assign")), "claimed");
  assert.equal(await run(client, commentPayload(2, "bob", "/assign")), "owned by recorded claim");
  assert.equal(await run(client, commentPayload(2, "Jellybiu", "/unassign")), "released");
  assert.deepEqual(issues[2].labels, []);
});

test("/unassign is limited to the owner or a maintainer and allows subsequent reclaim", async () => {
  const issues = { 1: newIssue({ assignees: [{ login: "alice" }], labels: ["claimed"] }) };
  const { client } = fakeGitHub(issues);
  assert.equal(await run(client, commentPayload(1, "bob", "/unassign")), "release refused");
  assert.equal(await run(client, commentPayload(1, "carol", "/unassign", "MEMBER")), "released");
  assert.deepEqual(issues[1].assignees, []);
  assert.deepEqual(issues[1].labels, []);
  assert.match(issues[1].comments.at(-1).body, /^<!-- lithe-claim-release:alice:/);

  assert.equal(await run(client, commentPayload(1, "bob", "/assign"), () => new Date("2026-09-02T00:00:00Z")), "claimed");
  assert.deepEqual(issues[1].assignees, [{ login: "bob" }]);
});

test("pull request comments, bot comments and other text are ignored without writes", async () => {
  const issues = { 1: newIssue() };
  const { client, writes } = fakeGitHub(issues);
  assert.equal(await run(client, { ...commentPayload(1, "alice", "/assign"), issue: { number: 1, pull_request: {} } }), "ignored pull request comment");
  assert.equal(await run(client, { issue: { number: 1 }, comment: { body: "/assign", user: bot("other[bot]") } }), "ignored bot comment");
  assert.equal(await run(client, commentPayload(1, "alice", "/assign please")), "ignored comment");
  assert.deepEqual(writes, []);
});

test("the sweep warns after 30 idle days and releases 7 days after the warning", async () => {
  const issues = { 1: newIssue({ assignees: [{ login: "alice" }], labels: ["claimed"], comments: [
    { user: bot("github-actions[bot]"), body: claimMarker("alice", "2026-08-01T00:00:00Z"), created_at: "2026-08-01T00:00:00Z" },
  ] }) };
  const { client } = fakeGitHub(issues);
  const warnAt = new Date("2026-09-02T00:00:00Z");
  assert.deepEqual(await sweepClaims({ client, repo, now: () => warnAt, log: silent }), { checked: 1, warned: 1, released: 0, cleared: 0 });
  assert.ok(issues[1].labels.includes("stale-claim"));
  assert.match(issues[1].comments.at(-1).body, /^<!-- lithe-claim-warning:alice:2026-09-02T00:00:00.000Z -->/);

  const releaseAt = new Date("2026-09-10T00:00:00Z");
  assert.deepEqual(await sweepClaims({ client, repo, now: () => releaseAt, log: silent }), { checked: 1, warned: 0, released: 1, cleared: 0 });
  assert.deepEqual(issues[1].assignees, []);
  assert.deepEqual(issues[1].labels, []);
});

test("progress from the claimant keeps the claim active", async () => {
  const issues = { 1: newIssue({ assignees: [{ login: "alice" }], labels: ["claimed", "stale-claim"], comments: [
    { user: bot("github-actions[bot]"), body: claimMarker("alice", "2026-08-01T00:00:00Z"), created_at: "2026-08-01T00:00:00Z" },
    { user: bot("github-actions[bot]"), body: warningMarker("alice", "2026-08-31T00:00:00Z"), created_at: "2026-08-31T00:00:00Z" },
    { user: user("alice"), body: "PR is in review", created_at: "2026-09-05T00:00:00Z" },
  ] }) };
  const { client } = fakeGitHub(issues);
  const result = await sweepClaims({ client, repo, now: () => new Date("2026-09-10T00:00:00Z"), log: silent });
  assert.deepEqual(result, { checked: 1, warned: 0, released: 0, cleared: 0 });
  assert.deepEqual(issues[1].assignees, [{ login: "alice" }]);
  assert.deepEqual(issues[1].labels, ["claimed"]);
});

test("sweep preserves claimed label when an official assignee exists without a marker and clears orphaned labels", async () => {
  const issues = {
    1530: newIssue({ assignees: [{ login: "puppyben1" }], labels: ["claimed"], comments: [
      { user: user("ghost"), body: `${claimMarker("puppyben1", "2026-10-28T06:25:26.570Z")}\n@puppyben1 已认领`, created_at: "2026-10-28T06:25:26.570Z" },
    ] }),
    2: newIssue({ labels: ["claimed", "stale-claim"] }),
    3: newIssue({ assignees: [{ login: "alice" }], labels: ["claimed"], comments: [
      { user: bot("github-actions[bot]"), body: claimMarker("alice", "2026-08-01T00:00:00Z"), created_at: "2026-08-01T00:00:00Z" },
      { user: bot("github-actions[bot]"), body: releaseMarker("alice", "2026-08-10T00:00:00Z"), created_at: "2026-08-10T00:00:00Z" },
    ] }),
  };
  const { client } = fakeGitHub(issues);
  assert.deepEqual(await sweepClaims({ client, repo, log: silent }), { checked: 3, warned: 0, released: 0, cleared: 2 });
  assert.deepEqual(issues[1530].labels, ["claimed"]);
  assert.deepEqual(issues[2].labels, []);
  assert.deepEqual(issues[3].assignees, []);
  assert.deepEqual(issues[3].labels, []);
});
