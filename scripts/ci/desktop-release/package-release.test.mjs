import assert from 'node:assert/strict';
import { chmod, copyFile, mkdir, mkdtemp, readFile, rm, symlink, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { runProcess } from '../../../.agents/skills/write-stable-tests/scripts/test-timing-lib.mjs';

function syntheticGlibcElf(version, machine = 62) {
  const strings = Buffer.from(`\0libc.so.6\0${version}\0`, 'utf8');
  const phoff = 64;
  const dynOff = 64 + 2 * 56;
  const verOff = dynOff + 4 * 16;
  const strOff = verOff + 32;
  const total = strOff + strings.length;
  const base = 0x400000n;
  const buf = Buffer.alloc(total);
  buf.set([0x7f, 0x45, 0x4c, 0x46, 2, 1, 1], 0);
  buf.writeUInt16LE(3, 16);
  buf.writeUInt16LE(machine, 18);
  buf.writeUInt32LE(1, 20);
  buf.writeBigUInt64LE(BigInt(phoff), 32);
  buf.writeUInt16LE(64, 52);
  buf.writeUInt16LE(56, 54);
  buf.writeUInt16LE(2, 56);
  // PT_LOAD
  buf.writeUInt32LE(1, phoff);
  buf.writeUInt32LE(5, phoff + 4);
  buf.writeBigUInt64LE(0n, phoff + 8);
  buf.writeBigUInt64LE(base, phoff + 16);
  buf.writeBigUInt64LE(base, phoff + 24);
  buf.writeBigUInt64LE(BigInt(total), phoff + 32);
  buf.writeBigUInt64LE(BigInt(total), phoff + 40);
  // PT_DYNAMIC
  buf.writeUInt32LE(2, phoff + 56);
  buf.writeUInt32LE(6, phoff + 60);
  buf.writeBigUInt64LE(BigInt(dynOff), phoff + 64);
  buf.writeBigUInt64LE(base + BigInt(dynOff), phoff + 72);
  buf.writeBigUInt64LE(base + BigInt(dynOff), phoff + 80);
  buf.writeBigUInt64LE(64n, phoff + 88);
  buf.writeBigUInt64LE(64n, phoff + 96);
  // Dynamic entries
  buf.writeBigUInt64LE(5n, dynOff);
  buf.writeBigUInt64LE(base + BigInt(strOff), dynOff + 8);
  buf.writeBigUInt64LE(0x6ffffffen, dynOff + 16);
  buf.writeBigUInt64LE(base + BigInt(verOff), dynOff + 24);
  buf.writeBigUInt64LE(0x6fffffffn, dynOff + 32);
  buf.writeBigUInt64LE(1n, dynOff + 40);
  // Verneed + Vernaux
  buf.writeUInt16LE(1, verOff);
  buf.writeUInt16LE(1, verOff + 2);
  buf.writeUInt32LE(1, verOff + 4); // "libc.so.6"
  buf.writeUInt32LE(16, verOff + 8);
  buf.writeUInt32LE(version ? 0 : 0, verOff + 12);
  buf.writeUInt32LE(11, verOff + 16 + 8); // version string
  strings.copy(buf, strOff);
  return buf;
}

async function linuxRelease(arch, wrongRPM = false, stringsMode = 'normal') {
  const root = await mkdtemp(path.join(os.tmpdir(), 'lithe-release-package-'));
  try {
    for (const dir of ['scripts/ci/desktop-release', 'scripts/ci/common', 'scripts/desktop', 'desktop', 'bin']) {
      await mkdir(path.join(root, dir), { recursive: true });
    }
    await copyFile(new URL('./package-release.sh', import.meta.url), path.join(root, 'scripts/ci/desktop-release/package-release.sh'));
    await copyFile(new URL('../common/desktop-packages.mjs', import.meta.url), path.join(root, 'scripts/ci/common/desktop-packages.mjs'));
    await writeFile(path.join(root, 'desktop/viva.toml'), '[app]\nversion = "0.7.0"\n');
    const executables = {
      'bin/go': '#!/bin/bash\nif [[ "$1" == env ]]; then echo linux; else echo "build -tags=lithe_stable"; fi\n',
      'bin/file': '#!/bin/bash\necho "ELF $FIXTURE_MACHINE"\n',
      'bin/strings': '#!/bin/bash\necho \'version = "0.7.0"\'\n',
      'bin/dpkg-deb': '#!/bin/bash\nif [[ "$3" == Version ]]; then echo 0.7.0; else echo "$FIXTURE_ARCH"; fi\n',
      'bin/rpm': '#!/bin/bash\nif [[ "$1" == --checksig ]]; then exit 0; fi\necho "$FIXTURE_RPM_VERSION 1 $FIXTURE_RPM_ARCH"\n',
      'scripts/desktop/package-desktop.sh': `#!/bin/bash
set -eu
printf '%s\\n' "$*" > "$FIXTURE_ROOT/package-args"
while [[ $# -gt 0 ]]; do
  case "$1" in
    --out) out="$2"; shift 2 ;;
    --format) formats="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$out" "$FIXTURE_ROOT/tar/lithe-0.7.0-linux-$FIXTURE_ARCH"
printf program > "$FIXTURE_ROOT/tar/lithe-0.7.0-linux-$FIXTURE_ARCH/lithe"
tar -czf "$out/lithe-0.7.0-linux-$FIXTURE_ARCH.tar.gz" -C "$FIXTURE_ROOT/tar" "lithe-0.7.0-linux-$FIXTURE_ARCH"
printf deb > "$out/lithe_0.7.0_$FIXTURE_ARCH.deb"
if [[ ",$formats," == *,rpm,* ]]; then
  printf rpm > "$out/lithe-0.7.0-1.$FIXTURE_RPM_ARCH.rpm"
fi
`,
    };
    if (stringsMode !== 'normal') {
      const version = stringsMode === 'missing' ? '0.6.0' : '0.7.0';
      // A version near the start of a real binary must not close strings' pipe
      // while it still has output. A late producer error must still fail.
      executables['bin/strings'] = `#!/usr/bin/env node
process.stdout.write('version = "${version}"\\n');
process.stdout.write('x'.repeat(2 * 1024 * 1024) + '\\n', () => { process.exitCode = ${stringsMode === 'late-failure' ? 9 : 0}; });
`;
    }
    for (const [name, source] of Object.entries(executables)) {
      await writeFile(path.join(root, name), source);
      await chmod(path.join(root, name), 0o755);
    }
    const env = { ...process.env, PATH: `${root}/bin${path.delimiter}${process.env.PATH}`,
      FIXTURE_ROOT: root, FIXTURE_ARCH: arch, FIXTURE_MACHINE: arch === 'amd64' ? 'x86-64' : 'aarch64',
      FIXTURE_RPM_ARCH: arch === 'amd64' ? 'x86_64' : 'aarch64', FIXTURE_RPM_VERSION: wrongRPM ? '0.6.0' : '0.7.0' };
    delete env.GITHUB_REF_TYPE;
    const result = await runProcess({ command: 'bash', args: ['scripts/ci/desktop-release/package-release.sh', arch, '0.7.0'],
      cwd: root, env, timeoutMs: 10000, maxCapturedBytes: 65536 });
    assert.equal(result.timedOut, false);
    assert.equal(result.terminationConfirmed, true);
    if (stringsMode === 'missing' || stringsMode === 'late-failure') {
      assert.notEqual(result.code, 0);
      assert.match(result.stderr, /does not carry version/);
    } else if (wrongRPM) {
      assert.notEqual(result.code, 0);
      assert.match(result.stderr, /RPM metadata/);
    } else {
      assert.equal(result.code, 0, result.stderr);
      assert.match(await readFile(path.join(root, 'package-args'), 'utf8'), /--format tar.gz,deb,rpm/);
      assert.match(result.stdout, /\.deb\.sha256/);
      assert.match(result.stdout, /\.rpm\.sha256/);
      assert.match(result.stdout, /\.tar.gz\.sha256/);
    }
  } finally {
    await rm(root, { recursive: true, force: true });
  }
}
for (const arch of ['amd64', 'arm64']) {
  test(`Linux ${arch} Release packages and checks all three formats`, { timeout: 20000 }, () => linuxRelease(arch));
}
test('Release refuses mismatched RPM metadata', { timeout: 20000 }, () => linuxRelease('amd64', true));

test('Release consumes output after a valid embedded version', { timeout: 20000 }, () => linuxRelease('amd64', false, 'large'));
test('Release refuses a missing embedded version', { timeout: 20000 }, () => linuxRelease('amd64', false, 'missing'));
test('Release refuses a strings failure after matching the version', { timeout: 20000 }, () => linuxRelease('amd64', false, 'late-failure'));

async function linuxReleaseWithGlibcGate(glibcVersion) {
  const root = await mkdtemp(path.join(os.tmpdir(), 'lithe-release-glibc-'));
  try {
    for (const dir of ['scripts/ci/desktop-release', 'scripts/ci/common', 'scripts/desktop/verify', 'desktop', 'bin']) {
      await mkdir(path.join(root, dir), { recursive: true });
    }
    await copyFile(new URL('./package-release.sh', import.meta.url), path.join(root, 'scripts/ci/desktop-release/package-release.sh'));
    await copyFile(new URL('../common/desktop-packages.mjs', import.meta.url), path.join(root, 'scripts/ci/common/desktop-packages.mjs'));
    await copyFile(new URL('../../desktop/verify/verify-linux-glibc.mjs', import.meta.url), path.join(root, 'scripts/desktop/verify/verify-linux-glibc.mjs'));
    await writeFile(path.join(root, 'desktop/viva.toml'), '[app]\nversion = "0.7.0"\n');
    await writeFile(path.join(root, 'fixture-elf'), syntheticGlibcElf(glibcVersion, 62));
    const executables = {
      'bin/go': '#!/bin/bash\nif [[ "$1" == env ]]; then echo linux; else echo "build -tags=lithe_stable"; fi\n',
      'bin/file': '#!/bin/bash\necho "ELF x86-64"\n',
      'bin/strings': '#!/bin/bash\necho \'version = "0.7.0"\'\n',
      'bin/dpkg-deb': '#!/bin/bash\nif [[ "$3" == Version ]]; then echo 0.7.0; else echo amd64; fi\n',
      'bin/rpm': '#!/bin/bash\nif [[ "$1" == --checksig ]]; then exit 0; fi\necho "0.7.0 1 x86_64"\n',
      'bin/mock-env': '#!/bin/bash\nshift\nprintf "%s\\n" "$*" > "$FIXTURE_ROOT/env-exec"\nexec "$@"\n',
      'scripts/desktop/package-desktop.sh': `#!/bin/bash
set -eu
while [[ $# -gt 0 ]]; do
  case "$1" in
    --out) out="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$out" "$FIXTURE_ROOT/tar/lithe-0.7.0-linux-amd64"
cp "$FIXTURE_ROOT/fixture-elf" "$FIXTURE_ROOT/tar/lithe-0.7.0-linux-amd64/lithe"
tar -czf "$out/lithe-0.7.0-linux-amd64.tar.gz" -C "$FIXTURE_ROOT/tar" "lithe-0.7.0-linux-amd64"
printf deb > "$out/lithe_0.7.0_amd64.deb"
printf rpm > "$out/lithe-0.7.0-1.x86_64.rpm"
`,
    };
    for (const [name, source] of Object.entries(executables)) {
      await writeFile(path.join(root, name), source);
      await chmod(path.join(root, name), 0o755);
    }
    const env = {
      ...process.env,
      PATH: `${root}/bin${path.delimiter}${process.env.PATH}`,
      FIXTURE_ROOT: root,
      LITHE_LINUX_BUILD_ENV: path.join(root, 'bin/mock-env'),
      LITHE_LINUX_MAX_GLIBC: '2.28',
    };
    delete env.GITHUB_REF_TYPE;
    const result = await runProcess({
      command: 'bash',
      args: ['scripts/ci/desktop-release/package-release.sh', 'amd64', '0.7.0'],
      cwd: root,
      env,
      timeoutMs: 10000,
      maxCapturedBytes: 65536,
    });
    assert.equal(result.timedOut, false);
    assert.match(await readFile(path.join(root, 'env-exec'), 'utf8'), /package-desktop\.sh/);
    return result;
  } finally {
    await rm(root, { recursive: true, force: true });
  }
}

test('Linux Release delegates to LITHE_LINUX_BUILD_ENV and enforces LITHE_LINUX_MAX_GLIBC=2.28', { timeout: 20000 }, async () => {
  const pass = await linuxReleaseWithGlibcGate('GLIBC_2.28');
  assert.equal(pass.code, 0, pass.stderr);
  assert.match(pass.stdout, /Verified .* max GLIBC 2\.28/);

  const fail = await linuxReleaseWithGlibcGate('GLIBC_2.34');
  assert.notEqual(fail.code, 0);
  assert.match(fail.stderr, /GLIBC_2\.34/);
});

async function resolveCommand(cmd) {
  const result = await runProcess({ command: 'which', args: [cmd], env: process.env, timeoutMs: 5000, maxCapturedBytes: 4096 });
  if (result.code !== 0) return null;
  return result.stdout.trim().split('\n')[0];
}

async function windowsReleasePowerShellFallback(missingEntry = false) {
  const root = await mkdtemp(path.join(os.tmpdir(), 'lithe-release-win-fallback-'));
  try {
    for (const dir of ['scripts/ci/desktop-release', 'scripts/ci/common', 'scripts/desktop', 'desktop', 'bin', 'sysbin']) {
      await mkdir(path.join(root, dir), { recursive: true });
    }
    for (const tool of ['awk', 'basename', 'bash', 'cat', 'chmod', 'dirname', 'env', 'grep', 'mkdir', 'mktemp', 'node', 'rm', 'sed', 'shasum', 'sha256sum', 'tr', 'uname']) {
      const resolved = await resolveCommand(tool);
      if (resolved) {
        await symlink(resolved, path.join(root, 'sysbin', tool));
      }
    }
    await copyFile(new URL('./package-release.sh', import.meta.url), path.join(root, 'scripts/ci/desktop-release/package-release.sh'));
    await copyFile(new URL('../common/desktop-packages.mjs', import.meta.url), path.join(root, 'scripts/ci/common/desktop-packages.mjs'));
    await writeFile(path.join(root, 'desktop/viva.toml'), '[app]\nversion = "0.7.0"\n');
    const executables = {
      'bin/go': '#!/bin/bash\nif [[ "$1" == env ]]; then echo windows; else echo "build -tags=lithe_stable"; fi\n',
      'bin/strings': '#!/bin/bash\necho \'version = "0.7.0"\'\n',
      'bin/powershell.exe': `#!${process.execPath}
const fs = require('node:fs');
if (process.env.FIXTURE_MISSING_ENTRY === '1') process.exit(2);
fs.writeFileSync(process.env.WINDOWS_EXTRACTED_PATH, 'stub lithe.exe');
`,
      'scripts/desktop/package-desktop.sh': `#!/bin/bash
set -eu
while [[ $# -gt 0 ]]; do
  case "$1" in
    --out) out="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$out"
printf setup > "$out/lithe-0.7.0-windows-amd64-setup.exe"
printf zip > "$out/lithe-0.7.0-windows-amd64.zip"
`,
    };
    for (const [name, source] of Object.entries(executables)) {
      await writeFile(path.join(root, name), source);
      await chmod(path.join(root, name), 0o755);
    }
    const env = {
      PATH: `${root}/bin${path.delimiter}${root}/sysbin`,
      HOME: os.homedir(),
      TMPDIR: os.tmpdir(),
      FIXTURE_MISSING_ENTRY: missingEntry ? '1' : '0',
    };
    return await runProcess({
      command: '/bin/bash',
      args: ['scripts/ci/desktop-release/package-release.sh', 'amd64', '0.7.0'],
      cwd: root,
      env,
      timeoutMs: 10000,
      maxCapturedBytes: 65536,
    });
  } finally {
    await rm(root, { recursive: true, force: true });
  }
}

test('Windows Release falls back to powershell.exe when unzip is absent from PATH', { timeout: 20000 }, async () => {
  const pass = await windowsReleasePowerShellFallback(false);
  assert.equal(pass.code, 0, pass.stderr);
  assert.match(pass.stdout, /lithe-0\.7\.0-windows-amd64-setup\.exe\.sha256/);
  assert.match(pass.stdout, /lithe-0\.7\.0-windows-amd64\.zip\.sha256/);

  const fail = await windowsReleasePowerShellFallback(true);
  assert.notEqual(fail.code, 0);
  assert.match(fail.stderr, /The Windows archive does not contain lithe\.exe/);
});
