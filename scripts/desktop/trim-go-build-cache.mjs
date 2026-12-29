#!/usr/bin/env node
// Keeps the large entries of the shared Go build cache under a size budget.
//
// Usage: node scripts/desktop/trim-go-build-cache.mjs GOCACHE [--force]
//
// desktop-go.sh runs this before every go command. Go trims only entries unused for five days, and
// the desktop's largest packages (internal/workbench compiled with its tests is over 300 MB) store a
// new archive after every edit, so repeated edit-and-test runs filled the cache by tens of GB a day.
// This deletes the least recently used output files of at least LARGE_ENTRY_BYTES once those files
// together exceed the budget. Go refreshes an entry's modification time when it uses the entry (at
// most once an hour), so the modification time is the last use. A deleted output is an ordinary
// cache miss: Go sees the file missing and compiles the package again. Entries used in the last hour
// are never deleted, so a build running in parallel keeps what it just wrote or read.
//
// It runs at most once an hour (the time of the last run is in TRIM_STAMP inside the cache), never
// on CI (CI=true; runners start from a restored cache), and not at all with LITHE_GO_CACHE_TRIM=0.
// LITHE_GO_CACHE_LARGE_BUDGET_GB changes the budget. Any failure is reported and ignored, because
// trimming must never stop a build.
//
// Reasons and measurements:
// .agents/notes/implemented/process/2026-12-02-bounded-go-build-cache-and-link-debuginfo.md
import { readdir, readFile, stat, unlink, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

export const LARGE_ENTRY_BYTES = 32 * 1024 * 1024;
export const DEFAULT_BUDGET_BYTES = 16 * 1024 * 1024 * 1024;
export const PROTECT_MS = 60 * 60 * 1000;
export const INTERVAL_MS = 60 * 60 * 1000;
export const TRIM_STAMP = 'lithe-large-entry-trim.txt';

const SUBDIRECTORY = /^[0-9a-f]{2}$/;
// Go names an output file by its 64-hex-digit output ID with the suffix -d.
const OUTPUT_FILE = /^[0-9a-f]{64}-d$/;

// Lists the cached output files of at least minBytes with their size and modification time.
export async function listLargeEntries(cacheDir, minBytes = LARGE_ENTRY_BYTES) {
  const entries = [];
  for (const subdirectory of await readdir(cacheDir)) {
    if (!SUBDIRECTORY.test(subdirectory)) continue;
    const directory = path.join(cacheDir, subdirectory);
    let names;
    try {
      names = await readdir(directory);
    } catch {
      continue;
    }
    for (const name of names) {
      if (!OUTPUT_FILE.test(name)) continue;
      const file = path.join(directory, name);
      let info;
      try {
        info = await stat(file);
      } catch {
        continue; // Another trim or Go itself removed it meanwhile.
      }
      if (info.isFile() && info.size >= minBytes) {
        entries.push({ file, size: info.size, mtimeMs: info.mtimeMs });
      }
    }
  }
  return entries;
}

// Chooses the entries to delete: the most recently used ones are kept until the budget is used up,
// and entries used within protectMs of nowMs are always kept.
export function chooseEntriesToDelete(entries, { budgetBytes, nowMs, protectMs = PROTECT_MS }) {
  const newestFirst = [...entries].sort((a, b) => b.mtimeMs - a.mtimeMs);
  const remove = [];
  let kept = 0;
  for (const entry of newestFirst) {
    if (nowMs - entry.mtimeMs < protectMs || kept + entry.size <= budgetBytes) {
      kept += entry.size;
    } else {
      remove.push(entry);
    }
  }
  return { remove, keptBytes: kept };
}

export async function trimLargeEntries(cacheDir, { budgetBytes, nowMs, minBytes, protectMs } = {}) {
  const entries = await listLargeEntries(cacheDir, minBytes);
  const { remove, keptBytes } = chooseEntriesToDelete(entries, {
    budgetBytes: budgetBytes ?? DEFAULT_BUDGET_BYTES,
    nowMs: nowMs ?? Date.now(),
    protectMs,
  });
  let removedBytes = 0;
  let removed = 0;
  for (const entry of remove) {
    try {
      await unlink(entry.file);
      removedBytes += entry.size;
      removed += 1;
    } catch (error) {
      if (error.code !== 'ENOENT') throw error;
    }
  }
  return { removed, removedBytes, keptBytes };
}

async function dueForTrim(cacheDir, nowMs) {
  try {
    const last = Number((await readFile(path.join(cacheDir, TRIM_STAMP), 'utf8')).trim());
    return !(Number.isFinite(last) && nowMs - last >= 0 && nowMs - last < INTERVAL_MS);
  } catch {
    return true;
  }
}

function budgetFromEnvironment(env) {
  const value = env.LITHE_GO_CACHE_LARGE_BUDGET_GB;
  if (value === undefined || value === '') return DEFAULT_BUDGET_BYTES;
  const gib = Number(value);
  if (!Number.isFinite(gib) || gib < 0) {
    throw new Error(`LITHE_GO_CACHE_LARGE_BUDGET_GB must be a number of GiB, not ${value}`);
  }
  return Math.round(gib * 1024 * 1024 * 1024);
}

const gib = (bytes) => (bytes / 1024 ** 3).toFixed(1);

async function main(argv, env) {
  const [cacheDir, ...flags] = argv;
  if (!cacheDir || flags.some((flag) => flag !== '--force')) {
    console.error('Usage: trim-go-build-cache.mjs GOCACHE [--force]');
    return 2;
  }
  if (env.LITHE_GO_CACHE_TRIM === '0' || env.CI === 'true') return 0;
  const nowMs = Date.now();
  if (!flags.includes('--force') && !(await dueForTrim(cacheDir, nowMs))) return 0;
  await writeFile(path.join(cacheDir, TRIM_STAMP), `${nowMs}\n`);
  const result = await trimLargeEntries(cacheDir, { budgetBytes: budgetFromEnvironment(env), nowMs });
  if (result.removed > 0) {
    console.error(
      `desktop-go: removed ${result.removed} least recently used Go build cache entries of 32 MiB or more ` +
        `(${gib(result.removedBytes)} GiB); ${gib(result.keptBytes)} GiB of such entries remain.`,
    );
  }
  return 0;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main(process.argv.slice(2), process.env).then(
    (code) => process.exit(code),
    (error) => {
      console.error(`desktop-go: trimming the Go build cache failed and was skipped: ${error.message}`);
      process.exit(0);
    },
  );
}
