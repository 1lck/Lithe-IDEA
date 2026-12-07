import assert from 'node:assert/strict';
import { createHash, generateKeyPairSync, sign } from 'node:crypto';
import test from 'node:test';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { compareBuilds, missingPackages, remoteFeed, verifyFeed } from './feed-state.mjs';
import { packageNames } from '../common/desktop-packages.mjs';

const version = '0.8.27-autobuild.20261206090000';
const { privateKey, publicKey } = generateKeyPairSync('ed25519');
const key = publicKey.export({ format: 'jwk' }).x;
const body = Buffer.from(JSON.stringify({ app: 'app.lithe.viva', channel: 'autobuild', latest: { version } }));
const signature = Buffer.from(sign(null, body, privateKey).toString('base64'));
const hash = (bytes) => createHash('sha256').update(bytes).digest('hex');
const base = 'https://updates.example.test';
const feedURL = base + '/desktop-update-feed/autobuild.json';
const rolling = base + '/desktop-AutoBuild/autobuild-';

test('two builds of the same base have ordered identities and distinct native package names', () => {
  const later = version.replace('090000', '100000');
  assert.equal(compareBuilds(version, later), -1);
  assert.equal(compareBuilds(later, version), 1);
  assert.equal(compareBuilds(version, version), 0);
  assert.throws(() => compareBuilds('0.8.27', version));
  assert.deepEqual(packageNames(version, 'linux', 'arm64'), [
    'lithe_0.8.27~autobuild.20261206090000_arm64.deb',
    'lithe-0.8.27~autobuild.20261206090000-1.aarch64.rpm',
    'lithe-0.8.27-autobuild.20261206090000-linux-arm64.tar.gz',
  ]);
});

test('verification covers the exact bytes, trusted key, application and channel', () => {
  assert.equal(verifyFeed(body, signature.toString(), key).latest.version, version);
  assert.throws(() => verifyFeed(Buffer.concat([body, Buffer.from(' ')]), signature.toString(), key));
  assert.throws(() => verifyFeed(body, signature.toString(), Buffer.alloc(32).toString('base64')));
  const stable = Buffer.from(body.toString().replace('"autobuild"', '"stable"'));
  assert.throws(() => verifyFeed(stable, sign(null, stable, privateKey).toString('base64'), key));
});

for (const missing of ['json', 'sig', 'mismatched-sig']) {
  test('publication retry verifies the saved counterpart after ' + missing, async () => {
    const files = new Map([[feedURL, body], [feedURL + '.sig', signature],
      [rolling + hash(body) + '.sig', signature], [rolling + hash(signature) + '.json', body]]);
    if (missing === 'mismatched-sig') files.set(feedURL + '.sig', Buffer.from('wrong'));
    else files.delete(missing === 'json' ? feedURL : feedURL + '.sig');
    const read = async (name, optional) => {
      if (files.has(name)) return files.get(name);
      if (optional) return null;
      throw new Error('Missing backup');
    };
    await assert.rejects(remoteFeed(base, key, false, read));
    assert.equal((await remoteFeed(base, key, true, read)).feed.latest.version, version);
    files.set(rolling + hash(signature) + '.json', Buffer.from('damaged'));
    files.set(rolling + hash(body) + '.sig', Buffer.from('damaged'));
    await assert.rejects(remoteFeed(base, key, true, read));
  });
}

test('an interrupted package upload resumes without replacing published bytes or moving backwards', async (t) => {
  const dir = await mkdtemp(path.join(os.tmpdir(), 'lithe-autobuild-'));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const names = packageNames(version);
  for (const name of names) await writeFile(path.join(dir, name + '.sha256'), hash(name) + '  ' + name + '\n');
  const uploaded = { name: names[0], digest: 'sha256:' + hash(names[0]) };
  const remaining = await missingPackages([uploaded], version, dir);
  assert.equal(remaining.length, names.length * 2 - 1);
  assert.ok(!remaining.includes(uploaded.name));
  await assert.rejects(missingPackages([{ ...uploaded, digest: 'sha256:' + '0'.repeat(64) }], version, dir), /differs/);
  const newer = { name: uploaded.name.replace(version, version.replace('090000', '100000')) };
  await assert.rejects(missingPackages([newer], version, dir), /newer/);
});
