import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";
import { verifyCIGate } from "./verify-ci-gate.mjs";

const lanes = ["prepare", "pins", "linux", "linux-test", "linux-visual", "remote-server", "dependency-perf", "macos", "windows"];
const passed = () => Object.fromEntries(lanes.map((lane) => [lane, { result: "success" }]));

test("ready PRs and main pushes require every lane to pass", { timeout: 1000 }, () => {
  assert.doesNotThrow(() => verifyCIGate(passed(), false, "full"));
  for (const lane of lanes) {
    for (const result of ["failure", "cancelled", "skipped", undefined]) {
      const needs = passed();
      needs[lane].result = result;
      assert.throws(() => verifyCIGate(needs, false, "full"), new RegExp(lane));
    }
  }
});

// Ready supersedes the Draft run on the same head. A cancelled Draft
// must not publish a separate red summary after the Ready run has begun.
test("only a cancelled Draft may omit the aggregate job", { timeout: 1000 }, () => {
  const workflow = readFileSync(new URL("../../../.github/workflows/desktop-ci.yml", import.meta.url), "utf8")
    .replaceAll("\r\n", "\n");
  const gate = workflow.split("\n  gate:\n")[1]?.split(/\n  [\w-]+:\n/)[0];
  assert.equal(gate?.match(/^    if: (.+)$/m)?.[1],
    "always() && (github.event_name != 'pull_request' || github.event.pull_request.draft != true || !cancelled())");
});

test("drafts defer only native lanes and still require all Linux lanes", { timeout: 1000 }, () => {
  const needs = passed();
  needs.macos.result = "skipped";
  needs.windows.result = "skipped";
  assert.doesNotThrow(() => verifyCIGate(needs, true, "full"));
  for (const lane of lanes) {
    const broken = structuredClone(needs);
    broken[lane].result = "failure";
    assert.throws(() => verifyCIGate(broken, true, "full"), new RegExp(lane));
    delete broken[lane];
    assert.throws(() => verifyCIGate(broken, true, "full"), /missing/);
  }
  for (const lane of ["prepare", "pins", "linux", "linux-test", "linux-visual", "remote-server", "dependency-perf"]) {
    const broken = structuredClone(needs);
    broken[lane].result = "skipped";
    assert.throws(() => verifyCIGate(broken, true, "full"), new RegExp(lane));
  }
});

for (const scope of ["release_only", "docs_only", "module_only"]) {
  test(scope + " skips heavy lanes but still requires prepare, pins and linux", { timeout: 1000 }, () => {
    const needs = passed();
    for (const lane of ["linux-test", "linux-visual", "remote-server", "dependency-perf", "macos", "windows"]) {
      needs[lane].result = "skipped";
    }
    for (const draft of [false, true]) assert.doesNotThrow(() => verifyCIGate(needs, draft, scope));
    for (const lane of ["prepare", "pins", "linux"]) {
      const broken = structuredClone(needs);
      broken[lane].result = "skipped";
      assert.throws(() => verifyCIGate(broken, false, scope), new RegExp(lane));
    }
    for (const lane of lanes) {
      for (const result of ["failure", "cancelled", undefined]) {
        const broken = structuredClone(needs);
        broken[lane].result = result;
        assert.throws(() => verifyCIGate(broken, false, scope), new RegExp(lane));
      }
    }
  });
}

test("an unknown scope cannot excuse a skipped job", { timeout: 1000 }, () => {
  const needs = passed();
  needs["linux-test"].result = "skipped";
  assert.throws(() => verifyCIGate(needs, false, "other"));
});

test("the gate job depends on exactly the lanes it requires", { timeout: 1000 }, () => {
  const workflow = readFileSync(new URL("../../../.github/workflows/desktop-ci.yml", import.meta.url), "utf8").replaceAll("\r\n", "\n");
  const gate = workflow.slice(workflow.indexOf("\n  gate:\n"));
  const needs = /\n    needs: \[([^\]]*)\]\n/.exec(gate);
  assert.ok(needs, "the gate job lists its dependencies on one line");
  assert.deepEqual(needs[1].split(",").map((lane) => lane.trim()), lanes);
});

test("heavy lanes fail fast on cheap checks and macOS/Windows avoid a second workbench vivahead build", { timeout: 1000 }, () => {
  const workflow = readFileSync(new URL("../../../.github/workflows/desktop-ci.yml", import.meta.url), "utf8").replaceAll("\r\n", "\n");
  const jobBlock = (name) => workflow.split(`\n  ${name}:\n`)[1]?.split(/\n  [\w-]+:\n/)[0] ?? "";
  const jobNeeds = (name) => {
    const match = /^    needs: \[([^\]]+)\]/m.exec(jobBlock(name));
    return match ? match[1].split(",").map((item) => item.trim()) : [];
  };

  assert.deepEqual(jobNeeds("linux-test"), ["prepare", "pins", "linux"]);
  assert.deepEqual(jobNeeds("remote-server"), ["prepare", "pins", "linux"]);
  assert.deepEqual(jobNeeds("dependency-perf"), ["prepare", "linux-test"]);
  assert.deepEqual(jobNeeds("wait-for-release"), ["prepare", "linux-test"]);
  assert.deepEqual(jobNeeds("macos"), ["prepare", "linux-test", "wait-for-release"]);
  assert.deepEqual(jobNeeds("windows"), ["prepare", "linux-test", "wait-for-release"]);
  assert.ok(jobBlock("prepare").includes("scope: ${{ steps.scope.outputs.scope || 'full' }}"));
  assert.ok(jobBlock("gate").includes("CI_SCOPE: ${{ needs.prepare.outputs.scope }}"));
  for (const lane of ["linux-test", "remote-server", "dependency-perf", "wait-for-release", "macos", "windows"]) {
    assert.match(jobBlock(lane), /^    if: .*needs\.prepare\.outputs\.scope == 'full'$/m, lane);
  }

  // Local checks are targeted. A platform job with only wrapper tests or screenshots
  // must not count as full desktop coverage.
  for (const lane of ["linux-test", "macos", "windows"]) {
    const minutes = jobBlock(lane).match(/^    timeout-minutes: (\d+)$/m)?.[1];
    assert.ok(minutes && jobBlock(lane).includes('LITHE_WORKBENCH_DEADLINE=$(( $(date +%s) + (' + minutes + ' - 3) * 60 ))'),
      lane + " must budget failure collection against its job timeout");
    const steps = jobBlock(lane).split(/^      - /m).slice(1);
    const check = steps.find((step) => /^ +(?:run: )?(?:\/usr\/bin\/time -l )?\.\/scripts\/desktop\/check\.sh *$/m.test(step));
    assert.ok(check, `${lane} must run the shared desktop check`);
    assert.doesNotMatch(check, /^(?: {8})?(?:if|continue-on-error):/m, `${lane} must require the full check`);
  }

  // Pure software-rendered workbench visual captures run once on Linux's pre-compiled visual binary
  // so macOS and Windows never pay for a second workbench compilation under vivahead.
  const linuxTest = jobBlock("linux-test");
  assert.match(linuxTest, /id: check/);
  assert.doesNotMatch(linuxTest, /fonts-noto-cjk|lithevisual/);
  assert.deepEqual(jobNeeds("linux-visual"), ["linux-test"]);
  const visual = jobBlock("linux-visual");
  assert.match(visual, /!cancelled\(\) && needs\.linux-test\.outputs\.core_cache == 'success'/);
  assert.match(visual, /needs\.linux-test\.outputs\.check == 'success' \|\|/);
  assert.match(visual, /github\.event_name == 'pull_request' && needs\.linux-test\.outputs\.check == 'failure'/);
  assert.match(visual, /LITHE_CORE_REVISION: .*needs\.linux-test\.outputs\.core_revision/);
  assert.match(visual, /key: .*needs\.linux-test\.outputs\.core_key/);
  assert.match(visual, /name: visual-timing-[\s\S]*path: \.artifacts\/test-stability\//);
  assert.match(visual, /id: font-cache[\s\S]+actions\/cache\/restore@v6[\s\S]+id: cjk-fonts[\s\S]+actions\/cache\/save@v6[\s\S]+id: visual-bins/);
  assert.match(visual, /id: core-stage[\s\S]+Set up Rust[\s\S]+if: steps\.core-stage\.outputs\.cache-hit != 'true'/);
  assert.equal(visual.match(/steps\.visual-bins\.outcome == 'success'/g)?.length, 10);
  assert.match(visual, /test -c -tags 'vivahead lithevisual'/);
  assert.match(visual, /TestVisualDiagnosticUnderline\|TestVisualUpdateDialog/);
  assert.match(visual, /go tool test2json -t -p github\.com\/1lck\/Lithe-IDEA\/desktop\/internal\/workbench[\s\S]*-test\.paniconexit0 -test\.v=test2json/);
  // Every direct invocation of a pre-compiled visual test binary must keep -test.paniconexit0.
  const visualBinaryCalls = visual.match(/(?<!-o )"\$RUNNER_TEMP\/lithe-visual-tests\/(?:workbench|settingswindow)\.test"[^\n]*/g) ?? [];
  assert.equal(visualBinaryCalls.length, 12, `expected 12 direct visual binary calls, got ${visualBinaryCalls.length}`);
  for (const call of visualBinaryCalls) {
    assert.match(call, /-test\.paniconexit0/, `missing -test.paniconexit0 in ${call}`);
  }
  const macosJob = jobBlock("macos");
  const macosMinutes = Number(macosJob.match(/^    timeout-minutes: (\d+)$/m)?.[1]);
  assert.equal(macosMinutes, 160, "allow for the workbench compile and all test groups");
  assert.ok(macosJob.includes(`top -l ${macosMinutes} -s 60 `), "sample memory through the macOS job deadline");
  assert.match(macosJob, /GOMEMLIMIT: 3600MiB/);
  assert.match(macosJob, /internal\/workbench=-dwarf=false -N -l -c=1/);
  for (const nativeJob of ["macos", "windows"]) {
    const block = jobBlock(nativeJob);
    assert.doesNotMatch(block, /vivahead lithevisual.*internal\/workbench/, `${nativeJob} must not recompile internal/workbench under vivahead`);
    assert.match(block, /TestVisualNativeSettingsForm\|TestVisualUpdatesPage/);
  }
});

const script = fileURLToPath(new URL("./verify-ci-gate.mjs", import.meta.url));

test("the summary shows the tested commits and failed lanes without exposing job outputs", { timeout: 10000 }, (t) => {
  const dir = mkdtempSync(join(tmpdir(), "desktop-ci-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const summary = join(dir, "summary.md");
  const needs = passed();
  needs.prepare.outputs = { diagnostic: "private" };
  needs.linux.result = "failure";
  needs.macos.result = needs.windows.result = "skipped";
  needs.pins.result = "private";
  const result = spawnSync(process.execPath, [script], {
    env: {
      ...process.env, CI_NEEDS: JSON.stringify(needs), CI_DRAFT: "true", CI_SCOPE: "full",
      CI_BASE_SHA: "a".repeat(40), CI_HEAD_SHA: "b".repeat(40), GITHUB_SHA: "c".repeat(40),
      GITHUB_STEP_SUMMARY: summary,
    },
    encoding: "utf8", timeout: 5000,
  });
  assert.ifError(result.error);
  assert.equal(result.status, 1);
  assert.match(result.stderr, /linux=failure/);
  const report = readFileSync(summary, "utf8");
  assert.match(report, /Draft · Linux/);
  assert.match(report, /Base `a{40}`/);
  assert.match(report, /Head `b{40}`/);
  assert.match(report, /Tested `c{40}`/);
  assert.ok(report.includes("| linux | failure |") && report.includes("| windows | skipped |"));
  assert.ok(report.includes("| pins | missing |"));
  assert.doesNotMatch(report, /private/);
});

test("workflow entry point fails closed for missing or malformed inputs", { timeout: 15000 }, () => {
  for (const [draft, scope, needs, success] of [
    ["false", "full", JSON.stringify(passed()), true],
    ["false", "release_only", JSON.stringify({ ...passed(), "linux-test": { result: "skipped" }, "linux-visual": { result: "skipped" }, "remote-server": { result: "skipped" }, macos: { result: "skipped" }, windows: { result: "skipped" } }), true],
    ["false", "docs_only", JSON.stringify(passed()), true],
    ["false", "module_only", JSON.stringify(passed()), true],
    ["false", "other", JSON.stringify(passed()), false],
    ["false", "", JSON.stringify(passed()), false],
    ["false", "full", "{}", false],
    ["true", "full", "null", false],
    ["false", "full", "invalid json", false],
    ["", "full", JSON.stringify(passed()), false],
  ]) {
    const result = spawnSync(process.execPath, [script], {
      env: { ...process.env, GITHUB_STEP_SUMMARY: "", CI_DRAFT: draft, CI_SCOPE: scope, CI_NEEDS: needs },
      encoding: "utf8", timeout: 2000,
    });
    assert.ifError(result.error);
    assert.equal(result.status === 0, success, result.stderr);
  }
});
