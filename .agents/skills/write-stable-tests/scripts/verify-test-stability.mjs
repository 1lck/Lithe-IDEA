#!/usr/bin/env node
// Static gate for blocking or unsafe synchronization primitives in Rust and
// desktop and bundled module Go test code.
//
// The gate is a ratchet: it fails only when a change introduces a disallowed
// pattern that did not exist before. A pattern counts as pre-existing when the
// base revision already contains a line with the same rule, the same enclosing
// test declaration, and the same statement text. Moving a test between files or
// re-indenting it therefore does not trip the gate, while adding a second sleep
// to a test that already had one does.

import { execFileSync } from "node:child_process";
import { readFileSync, readdirSync, realpathSync, statSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const SCRIPT_DIRECTORY = path.dirname(fileURLToPath(import.meta.url));
export const REPOSITORY_ROOT = path.resolve(SCRIPT_DIRECTORY, "../../../..");
const MINIMUM_REASON_LENGTH = 16;

const RULES = {
  rust: [
    {
      id: "rust-real-sleep",
      pattern: /\b(?:std::)?thread::sleep\s*\(/,
      message: "Use a channel, barrier, or injected clock instead of sleeping to coordinate a test.",
    },
    {
      id: "rust-unbounded-receive",
      pattern: /\.recv\(\s*\)/,
      message: "Use recv_timeout or another bounded receive in test synchronization.",
    },
  ],
  go: [
    {
      id: "go-real-sleep",
      pattern: /\btime\.Sleep\s*\(/,
      message: "Use a channel, clock, or bounded wait instead of sleeping to coordinate a test.",
    },
    {
      id: "go-fatal-in-goroutine",
      goroutineOnly: true,
      pattern: /\b(?:t|tb|b)\.(?:Fatal|Fatalf|FailNow)\s*\(/,
      message: "Do not call t.Fatal/Fatalf/FailNow inside a goroutine; report the error to the main test goroutine.",
    },
  ],
};

// The nearest enclosing declaration names the test a pattern belongs to. It is
// part of the identity used to recognize moved code, so a sleep that moves
// together with its test is pre-existing, while the same statement in another
// test is new.
const DECLARATIONS = {
  rust: /\bfn\s+([A-Za-z_]\w*)/,
  go: /\bfunc\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)\s*\(/,
};

const SKIPPED_DIRECTORIES = new Set([".git", ".build", ".artifacts", "target", "node_modules"]);

function normalizePath(filePath) {
  return filePath.split(path.sep).join("/").replace(/^\.\//, "");
}

// Active static rules cover Rust test regions and the Go test files of desktop/ and module/.
export function classifySource(filePath) {
  const normalized = normalizePath(filePath);
  if (normalized.endsWith(".rs")) return "rust";
  if (/^(desktop|module)\//.test(normalized) && normalized.endsWith("_test.go")) return "go";
  return null;
}

function stripStringsAndLineComments(line) {
  let result = "";
  let quote = null;
  let escaped = false;
  for (let index = 0; index < line.length; index += 1) {
    const character = line[index];
    const next = line[index + 1];
    if (quote) {
      if (escaped) escaped = false;
      else if (character === "\\") escaped = true;
      else if (character === quote) quote = null;
      result += " ";
      continue;
    }
    if (character === "/" && next === "/") break;
    if (character === '"' || character === "'") {
      quote = character;
      result += " ";
      continue;
    }
    result += character;
  }
  return result;
}

// Strips Go line comments, block comments, quoted strings, and multi-line raw
// backtick strings so fixture snippets embedded in test code never trip rules
// or corrupt brace depth.
function stripGoLines(lines) {
  const structural = [];
  let inBlockComment = false;
  let inRawString = false;

  for (const line of lines) {
    let result = "";
    let quote = null;
    let escaped = false;

    for (let index = 0; index < line.length; index += 1) {
      const ch = line[index];
      const next = line[index + 1];

      if (inBlockComment) {
        if (ch === "*" && next === "/") {
          inBlockComment = false;
          result += "  ";
          index += 1;
        } else {
          result += " ";
        }
        continue;
      }

      if (inRawString) {
        if (ch === "`") inRawString = false;
        result += " ";
        continue;
      }

      if (quote) {
        if (escaped) escaped = false;
        else if (ch === "\\") escaped = true;
        else if (ch === quote) quote = null;
        result += " ";
        continue;
      }

      if (ch === "/" && next === "/") break;
      if (ch === "/" && next === "*") {
        inBlockComment = true;
        result += "  ";
        index += 1;
        continue;
      }
      if (ch === "`") {
        inRawString = true;
        result += " ";
        continue;
      }
      if (ch === '"' || ch === "'") {
        quote = ch;
        result += " ";
        continue;
      }
      result += ch;
    }
    structural.push(result);
  }
  return structural;
}

// Marks lines inside `go func(...) { ... }` literals in Go test files so
// non-test-goroutine calls to `t.Fatal`/`t.Fatalf`/`t.FailNow` can be caught.
function goGoroutineLineMask(structuralLines) {
  const mask = structuralLines.map(() => false);
  let depth = 0;
  let goroutineState = null;
  let paramParenDepth = 0;
  const activeDepths = [];

  for (let index = 0; index < structuralLines.length; index += 1) {
    const line = structuralLines[index];
    let hasInlineGoroutine = false;
    const inGoroutineBeforeLine = activeDepths.length > 0;

    // Scan token-by-token on this line so single-line `go func() { t.Fatalf(...) }()`
    // is marked accurately without tripping on `struct{}` inside parameter lists.
    let i = 0;
    while (i < line.length) {
      if (goroutineState === null && (i === 0 || !/\w/.test(line[i - 1]))) {
        const match = line.slice(i).match(/^go\s+func\b/);
        if (match) {
          goroutineState = "await_params";
          i += match[0].length;
          continue;
        }
      }

      const ch = line[i];
      if (goroutineState === "await_params") {
        if (ch === "(") {
          goroutineState = "in_params";
          paramParenDepth = 1;
        } else if (!/\s/.test(ch)) {
          goroutineState = null;
        }
      } else if (goroutineState === "in_params") {
        if (ch === "(") paramParenDepth += 1;
        else if (ch === ")") {
          paramParenDepth -= 1;
          if (paramParenDepth === 0) goroutineState = "await_body";
        }
      }

      if (ch === "{") {
        depth += 1;
        if (goroutineState === "await_body") {
          activeDepths.push(depth);
          goroutineState = null;
          hasInlineGoroutine = true;
        }
      } else if (ch === "}") {
        depth -= 1;
        while (activeDepths.length > 0 && depth < activeDepths[activeDepths.length - 1]) {
          activeDepths.pop();
        }
      } else if (ch === ";" && goroutineState === "await_body") {
        goroutineState = null;
      }
      i += 1;
    }

    if (inGoroutineBeforeLine || hasInlineGoroutine || activeDepths.length > 0) {
      mask[index] = true;
    }
  }
  return mask;
}

// Rust keeps tests next to production code, so only lines inside
// `#[cfg(test)]` modules, `#[test]` functions, or `tests/` files are scanned.
function rustTestLineMask(lines, filePath) {
  const normalized = normalizePath(filePath);
  if (normalized.includes("/tests/") || /(?:^|\/)tests\.rs$/.test(normalized)) {
    return lines.map(() => true);
  }

  const mask = lines.map(() => false);
  let depth = 0;
  let pendingTestModule = false;
  let pendingTestFunction = false;
  const activeDepths = [];

  for (let index = 0; index < lines.length; index += 1) {
    const structural = stripStringsAndLineComments(lines[index]);
    if (/^\s*#\s*\[\s*cfg\s*\(\s*test\s*\)\s*\]/.test(structural)) {
      pendingTestModule = true;
    }
    if (/^\s*#\s*\[\s*(?:[A-Za-z_][\w:]*::)?test(?:\s*\([^\]]*\))?\s*\]/.test(structural)) {
      pendingTestFunction = true;
    }

    const startsModule = pendingTestModule && /\bmod\s+[A-Za-z_]\w*\s*\{/.test(structural);
    const startsFunction = pendingTestFunction && /\bfn\s+[A-Za-z_]\w*[^;]*\{/.test(structural);
    const startsTestRegion = startsModule || startsFunction;
    if (activeDepths.length > 0 || pendingTestFunction || startsTestRegion) mask[index] = true;

    const opens = (structural.match(/\{/g) ?? []).length;
    const closes = (structural.match(/\}/g) ?? []).length;
    if (startsTestRegion) activeDepths.push(depth + 1);
    depth += opens - closes;
    while (activeDepths.length > 0 && depth < activeDepths[activeDepths.length - 1]) {
      activeDepths.pop();
    }

    if (startsModule) pendingTestModule = false;
    if (startsFunction) pendingTestFunction = false;
  }

  return mask;
}

function exceptionReason(lines, lineIndex, ruleID) {
  const candidates = [lines[lineIndex], lines[lineIndex - 1]].filter(Boolean);
  const escapedRule = ruleID.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const pattern = new RegExp(`test-stability:\\s*allow\\(${escapedRule}\\)\\s*reason:\\s*(.+)$`);
  for (const candidate of candidates) {
    const match = candidate.match(pattern);
    if (match) return match[1].trim();
  }
  return null;
}

function enclosingDeclaration(lines, lineIndex, language) {
  const pattern = DECLARATIONS[language];
  for (let index = lineIndex; index >= 0; index -= 1) {
    const match = lines[index].match(pattern);
    if (match) return match[2] ?? match[1];
  }
  return "";
}

function violation(lines, lineIndex, rule, reason, language, reportIndex = lineIndex, declarationLines = lines) {
  return {
    file: null,
    line: reportIndex + 1,
    rule: rule.id,
    message: reason ? `Exception reason is too short. ${rule.message}` : rule.message,
    source: lines[reportIndex].trim(),
    declaration: enclosingDeclaration(declarationLines, lineIndex, language),
  };
}

function isAllowed(reason) {
  return reason !== null && reason.length >= MINIMUM_REASON_LENGTH;
}

// Scans Rust test regions or Go test files. `selectedLineNumbers`
// restricts matches to changed lines. `platform` remains a compatible call
// argument, and shared sources use the same cross-platform rules.
export function scanFile(filePath, content, selectedLineNumbers = null, platform = "all") {
  const normalized = normalizePath(filePath);
  const language = classifySource(normalized);
  if (!language || !RULES[language]) return [];

  const lines = content.split(/\r?\n/);
  const rustMask = language === "rust" ? rustTestLineMask(lines, normalized) : null;
  const goStructural = language === "go" ? stripGoLines(lines) : null;
  const goGoroutineMask = goStructural ? goGoroutineLineMask(goStructural) : null;
  const selected = selectedLineNumbers ? new Set(selectedLineNumbers) : null;
  const violations = [];

  for (let index = 0; index < lines.length; index += 1) {
    if (selected && !selected.has(index + 1)) continue;
    if (rustMask && !rustMask[index]) continue;

    const textToMatch = language === "go" ? goStructural[index] : stripStringsAndLineComments(lines[index]);
    for (const rule of RULES[language]) {
      if (rule.goroutineOnly && !(goGoroutineMask && goGoroutineMask[index])) continue;
      if (!rule.pattern.test(textToMatch)) continue;
      const reason = exceptionReason(lines, index, rule.id);
      if (isAllowed(reason)) continue;
      violations.push(violation(lines, index, rule, reason, language, index, goStructural ?? lines));
    }
  }
  return violations.map((entry) => ({ ...entry, file: normalized }));
}

function patchPath(line) {
  // With core.quotePath=false Git still terminates paths containing spaces
  // with a tab, and quotes special characters such as tabs and double quotes.
  const value = line.slice(4).replace(/\t$/, "");
  return value.startsWith('"') ? JSON.parse(value) : value;
}

/// Parses a unified diff with zero context into the added line numbers of each
/// new path and the set of paths that existed in the base revision.
export function parseDiff(diff) {
  const added = new Map();
  const basePaths = new Set();
  let currentPath = null;
  let newLine = null;
  for (const line of diff.split(/\r?\n/)) {
    if (line.startsWith("diff --git ")) {
      currentPath = null;
      newLine = null;
      continue;
    }
    // Only the file header carries paths. A change inside a raw string
    // can itself start with the patch's +++ or --- markers.
    if (newLine === null && line.startsWith("--- ")) {
      const value = patchPath(line);
      if (value !== "/dev/null") basePaths.add(normalizePath(value.replace(/^a\//, "")));
      continue;
    }
    if (newLine === null && line.startsWith("+++ ")) {
      const value = patchPath(line);
      currentPath = value === "/dev/null" ? null : normalizePath(value.replace(/^b\//, ""));
      continue;
    }
    const hunk = line.match(/^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@/);
    if (hunk) {
      newLine = Number(hunk[1]);
      continue;
    }
    if (!currentPath || newLine === null || line.startsWith("\\ No newline")) continue;
    if (line.startsWith("+")) {
      if (!added.has(currentPath)) added.set(currentPath, new Set());
      added.get(currentPath).add(newLine);
      newLine += 1;
    } else if (!line.startsWith("-")) {
      newLine += 1;
    }
  }
  return { added, basePaths };
}

export function parseAddedLines(diff) {
  return parseDiff(diff).added;
}

function identity(entry) {
  return `${entry.rule}\u0000${entry.declaration}\u0000${entry.source.replace(/\s+/g, " ")}`;
}

/// Decides which head violations are new. `headFiles` maps each head path to
/// `{ content, addedLines }` where `addedLines` is `null` for a file that did
/// not exist in the base; `baseFiles` maps base paths to their content.
///
/// Violations on unchanged lines first claim their base counterparts, so a
/// duplicate of an existing statement inside the same test cannot hide behind
/// the original. Added lines that still find a counterpart are moves and are
/// counted instead of reported.
export function reconcile({ headFiles, baseFiles, platform = "all" }) {
  const baseline = new Map();
  for (const [file, content] of baseFiles) {
    for (const entry of scanFile(file, content, null, platform)) {
      const key = identity(entry);
      baseline.set(key, (baseline.get(key) ?? 0) + 1);
    }
  }

  const claim = (entry) => {
    const key = identity(entry);
    const remaining = baseline.get(key) ?? 0;
    if (remaining === 0) return false;
    baseline.set(key, remaining - 1);
    return true;
  };

  const candidates = [];
  for (const [file, { content, addedLines }] of headFiles) {
    const everything = scanFile(file, content, null, platform);
    if (addedLines === null) {
      candidates.push(...everything);
      continue;
    }
    for (const entry of everything) {
      if (!addedLines.has(entry.line)) claim(entry);
    }
    candidates.push(...scanFile(file, content, addedLines, platform));
  }

  const violations = [];
  let moved = 0;
  for (const entry of candidates) {
    if (claim(entry)) moved += 1;
    else violations.push(entry);
  }
  return { violations, moved };
}

function walk(root, directory = root, result = []) {
  if (!statSync(directory).isDirectory()) return result;
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    if (SKIPPED_DIRECTORIES.has(entry.name)) continue;
    const absolute = path.join(directory, entry.name);
    if (entry.isDirectory()) walk(root, absolute, result);
    else result.push(normalizePath(path.relative(root, absolute)));
  }
  return result;
}

function git(root, ...arguments_) {
  return execFileSync("git", ["-c", `safe.directory=${root}`, ...arguments_], {
    cwd: root,
    encoding: "utf8",
    timeout: 15_000,
    maxBuffer: 64 * 1024 * 1024,
  });
}

// Only read paths listed for this side of the diff. An unreadable file
// must fail the scan instead of being counted as an empty change.
function fileAt(root, revision, file) {
  if (revision === null) return readFileSync(path.resolve(root, file), "utf8");
  return git(root, "cat-file", "blob", `${revision}:${file}`);
}

export function parseArguments(arguments_) {
  const options = { all: false, platform: "all", base: null, head: "HEAD", help: false };
  for (let index = 0; index < arguments_.length; index += 1) {
    const argument = arguments_[index];
    if (argument === "--all") options.all = true;
    else if (argument === "--platform") options.platform = arguments_[++index];
    else if (argument === "--base") options.base = arguments_[++index];
    else if (argument === "--head") options.head = arguments_[++index];
    else if (argument === "--help") options.help = true;
    else throw new Error(`Unknown argument: ${argument}`);
  }
  if (!["all", "macos", "windows"].includes(options.platform)) {
    throw new Error(`Unsupported platform: ${options.platform}`);
  }
  if (!options.base && options.head !== "HEAD") {
    throw new Error("--head requires --base");
  }
  return options;
}

/// Runs the gate. Without `--base` the working tree (including untracked
/// files) is compared with HEAD; with `--base` the committed `--head` revision
/// is compared with `--base`, so results do not depend on the working tree.
export function runWithCoverage(options) {
  const root = options.root ?? REPOSITORY_ROOT;
  const platform = options.platform ?? "all";
  const coverage = { rustFiles: [], goFiles: [] };
  const recordCoverage = (language, file, content) => {
    const normalized = normalizePath(file);
    if (language === "go") {
      coverage.goFiles.push(normalized);
      return;
    }
    // Go's data-only samples may contain #[test] for syntax highlighting. Keep
    // scanning their patterns, but do not count them as executable Rust tests.
    if (/^(desktop|module)\//.test(normalized) && normalized.split("/").includes("testdata")) return;
    // Production-only Rust files do not prove that a test region was checked.
    if (rustTestLineMask(content.split(/\r?\n/), file).some(Boolean)) coverage.rustFiles.push(normalized);
  };
  const report = (result) => {
    coverage.rustFiles.sort();
    coverage.goFiles.sort();
    return { ...result, coverage };
  };

  if (options.all) {
    const violations = [];
    for (const file of walk(root)) {
      const language = classifySource(file);
      if (!language) continue;
      const content = fileAt(root, null, file);
      recordCoverage(language, file, content);
      violations.push(...scanFile(file, content, null, platform));
    }
    return report({ violations, moved: 0 });
  }

  const baseRevision = options.base ?? "HEAD";
  const headRevision = options.base ? options.head ?? "HEAD" : null;
  // Renames are disabled so a moved file shows its content as removed and
  // added lines; the prefixes are pinned so user diff configuration cannot
  // change how paths are parsed.
  const diffArguments = [
    "-c",
    "core.quotePath=false",
    "diff",
    "--unified=0",
    "--no-ext-diff",
    "--no-textconv",
    "--no-color",
    "--no-renames",
    "--src-prefix=a/",
    "--dst-prefix=b/",
  ];
  diffArguments.push(baseRevision);
  if (headRevision !== null) diffArguments.push(headRevision);
  diffArguments.push("--", ":(glob)**/*.rs", ":(glob)desktop/**/*_test.go", ":(glob)module/**/*_test.go");
  const { added, basePaths } = parseDiff(git(root, ...diffArguments));

  if (headRevision === null) {
    const untracked = git(root, "ls-files", "-z", "--others", "--exclude-standard")
      .split("\0")
      .filter(Boolean);
    for (const file of untracked) added.set(normalizePath(file), null);
  }

  const headFiles = new Map();
  for (const [file, addedLines] of added) {
    const language = classifySource(file);
    if (!language) continue;
    const content = fileAt(root, headRevision, file);
    recordCoverage(language, file, content);
    headFiles.set(file, { content, addedLines });
  }

  const baseFiles = new Map();
  for (const file of basePaths) {
    if (!classifySource(file)) continue;
    baseFiles.set(file, fileAt(root, baseRevision, file));
  }

  return report(reconcile({ headFiles, baseFiles, platform }));
}

// Preserve the original programmatic result shape for existing callers.
export function run(options) {
  const { violations, moved } = runWithCoverage(options);
  return { violations, moved };
}

function main() {
  let options;
  try {
    options = parseArguments(process.argv.slice(2));
  } catch (error) {
    console.error(error.message);
    process.exitCode = 2;
    return;
  }
  if (options.help) {
    console.log(
      [
        "Usage: verify-test-stability.mjs [--all] [--platform all|macos|windows] [--base REV [--head REV]]",
        "",
        "Without --base, compares the working tree with HEAD. With --base, compares",
        "the committed --head revision (default HEAD) with --base. Blocking patterns",
        "that already existed in the base revision under the same rule, enclosing",
        "test and statement text are treated as moved code and are not reported.",
        "--all scans Rust test regions and the Go tests of desktop/ and module/ in the whole tree.",
        "--platform labels the invocation; shared sources use the same classification.",
      ].join("\n"),
    );
    return;
  }

  const scope = options.all ? "full tree" : options.base ? `${options.base}..${options.head}` : "working tree";
  const { violations, moved, coverage } = runWithCoverage(options);
  if (moved > 0) {
    console.log(`Ignored ${moved} pre-existing blocking pattern(s) that only moved.`);
  }
  const totalChecked = coverage.rustFiles.length + coverage.goFiles.length;
  if (violations.length === 0) {
    if (totalChecked === 0) {
      console.log(`Test stability static scan N/A: no applicable Rust or Go test files (${scope}, ${options.platform}).`);
    } else {
      const parts = [];
      if (coverage.goFiles.length > 0) parts.push(`${coverage.goFiles.length} Go test file(s)`);
      if (coverage.rustFiles.length > 0) parts.push(`${coverage.rustFiles.length} Rust source file(s)`);
      console.log(`Test stability static check passed for ${parts.join(" and ")} (${scope}, ${options.platform}).`);
    }
    return;
  }

  console.error(`Test stability check found ${violations.length} blocking issue(s) (${scope}, ${options.platform}):`);
  for (const entry of violations) {
    console.error(`${entry.file}:${entry.line}: [${entry.rule}] ${entry.message}`);
    console.error(`  ${entry.source}`);
  }
  console.error(
    "Use deterministic synchronization. An unavoidable primitive needs a bounded implementation and a `test-stability: allow(<rule>) reason: …` annotation on the line or the line above.",
  );
  process.exitCode = 1;
}

function isMainModule() {
  if (!process.argv[1]) return false;
  try {
    return realpathSync(process.argv[1]) === realpathSync(fileURLToPath(import.meta.url));
  } catch {
    return false;
  }
}

if (isMainModule()) main();
