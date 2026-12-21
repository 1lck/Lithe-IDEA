"""Check a pre-sign archive against the target and the actual installed tree."""

import hashlib
import json
import os
import re
import stat
import struct
import sys
import zipfile
from pathlib import Path


def check_image(data, platform, arch, library):
    try:
        _check_image(data, platform, arch, library)
    except struct.error as exc:
        raise ValueError(f'Expected {platform}-{arch} image header') from exc


def _check_image(data, platform, arch, library):
    # Only thin, little-endian, 64-bit images. A PIE executable can be ET_DYN,
    # so distinguish it from this plugin's entryless ELF shared object.
    if platform == 'macos':
        cpu = {'arm64': 0x100000c, 'amd64': 0x1000007}[arch]
        magic, machine, _, kind = struct.unpack_from('<IIII', data)
        valid = (magic, machine, kind) == (0xfeedfacf, cpu, 6 if library else 2)
    elif platform == 'linux':
        cpu = {'arm64': 183, 'amd64': 62}[arch]
        kind, machine, _, entry = struct.unpack_from('<HHIQ', data, 16)
        valid = (data.startswith(b'\x7fELF\x02\x01') and machine == cpu and
                 (kind == 3 and entry == 0 if library else kind in (2, 3) and entry != 0))
    elif platform == 'windows':
        cpu = {'arm64': 0xaa64, 'amd64': 0x8664}[arch]
        offset, = struct.unpack_from('<I', data, 0x3c)
        magic, machine, flags, fmt = struct.unpack_from('<4sH16xHH', data, offset)
        valid = (data.startswith(b'MZ') and magic == b'PE\0\0' and machine == cpu and
                 fmt == 0x20b and flags & 2 and bool(flags & 0x2000) == library)
    else:
        raise ValueError(f'Unknown platform: {platform}')
    if not valid:
        raise ValueError(f'Expected {platform}-{arch} {"library" if library else "executable"}')


def verify(root, archive, platform, arch):
    library = 'lib/github.' + {'macos': 'dylib', 'linux': 'so', 'windows': 'dll'}[platform]
    backend = 'bin/github-backend' + ('.exe' if platform == 'windows' else '')
    if archive.name != f'dev.lithe.github-0.1.0-{platform}-{arch}.zip':
        raise ValueError(f'Wrong archive name: {archive.name}')
    with zipfile.ZipFile(archive) as bundle:
        manifest = json.loads(bundle.read('plugin.json'))
        view = manifest['ui']['toolWindows'][0]['nativeView']
        if (manifest['id'] != 'dev.lithe.github' or manifest['version'] != '0.1.0'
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
