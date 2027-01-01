import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { packageMatrix, packageNames, packageTargets, verifyPackages } from './desktop-packages.mjs';

const version = '0.7.0';
test('both channels cover all five targets and eight downloadable packages', () => {
  assert.deepEqual(packageTargets.map(({ os, arch }) => `${os}/${arch}`),
    ['darwin/arm64', 'darwin/amd64', 'windows/amd64', 'linux/amd64', 'linux/arm64']);
  assert.deepEqual(packageMatrix().map(({ os, arches, runner }) => `${os}:${arches}@${runner}`),
    ['darwin:arm64@macos-26', 'darwin:amd64@macos-26', 'windows:amd64@windows-2022', 'linux:amd64@ubuntu-22.04', 'linux:arm64@ubuntu-22.04-arm']);
  // Windows packages in a job of its own; together the two jobs still cover every target once.
  assert.deepEqual(packageMatrix('windows').map(({ os }) => os), ['windows']);
  assert.deepEqual([...packageMatrix('darwin', 'linux'), ...packageMatrix('windows')].map(({ runner, arch }) => `${runner}/${arch}`).sort(),
    packageMatrix().map(({ runner, arch }) => `${runner}/${arch}`).sort());
  assert.throws(() => packageMatrix('macos'), /Unsupported/);
  const names = packageNames(version);
  assert.equal(names.length, 8);
  for (const arch of ['arm64', 'amd64']) {
    for (const format of ['dmg', 'zip']) assert.ok(names.includes(`lithe-${version}-darwin-${arch}.${format}`));
    assert.deepEqual(packageNames(version, 'linux', arch), [`lithe-${version}-linux-${arch}.tar.gz`]);
  }
  assert.throws(() => packageNames(version, 'windows', 'arm64'), /Unsupported/);
  assert.throws(() => packageNames('../bad'), /version/);
});

test('publication refuses missing Intel, missing Linux ARM64, corrupt or unexpected artifacts', { timeout: 15000 }, async () => {
  const root = await mkdtemp(path.join(os.tmpdir(), 'lithe-artifact-inventory-'));
  try {
    const names = packageNames(version);
    for (const name of names) {
      const bytes = Buffer.from(`package ${name}`);
      await writeFile(path.join(root, name), bytes);
      await writeFile(path.join(root, `${name}.sha256`), `${createHash('sha256').update(bytes).digest('hex')}  ${name}\n`);
    }
    await verifyPackages(version, root);
    for (const name of [`lithe-${version}-darwin-amd64.dmg`, `lithe-${version}-linux-arm64.tar.gz`]) {
      const bytes = await readFile(path.join(root, name));
      await rm(path.join(root, name));
      await assert.rejects(verifyPackages(version, root), /missing|ENOENT/i);
      await writeFile(path.join(root, name), bytes);
    }
    const name = names[0];
    const bytes = await readFile(path.join(root, name));
    await writeFile(path.join(root, name), 'corrupt');
    await assert.rejects(verifyPackages(version, root), /checksum/i);
    await writeFile(path.join(root, name), bytes);
    await writeFile(path.join(root, 'obsolete.zip'), 'stale');
    await assert.rejects(verifyPackages(version, root), /unexpected/i);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

test('both workflow matrices and publication gates consume the common package contract', async () => {
  for (const workflow of ['desktop-autobuild', 'desktop-release']) {
    const source = await readFile(new URL(`../../../.github/workflows/${workflow}.yml`, import.meta.url), 'utf8');
    assert.match(source, /matrix: \$\{\{ fromJSON\(needs.prepare.outputs.matrix\) \}\}/);
    assert.match(source, /node scripts\/ci\/common\/desktop-packages.mjs matrix/);
    assert.match(source, /desktop-packages.mjs matrix darwin linux\)/);
    assert.match(source, /desktop-packages.mjs matrix windows\)/);
    // Only the Windows package waits for the Windows Core, and nothing is published without it.
    const jobs = Object.fromEntries(source.replaceAll('\r\n', '\n').split('\njobs:\n')[1]
      .split(/\n(?=  [\w-]+:\n)/).map((text) => [text.trim().split(':')[0], text]));
    assert.doesNotMatch(jobs.build, /needs[^\n]*windows-core/);
    assert.match(jobs['build-windows'], /needs: \[prepare, remote-server, windows-core\]/);
    assert.match(jobs['build-windows'], /matrix: \$\{\{ fromJSON\(needs.prepare.outputs.windows_matrix\) \}\}/);
    assert.match(jobs['build-windows'], /steps: \*package-steps/);
    assert.match(jobs.publish, /needs:\n      - prepare\n      - build\n      - build-windows\n/);
    if (workflow === 'desktop-release') {
      assert.match(source, /desktop-packages.mjs verify/);
      // Even when file associations were checked elsewhere, bundle-plugins runs on the host.
      const hostCache = jobs.build.split('\n      - name: ').find(step => step.includes('lithe-core/aarch64-apple-darwin/release'));
      assert.ok(hostCache, 'Restore the Apple Silicon host Core when packaging for Intel');
      assert.match(hostCache, /if: matrix.os == 'darwin' && matrix.arch == 'amd64' && runner.arch == 'ARM64'/);
      assert.match(hostCache, /uses: actions\/cache\/restore@v6/);
      assert.ok(hostCache.includes('key: desktop-core-staged-aarch64-apple-darwin-${{ steps.rust.outputs.cachekey }}-release-${{ steps.core-pin.outputs.revision }}'));
      assert.ok(jobs.build.indexOf(hostCache) < jobs.build.indexOf('Package and verify on macOS'));
      // This job runs with !cancelled(), so both results have to be checked by name.
      assert.match(jobs.publish, /needs.build.result == 'success' && needs.build-windows.result == 'success'/);
      assert.match(jobs['resume-ci'], /needs:\n      - prepare\n      - build\n      - build-windows\n/);
    }
    else {
      assert.ok(
        source.indexOf('ref: ${{ github.workflow_sha }}') < source.indexOf('node scripts/ci/common/desktop-packages.mjs matrix')
        && source.indexOf('node scripts/ci/common/desktop-packages.mjs matrix') < source.indexOf('ref: ${{ env.SOURCE_BRANCH }}'),
        'AutoBuild must resolve the matrix from github.workflow_sha before checking out SOURCE_BRANCH',
      );
      const publisher = await readFile(new URL('../desktop-autobuild/publish-autobuild.sh', import.meta.url), 'utf8');
      assert.match(publisher, /desktop-packages.mjs" verify/);
      assert.ok(publisher.indexOf('desktop-packages.mjs" verify') < publisher.indexOf('if ! gh release view'));
    }
  }
});
