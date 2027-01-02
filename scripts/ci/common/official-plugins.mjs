import { createHash } from 'node:crypto';
import { mkdir, mkdtemp, readFile, rename, rm, stat } from 'node:fs/promises';
import { createReadStream, createWriteStream } from 'node:fs';
import { pipeline } from 'node:stream/promises';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const release = 'https://github.com/1lck/Lithe-IDEA/releases/download/';
const refs = 'https://api.github.com/repos/1lck/Lithe-IDEA/git/matching-refs/tags/official-plugins';

async function volumes(get) {
  // Hosted runners share addresses, so an anonymous lookup can hit GitHub's rate limit.
  const token = process.env.GH_TOKEN;
  const headers = token ? { authorization: `Bearer ${token}` } : {};
  const response = await get(refs, { headers, signal: AbortSignal.timeout(30000) });
  if (!response.ok) throw Error('Official plugin tag lookup: HTTP ' + response.status);
  const tags = (await response.json()).map(({ ref }) => /^refs\/tags\/(official-plugins-[1-9][0-9]*)$/.exec(ref)?.[1]).filter(Boolean);
  if (!tags.length) throw Error('No official-plugins-N tags found');
  return tags.sort((a, b) => b.length - a.length || b.localeCompare(a));
}

async function download(get, tags, asset) {
  const signal = AbortSignal.timeout(120000);
  for (const tag of tags) {
    const response = await get(release + tag + '/' + asset, { signal });
    if (response.status !== 404) return response;
    await response.body?.cancel();
  }
  throw Error(asset + ': not found in any official plugin release');
}
const maxBytes = 512 * 1024 * 1024;

// Use the checkout's catalog and lock, never a mutable latest-version index.
export function plan(catalog, lock, target) {
  if (catalog.schemaVersion !== 1 || !/^((darwin|linux)-(amd64|arm64)|windows-amd64)$/.test(target)) throw Error('Invalid catalog or target');
  const files = new Set();
  const result = [];
  for (const item of catalog.plugins) {
    const modes = Number(Boolean(item.defaultBundled)) + Number(Boolean(item.optional)) + Number(Boolean(item.updateOnly));
    if (modes > 1) throw Error('Conflicting module distribution flags');
    if (modes === 0 || (item.target && item.target !== target)) continue;
    const { id, version, localArchive } = item;
    if (![id, version].every(v => typeof v === 'string' && /^[a-zA-Z0-9][a-zA-Z0-9._-]*$/.test(v)) ||
        typeof localArchive !== 'string' || !localArchive.split('/').every(v => /^[a-zA-Z0-9][a-zA-Z0-9._-]*$/.test(v)) || files.has(localArchive.toLowerCase())) throw Error('Invalid or duplicate module path');
    files.add(localArchive.toLowerCase());
    const asset = `${id}-${version}-${target}.zip`;
    const digest = lock[asset];
    if (typeof digest !== 'string' || !/^[a-f0-9]{64}$/.test(digest)) throw Error(`Missing or invalid SHA256 in module/official-plugins.lock.json: ${asset}`);
    result.push({ asset, digest, localArchive });
  }
  if (!result.length) throw Error(`No official plugins for ${target}`);
  return result;
}

export async function stage(entries, root, get = fetch) {
  let tags;
  await mkdir(path.dirname(root), { recursive: true });
  await mkdir(root);
  try {
    for (const { asset, digest, localArchive } of entries) {
      const file = path.join(root, localArchive);
      await mkdir(path.dirname(file), { recursive: true });
      const response = await download(get, tags ??= await volumes(get), asset);
      if (!response.ok || !response.body) throw Error(`${asset}: HTTP ${response.status}`);
      const hash = createHash('sha256');
      let size = 0;
      await pipeline(response.body, async function* (source) {
        for await (const chunk of source) {
          size += chunk.length;
          if (size > maxBytes) throw Error(`${asset}: exceeds archive limit`);
          hash.update(chunk);
          yield chunk;
        }
      }, createWriteStream(file, { flags: 'wx' }));
      if (!size || hash.digest('hex') !== digest) throw Error(`${asset}: SHA256 mismatch`);
    }
  } catch (error) {
    await rm(root, { recursive: true, force: true });
    throw error;
  }
}

// Local builds reuse only complete, digest-checked directories. The caller serializes builds
// and gives each lock and platform a separate directory. Never replace an existing directory.
export async function stageLocal(entries, root, get = fetch) {
  const existing = await stat(root).catch(error => {
    if (error.code !== 'ENOENT') throw error;
  });
  if (existing) {
    for (const { localArchive, digest } of entries) {
      const file = path.join(root, localArchive);
      const hash = createHash('sha256');
      for await (const chunk of createReadStream(file)) hash.update(chunk);
      if (hash.digest('hex') !== digest) throw Error('SHA256 mismatch. Remove the cached directory and retry: ' + root);
    }
    return;
  }
  await mkdir(path.dirname(root), { recursive: true });
  const work = await mkdtemp(root + '.part-');
  try {
    await stage(entries, path.join(work, 'packages'), get);
    await rename(path.join(work, 'packages'), root);
  } finally {
    await rm(work, { recursive: true, force: true });
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const target = process.argv[2];
  const read = async name => JSON.parse(await readFile(`module/${name}.json`, 'utf8'));
  const lock = process.argv[3] ? JSON.parse(await readFile(process.argv[3], 'utf8')) : await read('official-plugins.lock');
  const entries = plan(await read('official-plugins'), lock, target);
  if (process.argv[4]) await stageLocal(entries, process.argv[4]);
  else await stage(entries, `.artifacts/distribution/${target}`);
}
