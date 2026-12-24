import { createHash } from 'node:crypto';
import { mkdir, readFile, rm } from 'node:fs/promises';
import { createReadStream, createWriteStream, existsSync } from 'node:fs';
import { pipeline } from 'node:stream/promises';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const release = 'https://github.com/1lck/Lithe-IDEA/releases/download/';
const refs = 'https://api.github.com/repos/1lck/Lithe-IDEA/git/matching-refs/tags/official-plugins';

async function volumes(get) {
  const response = await get(refs, { signal: AbortSignal.timeout(30000) });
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
    if ((!item.defaultBundled && !item.updateOnly) || (item.target && item.target !== target)) continue;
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

export async function stage(entries, root, get = fetch, signed) {
  let tags;
  await mkdir(path.dirname(root), { recursive: true });
  await mkdir(root);
  try {
    for (const { asset, digest, localArchive } of entries) {
      const file = path.join(root, localArchive);
      await mkdir(path.dirname(file), { recursive: true });
      const local = signed && path.join(signed, asset);
      const response = local && existsSync(local)
        ? { ok: true, body: createReadStream(local) }
        : await download(get, tags ??= await volumes(get), asset);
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

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const target = process.argv[2];
  const read = async name => JSON.parse(await readFile(`module/${name}.json`, 'utf8'));
  const signed = process.argv[3];
  const lock = signed ? JSON.parse(await readFile(path.join(signed, 'official-plugins.lock.json'), 'utf8')) : await read('official-plugins.lock');
  const entries = plan(await read('official-plugins'), lock, target);
  await stage(entries, `.artifacts/distribution/${target}`, fetch, signed);
}
