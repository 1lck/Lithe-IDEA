#!/usr/bin/env node
// Classify both Git trees before skipping any desktop checks. New release notes
// must match the checked-in app and pass the publisher's validator in every scope.

import { execFileSync } from "node:child_process";
import { appendFileSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { validateStableReleaseNotes } from "../../release/notes/validate-stable-release-notes.mjs";

const ZERO_SHA = /^0+$/;
const RELEASE_NOTE_PATTERN = /^docs\/releases\/v([0-9]+\.[0-9]+\.[0-9]+)\.md$/;
const VERSION_LINE_PATTERN = /^version = "([0-9]+\.[0-9]+\.[0-9]+)"$/;

export function isVivaTomlVersionOnlyDiff(diffText, expectedVersion) {
  const removed = [];
  const added = [];
  let hunkCount = 0;

  for (const line of diffText.replaceAll("\r\n", "\n").split("\n")) {
    if (line === "") continue;
    if (hunkCount === 0 && /^(diff --git|index|---|\+\+\+) /.test(line)) continue;
    if (line.startsWith("@@ ")) {
      hunkCount += 1;
      continue;
    }
    if (line.startsWith("-")) {
      removed.push(line.slice(1));
    } else if (line.startsWith("+")) {
      added.push(line.slice(1));
    } else {
      return false;
    }
  }

  if (hunkCount !== 1 || removed.length !== 1 || added.length !== 1) {
    return false;
  }
  const oldMatch = VERSION_LINE_PATTERN.exec(removed[0]);
  const newMatch = VERSION_LINE_PATTERN.exec(added[0]);
  if (!oldMatch || !newMatch) return false;
  return newMatch[1] === expectedVersion && oldMatch[1] !== newMatch[1];
}

// Markdown in desktop/ and module/ may be a fixture or a packaged asset.
// Keep release notes on their stricter path, including deletions and mixed changes.
function isDocumentation(file) {
  if (file.startsWith("docs/releases/")) return false;
  if (file.startsWith("docs/")) return /\.(md|txt|html|png|jpe?g|svg|webp|gif)$/.test(file);
  if (file.startsWith(".agents/notes/")) return file.endsWith(".md") || file.endsWith("/.gitkeep");
  return /^[^/]+\.md$/.test(file) || (file.startsWith(".agents/skills/") && file.endsWith(".md")) ||
    file === ".github/pull_request_template.md" || file === "shared/i18n/README.md" ||
    file === "module/README.md" || file === "module/CREATING.md";
}

// Only native-modules.yml owns these modules. check.sh also tests agent-manager,
// and dependency-bench.mjs tracks terminal-motty's Go dependency files.
function isIndependentModuleChange(files) {
  const root = /^module\/(github|dependencies|terminal-motty)\//.exec(files[0])?.[0];
  return root && files.every((file) => file.startsWith(root) && !file.startsWith("module/terminal-motty/go."));
}

// This only checks the shape of a diff. Call detectChangeScopeInRepo for
// decisions that depend on the contents of the two Git trees.
export function classifyChange({ changedFiles, vivaTomlDiff = "" }) {
  if (!Array.isArray(changedFiles) || changedFiles.length === 0) {
    return { scope: "full", reason: "no changed files" };
  }
  if (changedFiles.every(isDocumentation)) return { scope: "docs_only", reason: "documentation only" };
  if (isIndependentModuleChange(changedFiles)) return { scope: "module_only", reason: "one independent native module" };

  const releaseVersions = [];
  let changedVivaToml = false;

  for (const file of changedFiles) {
    const noteMatch = RELEASE_NOTE_PATTERN.exec(file);
    if (noteMatch) {
      releaseVersions.push(noteMatch[1]);
      continue;
    }
    if (file === "desktop/viva.toml") {
      changedVivaToml = true;
      continue;
    }
    return { scope: "full", reason: "mixed or unrecognized changes" };
  }

  if (releaseVersions.length !== 1) {
    return {
      scope: "full",
      reason: `expected exactly one docs/releases/v<version>.md file, found ${releaseVersions.length}`,
    };
  }

  const version = releaseVersions[0];
  if (changedVivaToml && !isVivaTomlVersionOnlyDiff(vivaTomlDiff, version)) {
    return {
      scope: "full",
      reason: `desktop/viva.toml diff is not a single [app] version bump to ${version}`,
    };
  }

  return {
    scope: "release_only",
    version,
    reason: changedVivaToml
      ? `release prep only: desktop/viva.toml version=${version} and docs/releases/v${version}.md`
      : `release notes only: docs/releases/v${version}.md`,
  };
}

// Match the publisher's single canonical version line, within [app].
function appVersion(manifest) {
  let inApp = false;
  let version;
  for (const line of manifest.split(/\r?\n/)) {
    if (/^\s*\[/.test(line)) inApp = /^\s*\[app\]\s*(?:#.*)?$/.test(line);
    const match = VERSION_LINE_PATTERN.exec(line);
    if (!match) continue;
    if (!inApp || version) return undefined;
    version = match[1];
  }
  return version;
}

export function detectChangeScopeInRepo({ baseSha, headSha, cwd = process.cwd() }) {
  if (!baseSha || !headSha || ZERO_SHA.test(baseSha) || ZERO_SHA.test(headSha)) {
    return { scope: "full", reason: "missing or initial commit SHA" };
  }
  const git = (...args) =>
    execFileSync("git", args, { cwd, encoding: "utf8", timeout: 10_000 });
  try {
    const diff = (...args) => git("diff", "--no-renames", "--no-ext-diff", "--no-textconv", ...args);
    // With rename detection off every entry has exactly one status and one path.
    const fields = diff("--name-status", "-z", baseSha, headSha).split("\0");
    const changes = new Map();
    for (let i = 0; i + 1 < fields.length; i += 2) changes.set(fields[i + 1], fields[i]);
    const changedFiles = [...changes.keys()];
    const manifest = "desktop/viva.toml";
    const vivaTomlDiff = changes.has(manifest)
      ? diff("-U0", "--no-color", baseSha, headSha, "--", manifest) : "";
    const result = classifyChange({ changedFiles, vivaTomlDiff });
    const notes = changedFiles.filter((file) => RELEASE_NOTE_PATTERN.test(file));
    const added = notes.filter((file) => changes.get(file) === "A");
    if (added.length === 0) {
      // Corrections to historical notes keep their original format and version.
      if (notes.length === 1 && changes.get(notes[0]) === "M" && !changes.has(manifest)) return result;
      return result.scope === "release_only" ? { scope: "full", reason: "not a new release or a notes correction" } : result;
    }

    // A new release note must agree with the app even if other files changed.
    // Read the PR tree, never the caller's working copy or a script from the PR.
    const invalid = (reason) => ({ scope: "full", invalidPreparation: true, reason });
    if (added.length !== 1) return invalid("Prepare one new stable desktop version at a time");
    const version = RELEASE_NOTE_PATTERN.exec(added[0])[1];
    try {
      if (appVersion(git("show", headSha + ":" + manifest)) !== version) {
        return invalid(manifest + " [app] version must match " + added[0]);
      }
      validateStableReleaseNotes(git("show", headSha + ":" + added[0]), added[0]);
    } catch (error) {
      return invalid(error.message);
    }
    return { ...result, pairedRelease: result.scope === "release_only" && changes.get(manifest) === "M" };
  } catch (error) {
    return { scope: "full", reason: `git diff failed: ${error.message}` };
  }
}

function main() {
  const eventName = process.env.GITHUB_EVENT_NAME || "";
  let result;
  if (eventName === "workflow_dispatch") {
    result = { scope: "full", reason: "workflow_dispatch always runs full CI" };
  } else {
    result = detectChangeScopeInRepo({
      baseSha: process.env.RELEASE_CHECK_BASE_SHA || "",
      headSha: process.env.RELEASE_CHECK_HEAD_SHA,
    });
  }
  if (result.invalidPreparation) {
    process.exitCode = 1;
    console.error(result.reason);
    return;
  }
  console.log(`scope=${result.scope} (${result.reason})`);
  if (process.env.GITHUB_OUTPUT) {
    appendFileSync(process.env.GITHUB_OUTPUT, `scope=${result.scope}\n`, "utf8");
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main();
}
