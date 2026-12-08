import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import {
  detectReleaseOnlyInRepo,
  isReleaseOnlyChange,
  isVivaTomlVersionOnlyDiff,
} from "./detect-release-only.mjs";

const options = { timeout: 10_000 };

const validVersionDiff = [
  "diff --git a/desktop/viva.toml b/desktop/viva.toml",
  "index 1111111..2222222 100644",
  "--- a/desktop/viva.toml",
  "+++ b/desktop/viva.toml",
  "@@ -12 +12 @@",
  '-version = "0.8.29"',
  '+version = "0.8.30"',
  "",
].join("\n");

test("accepts release notes plus matching single-line desktop/viva.toml version bump", options, () => {
  assert.equal(isVivaTomlVersionOnlyDiff(validVersionDiff, "0.8.30"), true);
  const result = isReleaseOnlyChange({
    changedFiles: ["desktop/viva.toml", "docs/releases/v0.8.30.md"],
    vivaTomlDiff: validVersionDiff,
  });
  assert.equal(result.releaseOnly, true);
  assert.equal(result.version, "0.8.30");
});

test("accepts release-notes-only edits", options, () => {
  const result = isReleaseOnlyChange({
    changedFiles: ["docs/releases/v0.8.30.md"],
  });
  assert.equal(result.releaseOnly, true);
});

test("rejects extra files, version mismatches, bare viva.toml edits, or extra viva.toml hunks", options, () => {
  assert.equal(
    isReleaseOnlyChange({
      changedFiles: ["desktop/viva.toml", "docs/releases/v0.8.30.md", "desktop/version.go"],
      vivaTomlDiff: validVersionDiff,
    }).releaseOnly,
    false,
  );
  assert.equal(
    isReleaseOnlyChange({
      changedFiles: ["desktop/viva.toml"],
      vivaTomlDiff: validVersionDiff,
    }).releaseOnly,
    false,
  );
  assert.equal(
    isReleaseOnlyChange({
      changedFiles: ["desktop/viva.toml", "docs/releases/v0.8.31.md"],
      vivaTomlDiff: validVersionDiff,
    }).releaseOnly,
    false,
  );
  const extraHunkDiff = `${validVersionDiff}@@ -508 +508 @@\n-min_system = "13.0"\n+min_system = "14.0"\n`;
  assert.equal(isVivaTomlVersionOnlyDiff(extraHunkDiff, "0.8.30"), false);
  assert.equal(
    isReleaseOnlyChange({
      changedFiles: ["desktop/viva.toml", "docs/releases/v0.8.30.md"],
      vivaTomlDiff: extraHunkDiff,
    }).releaseOnly,
    false,
  );
});

test("detectReleaseOnlyInRepo verifies real git commits and fails closed on zero SHA", options, (t) => {
  const dir = mkdtempSync(join(tmpdir(), "lithe-release-only-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const git = (...args) =>
    execFileSync("git", args, {
      cwd: dir,
      encoding: "utf8",
      env: {
        ...process.env,
        GIT_AUTHOR_NAME: "Test",
        GIT_AUTHOR_EMAIL: "test@example.com",
        GIT_COMMITTER_NAME: "Test",
        GIT_COMMITTER_EMAIL: "test@example.com",
      },
    }).trim();

  git("init", "-b", "main");
  mkdirSync(join(dir, "desktop"), { recursive: true });
  mkdirSync(join(dir, "docs/releases"), { recursive: true });
  writeFileSync(join(dir, "desktop/viva.toml"), '[app]\nversion = "0.8.29"\n');
  git("add", ".");
  git("commit", "-m", "base");
  const baseSha = git("rev-parse", "HEAD");

  writeFileSync(join(dir, "desktop/viva.toml"), '[app]\nversion = "0.8.30"\n');
  writeFileSync(join(dir, "docs/releases/v0.8.30.md"), "## 中文\n");
  git("add", ".");
  git("commit", "-m", "release");
  const releaseSha = git("rev-parse", "HEAD");

  assert.equal(detectReleaseOnlyInRepo({ baseSha, headSha: releaseSha, cwd: dir }).releaseOnly, true);
  assert.equal(
    detectReleaseOnlyInRepo({
      baseSha: "0000000000000000000000000000000000000000",
      headSha: releaseSha,
      cwd: dir,
    }).releaseOnly,
    false,
  );

  writeFileSync(join(dir, "desktop/viva.toml"), '[app]\nversion = "0.8.31"\nmin_system = "14.0"\n');
  writeFileSync(join(dir, "docs/releases/v0.8.31.md"), "## 中文\n");
  git("add", ".");
  git("commit", "-m", "non-version viva edit");
  const dirtySha = git("rev-parse", "HEAD");

  assert.equal(detectReleaseOnlyInRepo({ baseSha: releaseSha, headSha: dirtySha, cwd: dir }).releaseOnly, false);
});
