import { createHash, createPublicKey, verify } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';
import { packageNames } from '../common/desktop-packages.mjs';

const pattern = /^(\d+)\.(\d+)\.(\d+)-autobuild\.(\d{14})$/;
const publicPrefix = Buffer.from('302a300506032b6570032100', 'hex');

export function compareBuilds(a, b) {
  const parts = (v) => {
    const match = pattern.exec(v);
    if (!match) throw new Error(`Invalid AutoBuild version: ${v}`);
    return match.slice(1).map(BigInt);
  };
  const left = parts(a), right = parts(b);
  for (let i = 0; i < left.length; i++) {
    if (left[i] < right[i]) return -1;
    if (left[i] > right[i]) return 1;
  }
  return 0;
}

export function verifyFeed(bytes, signature, keys) {
  const valid = keys.split(',').some((value) => {
    const raw = Buffer.from(value.trim(), /^[a-f\d]{64}$/i.test(value.trim()) ? 'hex' : 'base64');
    if (raw.length !== 32) return false;
    const key = createPublicKey({ key: Buffer.concat([publicPrefix, raw]), format: 'der', type: 'spki' });
    return verify(null, bytes, key, Buffer.from(signature.trim(), 'base64'));
  });
  if (!valid) throw new Error('Invalid AutoBuild feed signature');
  const feed = JSON.parse(bytes);
  if (feed.app !== 'app.lithe.viva' || feed.channel !== 'autobuild' || !pattern.test(feed.latest?.version)) {
    throw new Error('Unexpected AutoBuild feed identity');
  }
  return feed;
}

async function download(url, optional = false) {
  const res = await fetch(url, { signal: AbortSignal.timeout(30000) });
  if (optional && res.status === 404) return null;
  if (!res.ok) throw new Error(`HTTP ${res.status} reading ${url}`);
  return Buffer.from(await res.arrayBuffer());
}

// Content-addressed copies of both files are uploaded with the packages before replacing the
// fixed JSON/signature pair. A failed multi-file upload can be retried using the same
// trusted bytes. A modified manifest has no valid signature at either location.
export async function remoteFeed(base, keys, recover, get = download) {
  const url = `${base}/desktop-update-feed/autobuild.json`;
  let body = await get(url, true);
  let sig = await get(url + '.sig', true);
  if (!body && !sig) return null;
  const hash = (bytes) => createHash('sha256').update(bytes).digest('hex');
  const backup = (name) => get(`${base}/desktop-AutoBuild/${name}`);
  if (!body) {
    if (!recover) throw new Error('AutoBuild feed has no manifest');
    body = await backup(`autobuild-${hash(sig)}.json`);
  }
  const signatureName = `autobuild-${hash(body)}.sig`;
  const result = () => ({
    feed: verifyFeed(body, sig.toString(), keys),
    receipts: [signatureName, `autobuild-${hash(sig)}.json`],
  });
  if (sig) {
    try { return result(); }
    catch (err) { if (!recover) throw err; }
  }
  if (!recover) throw new Error('AutoBuild feed has no valid signature');
  sig = await backup(signatureName);
  return result();
}

// A retry may fill missing files, but cannot replace different bytes under an existing version.
export async function missingPackages(assets, version, directory) {
  const missing = [];
  for (const asset of assets) {
    const match = /^lithe-(\d+\.\d+\.\d+-autobuild\.\d{14})-/.exec(asset.name);
    if (match && compareBuilds(match[1], version) > 0) throw new Error('A newer AutoBuild is already on the rolling release');
  }
  for (const name of packageNames(version)) {
    const hashFile = await readFile(`${directory}/${name}.sha256`);
    for (const [assetName, hash] of [[name, hashFile.toString().split(' ')[0]],
      [name + '.sha256', createHash('sha256').update(hashFile).digest('hex')]]) {
      const existing = assets.find((asset) => asset.name === assetName);
      if (!existing) missing.push(assetName);
      else if (existing.digest !== 'sha256:' + hash) throw new Error('Published asset differs: ' + assetName);
    }
  }
  return missing;
}

async function main([command, ...args]) {
  const keys = process.env.LITHE_UPDATE_PUBLIC_KEYS || '';
  switch (command) {
    case 'protect': {
      const [version, base] = args;
      const state = await remoteFeed(base, keys, true);
      if (!state) break;
      const { latest } = state.feed;
      if (compareBuilds(latest.version, version) > 0) throw new Error('The feed already offers a newer version');
      const names = new Set(state.receipts);
      for (const pkg of packageNames(latest.version)) {
        names.add(pkg);
        names.add(pkg + '.sha256');
      }
      for (const asset of latest.assets) {
        for (const patch of asset.patches || []) {
          names.add(decodeURIComponent(new URL(patch.url).pathname.split('/').pop()));
          // Re-signing the same build still needs the original archive and its checksum.
          const old = decodeURIComponent(new URL(asset.url).pathname.split('/').pop()).replace(latest.version, patch.from_version);
          names.add(old);
          names.add(old + '.sha256');
        }
      }
      console.log([...names].join('\n'));
      break;
    }
    case 'current': {
      const feed = await remoteFeed(args[0], keys, true);
      if (feed) process.stdout.write(JSON.stringify(feed.feed));
      break;
    }
    case 'complete': {
      const [commit, ...bases] = args;
      for (const base of bases) {
        const feed = await remoteFeed(base, keys, false);
        if (!feed || !feed.feed.latest.notes_url.endsWith('/commit/' + commit)) return;
      }
      console.log('complete');
      break;
    }
    case 'verify': {
      const [file, version] = args;
      const feed = verifyFeed(await readFile(file), await readFile(file + '.sig', 'utf8'), keys);
      if (feed.latest.version !== version) throw new Error('Signed feed version differs from package version');
      break;
    }
    // Asset names include the build identity, even before a new feed is available.
    case 'check-upload': {
      const [file, version, directory] = args;
      const { assets } = JSON.parse(await readFile(file));
      for (const name of await missingPackages(assets, version, directory)) console.log(name);
      break;
    }
    default: throw new Error('Unknown feed operation: ' + command);
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main(process.argv.slice(2)).catch((error) => { console.error(error.message); process.exitCode = 1; });
}
