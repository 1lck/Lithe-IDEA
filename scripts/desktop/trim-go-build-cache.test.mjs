import assert from 'node:assert/strict';
import { access, mkdir, mkdtemp, readFile, rm, truncate, utimes, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import { runProcess } from '../../.agents/skills/write-stable-tests/scripts/test-timing-lib.mjs';
import { chooseEntriesToDelete, TRIM_STAMP, trimLargeEntries } from './trim-go-build-cache.mjs';

const script = path.join(path.dirname(fileURLToPath(import.meta.url)), 'trim-go-build-cache.mjs');
const MiB = 1024 * 1024;
const HOUR = 60 * 60 * 1000;
const NOW = Date.UTC(2026, 11, 2, 12, 0, 0);

async function withCache(body) {
  const cacheDir = await mkdtemp(path.join(os.tmpdir(), 'lithe go-cache-trim-'));
  try {
    await body(cacheDir);
  } finally {
    await rm(cacheDir, { recursive: true, force: true });
  }
}

// Writes a sparse cache file of the given size, last used ageMs before baseMs.
async function cacheFile(cacheDir, name, size, ageMs, baseMs = NOW) {
  const directory = path.join(cacheDir, name.slice(0, 2));
  await mkdir(directory, { recursive: true });
  const file = path.join(directory, name);
  await writeFile(file, '');
  await truncate(file, size);
  const seconds = (baseMs - ageMs) / 1000;
  await utimes(file, seconds, seconds);
  return file;
}

const id = (digit) => digit.repeat(64);
const exists = (file) => access(file).then(() => true, () => false);

test('keeps the most recently used entries within the budget', () => {
  const entries = [
    { file: 'old', size: 40, mtimeMs: NOW - 5 * HOUR },
    { file: 'newest', size: 40, mtimeMs: NOW - 2 * HOUR },
    { file: 'middle', size: 40, mtimeMs: NOW - 3 * HOUR },
  ];
  const { remove, keptBytes } = chooseEntriesToDelete(entries, { budgetBytes: 100, nowMs: NOW });
  assert.deepEqual(remove.map((entry) => entry.file), ['old']);
  assert.equal(keptBytes, 80);
});

test('never removes an entry used within the last hour, even over the budget', () => {
  const entries = [
    { file: 'recent', size: 80, mtimeMs: NOW - HOUR / 2 },
    { file: 'just-written', size: 80, mtimeMs: NOW },
  ];
  const { remove, keptBytes } = chooseEntriesToDelete(entries, { budgetBytes: 100, nowMs: NOW });
  assert.deepEqual(remove, []);
  assert.equal(keptBytes, 160);
});

test('removes only large output files beyond the budget', async () => {
  await withCache(async (cacheDir) => {
    const newest = await cacheFile(cacheDir, `${id('a')}-d`, 40 * MiB, 2 * HOUR);
    const oldest = await cacheFile(cacheDir, `${id('b')}-d`, 40 * MiB, 50 * HOUR);
    const small = await cacheFile(cacheDir, `${id('c')}-d`, 1 * MiB, 90 * HOUR);
    const action = await cacheFile(cacheDir, `${id('d')}-a`, 40 * MiB, 90 * HOUR);
    await writeFile(path.join(cacheDir, 'README'), 'not a cache entry\n');

    const result = await trimLargeEntries(cacheDir, { budgetBytes: 50 * MiB, nowMs: NOW });

    assert.deepEqual(result, { removed: 1, removedBytes: 40 * MiB, keptBytes: 40 * MiB });
    assert.equal(await exists(oldest), false);
    assert.equal(await exists(newest), true);
    assert.equal(await exists(small), true, 'entries under 32 MiB are left to Go');
    assert.equal(await exists(action), true, 'action entries are not outputs');
  });
});

test('the command honours LITHE_GO_CACHE_TRIM=0, CI and the hourly interval', async () => {
  await withCache(async (cacheDir) => {
    // The command uses the real clock, so this entry's age is relative to it.
    const old = await cacheFile(cacheDir, `${id('e')}-d`, 40 * MiB, 50 * HOUR, Date.now());
    const env = { ...process.env, LITHE_GO_CACHE_LARGE_BUDGET_GB: '0' };
    delete env.CI;
    delete env.LITHE_GO_CACHE_TRIM;
    async function trim(extraEnv, ...flags) {
      const result = await runProcess({
        command: process.execPath,
        args: [script, cacheDir, ...flags],
        env: { ...env, ...extraEnv },
        timeoutMs: 30_000,
        maxCapturedBytes: 64 * 1024,
      });
      assert.equal(result.timedOut, false, `trim timed out: ${result.stderr}`);
      assert.equal(result.code, 0, result.stderr);
      return result.stderr;
    }

    await trim({ LITHE_GO_CACHE_TRIM: '0' });
    await trim({ CI: 'true' });
    assert.equal(await exists(old), true);

    // A trim that ran moments ago postpones the next one for an hour.
    await writeFile(path.join(cacheDir, TRIM_STAMP), `${Date.now()}\n`);
    await trim({});
    assert.equal(await exists(old), true);

    const output = await trim({}, '--force');
    assert.equal(await exists(old), false);
    assert.match(output, /removed 1 least recently used/);
    assert.match(await readFile(path.join(cacheDir, TRIM_STAMP), 'utf8'), /^\d+\n$/);
  });
});
