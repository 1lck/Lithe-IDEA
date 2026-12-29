import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import {
  detectChangeScopeInRepo,
  classifyChange,
  isVivaTomlVersionOnlyDiff,
} from "./detect-release-only.mjs";

const options = { timeout: 10_000 };
const template = readFileSync(new URL("../../../docs/releases/TEMPLATE.md", import.meta.url), "utf8")
  .replace(/<!--[\s\S]*?-->/, "");
const notes = (version = "0.8.30", previous = "0.8.29") =>
  template.replaceAll("{version}", version).replaceAll("{previous_version}", previous).replace(/\{[^{}]+\}/g, "Example");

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
  const result = classifyChange({
    changedFiles: ["desktop/viva.toml", "docs/releases/v0.8.30.md"],
    vivaTomlDiff: validVersionDiff,
  });
  assert.equal(result.scope, "release_only");
  assert.equal(result.version, "0.8.30");
});

test("accepts release-notes-only edits", options, () => {
  const result = classifyChange({
    changedFiles: ["docs/releases/v0.8.30.md"],
  });
  assert.equal(result.scope, "release_only");
});

test("rejects extra files, version mismatches, bare viva.toml edits, or extra viva.toml hunks", options, () => {
  assert.equal(
    classifyChange({
      changedFiles: ["desktop/viva.toml", "docs/releases/v0.8.30.md", "desktop/version.go"],
      vivaTomlDiff: validVersionDiff,
    }).scope,
    "full",
  );
  assert.equal(
    classifyChange({
      changedFiles: ["desktop/viva.toml"],
      vivaTomlDiff: validVersionDiff,
    }).scope,
    "full",
  );
  assert.equal(
    classifyChange({
      changedFiles: ["desktop/viva.toml", "docs/releases/v0.8.31.md"],
      vivaTomlDiff: validVersionDiff,
    }).scope,
    "full",
  );
  const extraHunkDiff = `${validVersionDiff}@@ -508 +508 @@\n-min_system = "13.0"\n+min_system = "14.0"\n`;
  assert.equal(isVivaTomlVersionOnlyDiff(extraHunkDiff, "0.8.30"), false);
  assert.equal(
    classifyChange({
      changedFiles: ["desktop/viva.toml", "docs/releases/v0.8.30.md"],
      vivaTomlDiff: extraHunkDiff,
    }).scope,
    "full",
  );
});

test("extra changed lines resembling patch headers are not metadata within a hunk", options, () => {
  const diff = validVersionDiff + "--- extra\n+++ extra\n";
  assert.equal(isVivaTomlVersionOnlyDiff(diff, "0.8.30"), false);
});

test("only documentation or one independently tested module can omit desktop tests", options, () => {
  const classify = (...changedFiles) => classifyChange({ changedFiles }).scope;
  assert.equal(classify("README.zh-CN.md", "docs/ci-builds.md", "docs/design/example.html",
    ".agents/notes/implemented/process/example.md", ".agents/skills/example/SKILL.md"), "docs_only");
  const catalog = JSON.parse(readFileSync(new URL("../../../module/official-plugins.json", import.meta.url), "utf8"));
  for (const name of ["github", "dependencies", "terminal-motty"]) {
    assert.ok(catalog.plugins.some((p) => (p.defaultBundled || p.updateOnly) && p.localArchive?.startsWith(name + "/")),
      name + " requires Native module packages coverage");
    assert.equal(classify(`module/${name}/README.md`, `module/${name}/src/main.go`), "module_only");
  }
  for (const files of [
    [], ["docs/build.sh"], ["docs/schema.json"], [".agents/notes/test.mjs"], ["desktop/testdata/sample.md"],
    [".agents/skills/example/scripts/check.mjs"], ["unknown/file.md"], ["shared/i18n/messages.json"],
    ["scripts/desktop/check.sh"], ["module/agent-manager/README.md"], ["module/official-plugins.json"],
    ["module/unknown/main.go"], ["module/terminal-motty/go.work.sum"], ["module/terminal-motty/go.mod"],
    ...["README.md", "module/dependencies/main.go", "desktop/main.go", "scripts/desktop/check.sh",
      ".github/workflows/desktop-ci.yml"].map((other) => ["module/github/main.go", other]),
    ["README.md", "desktop/main.go"], ["docs/releases/v0.8.30.md", "docs/guide.md"],
  ]) assert.equal(classify(...files), "full", files.join(", "));
});

function fixture(t) {
  const dir = mkdtempSync(join(tmpdir(), "lithe-release-only-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const git = (...args) => execFileSync("git", args, { cwd: dir, encoding: "utf8", timeout: 5_000 }).trim();
  git("init", "-q");
  git("config", "core.autocrlf", "false");
  const commit = () => {
    git("add", ".");
    git("-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "-qm", "fixture");
    return git("rev-parse", "HEAD");
  };
  mkdirSync(join(dir, "desktop"));
  mkdirSync(join(dir, "docs/releases"), { recursive: true });
  const manifest = join(dir, "desktop/viva.toml");
  const note = join(dir, "docs/releases/v0.8.30.md");
  const historical = join(dir, "docs/releases/v0.8.28.md");
  writeFileSync(manifest, '[app]\nversion = "0.8.29"\n');
  writeFileSync(historical, "old template\n");
  const base = commit();
  const scope = (headSha, baseSha = base) => detectChangeScopeInRepo({ baseSha, headSha, cwd: dir });
  const cli = (headSha, event = "pull_request") => {
    const result = spawnSync(process.execPath, [join(import.meta.dirname, "detect-release-only.mjs")], {
      cwd: dir, encoding: "utf8", timeout: 5_000,
      env: { ...process.env, GITHUB_EVENT_NAME: event, GITHUB_OUTPUT: join(dir, ".git", "output"),
        RELEASE_CHECK_BASE_SHA: base, RELEASE_CHECK_HEAD_SHA: headSha },
    });
    assert.ifError(result.error);
    return result;
  };
  return { dir, manifest, note, historical, commit, scope, cli };
}

test("prepare reads both sides of moves and manual runs always select full CI", options, (t) => {
  const { dir, commit, scope, cli } = fixture(t);
  const doc = join(dir, "docs/guide.md");
  writeFileSync(doc, "guide");
  const docs = commit();
  assert.equal(cli(docs).status, 0);
  assert.equal(readFileSync(join(dir, ".git", "output"), "utf8"), "scope=docs_only\n");
  assert.match(cli(docs, "workflow_dispatch").stdout, /scope=full/);
  assert.equal(scope(docs, docs).scope, "full");
  assert.equal(scope(docs, "0".repeat(40)).scope, "full");
  mkdirSync(join(dir, "module/github"), { recursive: true });
  writeFileSync(join(dir, "module/github/README.md"), "guide");
  const mixed = commit();
  assert.equal(scope(mixed, docs).scope, "module_only");
  rmSync(doc);
  assert.equal(scope(commit(), docs).scope, "full");
});

test("the classifier reads the two Git trees, requires one matching edit and falls back on missing history", options, (t) => {
  const { dir, manifest, note, commit, scope, cli } = fixture(t);
  writeFileSync(manifest, '[app]\nversion = "0.8.30"\n');
  writeFileSync(note, notes());
  const release = commit();
  writeFileSync(manifest, '[app]\nversion = "0.8.31"\nmin_system = "14.0"\n');
  writeFileSync(join(dir, "docs/releases/v0.8.31.md"), notes("0.8.31", "0.8.30"));

  assert.equal(scope(release).scope, "release_only");
  assert.equal(scope(release).pairedRelease, true);
  assert.equal(scope(release, "0".repeat(40)).scope, "full");
  assert.equal(cli(release).status, 0);
  assert.equal(readFileSync(join(dir, ".git", "output"), "utf8"), "scope=release_only\n");

  const otherChanges = scope(commit(), release);
  assert.equal(otherChanges.scope, "full");
  assert.ok(!otherChanges.invalidPreparation);
});

test("PR scope rejects missing or mismatched versions before merge, including notes-only #3050", options, (t) => {
  const { manifest, note, commit, scope, cli } = fixture(t);
  writeFileSync(note, notes());
  const notesOnly = commit();
  writeFileSync(manifest, '[app]\nversion = "0.8.30"\n');
  const error = scope(notesOnly);
  assert.equal(error.scope, "full");
  assert.match(error.reason, /desktop\/viva\.toml.*0\.8\.30/);
  const result = cli(notesOnly);
  assert.equal(result.status, 1);
  assert.match(result.stderr, /desktop\/viva\.toml/);

  writeFileSync(manifest, '[app]\nversion = "0.8.31"\n');
  assert.equal(scope(commit()).invalidPreparation, true);
  writeFileSync(manifest, '[app]\n  [other]\nversion = "0.8.30"\n');
  assert.equal(scope(commit()).invalidPreparation, true);
  writeFileSync(manifest, '[app]\nversion = "0.8.30"\n');
  writeFileSync(note, "bad notes");
  assert.equal(scope(commit()).invalidPreparation, true);
});

test("a historical correction is allowed, deleting notes is never release-only", options, (t) => {
  const { manifest, note, historical, commit, scope } = fixture(t);
  writeFileSync(manifest, '[app]\nversion = "0.8.30"\n');
  writeFileSync(note, notes());
  const pair = commit();
  writeFileSync(historical, "corrected historical notes\n");
  const correctionSha = commit();
  const correction = scope(correctionSha, pair);
  assert.equal(correction.scope, "release_only");
  assert.ok(!correction.pairedRelease);
  rmSync(note);
  assert.equal(scope(commit(), correctionSha).scope, "full");
});
