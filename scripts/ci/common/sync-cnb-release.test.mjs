import assert from 'node:assert/strict';
import http from 'node:http';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { compareSemverDesc, parseArgs, parsePrefixedSemver, run } from './sync-cnb-release.mjs';

function startMockCNB({ failFirstUpload = false, requireExistingTag = false } = {}) {
  const releases = new Map();
  const gitTags = new Set();
  let nextId = 1;
  let uploadPutCount = 0;
  const events = [];

  const server = http.createServer(async (req, res) => {
    const url = new URL(req.url, 'http://127.0.0.1');
    const chunks = [];
    for await (const chunk of req) chunks.push(chunk);
    const rawBody = Buffer.concat(chunks);

    if (url.pathname.startsWith('/upload/')) {
      const [, , tag, name] = url.pathname.split('/');
      uploadPutCount++;
      events.push(`PUT ${tag}/${name} attempt=${uploadPutCount}`);
      if (failFirstUpload && uploadPutCount === 1) {
        res.writeHead(502);
        res.end('bad gateway');
        return;
      }
      const rel = releases.get(tag);
      const existing = rel.assets.find((a) => a.name === name);
      if (existing) {
        existing.content = rawBody.toString('utf8');
      } else {
        rel.assets.push({ id: `asset-${rel.assets.length + 1}`, name, content: rawBody.toString('utf8') });
      }
      res.writeHead(200);
      res.end('ok');
      return;
    }

    if (req.headers.authorization !== 'Bearer secret-cnb-token') {
      res.writeHead(401);
      res.end('unauthorized');
      return;
    }

    if (url.pathname === '/lithe-idea/Lithe-IDEA/-/git/tags' && req.method === 'POST') {
      const body = JSON.parse(rawBody.toString('utf8'));
      gitTags.add(`${body.name}@${body.target}`);
      events.push(`POST git tag ${body.name}@${body.target}`);
      res.writeHead(201, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify(body));
      return;
    }

    const prefix = '/lithe-idea/Lithe-IDEA/-/releases';
    if (url.pathname === prefix && req.method === 'GET') {
      const page = Number(url.searchParams.get('page') || '1');
      const items = page === 1 ? [...releases.values()] : [];
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify(items));
      return;
    }

    if (url.pathname === prefix && req.method === 'POST') {
      const body = JSON.parse(rawBody.toString('utf8'));
      if (requireExistingTag && !gitTags.has(`${body.tag_name}@${body.target_commitish}`)) {
        res.writeHead(422, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ errcode: 422, errmsg: 'tag not found' }));
        return;
      }
      const rel = { id: `rel-${nextId++}`, ...body, assets: [] };
      releases.set(body.tag_name, rel);
      events.push(`POST release ${body.tag_name}`);
      res.writeHead(201, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify(rel));
      return;
    }

    if (url.pathname.startsWith(`${prefix}/tags/`) && req.method === 'GET') {
      const tag = decodeURIComponent(url.pathname.slice(`${prefix}/tags/`.length));
      const rel = releases.get(tag);
      if (!rel) {
        res.writeHead(404);
        res.end('not found');
        return;
      }
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify(rel));
      return;
    }

    const matchRel = new RegExp(`^${prefix}/([^/]+)$`).exec(url.pathname);
    if (matchRel && req.method === 'PATCH') {
      const id = decodeURIComponent(matchRel[1]);
      const rel = [...releases.values()].find((r) => r.id === id);
      Object.assign(rel, JSON.parse(rawBody.toString('utf8')));
      events.push(`PATCH release ${rel.tag_name}`);
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify(rel));
      return;
    }

    if (matchRel && req.method === 'DELETE') {
      const id = decodeURIComponent(matchRel[1]);
      for (const [tag, rel] of releases) {
        if (rel.id === id) {
          releases.delete(tag);
          events.push(`DELETE release ${tag}`);
          break;
        }
      }
      res.writeHead(200);
      res.end('{}');
      return;
    }

    const matchUploadUrl = new RegExp(`^${prefix}/([^/]+)/asset-upload-url$`).exec(url.pathname);
    if (matchUploadUrl && req.method === 'POST') {
      const id = decodeURIComponent(matchUploadUrl[1]);
      const rel = [...releases.values()].find((r) => r.id === id);
      const body = JSON.parse(rawBody.toString('utf8'));
      const base = `http://127.0.0.1:${server.address().port}`;
      res.writeHead(201, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({
        upload_url: `${base}/upload/${rel.tag_name}/${body.asset_name}`,
        verify_url: `${base}${prefix}/${id}/asset-upload-confirmation/tok/${body.asset_name}`,
      }));
      return;
    }

    const matchConfirm = new RegExp(`^${prefix}/([^/]+)/asset-upload-confirmation/tok/(.+)$`).exec(url.pathname);
    if (matchConfirm && req.method === 'POST') {
      events.push(`CONFIRM ${matchConfirm[2]} ttl=${url.searchParams.get('ttl')}`);
      res.writeHead(200);
      res.end('{}');
      return;
    }

    const matchDelAsset = new RegExp(`^${prefix}/([^/]+)/assets/([^/]+)$`).exec(url.pathname);
    if (matchDelAsset && req.method === 'DELETE') {
      const id = decodeURIComponent(matchDelAsset[1]);
      const assetId = decodeURIComponent(matchDelAsset[2]);
      const rel = [...releases.values()].find((r) => r.id === id);
      rel.assets = rel.assets.filter((a) => a.id !== assetId);
      events.push(`DELETE asset ${assetId}`);
      res.writeHead(200);
      res.end('{}');
      return;
    }

    res.writeHead(404);
    res.end(`unhandled ${req.method} ${url.pathname}`);
  });

  return new Promise((resolve) => {
    server.listen(0, '127.0.0.1', () => {
      const baseUrl = `http://127.0.0.1:${server.address().port}`;
      resolve({
        baseUrl,
        releases,
        events,
        close: () => new Promise((done) => server.close(done)),
      });
    });
  });
}

test('parsePrefixedSemver and compareSemverDesc order 0.8.10 above 0.8.9', () => {
  const tags = ['desktop-v0.8.9', 'desktop-v0.8.10', 'desktop-v0.8.2', 'desktop-AutoBuild'];
  const parsed = tags
    .map((t) => ({ t, v: parsePrefixedSemver(t, 'desktop-v') }))
    .filter((x) => x.v !== null)
    .sort((a, b) => compareSemverDesc(a.v, b.v))
    .map((x) => x.t);
  assert.deepEqual(parsed, ['desktop-v0.8.10', 'desktop-v0.8.9', 'desktop-v0.8.2']);
});

test('sync-cnb-release creates/updates release, retries transient 502, prunes stale assets and old releases', { timeout: 30000 }, async () => {
  const mock = await startMockCNB({ failFirstUpload: true });
  const dir = await mkdtemp(path.join(os.tmpdir(), 'cnb-sync-test-'));
  const prevEnv = { ...process.env };
  try {
    process.env.CNB_TOKEN = 'secret-cnb-token';
    process.env.CNB_API_BASE = mock.baseUrl;

    const f1 = path.join(dir, 'app-0.8.9.zip');
    const f2 = path.join(dir, 'old.zip');
    await writeFile(f1, 'v0.8.9');
    await writeFile(f2, 'stale');

    // Create 0.8.8, 0.8.9, 0.8.10, and stale asset on 0.8.10
    await run([
      '--repo', 'lithe-idea/Lithe-IDEA', '--tag', 'desktop-v0.8.8',
      '--notes', 'old', '--skip-git-push', '--files', f2,
    ]);
    await run([
      '--repo', 'lithe-idea/Lithe-IDEA', '--tag', 'desktop-v0.8.9',
      '--notes', 'base', '--skip-git-push', '--files', f1,
    ]);
    await run([
      '--repo', 'lithe-idea/Lithe-IDEA', '--tag', 'desktop-v0.8.10',
      '--notes', 'pre-existing', '--skip-git-push', '--files', f2,
    ]);

    const f3 = path.join(dir, 'app-0.8.11.zip');
    await writeFile(f3, 'v0.8.11');
    // Update desktop-v0.8.10 with f3, prune stale f2, and prune desktop-v* keeping 1 + protecting 0.8.9.
    await run([
      '--repo', 'lithe-idea/Lithe-IDEA', '--tag', 'desktop-v0.8.10',
      '--title', 'Lithe Desktop 0.8.10', '--notes', 'updated',
      '--prerelease', 'false', '--make-latest', 'true',
      '--skip-git-push', '--prune-assets',
      '--prune-releases-prefix', 'desktop-v', '--keep-releases', '1',
      '--protect-tag', 'desktop-v0.8.9',
      '--files', f3,
    ]);

    assert.equal(mock.releases.has('desktop-v0.8.8'), false);
    assert.equal(mock.releases.has('desktop-v0.8.9'), true);
    assert.equal(mock.releases.has('desktop-v0.8.10'), true);
    assert.deepEqual(
      mock.releases.get('desktop-v0.8.10').assets.map((a) => a.name),
      ['app-0.8.11.zip'],
    );
    assert.ok(mock.events.some((e) => e.includes('PUT desktop-v0.8.8/old.zip attempt=2')));
    assert.ok(mock.events.includes('CONFIRM app-0.8.11.zip ttl=0'));
  } finally {
    process.env = prevEnv;
    await rm(dir, { recursive: true, force: true });
    await mock.close();
  }
});

test('sync-cnb-release fails cleanly without CNB_TOKEN and parses options', async () => {
  const prev = process.env.CNB_TOKEN;
  delete process.env.CNB_TOKEN;
  try {
    await assert.rejects(
      () => run(['--repo', 'lithe-idea/Lithe-IDEA', '--tag', 'desktop-v0.9.0']),
      /CNB_TOKEN is not set/,
    );
    const parsed = parseArgs(['--repo', 'a/b', '--tag', 't', '--ensure-mirror-repo', '--target-commitish', 'main', '--files', 'x', 'y', '--prune-assets']);
    assert.deepEqual(parsed.files, ['x', 'y']);
    assert.equal(parsed.pruneAssets, true);
    assert.equal(parsed.ensureMirrorRepo, true);
    assert.equal(parsed.targetCommitish, 'main');
  } finally {
    if (prev !== undefined) process.env.CNB_TOKEN = prev;
  }
});

test('sync-cnb-release passes target_commitish and falls back to POST git tag on 422', async () => {
  const mock = await startMockCNB({ requireExistingTag: true });
  const dir = await mkdtemp(path.join(os.tmpdir(), 'cnb-tag-fallback-'));
  const prevEnv = { ...process.env };
  try {
    process.env.CNB_TOKEN = 'secret-cnb-token';
    process.env.CNB_API_BASE = mock.baseUrl;
    const f1 = path.join(dir, 'feed.json');
    await writeFile(f1, '{}');

    await run([
      '--repo', 'lithe-idea/Lithe-IDEA', '--tag', 'desktop-update-feed',
      '--notes', 'feed', '--skip-git-push', '--files', f1,
    ]);
    assert.ok(mock.events.includes('POST git tag desktop-update-feed@main'));
    assert.equal(mock.releases.get('desktop-update-feed').target_commitish, 'main');
  } finally {
    process.env = prevEnv;
    await rm(dir, { recursive: true, force: true });
    await mock.close();
  }
});
