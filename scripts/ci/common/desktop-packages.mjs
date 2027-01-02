// Shared by Desktop Release and AutoBuild: target matrix, formats and download inventory.
import { createHash } from 'node:crypto';
import { createReadStream } from 'node:fs';
import { readdir, readFile, stat } from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

export const packageTargets = [
  { os: 'darwin', arch: 'arm64', runner: 'ubuntu-24.04', 'rust-target': 'aarch64-apple-darwin' },
  { os: 'darwin', arch: 'amd64', runner: 'ubuntu-24.04', 'rust-target': 'x86_64-apple-darwin' },
  { os: 'windows', arch: 'amd64', runner: 'ubuntu-24.04', 'rust-target': 'x86_64-pc-windows-gnu' },
  { os: 'linux', arch: 'amd64', runner: 'ubuntu-22.04', 'rust-target': 'x86_64-unknown-linux-gnu' },
  { os: 'linux', arch: 'arm64', runner: 'ubuntu-22.04-arm', 'rust-target': 'aarch64-unknown-linux-gnu' },
];

// Each target runs as its own workflow matrix job so macOS arm64 and amd64 package in parallel.
// Naming systems keeps only their targets: Windows is a separate job that also waits for its Core.
export function packageMatrix(...systems) {
  for (const os of systems) {
    if (!packageTargets.some((entry) => entry.os === os)) throw new Error(`Unsupported desktop package system ${os}`);
  }
  return packageTargets.filter((entry) => systems.length === 0 || systems.includes(entry.os)).map((entry) => ({
    os: entry.os,
    arch: entry.arch,
    arches: entry.arch,
    runner: entry.runner,
    'rust-target': entry['rust-target'],
  }));
}

function target(os, arch) {
  const found = packageTargets.find((entry) => entry.os === os && entry.arch === arch);
  if (!found) throw new Error(`Unsupported desktop package target ${os}/${arch}`);
  return found;
}

export function packageFormats(os, arch) {
  target(os, arch);
  return { darwin: 'app,zip,dmg', windows: 'nsis,zip', linux: 'tar.gz' }[os];
}

export function packageNames(version, os, arch) {
  if (!/^\d+\.\d+\.\d+(?:-autobuild\.\d{14})?$/.test(version)) throw new Error('Invalid desktop package version');
  if (os === undefined && arch === undefined) {
    return packageTargets.flatMap((entry) => packageNames(version, entry.os, entry.arch));
  }
  target(os, arch);
  const stem = `lithe-${version}-${os}-${arch}`;
  switch (os) {
    case 'darwin': return [`${stem}.dmg`, `${stem}.zip`];
    case 'windows': return [`${stem}-setup.exe`, `${stem}.zip`];
    case 'linux': return [`${stem}.tar.gz`];
  }
}

// Validate the flat download directory before any publication side effects. Hash streams keep
// memory bounded even when all five targets' large packages are present on the publisher.
export async function verifyPackages(version, directory) {
  const names = packageNames(version);
  const expected = new Set(names.flatMap((name) => [name, `${name}.sha256`]));
  const entries = await readdir(directory, { withFileTypes: true });
  for (const entry of entries) {
    if (!entry.isFile() || !expected.has(entry.name)) throw new Error(`Unexpected artifact: ${entry.name}`);
  }
  for (const name of expected) {
    if (!entries.some((entry) => entry.name === name)) throw new Error(`Missing artifact: ${name}`);
  }
  for (const name of names) {
    const file = path.join(directory, name);
    if ((await stat(file)).size === 0) throw new Error(`Empty artifact: ${name}`);
    const checksum = await readFile(`${file}.sha256`, 'utf8');
    const match = checksum.match(/^([a-f0-9]{64}) [ *]([^\r\n]+)\r?\n?$/i);
    if (!match || match[2] !== name) throw new Error(`Invalid checksum file: ${name}.sha256`);
    const hash = createHash('sha256');
    for await (const bytes of createReadStream(file)) hash.update(bytes);
    if (hash.digest('hex') !== match[1].toLowerCase()) throw new Error(`Checksum mismatch: ${name}`);
  }
}

async function main([command, ...args]) {
  switch (command) {
    case 'matrix': console.log(JSON.stringify({ include: packageMatrix(...args) })); break;
    case 'targets': console.log(packageTargets.map(({ os, arch }) => os + '-' + arch).join('\n')); break;
    case 'formats': console.log(packageFormats(...args)); break;
    case 'names': console.log(packageNames(...args).join('\n')); break;
    case 'verify': await verifyPackages(...args); console.log('Verified all 8 desktop packages and 8 checksums.'); break;
    default: throw new Error('Usage: desktop-packages.mjs matrix [OS...] | targets | formats OS ARCH | names VERSION [OS ARCH] | verify VERSION DIR');
  }
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main(process.argv.slice(2)).catch((error) => { console.error(error.message); process.exitCode = 1; });
}
