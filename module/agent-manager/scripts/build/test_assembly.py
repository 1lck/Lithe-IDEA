"""Exercise the native packaging scripts without compiling, signing or installing a plugin."""

import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile

MODULE = Path(__file__).resolve().parents[2]
ROOT = MODULE.parents[1]
TARGETS = {
    'darwin-arm64': 'aarch64-apple-darwin',
    'darwin-amd64': 'x86_64-apple-darwin',
    'linux-arm64': 'aarch64-unknown-linux-gnu',
    'linux-amd64': 'x86_64-unknown-linux-gnu',
    'windows-amd64': 'x86_64-pc-windows-gnu',
}


class Assembly(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory(prefix='module assembly ')
        self.addCleanup(temp.cleanup)
        root = Path(temp.name).resolve()
        self.module = root / 'module' / MODULE.name
        self.tools = root / 'bin'
        self.tools.mkdir()
        for name in ['scripts/desktop/desktop-go.sh', 'module/agent-manager/plugin.json.in',
                     'module/agent-manager/icons/agents.svg',
                     'module/agent-manager/library/Cargo.toml.in', 'module/agent-manager/scripts/go.sh',
                     'module/agent-manager/scripts/library.sh', 'module/agent-manager/scripts/build/plugin.sh',
                     'module/agent-manager/scripts/build/package.py']:
            (root / name).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(ROOT / name, root / name)
        self.core = root / 'core'
        for path in ['rust/Cargo.lock', 'rust-toolchain.toml', 'rust/crates/core/include/lithe_core.h']:
            (self.core / path).parent.mkdir(parents=True, exist_ok=True)
            (self.core / path).write_text('fixture')
        (self.module / 'library/include').mkdir()
        (self.module / 'library/include/lithe_agent_manager.h').write_text('module header')
        self.manifest = self.core / 'rust/crates/core/Cargo.toml'
        self.manifest.write_text('[features]\nbuiltin-ai = []\n')
        self.tool('rustc', 'echo "host: $HOST_TRIPLE"')
        self.tool('cygpath', 'echo "$2"')
        self.tool('codesign', '[[ $GOOS == darwin ]]')
        self.tool('cargo', '''
            [[ $1 != clean ]] || exit 0
            [[ $1 == rustc && " $* " == *" --release "* ]]
            out=$CARGO_TARGET_DIR/release
            libs=${!#}
            if [[ $GOOS == windows ]]; then
                [[ $WINAPI_NO_BUNDLED_LIBRARIES == 1 && " $* " == *" --target x86_64-pc-windows-gnu "* ]]
                out=$CARGO_TARGET_DIR/x86_64-pc-windows-gnu/release
                mkdir -p "$out/build/example" "$HOME/import libs"
                echo fixture > "$HOME/import libs/libexample.a"
                echo "cargo:rustc-link-search=native=$HOME/import libs" > "$out/build/example/output"
            fi
            mkdir -p "$out"
            echo "$LITHE_CORE_TARGET" > "$out/liblithe_agent_manager.a"
            echo -lexample > "${libs#native-static-libs=}"
        ''')
        self.tool('go', '''
            case $1 in
                env) case $2 in
                    GOOS|GOHOSTOS) echo "$GOOS" ;;
                    GOARCH|GOHOSTARCH) echo "$GOARCH" ;;
                    *) exit 1 ;;
                esac ;;
                build)
                    [[ $CGO_LDFLAGS == *"$LITHE_CORE_STAGE_DIR/lib"* && $CGO_LDFLAGS == *-lexample* ]]
                    [[ $CGO_CFLAGS == *-DLITHE_CORE_LINK_* ]]
                    if [[ $GOOS == windows ]]; then [[ $CGO_LDFLAGS == *'import libs'* ]]; fi
                    while [[ $1 != -o ]]; do shift; done
                    cp "$LITHE_CORE_STAGE_DIR/lib/liblithe_core.a" "$2" ;;
                *) exit 1 ;;
            esac
        ''')

    def tool(self, name, body):
        path = self.tools / name
        path.write_text('#!/bin/bash\nset -eu\n' + body)
        path.chmod(0o755)

    def package(self, target, split='1'):
        system, arch = target.split('-')
        env = dict(PATH=str(self.tools) + os.pathsep + os.environ['PATH'], HOME=str(self.tools.parent),
                   GOOS=system, GOARCH=arch, PYTHON=sys.executable, LITHE_DESKTOP_NO_BUILTIN_AI=split,
                   LITHE_CORE_RUST_DIR=str(self.core), HOST_TRIPLE=TARGETS[target].replace('windows-gnu', 'windows-msvc'))
        return subprocess.run(['bash', 'scripts/build/plugin.sh', 'package'], cwd=self.module, env=env,
                              timeout=20, capture_output=True, text=True)

    def test_bundled_targets(self):
        catalog = json.loads((ROOT / 'module/official-plugins.json').read_bytes())
        template = json.loads((MODULE / 'plugin.json.in').read_bytes())
        entries = [p for p in catalog['plugins'] if p['id'] == template['id']]
        self.assertCountEqual([p['target'] for p in entries], TARGETS.keys())
        for entry in entries:
            target = entry['target']
            with self.subTest(target=target):
                self.assertTrue(entry['defaultBundled'] and not entry.get('updateOnly'))
                for name in (entry['icon'], entry['listing']):
                    self.assertTrue((ROOT / 'module' / name).is_file(), name)
                self.assertEqual(entry['localArchive'], f'{MODULE.name}/dist/package')
                self.assertEqual(entry['version'], template['version'])
                result = self.package(target)
                self.assertEqual(result.returncode, 0, result.stderr)
                cargo = (self.module / '.artifacts/library/builtin-ai/Cargo.toml').read_text()
                self.assertIn('default-features = false, features = ["builtin-ai"]', cargo)
                archive = f"{entry['id']}-{entry['version']}-{target.replace('darwin', 'macos')}.zip"
                with zipfile.ZipFile(self.module / 'dist' / archive) as bundle:
                    backend = json.loads(bundle.read('plugin.json'))['backend']['launch']['path']
                    self.assertEqual(backend, 'bin/agent-manager.exe' if target.startswith('windows') else 'bin/agent-manager')
                    self.assertEqual(bundle.read(backend).decode().strip(), TARGETS[target])
                    self.assertEqual(bundle.getinfo(backend).external_attr >> 16, 0o100755)
                    self.assertIn('icons/agents.svg', bundle.namelist())

    def test_legacy_only_for_standalone(self):
        self.manifest.write_text('[features]\n')
        result = self.package('linux-amd64')
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('builtin-ai', result.stderr)
        result = self.package('linux-amd64', '0')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertNotIn('builtin-ai', (self.module / '.artifacts/library/legacy/Cargo.toml').read_text())


if __name__ == '__main__':
    unittest.main()
