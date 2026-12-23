"""Exercise all six package layouts even on a single native runner."""

import hashlib
import json
from pathlib import Path
import struct
import sys
import tempfile
import unittest
import zipfile

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / 'scripts/build'))
import inputs
import package


def image(system, arch):
    # Minimal machine/type headers, not a substitute for loading the native build.
    arm = arch == 'arm64'
    data = bytearray(128)
    if system == 'darwin':
        struct.pack_into('<IIII', data, 0, 0xfeedfacf, 0x100000c if arm else 0x1000007, 0, 6)
    elif system == 'linux':
        data[:6] = b'\x7fELF\x02\x01'
        struct.pack_into('<HH', data, 16, 3, 183 if arm else 62)
    else:
        data[:2] = b'MZ'
        struct.pack_into('<I', data, 60, 64)
        struct.pack_into('<4sH16xHH', data, 64, b'PE\0\0', 0xaa64 if arm else 0x8664, 0x2002, 0x20b)
    return data


class Packaging(unittest.TestCase):
    def test_six_packages(self):
        for system, suffix in [('darwin', 'dylib'), ('linux', 'so'), ('windows', 'dll')]:
            for arch in ('arm64', 'amd64'):
                with self.subTest(system=system, arch=arch), tempfile.TemporaryDirectory() as tmp:
                    work = Path(tmp)
                    root = work / 'package'
                    (root / 'lib').mkdir(parents=True)
                    library = f'lib/terminal.{suffix}'
                    data = image(system, arch)
                    (root / library).write_bytes(data)
                    for name in package.FILES:
                        if name.startswith('licenses/'):
                            (work / name).parent.mkdir(parents=True, exist_ok=True)
                            (work / name).write_bytes(b'test license')
                    archive = package.assemble(work, system, arch)
                    platform = 'macos' if system == 'darwin' else system
                    self.assertEqual(archive.name, f'dev.lithe.terminal-0.1.0-{platform}-{arch}.zip')
                    with zipfile.ZipFile(archive) as bundle:
                        self.assertCountEqual(bundle.namelist(), [library, 'plugin.json', 'LICENSE', 'NOTICE',
                            'internal/termview/NOTICE', 'resources/l10n/en.json', 'resources/l10n/zh-Hans.json', 'licenses/go/LICENSE',
                            'licenses/viva/LICENSE', 'licenses/viva/NOTICE', 'licenses/viva/THIRD_PARTY_NOTICES.md'])
                        for entry in bundle.infolist():
                            self.assertEqual(entry.create_system, 3)
                            self.assertEqual(entry.external_attr >> 16, 0o100755 if entry.filename == library else 0o100644)
                        manifest = json.loads(bundle.read('plugin.json'))
                        self.assertNotIn('backend', manifest)
                        self.assertEqual(manifest['permissions'], ['ui.contribute', 'terminal.provide'])
                        self.assertEqual(manifest['vendor']['signatureRequirement'], 'publisherPackage')
                        provider, = manifest['ui']['terminalProviders']
                        self.assertEqual(provider['id'], 'dev.lithe.terminal.motty')
                        self.assertEqual(manifest['activationEvents'], ['onTerminalProvider:' + provider['id']])
                        self.assertEqual(provider['nativeView'], {'library': library, 'sha256': hashlib.sha256(data).hexdigest()})
                        self.assertEqual(provider['variants'], [{'id': 'canvas', 'session': 'stream', 'surface': 'canvas',
                            'authority': ['local', 'remote'], 'features': ['interactive', 'hiddenStart', 'retainedText', 'clear', 'copy']}])
                        title = 'terminal-motty'
                        self.assertEqual(manifest['displayName'], title)
                        self.assertEqual(provider['title'], title)
                        for locale in ('en', 'zh-Hans'):
                            labels = json.loads(bundle.read(f'resources/l10n/{locale}.json'))
                            self.assertEqual(labels['terminalProviders'][provider['id']]['title'], title)
                            self.assertEqual(labels['displayName'], title)
                    with self.assertRaises(ValueError):
                        package.check_image(data, system, 'amd64' if arch == 'arm64' else 'arm64')
                    (root / library).write_bytes(data + b'tampered')
                    with self.assertRaisesRegex(ValueError, 'contents'):
                        package.verify(root, archive, system, arch)

    def test_registration(self):
        # Consume the shipping catalog after migration, not a detached copy.
        path = ROOT.parent if ROOT.parent.name == 'module' else ROOT
        catalog = json.loads((path / 'official-plugins.json').read_bytes())
        manifest = json.loads((ROOT / 'plugin.json.in').read_bytes())
        rows = [row for row in catalog['plugins'] if row['id'] == manifest['id']]
        self.assertCountEqual([r['target'] for r in rows], [f'{s}-{a}' for s in ('darwin', 'linux', 'windows')
                                                            for a in ('amd64', 'arm64')])
        for row in rows:
            self.assertIs(row['defaultBundled'], True)
            self.assertEqual(row['localArchive'], 'terminal-motty/dist/package')
            self.assertEqual(row['icon'], 'terminal-motty/assets/icon.png')
            self.assertTrue((path / row['icon']).is_file())
            self.assertEqual(row['version'], manifest['version'])

    def test_header_mismatch(self):
        with tempfile.TemporaryDirectory() as tmp:
            header = Path(tmp) / 'viva.h'
            header.write_bytes(b'#define VIVA_BUILD_ID 2u\r\n')
            for digest in (inputs.VIVA_SHA, inputs.TERMINAL_SHA):
                with self.assertRaisesRegex(ValueError, 'ABI input mismatch'):
                    inputs.verified(header, digest)
            digest = hashlib.sha256(b'#define VIVA_BUILD_ID 2u\n').hexdigest()
            self.assertEqual(inputs.verified(header, digest, desktop=True), b'#define VIVA_BUILD_ID 2u\n')
            with self.assertRaises(ValueError):
                inputs.verified(header, digest)


if __name__ == '__main__':
    unittest.main()
