"""Offline packaging tests using synthetic headers, never a host or plugin build."""

import json
import struct
import sys
import tempfile
import unittest
import zipfile
from pathlib import Path

from archive import verify

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'scripts' / 'build'))
from package import ICONS, assemble, render


def images(platform, arch):
    if platform == 'macos':
        cpu = {'amd64': 0x01000007, 'arm64': 0x0100000c}[arch]
        return [struct.pack('<IIII', 0xfeedfacf, cpu, 0, kind) for kind in (6, 2)]
    if platform == 'linux':
        cpu = {'amd64': 62, 'arm64': 183}[arch]
        return [struct.pack('<16sHHIQ', b'\x7fELF\x02\x01', 3, cpu, 1, entry) for entry in (0, 4096)]
    cpu = {'amd64': 0x8664, 'arm64': 0xaa64}[arch]
    return [struct.pack('<2s58xI4sHHIIIHHH', b'MZ', 64, b'PE\0\0', cpu, 4, 0, 0, 0, 240, flags, 0x20b)
            for flags in (0x2022, 0x22)]


class PackageTests(unittest.TestCase):
    def fixture(self, platform='windows', arch='arm64'):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name) / 'package'
        (root / 'lib').mkdir(parents=True)
        (root / 'bin').mkdir()
        lib = 'lib/github.' + {'macos': 'dylib', 'linux': 'so', 'windows': 'dll'}[platform]
        exe = 'bin/github-backend.exe' if platform == 'windows' else 'bin/github-backend'
        panel, backend = images(platform, arch)
        (root / lib).write_bytes(panel)
        (root / exe).write_bytes(backend)
        (root / exe).chmod(0o755)
        for name in ICONS:
            (root / name).parent.mkdir(parents=True, exist_ok=True)
            (root / name).write_bytes(b'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"/>')
        render(root, lib, exe)
        archive = root.parent / f'dev.lithe.github-0.1.0-{platform}-{arch}.zip'
        return root, lib, exe, archive

    def test_six_targets(self):
        for platform in ['windows', 'linux', 'macos']:
            for arch in ['amd64', 'arm64']:
                with self.subTest(platform=platform, arch=arch):
                    root, lib, exe, archive = self.fixture(platform, arch)
                    assemble(root, lib, exe, archive)
                    verify(root, archive, platform, arch)
                    with zipfile.ZipFile(archive) as bundle:
                        self.assertCountEqual(bundle.namelist(), ['plugin.json', lib, exe, *ICONS])
                        self.assertEqual(bundle.getinfo(exe).external_attr >> 16, 0o100755)
                        for name in ICONS:
                            self.assertEqual(bundle.getinfo(name).external_attr >> 16, 0o100644)

    def test_wrong_target_or_binary_role(self):
        for platform in ['windows', 'linux', 'macos']:
            for role in (0, 1):
                other_os = 'linux' if platform == 'macos' else 'macos'
                for target, cpu, index in [(platform, 'amd64', role), (other_os, 'arm64', role),
                                           (platform, 'arm64', 1 - role)]:
                    with self.subTest(platform=platform, role=role, target=target, arch=cpu):
                        root, lib, exe, archive = self.fixture(platform)
                        (root / [lib, exe][role]).write_bytes(images(target, cpu)[index])
                        render(root, lib, exe)
                        assemble(root, lib, exe, archive)
                        with self.assertRaisesRegex(ValueError, f'Expected {platform}-arm64'):
                            verify(root, archive, platform, 'arm64')

    def test_rejects_stale_digest_or_wrong_program_path(self):
        for reason in ['digest', 'paths']:
            with self.subTest(reason=reason):
                root, lib, exe, archive = self.fixture()
                if reason == 'digest':
                    with (root / lib).open('ab') as f:
                        f.write(b'changed')
                else:
                    manifest = json.loads((root / 'plugin.json').read_bytes())
                    manifest['backend']['launch']['path'] = 'bin/github-backend'
                    (root / 'plugin.json').write_text(json.dumps(manifest), encoding='utf-8')
                assemble(root, lib, exe, archive)
                with self.assertRaisesRegex(ValueError, reason):
                    verify(root, archive, 'windows', 'arm64')

    def test_rejects_changed_install_tree(self):
        root, lib, exe, archive = self.fixture('linux')
        assemble(root, lib, exe, archive)
        with (root / exe).open('ab') as f:
            f.write(b'changed')
        with self.assertRaisesRegex(ValueError, 'content mismatch'):
            verify(root, archive, 'linux', 'arm64')
        (root / 'lib' / 'extra.so').touch()
        with self.assertRaisesRegex(ValueError, 'Unexpected files'):
            verify(root, archive, 'linux', 'arm64')

    def test_rejects_missing_execute_bit_and_extra_file(self):
        root, lib, exe, archive = self.fixture()
        assemble(root, lib, exe, archive)
        with zipfile.ZipFile(archive, 'a') as bundle:
            bundle.getinfo(exe).external_attr = 0o100644 << 16
            bundle.comment = b'non-executable'
        with self.assertRaisesRegex(ValueError, 'not executable'):
            verify(root, archive, 'windows', 'arm64')
        with zipfile.ZipFile(archive, 'a') as bundle:
            bundle.writestr('lib/github.pdb', b'debug')
        with self.assertRaisesRegex(ValueError, 'Unexpected zip entries'):
            verify(root, archive, 'windows', 'arm64')


if __name__ == '__main__':
    unittest.main()
