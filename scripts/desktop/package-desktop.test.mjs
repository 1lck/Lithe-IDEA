import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { chmod, copyFile, mkdir, mkdtemp, readdir, readFile, realpath, rm, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import { runProcess } from '../../.agents/skills/write-stable-tests/scripts/test-timing-lib.mjs';

const scripts = path.dirname(fileURLToPath(import.meta.url));
const desktop = path.join(scripts, '../../desktop');

// Go stand-in: reports the simulated host, resolves the Viva module to a fixture directory and
// "builds" a Viva tool that records which lithe-mcp helper and build information it packaged.
const fakeGo = `#!/usr/bin/env bash
set -euo pipefail
if [[ "\${1:-}" == "-C" ]]; then shift 2; fi
case "$1" in
    env)
        case "$2" in
            GOOS) printf '%s\\n' "\${GOOS:-$FIXTURE_GOOS}" ;;
            GOHOSTOS) printf '%s\\n' "$FIXTURE_GOOS" ;;
            GOHOSTARCH) printf '%s\\n' "$FIXTURE_GOARCH" ;;
            GOARCH) printf '%s\\n' "\${GOARCH:-$FIXTURE_GOARCH}" ;;
            GOEXE) if [[ "$FIXTURE_GOOS" == windows ]]; then printf '.exe\\n'; else printf '\\n'; fi ;;
            *) printf 'unexpected go env %s\\n' "$2" >&2; exit 1 ;;
        esac
        ;;
    mod) ;;
    run)
        if [[ "$2" == ./cmd/bundle-plugins ]]; then
            [[ "$GOOS" == "$FIXTURE_GOOS" && "$GOARCH" == "$FIXTURE_GOARCH" && -f "$3" ]]
            if [[ -d "$FIXTURE_ROOT/signed inputs" ]]; then
                [[ "$LITHE_OFFICIAL_PLUGIN_ROOT" -ef "$FIXTURE_ROOT/signed inputs" ]]
            fi
            [[ "$LITHE_OFFICIAL_PLUGIN_ICON_ROOT" == */module ]]
            mkdir -p "$5"
            if [[ -n "\${FIXTURE_EMPTY_INDEX:-}" ]]; then
                printf '[]' > "$5/index.json"
            else
                printf '%s' "$4" > "$5/index.json"
                printf archive > "$5/0.zip"
            fi
            [[ -s "$3" ]] || exit 1
        else
            [[ "$2" == ./cmd/file-associations-manifest && "$3" == --check ]]
        fi
        ;;
    list)
        case "$4" in
            *.Replace.Path*) printf '%s\\n' "\${FIXTURE_REPLACEMENT-github.com/Lithe-IDEA/viva}" ;;
            *.Dir*) printf '%s\\n' "$FIXTURE_ROOT/viva-src" ;;
            *) printf 'v0.0.0-fixture\\n' ;;
        esac
        ;;
    build)
        if [[ "$2" == -trimpath ]]; then
            [[ "$GOOS" == darwin && "$CGO_ENABLED" == 1 && "$GOARCH" == amd64 ]]
            [[ "$CGO_LDFLAGS" == *"$SDKROOT/libclang_rt.osx.a"* ]]
            [[ "$*" == *lithe_bundled_helper*lithe_bundled_remote_server*lithe_package_info* ]]
            cp internal/idehelp/lithe-mcp.bin "$FIXTURE_ROOT/embedded-helper.txt"
            "$CARGO_TARGET_X86_64_APPLE_DARWIN_LINKER" -c "input file.m"
            while [[ "$1" != -o ]]; do shift; done
            printf 'Mach-O' > "$2"
            exit 0
        fi
        if [[ "$4" == */mac-bundle.go ]]; then
            [[ -z "\${GOARCH:-}" && -z "\${GOOS:-}" ]]
            cp "$FIXTURE_ROOT/fake-bin/mac-bundle" "$3"
            exit 0
        fi
        printf '%s\\n' '#!/usr/bin/env bash' 'set -euo pipefail' \\
            '[[ " $* " == *" --cgo "* ]] || { echo "packaging must retain the native core bridge" >&2; exit 1; }' \\
            'printf "%s\\n" "$@" > "$FIXTURE_ROOT/viva-args.txt"' \\
            'printf "%s\\n" "$GOOS/$GOARCH" "$LITHE_CORE_TARGET" "\${CC:-}" > "$FIXTURE_ROOT/viva-target.txt"' \\
            'for arg in "$@"; do if [[ "\${previous:-}" == -C ]]; then cd "$arg"; fi; previous=$arg; done' \\
            'signed="$(sed -n "s/^entitlements = \\"\\(.*\\)\\"$/\\1/p" viva.toml)"' \\
            '[[ -z "$signed" || -f "$signed" ]] || { echo "entitlements $signed is not a file" >&2; exit 1; }' \\
            'cp internal/idehelp/lithe-mcp.bin "$FIXTURE_ROOT/embedded-helper.txt"' \\
            'cp internal/buildinfo/package_info.go "$FIXTURE_ROOT/package-info.go"' \\
            'if [[ "$*" == *lithe_bundled_plugins* ]]; then cp internal/pluginservice/bundled/index.json "$FIXTURE_ROOT/plugin-target"; cp internal/pluginservice/bundled/0.zip "$FIXTURE_ROOT/embedded-plugin"; fi' \\
            'rm -rf "$FIXTURE_ROOT/embedded-remote-server"' \\
            'cp -R internal/remoteserver "$FIXTURE_ROOT/embedded-remote-server"' > "$3"
        chmod +x "$3"
        ;;
    *) printf 'unexpected go command: %s\\n' "$*" >&2; exit 1 ;;
esac
`;

const fakeRustc = `#!/usr/bin/env bash
printf 'rustc 0.0.0-fixture\\nhost: %s\\n' "$FIXTURE_RUST_HOST"
`;

// build-desktop-core.sh stand-in with the real script's target contract: LITHE_CORE_TARGET, else the
// rustc host, and an MSVC target is refused. Each staged helper names the target it was built for.
const fakeCoreBuild = `#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "\${BASH_SOURCE[0]}")/../.." && pwd -P)"
host="$(rustc -vV | sed -n 's/^host: //p')"
target="\${LITHE_CORE_TARGET:-$host}"
printf '%s %s\\n' "$target" "$1" >> "$ROOT_DIR/core-builds.txt"
if [[ "$target" == *-windows-msvc ]]; then
    printf 'cgo cannot link the MSVC .lib archive for %s\\n' "$target" >&2
    exit 2
fi
stage="$ROOT_DIR/stage/$target"
helper="lithe-mcp"
if [[ "$target" == *windows* ]]; then helper="lithe-mcp.exe"; fi
mkdir -p "$stage/include" "$stage/lib" "$stage/bin"
: > "$stage/include/lithe_core.h"
: > "$stage/lib/liblithe_core.a"
: > "$stage/native-static-libs.txt"
printf 'lithe-mcp for %s\\n' "$target" > "$stage/bin/$helper"
chmod +x "$stage/bin/$helper"
if [[ -n "\${FIXTURE_CORE_REVISION:-}" ]]; then
    printf 'core-revision=%s\\n' "\$FIXTURE_CORE_REVISION" > "$stage/identity.txt"
fi
printf '%s\\n' "$stage"
`;

// build-remote-server.sh stand-in: records that it ran and prints the stage withFixture wrote.
const fakeServerBuild = `#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "\${BASH_SOURCE[0]}")/../.." && pwd -P)"
printf 'built\\n' >> "$ROOT_DIR/remote-server-builds.txt"
printf '%s\\n' "$ROOT_DIR/remote-stage/built"
`;

// verify-remote-server-artifacts.mjs stand-in: records its arguments, and fails when asked to.
const fakeServerVerify = `import { appendFileSync } from 'node:fs';
appendFileSync(process.env.FIXTURE_ROOT + '/remote-server-verify.txt', JSON.stringify(process.argv.slice(2)) + '\\n');
if (process.env.FIXTURE_VERIFY_FAIL) {
  console.error('the remote server check failed');
  process.exit(1);
}
`;

const serverTargets = ['x86_64-unknown-linux-musl', 'aarch64-unknown-linux-musl'];

// writeServerStage writes what build-remote-server.sh stages, with one build per target whose bytes
// name the stage. A changed target gets other bytes than its manifest describes.
async function writeServerStage(dir, name, changed) {
  const artifacts = [];
  for (const target of serverTargets) {
    const build = `${name} server for ${target}\n`;
    await mkdir(path.join(dir, target), { recursive: true });
    await writeFile(path.join(dir, target, 'lithe-remote-server'), target === changed ? `${build}changed\n` : build, { mode: 0o755 });
    artifacts.push({ target, path: `${target}/lithe-remote-server`, size: build.length, sha256: createHash('sha256').update(build).digest('hex') });
  }
  await writeFile(path.join(dir, 'remote-server-manifest.json'), `${JSON.stringify({
    schemaVersion: 1, coreRevision: '0123456789abcdef0123456789abcdef01234567', coreWorktree: 'clean', coreSource: 'pinned',
    serverVersion: '0.1.0', rustc: 'rustc 0.0.0-fixture', profile: 'release', artifacts,
  }, null, 2)}\n`);
}

async function withFixture(host, body) {
  const root = await mkdtemp(path.join(os.tmpdir(), 'lithe package-desktop-'));
  try {
    const bin = path.join(root, 'fake-bin');
    await mkdir(path.join(root, 'scripts/desktop'), { recursive: true });
    await mkdir(path.join(root, 'scripts/ci/common'), { recursive: true });
    await copyFile(path.join(scripts, '../ci/common/desktop-packages.mjs'), path.join(root, 'scripts/ci/common/desktop-packages.mjs'));
    await mkdir(path.join(root, 'desktop/internal/pluginservice'), { recursive: true });
    await mkdir(path.join(root, 'desktop/internal/buildinfo'), { recursive: true });
    // The tracked sources of the package the server builds are embedded into, which packaging keeps.
    await mkdir(path.join(root, 'desktop/internal/remoteserver'), { recursive: true });
    await writeFile(path.join(root, 'desktop/internal/remoteserver/remoteserver.go'), 'package remoteserver\n');
    await mkdir(path.join(root, 'scripts/desktop/verify'), { recursive: true });
    await mkdir(path.join(root, 'viva-src'));
    await mkdir(bin);
    await writeFile(path.join(root, 'channel.json'), JSON.stringify({ schemaVersion: 1, plugins: [{
      id: 'dev.lithe.test.channel', version: '1.0.0', defaultBundled: true, localArchive: 'fixture.zip',
    }] }));
    for (const name of ['package-desktop.sh', 'package-mac-cross.sh', 'mac-bundle.go', 'build-viva-tool.sh', 'desktop-go.sh', 'zig-cc.sh', 'darwin-cc.sh', 'generate-file-associations.sh']) {
      await copyFile(path.join(scripts, name), path.join(root, 'scripts/desktop', name));
    }
    await copyFile(path.join(desktop, 'Makefile'), path.join(root, 'desktop/Makefile'));
    await writeFile(path.join(root, 'desktop/viva.toml'), '[app]\nversion = "0.0.1"\n');
    await writeFile(path.join(root, 'scripts/desktop/build-desktop-core.sh'), fakeCoreBuild);
    await writeFile(path.join(root, 'scripts/desktop/build-remote-server.sh'), fakeServerBuild);
    await writeFile(path.join(root, 'scripts/desktop/verify/verify-remote-server-artifacts.mjs'), fakeServerVerify);
    await writeServerStage(path.join(root, 'remote-stage/built'), 'built');
    await writeFile(path.join(bin, 'go'), fakeGo);
    await writeFile(path.join(bin, 'rustc'), fakeRustc);
    for (const file of ['scripts/desktop/build-desktop-core.sh', 'scripts/desktop/build-remote-server.sh', 'fake-bin/go', 'fake-bin/rustc']) {
      await chmod(path.join(root, file), 0o755);
    }
    const env = {
      ...process.env,
      PATH: `${bin}${path.delimiter}${process.env.PATH}`,
      FIXTURE_ROOT: root,
      FIXTURE_GOOS: host.goos,
      FIXTURE_GOARCH: host.goarch,
      FIXTURE_RUST_HOST: host.rustHost,
      // What the staged Core records, and what writeServerStage's manifest names as coreRevision.
      FIXTURE_CORE_REVISION: '0123456789abcdef0123456789abcdef01234567',
    };
    for (const name of ['GOOS', 'GOARCH', 'LITHE_CORE_TARGET', 'LITHE_CORE_RUST_DIR', 'LITHE_DESKTOP_CORE_PROFILE',
      'LITHE_CORE_REVISION', 'LITHE_CORE_PIN', 'LITHE_CORE_BRANCH', 'LITHE_DESKTOP_NO_BUILTIN_AI',
      'CGO_CFLAGS', 'CGO_LDFLAGS', 'MACOSX_DEPLOYMENT_TARGET', 'MAKEFLAGS', 'MFLAGS', 'MAKELEVEL',
      'LITHE_OFFICIAL_PLUGINS', 'LITHE_OFFICIAL_PLUGIN_ROOT', 'LITHE_PLUGIN_PUBLISHER_KEYS',
      'APPLE_CERTIFICATE', 'APPLE_CERTIFICATE_PASSWORD', 'APPLE_SIGNING_IDENTITY', 'APPLE_NOTARY_API_KEY',
      'LITHE_BUILD_TIME', 'LITHE_BUILD_COMMIT', 'LITHE_UPDATE_PUBLIC_KEYS', 'LITHE_REMOTE_SERVER_STAGE']) {
      delete env[name];
    }
    async function exec(command, args, extra) {
      const result = await runProcess({ command, args, cwd: root, env: { ...env, ...extra }, timeoutMs: 60_000, maxCapturedBytes: 1024 * 1024 });
      assert.equal(result.timedOut, false, `${command} timed out: ${result.stderr}`);
      assert.equal(result.terminationConfirmed, true, `${command} left a process tree`);
      return result;
    }
    async function run(command, args, extra = {}) {
      const result = await exec(command, args, extra);
      assert.equal(result.code, 0, `${command} ${args.join(' ')}: ${result.stdout}\n${result.stderr}`);
      return result.stdout.trim();
    }
    // refused runs a command that must stop with a usage error and returns what it said.
    async function refused(command, args, extra = {}) {
      const result = await exec(command, args, extra);
      assert.equal(result.code, 2, `${command} ${args.join(' ')} should be refused: ${result.stdout}\n${result.stderr}`);
      return result.stderr;
    }
    // failed runs a command that must fail after the usage checks and returns what it said.
    async function failed(command, args, extra = {}) {
      const result = await exec(command, args, extra);
      assert.equal(result.code, 1, `${command} ${args.join(' ')} should fail: ${result.stdout}\n${result.stderr}`);
      return result.stderr;
    }
    const coreBuilds = async () => (await readFile(path.join(root, 'core-builds.txt'), 'utf8')).trim().split('\n');
    await body({ root: await realpath(root), run, refused, failed, coreBuilds });
  } finally {
    await rm(root, { recursive: true, force: true });
  }
}

test('Mac packaging discards a failed batch and exposes only a complete verified retry', async () => {
  await withFixture({ goos: 'darwin', goarch: 'arm64', rustHost: 'aarch64-apple-darwin' }, async ({ root, run, failed }) => {
    const entry = 'scripts/desktop/package-all.sh';
    await copyFile(path.join(scripts, 'package-all.sh'), path.join(root, entry));
    await mkdir(path.join(root, 'scripts/ci/desktop-release'));
    const tools = {
      uname: 'echo Darwin',
      git: 'echo "$FIXTURE_CORE_REVISION"',
      gh: '[[ "$1 $2" == "variable get" ]] && echo fixture',
      rustup: 'printf "%s\\n" {aarch64,x86_64}-{apple-darwin,unknown-linux-gnu,unknown-linux-musl} x86_64-pc-windows-gnu',
      python3: 'mkdir "$3"\necho "{}" > "$3/official-plugins.lock.json"',
      zig: 'exit 1',
      'x86_64-w64-mingw32-gcc': 'exit 1',
      makensis: 'exit 1',
    };
    for (const [name, body] of Object.entries(tools)) {
      await writeFile(path.join(root, 'fake-bin', name), '#!/bin/bash\nset -eu\n' + body + '\n', { mode: 0o755 });
    }
    await writeFile(path.join(root, 'scripts/ci/common/official-plugins.mjs'), '');
    await writeFile(path.join(root, 'scripts/ci/desktop-release/resolve-release-version.sh'), '[[ "$1" == 0.0.1 ]]');
    await writeFile(path.join(root, 'scripts/ci/desktop-release/package-release.sh'), [
      'set -eu',
      'os=darwin',
      'if [[ $# -eq 4 && $3 == --target ]]; then os=$4; fi',
      '[[ "$LITHE_OFFICIAL_PLUGIN_ROOT" == */"$os-$1" && "$LITHE_CORE_PIN" == 1 ]]',
      'if [[ "$os" == windows && -n "${FAIL_WINDOWS:-}" ]]; then echo interrupted >&2; exit 1; fi',
      'names="$(node scripts/ci/common/desktop-packages.mjs names "$2" "$os" "$1")"',
      'mkdir -p "$LITHE_RELEASE_PACKAGE_ROOT/$os-$1"',
      'cd "$LITHE_RELEASE_PACKAGE_ROOT/$os-$1"',
      'for name in $names; do',
      '  echo fixture > "$name"',
      '  shasum -a 256 "$name" > "$name.sha256"',
      'done',
    ].join('\n'));
    assert.match(await failed('sh', [entry], { FAIL_WINDOWS: '1' }), /interrupted/);
    assert.deepEqual(await readdir(path.join(root, 'dist/desktop-local')), []);
    const output = await run('sh', [entry]);
    const packages = output.split('\n').at(-1);
    assert.match(output, /Verified all 8 desktop packages and 8 checksums/);
    assert.equal((await readdir(packages)).length, 16);
    assert.equal(await readFile(path.join(packages, '../official-plugins.lock.json'), 'utf8'), '{}\n');
  });
});

test('Windows packaging stages and embeds the GNU core when rustc defaults to MSVC', async () => {
  await withFixture({ goos: 'windows', goarch: 'amd64', rustHost: 'x86_64-pc-windows-msvc' }, async ({ root, run, coreBuilds }) => {
    await run('bash', ['scripts/desktop/package-desktop.sh', '--no-sign']);
    assert.deepEqual(new Set(await coreBuilds()), new Set(['x86_64-pc-windows-gnu --release']));
    assert.equal(await readFile(path.join(root, 'embedded-helper.txt'), 'utf8'), 'lithe-mcp for x86_64-pc-windows-gnu\n');
  });
});

test('packaging selects the distribution target and cleans inputs on success and failure', async () => {
  await withFixture({ goos: 'darwin', goarch: 'arm64', rustHost: 'aarch64-apple-darwin' }, async ({ root, run, failed }) => {
    const dir = path.join(root, 'module');
    const catalog = path.join(dir, 'official-plugins.json');
    const generated = path.join(root, 'desktop/internal/pluginservice/bundled');
    await mkdir(dir, { recursive: true });
    await writeFile(catalog, '{"schemaVersion":1,"plugins":[]}');
    const args = ['scripts/desktop/package-desktop.sh', '--arch', 'amd64', '--format', 'app,zip', '--no-sign'];
    // A clean source checkout has a catalog but no signed release inputs.
    await run('bash', args);
    await assert.rejects(readFile(path.join(root, 'plugin-target')), { code: 'ENOENT' });
    await mkdir(path.join(root, 'signed inputs'));
    await run('bash', args, { LITHE_OFFICIAL_PLUGIN_ROOT: 'signed inputs' });
    assert.equal(await readFile(path.join(root, 'plugin-target'), 'utf8'), 'darwin-amd64');
    await assert.rejects(readdir(generated), { code: 'ENOENT' });
    const out = path.join(root, 'dist/desktop/darwin-amd64');
    const invalid = path.join(root, 'invalid.json');
    await writeFile(invalid, '');
    await failed('bash', args, { LITHE_OFFICIAL_PLUGINS: invalid, LITHE_OFFICIAL_PLUGIN_ROOT: 'signed inputs' });
    assert.deepEqual((await readdir(out)).filter(name => name.startsWith('.plugin-stage.')), []);
    await assert.rejects(readdir(generated), { code: 'ENOENT' });
  });
});

// The updaters and the Linux install script replace the program alone, so files beside it are lost.
for (const host of [
  { goos: 'darwin', goarch: 'arm64', rustHost: 'aarch64-apple-darwin' },
  { goos: 'windows', goarch: 'amd64', rustHost: 'x86_64-pc-windows-msvc' },
  { goos: 'linux', goarch: 'amd64', rustHost: 'x86_64-unknown-linux-gnu' },
]) {
  test(`${host.goos} packages carry the plugin archives inside the program`, { timeout: 90000 }, async () => {
    await withFixture(host, async ({ root, run }) => {
      const catalog = path.join(root, 'distribution.json');
      await writeFile(catalog, '{}');
      await run('bash', ['scripts/desktop/package-desktop.sh', '--no-sign'], { LITHE_OFFICIAL_PLUGINS: catalog });
      assert.equal(await readFile(path.join(root, 'embedded-plugin'), 'utf8'), 'archive');
      assert.doesNotMatch(await readFile(path.join(root, 'viva-args.txt'), 'utf8'), /--file/);
      const out = await readdir(path.join(root, `dist/desktop/${host.goos}-${host.goarch}`));
      assert.equal(out.includes('lithe-plugins'), false);
      await assert.rejects(readdir(path.join(root, 'desktop/internal/pluginservice/bundled')), { code: 'ENOENT' });
    });
  });
}

test('an amd64 macOS package on an arm64 host embeds the amd64 helper', async () => {
  await withFixture({ goos: 'darwin', goarch: 'arm64', rustHost: 'aarch64-apple-darwin' }, async ({ root, run, coreBuilds }) => {
    await run('bash', ['scripts/desktop/package-desktop.sh', '--arch', 'amd64', '--no-sign']);
    // The catalog checker executes on the host; the packaged helper still comes
    // from the target stage, independently of that first host-tool build.
    assert.deepEqual(new Set(await coreBuilds()), new Set(['aarch64-apple-darwin --release', 'x86_64-apple-darwin --release']));
    assert.equal(await readFile(path.join(root, 'embedded-helper.txt'), 'utf8'), 'lithe-mcp for x86_64-apple-darwin\n');
  });
});

test('skipping the file associations check avoids the host Core when there are no plugin inputs', async () => {
  await withFixture({ goos: 'darwin', goarch: 'arm64', rustHost: 'aarch64-apple-darwin' }, async ({ root, run, coreBuilds }) => {
    await run('bash', ['scripts/desktop/package-desktop.sh', '--arch', 'amd64', '--no-sign', '--skip-file-associations-check']);
    assert.deepEqual(new Set(await coreBuilds()), new Set(['x86_64-apple-darwin --release']));
    assert.equal(await readFile(path.join(root, 'embedded-helper.txt'), 'utf8'), 'lithe-mcp for x86_64-apple-darwin\n');
  });
});

test('the Linux cross compiler uses the same glibc target for Cargo and cgo on both architectures', async () => {
  await withFixture({ goos: 'darwin', goarch: 'arm64', rustHost: 'aarch64-apple-darwin' }, async ({ root, run }) => {
    await writeFile(path.join(root, 'fake-bin/zig'), '#!/bin/bash\nprintf "%s\\n" "$@"\n', { mode: 0o755 });
    for (const [arch, cpu] of [['arm64', 'aarch64'], ['amd64', 'x86_64']]) {
      const check = [
        'set -euo pipefail',
        'linker="CARGO_TARGET_$(printf %s "$LITHE_CORE_TARGET" | tr "[:lower:]-" "[:upper:]_")_LINKER"',
        '[[ "$GOOS" == linux && "$CGO_ENABLED" == 1 && "$CC" == \\""${!linker}"\\" ]]',
        '"${!linker}" "--target=$LITHE_CORE_TARGET" -c "example file.c"',
      ].join('\n');
      const output = await run('bash', ['scripts/desktop/desktop-go.sh', '--target', 'linux', '--exec', 'bash', '-c', check], { GOARCH: arch });
      assert.deepEqual(output.split('\n'), ['cc', '-target', cpu + '-linux-gnu.2.28', '-c', 'example file.c']);
    }
  });
});

test('Linux builds a Mac preview with the SDK, compiler runtime and target helper', async () => {
  await withFixture({ goos: 'linux', goarch: 'arm64', rustHost: 'aarch64-unknown-linux-gnu' }, async ({ root, refused, run, coreBuilds }) => {
    const sdk = path.join(root, 'Mac OS.sdk');
    const args = ['scripts/desktop/package-desktop.sh', '--target', 'darwin', '--arch', 'amd64', '--skip-file-associations-check'];
    const env = { SDKROOT: sdk };
    assert.match(await refused('bash', [...args, '--format', 'binary,zip'], env), /standalone binary/);
    args.push('--format', 'binary');
    assert.match(await refused('bash', [...args, '--stable'], env), /preview executable/);
    assert.match(await refused('bash', args, env), /SDKROOT/);
    await mkdir(path.join(sdk, 'usr/lib'), { recursive: true });
    await writeFile(path.join(sdk, 'usr/lib/libSystem.tbd'), 'fixture');
    assert.match(await refused('bash', args, env), /libclang_rt/);
    await writeFile(path.join(sdk, 'libclang_rt.osx.a'), 'fixture');
    await writeFile(path.join(sdk, 'SDKSettings.json'), '{}');
    await writeFile(path.join(root, 'fake-bin/clang'), '#!/bin/bash\nprintf "%s\\n" "$@" > "$FIXTURE_ROOT/clang-args"\n', { mode: 0o755 });
    await run('bash', args, env);
    assert.deepEqual(new Set(await coreBuilds()), new Set(['x86_64-apple-darwin --release']));
    assert.equal(await readFile(path.join(root, 'embedded-helper.txt'), 'utf8'), 'lithe-mcp for x86_64-apple-darwin\n');
    const flags = (await readFile(path.join(root, 'clang-args'), 'utf8')).trim().split('\n');
    assert.deepEqual(flags.slice(0, 4), ['-target', 'x86_64-apple-macos13.0', '-isysroot', sdk]);
    assert.deepEqual(flags.slice(-2), ['-c', 'input file.m']);
    assert.equal(await readFile(path.join(root, 'dist/desktop/darwin-amd64/lithe'), 'utf8'), 'Mach-O');
    await assert.rejects(readFile(path.join(root, 'desktop/internal/idehelp/lithe-mcp.bin')), { code: 'ENOENT' });
  });
});

test('Linux seals the Mac app before archiving and removes staged credentials on failure and retry', async () => {
  await withFixture({ goos: 'linux', goarch: 'arm64', rustHost: 'aarch64-unknown-linux-gnu' }, async ({ root, refused, failed, run }) => {
    const sdk = path.join(root, 'SDK');
    await mkdir(path.join(sdk, 'usr/lib'), { recursive: true });
    for (const file of ['usr/lib/libSystem.tbd', 'libclang_rt.osx.a', 'SDKSettings.json']) {
      await writeFile(path.join(sdk, file), 'fixture');
    }
    const tools = {
      clang: 'exit 0',
      'mac-bundle': `if [[ "$1" == assemble ]]; then
        echo "$LITHE_MAC_BUNDLE_VERSION" > "$FIXTURE_ROOT/mac-version"
        mkdir -p "$4/Contents"
        cp "$3" "$4/Contents/program"
        echo "$2/entitlements.macos.plist"
      else
        [[ "$1" == zip ]]
        cp "$2/Contents/seal" "$3"
      fi`,
      rcodesign: `if [[ "$*" == *notary-submit* ]]; then
        [[ "$*" == *--staple* && -z "\${APPLE_NOTARY_API_KEY:-}" ]]
        app="\${!#}"
        [[ "$(cat "$app/../../notary.json")" == 'fixture-key' ]]
        if [[ -n "\${FAIL_NOTARY:-}" ]]; then echo 'notary failed' >&2; exit 1; fi
        echo stapled >> "$app/Contents/seal"
        exit 0
      fi
      [[ "$*" == *'--code-signature-flags runtime'* && "$*" == *entitlements.macos.plist* ]]
      [[ -z "\${APPLE_CERTIFICATE:-}\${APPLE_CERTIFICATE_PASSWORD:-}" && "$*" != *fixture-password* ]]
      app="\${!#}"
      if [[ "$*" == *--p12-file* ]]; then
        [[ "$*" == *--p12-password-file* && "$*" == *--for-notarization* ]]
        [[ "$(cat "$app/../../signing.p12")" == fixture-cert ]]
        [[ "$(cat "$app/../../password")" == fixture-password ]]
        if [[ -n "\${FAIL_SIGN:-}" ]]; then echo 'signing failed' >&2; exit 1; fi
        echo certificate > "$app/Contents/seal"
      else
        echo adhoc > "$app/Contents/seal"
      fi`,
    };
    for (const [name, body] of Object.entries(tools)) {
      await writeFile(path.join(root, 'fake-bin', name), `#!/bin/bash\nset -eu\n${body}\n`, { mode: 0o755 });
    }
    const args = ['scripts/desktop/package-desktop.sh', '--target', 'darwin', '--arch', 'amd64', '--format', 'app,zip', '--skip-file-associations-check'];
    const out = path.join(root, 'dist/desktop/darwin-amd64');
    const zip = 'lithe-0.0.1-darwin-amd64.zip';
    const env = { SDKROOT: sdk, APPLE_CERTIFICATE: Buffer.from('fixture-cert').toString('base64') };
    await run('bash', [...args, '--ad-hoc-sign'], { SDKROOT: sdk });
    assert.equal(await readFile(path.join(out, zip), 'utf8'), 'adhoc\n');
    assert.match(await refused('bash', args, env), /APPLE_CERTIFICATE_PASSWORD/);
    env.APPLE_CERTIFICATE_PASSWORD = 'fixture-password';
    assert.match(await failed('bash', args, { ...env, FAIL_SIGN: '1' }), /signing failed/);
    assert.deepEqual((await readdir(out)).sort(), ['Lithe Desktop.app', zip]);
    assert.equal(await readFile(path.join(out, zip), 'utf8'), 'adhoc\n');
    await run('bash', args, env);
    assert.equal(await readFile(path.join(out, zip), 'utf8'), 'certificate\n');
    env.APPLE_NOTARY_API_KEY = 'fixture-key';
    assert.match(await refused('bash', [...args, '--ad-hoc-sign'], env), /requires a Developer ID/);
    assert.match(await failed('bash', args, { ...env, FAIL_NOTARY: '1' }), /notary failed/);
    assert.equal(await readFile(path.join(out, zip), 'utf8'), 'certificate\n');
    await run('bash', args, env);
    assert.equal(await readFile(path.join(out, zip), 'utf8'), 'certificate\nstapled\n');
    assert.deepEqual((await readdir(out)).sort(), ['Lithe Desktop.app', zip]);
    const preview = '0.0.1-autobuild.20261116100000';
    await run('bash', [...args, '--autobuild', '--ad-hoc-sign'], {
      ...channelInputs, SDKROOT: sdk, LITHE_AUTOBUILD_VERSION: preview, LITHE_UPDATE_PUBLIC_KEYS: fixtureKey,
    });
    assert.equal((await readFile(path.join(root, 'mac-version'), 'utf8')).trim(), preview);
    assert.equal(await readFile(path.join(out, `lithe-${preview}-darwin-amd64.zip`), 'utf8'), 'adhoc\n');
  });
});

test('a Mac builds a Windows zip with host plugin checks and the MinGW target helper', async () => {
  await withFixture({ goos: 'darwin', goarch: 'arm64', rustHost: 'aarch64-apple-darwin' }, async ({ root, run, coreBuilds }) => {
    await writeFile(path.join(root, 'fake-bin/x86_64-w64-mingw32-gcc'), '#!/bin/bash\nexit 1\n', { mode: 0o755 });
    await run('bash', ['scripts/desktop/package-desktop.sh', '--target', 'windows', '--arch', 'amd64', '--format', 'zip', '--no-sign'], {
      LITHE_OFFICIAL_PLUGINS: path.join(root, 'channel.json'),
    });
    assert.deepEqual(new Set(await coreBuilds()), new Set(['aarch64-apple-darwin --release', 'x86_64-pc-windows-gnu --release']));
    assert.equal(await readFile(path.join(root, 'plugin-target'), 'utf8'), 'windows-amd64');
    assert.equal(await readFile(path.join(root, 'embedded-helper.txt'), 'utf8'), 'lithe-mcp for x86_64-pc-windows-gnu\n');
    assert.equal(await readFile(path.join(root, 'viva-target.txt'), 'utf8'), 'windows/amd64\nx86_64-pc-windows-gnu\nx86_64-w64-mingw32-gcc\n');
    assert.match(await readFile(path.join(root, 'viva-args.txt'), 'utf8'), /--target\nwindows\n/);
  });
});

test('cross-packaging on a Mac is explicit and keeps sandbox and AutoBuild native', async () => {
  await withFixture({ goos: 'darwin', goarch: 'arm64', rustHost: 'aarch64-apple-darwin' }, async ({ root, refused }) => {
    const script = 'scripts/desktop/package-desktop.sh';
    assert.match(await refused('bash', [script], { GOOS: 'linux' }), /requires the host GOOS/);
    assert.match(await refused('bash', [script, '--target', 'linux', '--stable']), /Missing signed plugin inputs/);
    for (const mode of [['--autobuild'], ['--sandbox-version', '1.2.3']]) {
      assert.match(await refused('bash', [script, '--target', 'linux', ...mode]), /AutoBuild on Linux/);
    }
    await assert.rejects(readFile(path.join(root, 'core-builds.txt')), { code: 'ENOENT' });
  });
});

test('Linux packaging retains cgo and embeds its native core helper', { timeout: 90000 }, async () => {
  await withFixture({ goos: 'linux', goarch: 'arm64', rustHost: 'aarch64-unknown-linux-gnu' }, async ({ root, run, coreBuilds }) => {
    await run('bash', ['scripts/desktop/package-desktop.sh', '--no-sign']);
    assert.deepEqual(new Set(await coreBuilds()), new Set(['aarch64-unknown-linux-gnu --release']));
    assert.equal(await readFile(path.join(root, 'embedded-helper.txt'), 'utf8'), 'lithe-mcp for aarch64-unknown-linux-gnu\n');
  });
});

test('macOS ad hoc packaging uses Viva signing rather than skipping the resource seal', { timeout: 90000 }, async () => {
  await withFixture({ goos: 'darwin', goarch: 'arm64', rustHost: 'aarch64-apple-darwin' }, async ({ root, run }) => {
    await run('bash', ['scripts/desktop/package-desktop.sh', '--ad-hoc-sign']);
    const args = (await readFile(path.join(root, 'viva-args.txt'), 'utf8')).trim().split('\n');
    assert.equal(args[args.indexOf('--sign-identity') + 1], '-');
    assert.equal(args.includes('--no-sign'), false);
  });
});

test('release tooling refuses a missing or unrelated Viva replacement', { timeout: 30000 }, async () => {
  await withFixture({ goos: 'linux', goarch: 'amd64', rustHost: 'x86_64-unknown-linux-gnu' }, async ({ failed }) => {
    for (const replacement of ['', 'example.invalid/another-viva']) {
      assert.match(await failed('bash', ['scripts/desktop/build-viva-tool.sh'], { FIXTURE_REPLACEMENT: replacement }), /Lithe Viva fork/);
    }
  });
});

test('distribution cannot inherit split development flags or ship without its plugins', async () => {
  await withFixture({ goos: 'linux', goarch: 'amd64', rustHost: 'x86_64-unknown-linux-gnu' }, async ({ root, refused }) => {
    const script = 'scripts/desktop/package-desktop.sh';
    assert.match(await refused('bash', [script, '--stable'], { LITHE_DESKTOP_NO_BUILTIN_AI: '1' }), /development-only/);
    for (const channel of ['--stable', '--autobuild']) {
      assert.match(await refused('bash', [script, channel]), /plugin inputs/);
    }
    await assert.rejects(readFile(path.join(root, 'core-builds.txt')), { code: 'ENOENT' });
  });
});

const channelInputs = { LITHE_OFFICIAL_PLUGINS: 'channel.json', LITHE_OFFICIAL_PLUGIN_ROOT: '.' };
const fixtureKey = 'MCowBQYDK2VwAyEAfixturefixturefixturefixturefixt=';

test('an AutoBuild package records its channel, time, commit and feed keys, then removes the file', { timeout: 90000 }, async () => {
  await withFixture({ goos: 'linux', goarch: 'amd64', rustHost: 'x86_64-unknown-linux-gnu' }, async ({ root, run }) => {
    await run('bash', ['scripts/desktop/package-desktop.sh', '--autobuild', '--no-sign'], {
      ...channelInputs, LITHE_AUTOBUILD_VERSION: '0.0.1-autobuild.20261116100000',
      LITHE_BUILD_TIME: '2026-11-16T10:00:00Z',
      LITHE_BUILD_COMMIT: '0123456789abcdef0123456789abcdef01234567',
      LITHE_UPDATE_PUBLIC_KEYS: ` ${fixtureKey},\n${fixtureKey} `,
    });
    const info = await readFile(path.join(root, 'package-info.go'), 'utf8');
    assert.match(info, /^\/\/ Code generated .* DO NOT EDIT\.\n\n\/\/go:build lithe_package_info\n\npackage buildinfo\n/);
    const args = (await readFile(path.join(root, 'viva-args.txt'), 'utf8')).trim().split('\n');
    assert.equal(args[args.indexOf('--app-version') + 1], '0.0.1-autobuild.20261116100000');
    assert.ok(info.includes('PackageVersion = "0.0.1-autobuild.20261116100000"'));
    assert.match(info, /\tChannel = "autobuild"\n/);
    assert.match(info, /\tBuildTime = "2026-11-16T10:00:00Z"\n/);
    assert.match(info, /\tCommit = "0123456789abcdef0123456789abcdef01234567"\n/);
    assert.ok(info.includes(`\tUpdatePublicKeys = "${fixtureKey},${fixtureKey}"\n`), info);
    const tags = args[args.indexOf('-tags') + 1].split(',');
    assert.ok(tags.includes('lithe_package_info'), tags.join(','));
    assert.equal(tags.includes('lithe_stable'), false);
    await assert.rejects(readFile(path.join(root, 'desktop/internal/buildinfo/package_info.go')), { code: 'ENOENT' });
  });
});

test('a stable package updates from the stable channel; a local one has no channel', { timeout: 90000 }, async () => {
  await withFixture({ goos: 'linux', goarch: 'amd64', rustHost: 'x86_64-unknown-linux-gnu' }, async ({ root, run, failed }) => {
    await mkdir(path.join(root, 'module'), { recursive: true });
    await copyFile(path.join(root, 'channel.json'), path.join(root, 'module/official-plugins.json'));
    const inputs = { LITHE_OFFICIAL_PLUGIN_ROOT: '.', LITHE_UPDATE_PUBLIC_KEYS: fixtureKey };
    const args = ['scripts/desktop/package-desktop.sh', '--stable', '--no-sign'];
    assert.match(await failed('bash', args, { ...inputs, FIXTURE_EMPTY_INDEX: '1' }), /No reviewed plugin inputs/);
    await assert.rejects(readFile(path.join(root, 'viva-args.txt')), { code: 'ENOENT' });
    await run('bash', args, inputs);
    assert.match(await readFile(path.join(root, 'package-info.go'), 'utf8'), /\tChannel = "stable"\n/);
    const tags = (await readFile(path.join(root, 'viva-args.txt'), 'utf8')).trim().split('\n');
    assert.ok(tags[tags.indexOf('-tags') + 1].split(',').includes('lithe_stable'));
    await run('bash', ['scripts/desktop/package-desktop.sh', '--no-sign'], { LITHE_BUILD_COMMIT: 'abcdef1' });
    const local = await readFile(path.join(root, 'package-info.go'), 'utf8');
    assert.match(local, /\tChannel = ""\n/);
    assert.match(local, /\tBuildTime = "\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z"\n/);
    assert.match(local, /\tCommit = "abcdef1"\n/);
    assert.match(local, /\tUpdatePublicKeys = ""\n/);
  });
});

test('packaging refuses two channels and build information a Go string would need escaped', { timeout: 30000 }, async () => {
  await withFixture({ goos: 'linux', goarch: 'amd64', rustHost: 'x86_64-unknown-linux-gnu' }, async ({ refused }) => {
    assert.match(await refused('bash', ['scripts/desktop/package-desktop.sh', '--stable', '--autobuild']), /different channels/);
    assert.match(await refused('bash', ['scripts/desktop/package-desktop.sh'], { LITHE_UPDATE_PUBLIC_KEYS: 'key"+os.Exit(1)+"' }), /LITHE_UPDATE_PUBLIC_KEYS/);
    assert.match(await refused('bash', ['scripts/desktop/package-desktop.sh'], { LITHE_BUILD_COMMIT: 'main' }), /LITHE_BUILD_COMMIT/);
    assert.match(await refused('bash', ['scripts/desktop/package-desktop.sh'], { LITHE_BUILD_TIME: 'yesterday' }), /LITHE_BUILD_TIME/);
  });
});

test('sandbox packaging refuses a version that is not MAJOR.MINOR.PATCH and options it chooses itself', { timeout: 30000 }, async () => {
  await withFixture({ goos: 'linux', goarch: 'amd64', rustHost: 'x86_64-unknown-linux-gnu' }, async ({ refused }) => {
    for (const version of ['', '0.8', '0.8.33-beta', 'v0.8.33']) {
      assert.match(await refused('bash', ['scripts/desktop/package-desktop.sh', '--sandbox-version', version]), /MAJOR\.MINOR\.PATCH/);
    }
    for (const option of [['--stable'], ['--autobuild'], ['--no-sign'], ['--format', 'zip'], ['--out', 'elsewhere']]) {
      assert.match(await refused('bash', ['scripts/desktop/package-desktop.sh', '--sandbox-version', '0.8.33', ...option]), /Sandbox packaging chooses its own/);
    }
  });
});

test('a sandbox package stages every file its manifest names and leaves no generated input', { timeout: 60000 }, async () => {
  await withFixture({ goos: 'darwin', goarch: 'arm64', rustHost: 'aarch64-apple-darwin' }, async ({ root, run }) => {
    for (const dir of ['assets', 'cmd']) await mkdir(path.join(root, 'desktop', dir));
    for (const name of ['go.mod', 'go.sum', 'main.go', 'entitlements.macos.plist']) await writeFile(path.join(root, 'desktop', name), '');
    await writeFile(path.join(root, 'desktop/viva.toml'),
      '[app]\nid = "app.lithe.fixture"\nversion = "0.0.1"\n\n[mac]\nentitlements = "entitlements.macos.plist"\n');
    await writeFile(path.join(root, 'fake-bin/codesign'), '#!/usr/bin/env bash\n', { mode: 0o755 });
    await run('bash', ['scripts/desktop/package-desktop.sh', '--sandbox-version', '0.8.33']);
    const out = path.join(root, '.artifacts/desktop/sandbox/0.8.33/darwin-arm64');
    assert.equal(JSON.parse(await readFile(path.join(out, 'sandbox.json'), 'utf8')).version, '0.8.33');
    assert.deepEqual((await readdir(out)).filter(name => name.startsWith('source.')), []);
    assert.deepEqual(await generatedFiles(root), []);
  });
});

// generatedFiles lists what packaging left in the directories it generates build input in.
async function generatedFiles(root) {
  const left = [];
  for (const [dir, tracked] of [['desktop/internal/idehelp', []], ['desktop/internal/buildinfo', []], ['desktop/internal/remoteserver', ['remoteserver.go']]]) {
    const entries = await readdir(path.join(root, dir)).catch(error => (error.code === 'ENOENT' ? [] : Promise.reject(error)));
    left.push(...entries.filter(name => !tracked.includes(name)).map(name => `${dir}/${name}`));
  }
  return left;
}

async function assertEmbedsStage(root, stage) {
  const embedded = path.join(root, 'embedded-remote-server');
  assert.deepEqual((await readdir(embedded)).sort(), [...serverTargets.map(target => `${target}.bin`), 'remote-server-manifest.json', 'remoteserver.go'].sort());
  assert.equal(await readFile(path.join(embedded, 'remote-server-manifest.json'), 'utf8'), await readFile(path.join(stage, 'remote-server-manifest.json'), 'utf8'));
  for (const target of serverTargets) {
    assert.equal(await readFile(path.join(embedded, `${target}.bin`), 'utf8'), await readFile(path.join(stage, target, 'lithe-remote-server'), 'utf8'));
  }
  const args = (await readFile(path.join(root, 'viva-args.txt'), 'utf8')).trim().split('\n');
  assert.ok(args[args.indexOf('-tags') + 1].split(',').includes('lithe_bundled_remote_server'));
}

const verifyRuns = async root => (await readFile(path.join(root, 'remote-server-verify.txt'), 'utf8')).trim().split('\n').map(line => JSON.parse(line));

test('a local package builds the remote server and embeds every build of its manifest', { timeout: 90000 }, async () => {
  await withFixture({ goos: 'linux', goarch: 'amd64', rustHost: 'x86_64-unknown-linux-gnu' }, async ({ root, run }) => {
    // A build an interrupted run left is not embedded.
    await writeFile(path.join(root, 'desktop/internal/remoteserver/riscv64gc-unknown-linux-musl.bin'), 'stale\n');
    await run('bash', ['scripts/desktop/package-desktop.sh', '--no-sign']);
    const stage = path.join(root, 'remote-stage/built');
    assert.equal(await readFile(path.join(root, 'remote-server-builds.txt'), 'utf8'), 'built\n');
    assert.deepEqual(await verifyRuns(root), [['--stage', stage]]);
    await assertEmbedsStage(root, stage);
    assert.deepEqual(await generatedFiles(root), []);
  });
});

test('a release package embeds the stage CI built, checked against the core it links', { timeout: 90000 }, async () => {
  await withFixture({ goos: 'darwin', goarch: 'arm64', rustHost: 'aarch64-apple-darwin' }, async ({ root, run }) => {
    const stage = path.join(root, 'remote-stage/downloaded by CI');
    await writeServerStage(stage, 'CI');
    await run('bash', ['scripts/desktop/package-desktop.sh', '--stable', '--no-sign'], { ...channelInputs, LITHE_REMOTE_SERVER_STAGE: stage });
    await assert.rejects(readFile(path.join(root, 'remote-server-builds.txt')), { code: 'ENOENT' });
    // The revision the staged Core records, which is the commit the run resolved and built the
    // server from, not necessarily the pin of build-desktop-core.sh.
    assert.deepEqual(await verifyRuns(root), [['--stage', stage, '--require-revision', '0123456789abcdef0123456789abcdef01234567']]);
    await assertEmbedsStage(root, stage);
    assert.deepEqual(await generatedFiles(root), []);
  });
});

test('a stage with no core identity is checked against the pin', { timeout: 90000 }, async () => {
  await withFixture({ goos: 'linux', goarch: 'amd64', rustHost: 'x86_64-unknown-linux-gnu' }, async ({ root, run }) => {
    const stage = path.join(root, 'remote-stage/downloaded by CI');
    await writeServerStage(stage, 'CI');
    await run('bash', ['scripts/desktop/package-desktop.sh', '--stable', '--no-sign'], {
      ...channelInputs, LITHE_REMOTE_SERVER_STAGE: stage,
      FIXTURE_CORE_REVISION: '',
    });
    assert.deepEqual(await verifyRuns(root), [['--stage', stage, '--require-pinned']]);
  });
});

test('packaging stops before building the client when a remote server build fails its check', { timeout: 90000 }, async () => {
  await withFixture({ goos: 'linux', goarch: 'amd64', rustHost: 'x86_64-unknown-linux-gnu' }, async ({ root, failed }) => {
    assert.match(await failed('bash', ['scripts/desktop/package-desktop.sh', '--no-sign'], { FIXTURE_VERIFY_FAIL: '1' }), /the remote server check failed/);
    await assert.rejects(readFile(path.join(root, 'viva-args.txt')), { code: 'ENOENT' });
    assert.deepEqual(await generatedFiles(root), []);

    // A build that changes after the check is refused when it is copied, and nothing stays behind.
    const stage = path.join(root, 'remote-stage/changed');
    await writeServerStage(stage, 'changed', 'aarch64-unknown-linux-musl');
    assert.match(await failed('bash', ['scripts/desktop/package-desktop.sh', '--no-sign'], { LITHE_REMOTE_SERVER_STAGE: stage }),
      /The staged aarch64-unknown-linux-musl server changed after it was checked\./);
    await assert.rejects(readFile(path.join(root, 'viva-args.txt')), { code: 'ENOENT' });
    assert.deepEqual(await generatedFiles(root), []);
  });
});

test('make core stages the GNU core on Windows', async () => {
  await withFixture({ goos: 'windows', goarch: 'amd64', rustHost: 'x86_64-pc-windows-msvc' }, async ({ root, run, coreBuilds }) => {
    const output = await run('make', ['-s', '--no-print-directory', '-C', 'desktop', 'core']);
    assert.deepEqual(await coreBuilds(), ['x86_64-pc-windows-gnu --debug']);
    assert.equal(output, path.join(root, 'stage/x86_64-pc-windows-gnu'));
  });
});

test('Windows tool setup skips optional NSIS and preserves its version switch in Git Bash', { timeout: 20000 }, async () => {
  const action = await readFile(path.join(scripts, '../../.github/actions/setup-desktop-windows-build-tools/action.yml'), 'utf8');
  const body = action.split('      run: |\n')[1].split('\n').map(line => line.slice(8)).join('\n');
  for (const location of ['disabled', 'path', 'x86', 'x64']) {
    const root = await mkdtemp(path.join(os.tmpdir(), 'lithe nsis-check-'));
    try {
      const bin = path.join(root, 'bin');
      const x86 = path.join(root, 'Program Files (x86)/NSIS');
      const x64 = path.join(root, 'Program Files/NSIS');
      await mkdir(bin);
      await mkdir(x86, { recursive: true });
      await mkdir(x64, { recursive: true });
      const nsis = location === 'path' ? path.join(bin, 'makensis') : path.join(location === 'x86' ? x86 : x64, 'makensis.exe');
      // Model the MSYS boundary: the native compiler must receive /VERSION as an option,
      // not a translated Git-installation path. The real native check runs in Windows.
      const commands = {
        gcc: 'printf "fixture gcc\\n"',
        choco: 'echo "unexpected install" >&2; exit 1',
        cygpath: 'printf "%s\\n" "$2"',
      };
      for (const [name, content] of Object.entries(commands)) {
        await writeFile(path.join(bin, name), `#!/usr/bin/env bash\n${content}\n`, { mode: 0o755 });
      }
      if (location !== 'disabled') {
        await writeFile(nsis, '#!/usr/bin/env bash\nset -eu\n[[ "${MSYS2_ARG_CONV_EXCL:-}" == /VERSION && "$#" == 1 && "$1" == /VERSION ]] || { echo "NSIS version switch was not protected from path conversion" >&2; exit 1; }\nprintf "v3.11\\n"\n', { mode: 0o755 });
      }
      // Force the fallback layouts even if the machine has another NSIS installation.
      const commandLookup = location === 'path' ? '' : 'command() { if [[ "$1" == -v && "$2" == makensis ]]; then return 1; fi; builtin command "$@"; }\n';
      const script = commandLookup + body.replaceAll('/c/Program Files (x86)/NSIS', x86).replaceAll('/c/Program Files/NSIS', x64);
      const result = await runProcess({
        command: 'bash', args: ['-e', '-o', 'pipefail', '-c', script], cwd: root,
        env: { ...process.env, PATH: `${bin}${path.delimiter}${process.env.PATH}`, GITHUB_PATH: path.join(root, 'github-path'), MSYS2_ARG_CONV_EXCL: '', SETUP_NSIS: location === 'disabled' ? 'false' : 'true' },
        timeoutMs: 4000, maxCapturedBytes: 65536,
      });
      assert.equal(result.timedOut, false);
      assert.equal(result.terminationConfirmed, true);
      assert.equal(result.code, 0, `${location}: ${result.stderr}`);
      assert.match(result.stdout, /fixture gcc/);
      if (location === 'disabled') {
        assert.doesNotMatch(result.stdout, /v3\.11/);
      } else {
        assert.match(result.stdout, /v3\.11/);
      }
    } finally {
      await rm(root, { recursive: true, force: true });
    }
  }
});
