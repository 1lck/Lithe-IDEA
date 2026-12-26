import { appendFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

const lanes = ["prepare", "pins", "linux", "linux-test", "remote-server", "dependency-perf", "macos", "windows"];

// Keep the required lanes explicit: an omitted dependency must never pass the gate.
export function verifyCIGate(needs, draft, releaseOnly = false) {
  const skippedForReleaseOnly = ["linux-test", "remote-server", "dependency-perf", "macos", "windows"];
  const skippedForDraft = ["macos", "windows"];
  const failures = lanes.filter((lane) => {
    const result = needs?.[lane]?.result;
    if (result === "success") return false;
    if (releaseOnly && skippedForReleaseOnly.includes(lane) && result === "skipped") return false;
    if (draft && skippedForDraft.includes(lane) && result === "skipped") return false;
    return true;
  });
  if (failures.length) {
    throw new Error(`Required CI lanes did not pass: ${failures.map((lane) => `${lane}=${needs?.[lane]?.result ?? "missing"}`).join(", ")}`);
  }
}

// Show the exact merge and scope even when a dependency failed. Never copy
// arbitrary step outputs, branch names or PR text into runner Markdown.
function writeSummary(needs, draft, releaseOnly) {
  const { GITHUB_STEP_SUMMARY, CI_BASE_SHA, CI_HEAD_SHA, GITHUB_SHA } = process.env;
  if (!GITHUB_STEP_SUMMARY) return;
  const sha = (value) => /^[a-f0-9]{40}$/.test(value) ? "`" + value + "`" : "—";
  const lines = [
    "### Desktop CI · " + (draft ? "Draft · " : "") + (releaseOnly ? "Release only" : draft ? "Linux" : "Full"),
    "",
    "- Base " + sha(CI_BASE_SHA),
    "- Head " + sha(CI_HEAD_SHA),
    "- Tested " + sha(GITHUB_SHA),
    "",
    "| Job | Result |",
    "| --- | --- |",
  ];
  for (const lane of lanes) {
    const result = needs?.[lane]?.result;
    const known = ["success", "failure", "cancelled", "skipped"].includes(result);
    lines.push("| " + lane + " | " + (known ? result : "missing") + " |");
  }
  appendFileSync(GITHUB_STEP_SUMMARY, lines.join("\n") + "\n");
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  if (!["true", "false"].includes(process.env.CI_DRAFT)) throw new Error("CI_DRAFT must be true or false");
  if (!["true", "false"].includes(process.env.CI_RELEASE_ONLY)) throw new Error("CI_RELEASE_ONLY must be true or false");
  const needs = JSON.parse(process.env.CI_NEEDS);
  const draft = process.env.CI_DRAFT === "true";
  const releaseOnly = process.env.CI_RELEASE_ONLY === "true";
  writeSummary(needs, draft, releaseOnly);
  verifyCIGate(needs, draft, releaseOnly);
  console.log("Required Desktop CI lanes passed.");
}
