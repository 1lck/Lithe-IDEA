import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const scripts = fileURLToPath(new URL('.', import.meta.url));

test('the opt-in desktop requires feature-aware Core and never overwrites the default stage', t => {
  const root = mkdtempSync(join(scripts, '.core features-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const core = join(root, 'core');
  for (const dir of ['scripts/desktop', 'bin', 'core/rust/crates/core/include']) mkdirSync(join(root, dir), { recursive: true });
  const script = 'scripts/desktop/build-desktop-core.sh';
  copyFileSync(join(scripts, 'build-desktop-core.sh'), join(root, script));
  const tool = (name, body) => writeFileSync(join(root, 'bin', name), `#!/bin/bash\nset -eu\n${body}\n`, { mode: 0o755 });
  tool('git', 'case "$3" in rev-parse) echo 0123456789abcdef0123456789abcdef01234567 ;; status) : ;; *) exit 1 ;; esac');
  tool('rustc', 'echo "host: x86_64-unknown-linux-gnu"');
  tool('cargo', `out="$CARGO_TARGET_DIR/debug"
    mkdir -p "$out"
    case $1 in
      clean) rm -f "$out/liblithe_core.a" ;;
      rustc)
        # Simulate a shared Cargo output that looks fresh after switching features.
        if [[ -s "$out/liblithe_core.a" ]]; then exit 0; fi
        case " $* " in *' --no-default-features -- --print '*) mode=without ;; *) mode=default ;; esac
        printf %s "$mode" > "$out/liblithe_core.a"
        libs="\${!#}"
        printf %s "-l$mode" > "\${libs#native-static-libs=}"
        ;;
      build) echo helper > "$out/lithe-mcp" ;;
      *) exit 1 ;;
    esac`);
  const manifest = join(core, 'rust/crates/core/Cargo.toml');
  writeFileSync(join(core, 'rust/Cargo.toml'), '[workspace]\n');
  writeFileSync(join(core, 'rust/crates/core/include/lithe_core.h'), 'header');
  writeFileSync(manifest, '[features]\nplugin-sdk-e2e = []\n');
  const run = value => execFileSync('bash', [script], {
    cwd: root, timeout: 10000, encoding: 'utf8', stdio: 'pipe',
    env: { PATH: `${root}/bin:${process.env.PATH}`, LITHE_CORE_RUST_DIR: core, LITHE_DESKTOP_NO_BUILTIN_AI: value },
  }).trim();
  assert.throws(() => run('1'), /builtin-ai/);
  writeFileSync(manifest, '[features]\ndefault = ["builtin-ai"]\nbuiltin-ai = []\n');
  const normal = run('0');
  const split = run('1');
  assert.notEqual(normal, split);
  assert.equal(run('0'), normal);
  for (const [stage, mode] of [[normal, 'default'], [split, 'without']]) {
    assert.equal(readFileSync(join(stage, 'lib/liblithe_core.a'), 'utf8'), mode);
    assert.equal(readFileSync(join(stage, 'native-static-libs.txt'), 'utf8'), `-l${mode}`);
  }
  assert.match(readFileSync(join(split, 'identity.txt'), 'utf8'), /^core-features=no-default-features$/m);
});
