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
        for name in ['scripts/desktop/desktop-go.sh', 'scripts/ci/common/module-target.sh',
                     'module/agent-manager/plugin.json.in',
                     'module/agent-manager/icons/agents.svg', 'module/agent-manager/scripts/go.sh',
                     'module/agent-manager/scripts/build/plugin.sh',
                     'module/agent-manager/scripts/build/package.py']:
            (root / name).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(ROOT / name, root / name)
        self.core = root / 'core'
        self.core.mkdir()
        (root / 'desktop').mkdir()
        self.script(root / 'scripts/desktop/build-desktop-core.sh', '''
            [[ $1 == --release ]]
            root=$(cd "$(dirname "$0")/../.." && pwd)
            stage=$root/.artifacts/stage
            mkdir -p "$stage/lib" "$stage/include"
            if [[ $GOOS == windows ]]; then
                build=$root/.artifacts/desktop/lithe-core-rust/target/x86_64-pc-windows-gnu/release/build/example
                mkdir -p "$build" "$HOME/import libs"
                echo fixture > "$HOME/import libs/libexample.a"
                echo "cargo:rustc-link-search=native=$HOME/import libs" > "$build/output"
            fi
            echo fixture > "$stage/include/lithe_core.h"
            echo "$LITHE_CORE_TARGET" > "$stage/lib/liblithe_core.a"
            echo -lexample > "$stage/native-static-libs.txt"
            echo "$stage"
        ''')
        self.tool('rustc', 'echo "host: $HOST_TRIPLE"')
        self.tool('cygpath', 'echo "$2"')
        self.tool('codesign', '[[ $GOOS == darwin ]]')
        self.tool('go', '''
            case $1 in
                env) case $2 in
                    GOOS|GOHOSTOS) echo "$GOOS" ;;
                    GOARCH|GOHOSTARCH) echo "$GOARCH" ;;
                    GOCACHE) echo "$HOME/no-cache" ;;
                    *) exit 1 ;;
                esac ;;
                build)
                    [[ $2 == -C && $GOWORK == "$3/go.work" ]]
                    cd "$3"
                    [[ $CGO_LDFLAGS == *"$LITHE_CORE_STAGE_DIR/lib"* && $CGO_LDFLAGS == *-lexample* ]]
                    [[ $CGO_CFLAGS == *-DLITHE_CORE_LINK_* ]]
                    if [[ $GOOS == windows ]]; then [[ $CGO_LDFLAGS == *'import libs'* ]]; fi
                    while [[ $1 != -o ]]; do shift; done
                    cp "$LITHE_CORE_STAGE_DIR/lib/liblithe_core.a" "$2" ;;
                *) exit 1 ;;
            esac
        ''')

    def tool(self, name, body):
        self.script(self.tools / name, body)

    def script(self, path, body):
        path.write_text('#!/bin/bash\nset -eu\n' + body)
        path.chmod(0o755)

    def package(self, target):
        system, arch = target.split('-')
        env = dict(PATH=str(self.tools) + os.pathsep + os.environ['PATH'], HOME=str(self.tools.parent),
                   GOOS=system, GOARCH=arch, PYTHON=sys.executable, LITHE_DESKTOP_NO_BUILTIN_AI='1',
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
                archive = f"{entry['id']}-{entry['version']}-{target.replace('darwin', 'macos')}.zip"
                with zipfile.ZipFile(self.module / 'dist' / archive) as bundle:
                    backend = json.loads(bundle.read('plugin.json'))['backend']['launch']['path']
                    self.assertEqual(backend, 'bin/agent-manager.exe' if target.startswith('windows') else 'bin/agent-manager')
                    self.assertEqual(bundle.read(backend).decode().strip(), TARGETS[target])
                    self.assertEqual(bundle.getinfo(backend).external_attr >> 16, 0o100755)
                    self.assertIn('icons/agents.svg', bundle.namelist())


if __name__ == '__main__':
    unittest.main()
