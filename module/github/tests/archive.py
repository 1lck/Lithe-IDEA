"""Check a pre-sign archive against the target and the actual installed tree."""

import hashlib
import json
import os
import re
import stat
import sys
import zipfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / 'scripts/ci/common'))
from module_image import check_image


def verify(root, archive, platform, arch):
    library = 'lib/github.' + {'macos': 'dylib', 'linux': 'so', 'windows': 'dll'}[platform]
    backend = 'bin/github-backend' + ('.exe' if platform == 'windows' else '')
    if archive.name != f'dev.lithe.github-0.1.2-{platform}-{arch}.zip':
        raise ValueError(f'Wrong archive name: {archive.name}')
    with zipfile.ZipFile(archive) as bundle:
        manifest = json.loads(bundle.read('plugin.json'))
        view = manifest['ui']['toolWindows'][0]['nativeView']
        if (manifest['id'] != 'dev.lithe.github' or manifest['version'] != '0.1.2'
                or manifest['requires']['nativeUI'] != 0 or view['library'] != library
                or manifest['backend']['launch'] != {'kind': 'packaged', 'path': backend}):
            raise ValueError('Unexpected manifest or program paths')
        if manifest['ui']['toolWindows'][0].get('icon') != {'path': 'icons/github.svg', 'mode': 'template'}:
            raise ValueError('Unexpected tool window icon')
        icon = 'icons/github.svg'
        expected = sorted(['plugin.json', library, backend, icon])
        directories = sorted({name.split('/', 1)[0] for name in expected if '/' in name})
        tree = sorted(p.relative_to(root).as_posix() for p in root.rglob('*'))
        if (root.is_symlink() or tree != sorted(expected + directories) or
                any((root / name).is_symlink() for name in tree)):
            raise ValueError('Unexpected files in package directory')
        if sorted(bundle.namelist()) != expected:
            raise ValueError('Unexpected zip entries')
        for entry in bundle.infolist():
            path = root / entry.filename
            mode = entry.external_attr >> 16
            if entry.create_system != 3 or not stat.S_ISREG(mode) or not path.is_file():
                raise ValueError(f'Not a regular Unix file: {entry.filename}')
            if entry.filename == backend and (not mode & stat.S_IXUSR or
                    (os.name != 'nt' and not path.stat().st_mode & stat.S_IXUSR)):
                raise ValueError('Backend not executable')
            data = bundle.read(entry)
            if data != path.read_bytes():
                raise ValueError(f'Archive content mismatch: {entry.filename}')
            if entry.filename == icon:
                if mode != stat.S_IFREG | 0o644 or not data.startswith(b'<svg'):
                    raise ValueError('Icon is not a template SVG file')
            elif entry.filename != 'plugin.json':
                check_image(data, platform, arch, entry.filename == library)
        if hashlib.sha256(bundle.read(library)).hexdigest() != view['sha256']:
            raise ValueError('Native digest mismatch')


if __name__ == '__main__':
    root, archive = map(Path, sys.argv[1:3])
    if len(sys.argv) == 3:
        # Keep the standalone two-argument verifier usable on downloaded zips.
        target = re.search(r'-(macos|linux|windows)-(arm64|amd64)\.zip$', archive.name)
        if not target:
            raise ValueError(f'Unknown archive target: {archive.name}')
        verify(root, archive, *target.groups())
    else:
        verify(root, archive, *sys.argv[3:])
