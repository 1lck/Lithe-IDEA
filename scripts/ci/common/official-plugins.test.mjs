import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { mkdtemp, readFile, rm, stat, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { plan, stage, stageLocal } from './official-plugins.mjs';

const item = { id: 'dev.lithe.test.one', version: '1.0.0', localArchive: 'one/dist/package', target: 'darwin-arm64', defaultBundled: true };
const catalog = { schemaVersion: 1, plugins: [item, { ...item, target: 'linux-amd64' }] };
const name = 'dev.lithe.test.one-1.0.0-darwin-arm64.zip';
const digest = createHash('sha256').update('fixture').digest('hex');
const lock = { [name]: digest, [name.replace('1.0.0', '2.0.0')]: '0'.repeat(64) };

test('checkout selects one exact platform and version, not latest', async t => {
  const entries = plan(catalog, lock, item.target);
  assert.deepEqual(entries, [{ asset: name, digest, localArchive: item.localArchive }]);
  const dir = await mkdtemp(path.join(tmpdir(), 'plugin-release-'));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const root = path.join(dir, 'stage');
  const calls = [];
  function mock(body, status = 200) {
    return async url => {
      if (url === 'https://api.github.com/repos/1lck/Lithe-IDEA/git/matching-refs/tags/official-plugins') {
        return Response.json(['2', '10', '0', '1-test', 'beta'].map(n => ({ ref: `refs/tags/official-plugins-${n}` })));
      }
      calls.push(url);
      if (url.endsWith(`/official-plugins-10/${name}`)) return new Response(null, { status: 404 });
      assert.equal(url, `https://github.com/1lck/Lithe-IDEA/releases/download/official-plugins-2/${name}`);
      return new Response(body, { status });
    };
  }
  await assert.rejects(stage(entries, root, mock('wrong')), /SHA256 mismatch/);
  await assert.rejects(stat(root), { code: 'ENOENT' });
  await assert.rejects(stage(entries, root, mock('', 503)), /HTTP 503/);
  await assert.rejects(stage(entries, root, mock('', 404)), /not found/);
  calls.length = 0;
  await stage(entries, root, mock('fixture'));
  assert.equal(calls.length, 2);
  assert.ok(calls[0].endsWith(`/official-plugins-10/${name}`));
  assert.equal(await readFile(path.join(root, item.localArchive), 'utf8'), 'fixture');
});

test('local packaging rechecks cached archives and never publishes an incomplete cache', async t => {
  const entries = plan(catalog, lock, item.target);
  const dir = await mkdtemp(path.join(tmpdir(), 'plugin-cache-'));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const root = path.join(dir, item.target);
  const download = body => async url => url.endsWith(name)
    ? new Response(body)
    : Response.json([{ ref: 'refs/tags/official-plugins-1' }]);
  await assert.rejects(stageLocal(entries, root, download('broken')), /SHA256 mismatch/);
  await assert.rejects(stat(root), { code: 'ENOENT' });
  await stageLocal(entries, root, download('fixture'));
  const offline = () => assert.fail('cached packages must work offline');
  await stageLocal(entries, root, offline);
  await writeFile(path.join(root, item.localArchive), 'changed');
  await assert.rejects(stageLocal(entries, root, offline), /SHA256 mismatch/);
});

test('missing pin, unsafe path and wrong platform fail before downloading', () => {
  assert.throws(() => plan(catalog, {}, item.target), /SHA256/);
  assert.throws(() => plan(catalog, lock, 'windows-amd64'), /No official/);
  assert.throws(() => plan({ ...catalog, plugins: [{ ...item, localArchive: '../bad' }] }, lock, item.target), /Invalid/);
  const optional = { id: 'dev.lithe.test.opt', version: '0.2.0', localArchive: 'opt/dist/package', target: item.target, defaultBundled: false, optional: true };
  const hidden = { id: 'dev.lithe.test.hidden', version: '0.2.0', localArchive: 'hidden/dist/package', target: item.target, defaultBundled: false };
  const optAsset = 'dev.lithe.test.opt-0.2.0-darwin-arm64.zip';
  assert.deepEqual(plan({ schemaVersion: 1, plugins: [optional, hidden] }, { [optAsset]: digest }, item.target),
    [{ asset: optAsset, digest, localArchive: optional.localArchive }]);
  assert.throws(() => plan({ schemaVersion: 1, plugins: [{ ...optional, defaultBundled: true }] }, { [optAsset]: digest }, item.target), /Conflicting/);
  assert.throws(() => plan({ schemaVersion: 1, plugins: [{ ...optional, updateOnly: true }] }, { [optAsset]: digest }, item.target), /Conflicting/);
});
