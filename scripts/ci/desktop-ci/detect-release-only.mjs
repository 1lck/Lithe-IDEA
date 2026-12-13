#!/usr/bin/env node
// Detects whether a commit range is strictly a desktop release preparation change:
// only docs/releases/v<MAJOR.MINOR.PATCH>.md plus an optional single-line [app] version
// update in desktop/viva.toml matching that exact version. New notes must match
// the checked-in app and pass the publisher's validator. Missing history selects full CI.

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

// This only checks the shape of a diff. Call detectReleaseOnlyInRepo for
// decisions that depend on the contents of the two Git trees.
export function isReleaseOnlyChange({ changedFiles, vivaTomlDiff = "" }) {
  if (!Array.isArray(changedFiles) || changedFiles.length === 0) {
    return { releaseOnly: false, reason: "no changed files" };
  }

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
    return { releaseOnly: false, reason: `non-release file changed: ${file}` };
  }

  if (releaseVersions.length !== 1) {
    return {
      releaseOnly: false,
      reason: `expected exactly one docs/releases/v<version>.md file, found ${releaseVersions.length}`,
    };
  }

  const version = releaseVersions[0];
  if (changedVivaToml && !isVivaTomlVersionOnlyDiff(vivaTomlDiff, version)) {
    return {
      releaseOnly: false,
      reason: `desktop/viva.toml diff is not a single [app] version bump to ${version}`,
    };
  }

  return {
    releaseOnly: true,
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

export function detectReleaseOnlyInRepo({ baseSha, headSha, cwd = process.cwd() }) {
  if (!baseSha || !headSha || ZERO_SHA.test(baseSha) || ZERO_SHA.test(headSha)) {
    return { releaseOnly: false, reason: "missing or initial commit base SHA" };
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
    const scope = isReleaseOnlyChange({ changedFiles, vivaTomlDiff });
    const notes = changedFiles.filter((file) => RELEASE_NOTE_PATTERN.test(file));
    const added = notes.filter((file) => changes.get(file) === "A");
    if (added.length === 0) {
      // Corrections to historical notes keep their original format and version.
      if (notes.length === 1 && changes.get(notes[0]) === "M" && !changes.has(manifest)) return scope;
      return scope.releaseOnly ? { releaseOnly: false, reason: "not a new release or a notes correction" } : scope;
    }

    // A new release note must agree with the app even if other files changed.
    // Read the PR tree, never the caller's working copy or a script from the PR.
    const invalid = (reason) => ({ releaseOnly: false, invalidPreparation: true, reason });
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
    return { ...scope, pairedRelease: scope.releaseOnly && changes.get(manifest) === "M" };
  } catch (error) {
    return { releaseOnly: false, reason: `git diff failed: ${error.message}` };
  }
}

function main() {
  const eventName = process.env.GITHUB_EVENT_NAME || "";
  let result;
  if (eventName === "workflow_dispatch") {
    result = { releaseOnly: false, reason: "workflow_dispatch always runs full CI" };
  } else {
    result = detectReleaseOnlyInRepo({
      baseSha: process.env.RELEASE_CHECK_BASE_SHA || "",
      headSha: process.env.RELEASE_CHECK_HEAD_SHA || "HEAD",
    });
  }
  if (result.invalidPreparation) {
    process.exitCode = 1;
    console.error(result.reason);
    return;
  }
  console.log(`release_only=${result.releaseOnly} (${result.reason})`);
  if (process.env.GITHUB_OUTPUT) {
    appendFileSync(process.env.GITHUB_OUTPUT, `release_only=${result.releaseOnly}\n`, "utf8");
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main();
}
