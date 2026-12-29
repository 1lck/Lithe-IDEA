#!/usr/bin/env node

import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { classifySource, parseDiff, reconcile, run, runWithCoverage, scanFile } from "./verify-test-stability.mjs";

const scannerSource = readFileSync(new URL("./verify-test-stability.mjs", import.meta.url), "utf8");
const goSleepSource = "package sample\nfunc TestWait(t *testing.T) { time.Sleep(time.Second) }\n";
const goCleanSource = [
  "package sample",
  "func TestClean(t *testing.T) {",
  '  _ = "time.Sleep(time.Second)"',
  "  _ = `",
  "    time.Sleep(time.Second)",
  "    go func() { t.Fatalf(\"inside raw string\") }()",
  "  `",
  "  /* time.Sleep(time.Second) */",
  "  // go func() { t.Fatalf(\"comment\") }()",
  "  // Word boundary: `argo func` must not start a goroutine region.",
  "  _ = argo(func() { t.Fatalf(\"synchronous callback is allowed\") })",
  "  t.Fatalf(\"main goroutine fatal is allowed\")",
  "}",
  "",
].join("\n");
const goGoroutineFatalSource = [
  "package sample",
  "func TestBadGoroutine(t *testing.T) {",
  "  go func(done chan struct{}) {",
  "    t.Fatalf(\"must not fatal in goroutine\")",
  "  }(nil)",
  "  go func() { t.FailNow() }()",
  "}",
  "",
].join("\n");
const goAllowedSleepSource = [
  "package sample",
  "func TestAllowed(t *testing.T) {",
  "  // test-stability: allow(go-real-sleep) reason: OS filesystem mtime granularity requires a real clock tick",
  "  time.Sleep(10 * time.Millisecond)",
  "}",
  "",
].join("\n");
const rustSource = "#[test]\nfn waits() { thread::sleep(Duration::from_secs(1)); }\n";

function fixture(t) {
  const root = mkdtempSync(path.join(os.tmpdir(), "lithe-stability-coverage-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const put = (relative, content) => {
    const target = path.join(root, relative);
    mkdirSync(path.dirname(target), { recursive: true });
    writeFileSync(target, content);
    return target;
  };
  const script = put(".agents/skills/write-stable-tests/scripts/verify-test-stability.mjs", scannerSource);
  const git = (...args) => {
    const result = spawnSync("git", args, { cwd: root, encoding: "utf8", timeout: 5_000 });
    assert.equal(result.error, undefined, String(result.error));
    assert.equal(result.status, 0, result.stderr);
    return result.stdout.trim();
  };
  const cli = (...args) => {
    const result = spawnSync(process.execPath, [script, ...args], {
      cwd: root, encoding: "utf8", timeout: 5_000,
    });
    assert.equal(result.error, undefined, String(result.error));
    assert.equal(result.signal, null, result.stderr);
    return result;
  };
  return { root, put, git, cli };
}

await test("source classification covers Rust and desktop Go tests while ignoring retired paths", { timeout: 5_000 }, () => {
  assert.equal(classifySource("rust/crates/core/src/lib.rs"), "rust");
  for (const source of ["desktop/search_test.go", "desktop/internal/run/run_windows_test.go", "desktop/internal/run/run_darwin_test.go", "module/sample/internal/view/view_test.go"]) {
    assert.equal(classifySource(source), "go");
  }
  for (const source of ["desktop/search.go", "other/sample_test.go", "macos/Tests/Old.swift", "Plugins/mac/Tests/Old.swift", "windows/tauri/src/example.test.ts"]) {
    assert.equal(classifySource(source), null);
    assert.deepEqual(scanFile(source, "gate.wait(); setTimeout(work, 1); time.Sleep(1);"), []);
  }
  assert.deepEqual(scanFile("rust/crates/core/src/lib.rs", rustSource).map(({ rule }) => rule), ["rust-real-sleep"]);
  assert.deepEqual(scanFile("desktop/sample_test.go", goSleepSource).map(({ rule }) => rule), ["go-real-sleep"]);
  assert.deepEqual(scanFile("desktop/sample_test.go", goCleanSource), []);
  assert.deepEqual(scanFile("desktop/sample_test.go", goAllowedSleepSource), []);
  assert.deepEqual(
    scanFile("desktop/sample_test.go", goGoroutineFatalSource).map(({ rule }) => rule),
    ["go-fatal-in-goroutine", "go-fatal-in-goroutine"],
  );
});

await test("Go static ratchet ignores moved sleeps and flags newly added or duplicated ones", { timeout: 5_000 }, () => {
  const moved = reconcile({
    headFiles: new Map([["desktop/new_test.go", { content: goSleepSource, addedLines: null }]]),
    baseFiles: new Map([["desktop/old_test.go", goSleepSource]]),
  });
  assert.deepEqual(moved, { violations: [], moved: 1 });

  const duplicated = "package sample\nfunc TestWait(t *testing.T) {\n  time.Sleep(time.Second)\n  time.Sleep(time.Second)\n}\n";
  const dupResult = reconcile({
    headFiles: new Map([["desktop/old_test.go", { content: duplicated, addedLines: new Set([4]) }]]),
    baseFiles: new Map([["desktop/old_test.go", "package sample\nfunc TestWait(t *testing.T) {\n  time.Sleep(time.Second)\n}\n"]]),
  });
  assert.equal(dupResult.violations.length, 1);
  assert.equal(dupResult.violations[0].rule, "go-real-sleep");
});

await test("all platform invocations scan desktop Go test files consistently", { timeout: 5_000 }, (t) => {
  const f = fixture(t);
  f.put("desktop/internal/example_test.go", goCleanSource);
  f.put("desktop/internal/editor/textmate/testdata/sample.rs", "#[test]\nfn sample() { assert_eq!(1, 1); }\n");
  f.put("rust/crates/core/src/main.rs", "fn main() {}\n");
  for (const platform of ["all", "macos", "windows"]) {
    const options = { root: f.root, all: true, platform };
    assert.deepEqual(run(options), { violations: [], moved: 0 });
    assert.deepEqual(runWithCoverage(options), {
      violations: [], moved: 0,
      coverage: { rustFiles: [], goFiles: ["desktop/internal/example_test.go"] },
    });
    const result = f.cli("--all", "--platform", platform);
    assert.equal(result.status, 0, result.stderr);
    assert.match(result.stdout, /passed for 1 Go test file/);
  }
});

await test("quoted patch paths are decoded only in file headers", { timeout: 5_000 }, () => {
  const file = "desktop/path with\ttab/sample_test.go";
  const { added, basePaths } = parseDiff([
    "diff --git " + JSON.stringify("a/" + file) + " " + JSON.stringify("b/" + file),
    "--- " + JSON.stringify("a/" + file),
    "+++ " + JSON.stringify("b/" + file),
    "@@ -1 +1,2 @@",
    "--- a/inside-a-raw-string",
    "+++ b/also-in-a-raw-string",
    "+time.Sleep(time.Second)",
  ].join("\n"));
  assert.deepEqual([...basePaths], [file]);
  assert.deepEqual([...added.keys()], [file]);
  assert.deepEqual([...added.get(file)], [1, 2]);
});

await test("revision and working-tree scans catch tracked and untracked Go regressions", { timeout: 10_000 }, (t) => {
  const f = fixture(t);
  f.git("init", "-q");
  f.git("config", "user.name", "Stability Test");
  f.git("config", "user.email", "test@example.invalid");
  f.git("config", "commit.gpgSign", "false");
  f.git("add", ".");
  f.git("commit", "-qm", "baseline");
  const base = f.git("rev-parse", "HEAD");
  // Git terminates unquoted patch headers with a tab when the path has a
  // space. Its regular ls-files output can also quote non-ASCII paths.
  const tracked = "desktop/测试 project/example_test.go";
  const untracked = "desktop/internal/新增_test.go";
  f.put(tracked, goSleepSource);
  f.git("add", ".");
  f.git("commit", "-qm", "tracked Go regression");
  const head = f.git("rev-parse", "HEAD");
  f.put(untracked, goGoroutineFatalSource);

  const revision = runWithCoverage({ root: f.root, base, head, platform: "windows" });
  assert.deepEqual(revision.coverage, { rustFiles: [], goFiles: [tracked] });
  assert.deepEqual(revision.violations.map(({ rule }) => rule), ["go-real-sleep"]);

  const working = runWithCoverage({ root: f.root, platform: "macos" });
  assert.deepEqual(working.coverage, { rustFiles: [], goFiles: [untracked] });
  assert.deepEqual(working.violations.map(({ rule }) => rule), ["go-fatal-in-goroutine", "go-fatal-in-goroutine"]);
});

await test("zero applicable sources are N/A and real Rust/Go violations fail the CLI", { timeout: 5_000 }, (t) => {
  const f = fixture(t);
  f.put("README.md", "No applicable source files.\n");
  f.put("desktop/internal/editor/textmate/testdata/sample.rs", "#[test]\nfn sample() { assert_eq!(1, 1); }\n");
  const empty = f.cli("--all");
  assert.equal(empty.status, 0, empty.stderr);
  assert.match(empty.stdout, /static scan N\/A/);
  assert.doesNotMatch(empty.stdout, /check passed/);

  // Excluding a data-only sample from coverage must not exempt its patterns.
  f.put("desktop/internal/editor/textmate/testdata/sample.rs", rustSource);
  const sampleFailure = f.cli("--all");
  assert.equal(sampleFailure.status, 1);
  assert.match(sampleFailure.stderr, /\[rust-real-sleep\]/);
  f.put("desktop/internal/editor/textmate/testdata/sample.rs", "fn main() {}\n");

  f.put("desktop/example_test.go", goSleepSource);
  f.put("rust/crates/core/src/lib.rs", rustSource);
  const failed = f.cli("--all");
  assert.equal(failed.status, 1);
  assert.match(failed.stderr, /\[go-real-sleep\]/);
  assert.match(failed.stderr, /\[rust-real-sleep\]/);
  assert.doesNotMatch(failed.stdout, /check passed/);
});

await test("symlinked CLI invocation executes the scanner instead of exiting 0", { timeout: 5_000 }, (t) => {
  const f = fixture(t);
  f.put("desktop/example_test.go", goSleepSource);
  f.put("rust/crates/core/src/lib.rs", rustSource);
  const link = path.join(f.root, "verify-link.mjs");
  try {
    symlinkSync(path.join(f.root, ".agents/skills/write-stable-tests/scripts/verify-test-stability.mjs"), link);
  } catch (error) {
    if (process.platform === "win32" && ["EPERM", "ENOTSUP"].includes(error.code)) {
      t.skip(`symlinks unavailable on this host (${error.code})`);
      return;
    }
    throw error;
  }
  const result = spawnSync(process.execPath, [link, "--all"], { cwd: f.root, encoding: "utf8", timeout: 5_000 });
  assert.equal(result.error, undefined, String(result.error));
  assert.equal(result.status, 1, result.stdout + result.stderr);
  assert.match(result.stderr, /\[go-real-sleep\]/);
  assert.match(result.stderr, /\[rust-real-sleep\]/);
});
