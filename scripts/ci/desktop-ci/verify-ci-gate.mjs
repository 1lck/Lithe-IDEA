import { pathToFileURL } from "node:url";

// Keep the required lanes explicit: an omitted dependency must never pass the gate.
export function verifyCIGate(needs, draft, releaseOnly = false) {
  const lanes = ["prepare", "pins", "linux", "linux-test", "remote-server", "macos", "windows"];
  const skippedForReleaseOnly = ["linux-test", "remote-server", "macos", "windows"];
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

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  if (!["true", "false"].includes(process.env.CI_DRAFT)) throw new Error("CI_DRAFT must be true or false");
  if (!["true", "false"].includes(process.env.CI_RELEASE_ONLY)) throw new Error("CI_RELEASE_ONLY must be true or false");
  verifyCIGate(
    JSON.parse(process.env.CI_NEEDS),
    process.env.CI_DRAFT === "true",
    process.env.CI_RELEASE_ONLY === "true",
  );
  console.log("Required Desktop CI lanes passed.");
}
