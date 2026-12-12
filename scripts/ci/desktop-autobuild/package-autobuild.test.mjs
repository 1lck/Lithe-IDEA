import assert from 'node:assert/strict';
import { chmod, copyFile, mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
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
  buf.writeUInt32LE(1, phoff);
  buf.writeUInt32LE(5, phoff + 4);
  buf.writeBigUInt64LE(0n, phoff + 8);
  buf.writeBigUInt64LE(base, phoff + 16);
  buf.writeBigUInt64LE(base, phoff + 24);
  buf.writeBigUInt64LE(BigInt(total), phoff + 32);
  buf.writeBigUInt64LE(BigInt(total), phoff + 40);
  buf.writeUInt32LE(2, phoff + 56);
  buf.writeUInt32LE(6, phoff + 60);
  buf.writeBigUInt64LE(BigInt(dynOff), phoff + 64);
  buf.writeBigUInt64LE(base + BigInt(dynOff), phoff + 72);
  buf.writeBigUInt64LE(base + BigInt(dynOff), phoff + 80);
  buf.writeBigUInt64LE(64n, phoff + 88);
  buf.writeBigUInt64LE(64n, phoff + 96);
  buf.writeBigUInt64LE(5n, dynOff);
  buf.writeBigUInt64LE(base + BigInt(strOff), dynOff + 8);
  buf.writeBigUInt64LE(0x6ffffffen, dynOff + 16);
  buf.writeBigUInt64LE(base + BigInt(verOff), dynOff + 24);
  buf.writeBigUInt64LE(0x6fffffffn, dynOff + 32);
  buf.writeBigUInt64LE(1n, dynOff + 40);
  buf.writeUInt16LE(1, verOff);
  buf.writeUInt16LE(1, verOff + 2);
  buf.writeUInt32LE(1, verOff + 4);
  buf.writeUInt32LE(16, verOff + 8);
  buf.writeUInt32LE(11, verOff + 16 + 8);
  strings.copy(buf, strOff);
  return buf;
}

async function packageFixture(goos, arch, invalidSignature = false) {
  const root = await mkdtemp(path.join(os.tmpdir(), 'lithe-autobuild-package-'));
  try {
    for (const dir of ['scripts/ci/desktop-autobuild', 'scripts/desktop', 'scripts/ci/common', 'desktop', 'bin']) {
      await mkdir(path.join(root, dir), { recursive: true });
    }
    await copyFile(new URL('./package-autobuild.sh', import.meta.url), path.join(root, 'scripts/ci/desktop-autobuild/package-autobuild.sh'));
    await copyFile(new URL('../common/desktop-packages.mjs', import.meta.url), path.join(root, 'scripts/ci/common/desktop-packages.mjs'));
    await writeFile(path.join(root, 'desktop/viva.toml'), '[app]\nversion = "0.7.0"\n');
    const executables = {
      'bin/go': '#!/bin/bash\nprintf "%s\\n" "$FIXTURE_GOOS"\n',
      'bin/codesign': '#!/bin/bash\nprintf "%s\\n" "$*" > "$FIXTURE_ROOT/signature-check"\nexit "$FIXTURE_SIGNATURE_STATUS"\n',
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
mkdir -p "$out"
if [[ "$FIXTURE_GOOS" == linux ]]; then
  printf tar > "$out/lithe-0.7.0-autobuild.20261206000000-linux-$FIXTURE_ARCH.tar.gz"
  printf deb > "$out/lithe_0.7.0~autobuild.20261206000000_$FIXTURE_ARCH.deb"
  if [[ ",$formats," == *,rpm,* ]]; then
    rpm_arch=x86_64
    if [[ "$FIXTURE_ARCH" == arm64 ]]; then rpm_arch=aarch64; fi
    printf rpm > "$out/lithe-0.7.0~autobuild.20261206000000-1.$rpm_arch.rpm"
  fi
else
  mkdir -p "$out/Lithe Desktop.app"
  printf zip > "$out/lithe-0.7.0-autobuild.20261206000000-darwin-$FIXTURE_ARCH.zip"
  printf dmg > "$out/lithe-0.7.0-autobuild.20261206000000-darwin-$FIXTURE_ARCH.dmg"
fi
`,
    };
    for (const [file, content] of Object.entries(executables)) {
      await writeFile(path.join(root, file), content);
      await chmod(path.join(root, file), 0o755);
    }
    const env = { ...process.env, PATH: `${root}/bin${path.delimiter}${process.env.PATH}`,
      LITHE_AUTOBUILD_VERSION: "0.7.0-autobuild.20261206000000", FIXTURE_ROOT: root, FIXTURE_GOOS: goos, FIXTURE_ARCH: arch,
      FIXTURE_SIGNATURE_STATUS: invalidSignature ? '1' : '0' };
    for (const name of ['APPLE_CERTIFICATE', 'APPLE_CERTIFICATE_PASSWORD', 'APPLE_SIGNING_IDENTITY']) delete env[name];
    const result = await runProcess({ command: 'bash', args: ['scripts/ci/desktop-autobuild/package-autobuild.sh', arch],
      cwd: root, env, timeoutMs: 10000, maxCapturedBytes: 65536 });
    assert.equal(result.timedOut, false);
    assert.equal(result.terminationConfirmed, true);
    if (goos === 'linux') {
      assert.equal(result.code, 0, result.stderr);
      const rpmArch = arch === 'amd64' ? 'x86_64' : 'aarch64';
      assert.match(await readFile(path.join(root, `dist/autobuild/lithe-0.7.0~autobuild.20261206000000-1.${rpmArch}.rpm.sha256`), 'utf8'), /[a-f0-9]{64}  lithe-/);
      assert.match(result.stdout, /\.deb\n/);
      assert.match(await readFile(path.join(root, 'package-args'), 'utf8'), /--autobuild/);
    } else if (invalidSignature) {
      assert.notEqual(result.code, 0, 'an invalid application signature must block publication');
    } else {
      assert.equal(result.code, 0, result.stderr);
      assert.match(await readFile(path.join(root, 'package-args'), 'utf8'), /--ad-hoc-sign/);
      assert.match(await readFile(path.join(root, 'signature-check'), 'utf8'), /--verify --deep --strict/);
    }
  } finally {
    await rm(root, { recursive: true, force: true });
  }
}

for (const arch of ['amd64', 'arm64']) {
  test(`Linux ${arch} publishes DEB, RPM and checksums`, { timeout: 20000 }, () => packageFixture('linux', arch));
}
test('macOS without a certificate seals and verifies the app bundle', { timeout: 20000 }, () => packageFixture('darwin', 'arm64'));
test('macOS refuses to publish an invalid app signature', { timeout: 20000 }, () => packageFixture('darwin', 'arm64', true));

test('Intel macOS uses the same formats and signature check', { timeout: 20000 }, () => packageFixture('darwin', 'amd64'));

async function autobuildWithGlibcGate(glibcVersion) {
  const root = await mkdtemp(path.join(os.tmpdir(), 'lithe-autobuild-glibc-'));
  try {
    for (const dir of ['scripts/ci/desktop-autobuild', 'scripts/desktop/verify', 'scripts/ci/common', 'desktop', 'bin']) {
      await mkdir(path.join(root, dir), { recursive: true });
    }
    await copyFile(new URL('./package-autobuild.sh', import.meta.url), path.join(root, 'scripts/ci/desktop-autobuild/package-autobuild.sh'));
    await copyFile(new URL('../common/desktop-packages.mjs', import.meta.url), path.join(root, 'scripts/ci/common/desktop-packages.mjs'));
    await copyFile(new URL('../../desktop/verify/verify-linux-glibc.mjs', import.meta.url), path.join(root, 'scripts/desktop/verify/verify-linux-glibc.mjs'));
    await writeFile(path.join(root, 'desktop/viva.toml'), '[app]\nversion = "0.7.0"\n');
    await writeFile(path.join(root, 'fixture-elf'), syntheticGlibcElf(glibcVersion, 62));
    const version = '0.7.0-autobuild.20261206000000';
    const executables = {
      'bin/go': '#!/bin/bash\nprintf "linux\\n"\n',
      'bin/mock-env': '#!/bin/bash\nshift\nprintf "%s\\n" "$*" > "$FIXTURE_ROOT/env-exec"\nexec "$@"\n',
      'scripts/desktop/package-desktop.sh': `#!/bin/bash
set -eu
while [[ $# -gt 0 ]]; do
  case "$1" in
    --out) out="$2"; shift 2 ;;
    *) shift ;;
  esac
done
mkdir -p "$out" "$FIXTURE_ROOT/tar/lithe-${version}-linux-amd64"
cp "$FIXTURE_ROOT/fixture-elf" "$FIXTURE_ROOT/tar/lithe-${version}-linux-amd64/lithe"
tar -czf "$out/lithe-${version}-linux-amd64.tar.gz" -C "$FIXTURE_ROOT/tar" "lithe-${version}-linux-amd64"
printf deb > "$out/lithe_0.7.0~autobuild.20261206000000_amd64.deb"
printf rpm > "$out/lithe-0.7.0~autobuild.20261206000000-1.x86_64.rpm"
`,
    };
    for (const [file, content] of Object.entries(executables)) {
      await writeFile(path.join(root, file), content);
      await chmod(path.join(root, file), 0o755);
    }
    const env = {
      ...process.env,
      PATH: `${root}/bin${path.delimiter}${process.env.PATH}`,
      LITHE_AUTOBUILD_VERSION: version,
      FIXTURE_ROOT: root,
      LITHE_LINUX_BUILD_ENV: path.join(root, 'bin/mock-env'),
      LITHE_LINUX_MAX_GLIBC: '2.28',
    };
    const result = await runProcess({
      command: 'bash',
      args: ['scripts/ci/desktop-autobuild/package-autobuild.sh', 'amd64'],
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

test('Linux AutoBuild delegates to LITHE_LINUX_BUILD_ENV and enforces LITHE_LINUX_MAX_GLIBC=2.28', { timeout: 20000 }, async () => {
  const pass = await autobuildWithGlibcGate('GLIBC_2.28');
  assert.equal(pass.code, 0, pass.stderr);

  const fail = await autobuildWithGlibcGate('GLIBC_2.34');
  assert.notEqual(fail.code, 0);
  assert.match(fail.stderr, /GLIBC_2\.34/);
});
