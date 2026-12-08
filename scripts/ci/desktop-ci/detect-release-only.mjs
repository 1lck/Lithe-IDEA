#!/usr/bin/env node
// Detects whether a commit range is strictly a desktop release preparation change:
// only docs/releases/v<MAJOR.MINOR.PATCH>.md plus an optional single-line [app] version
// update in desktop/viva.toml matching that exact version. Fails closed (false) on any
// other change or missing git history so normal changes never skip platform CI lanes.

import { execFileSync } from "node:child_process";
import { appendFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

const ZERO_SHA = /^0+$/;
const RELEASE_NOTE_PATTERN = /^docs\/releases\/v([0-9]+\.[0-9]+\.[0-9]+)\.md$/;
const VERSION_LINE_PATTERN = /^version = "([0-9]+\.[0-9]+\.[0-9]+)"$/;

export function isVivaTomlVersionOnlyDiff(diffText, expectedVersion) {
  const removed = [];
  const added = [];
  let hunkCount = 0;

  for (const line of diffText.replaceAll("\r\n", "\n").split("\n")) {
    if (
      line === ""
      || line.startsWith("diff --git ")
      || line.startsWith("index ")
      || line.startsWith("--- ")
      || line.startsWith("+++ ")
    ) {
      continue;
    }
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

export function detectReleaseOnlyInRepo({ baseSha, headSha, cwd = process.cwd() }) {
  if (!baseSha || !headSha || ZERO_SHA.test(baseSha) || ZERO_SHA.test(headSha)) {
    return { releaseOnly: false, reason: "missing or initial commit base SHA" };
  }
  const git = (...args) =>
    execFileSync("git", args, { cwd, encoding: "utf8", timeout: 10_000 });
  try {
    const rawFiles = git("diff", "--name-only", "--no-renames", "-z", baseSha, headSha);
    const changedFiles = rawFiles.split("\0").filter(Boolean);
    const vivaTomlDiff = changedFiles.includes("desktop/viva.toml")
      ? git("diff", "-U0", "--no-color", baseSha, headSha, "--", "desktop/viva.toml")
      : "";
    return isReleaseOnlyChange({ changedFiles, vivaTomlDiff });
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
  console.log(`release_only=${result.releaseOnly} (${result.reason})`);
  if (process.env.GITHUB_OUTPUT) {
    appendFileSync(process.env.GITHUB_OUTPUT, `release_only=${result.releaseOnly}\n`, "utf8");
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main();
}
