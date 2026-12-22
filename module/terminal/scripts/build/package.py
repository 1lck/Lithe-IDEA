"""Render and verify a pre-sign terminal package, with portable Unix modes."""

import hashlib
import json
import os
from pathlib import Path
import stat
import struct
import sys
import zipfile

ROOT = Path(__file__).resolve().parents[2]
SUFFIX = {'darwin': 'dylib', 'linux': 'so', 'windows': 'dll'}
FILES = ('LICENSE', 'NOTICE', 'internal/termview/NOTICE', 'resources/l10n/en.json', 'resources/l10n/zh-Hans.json',
         'licenses/go/LICENSE', 'licenses/viva/LICENSE', 'licenses/viva/NOTICE',
         'licenses/viva/THIRD_PARTY_NOTICES.md')


def check_image(data, system, arch):
    if arch not in ('amd64', 'arm64'):
        raise ValueError(f'Unsupported architecture: {arch}')
    arm = arch == 'arm64'
    if system == 'darwin':
        magic, cpu, kind = struct.unpack_from('<II4xI', data)
        valid = (magic, cpu, kind) == (0xfeedfacf, 0x100000c if arm else 0x1000007, 6)
    elif system == 'linux':
        kind, cpu = struct.unpack_from('<HH', data, 16)
        valid = data.startswith(b'\x7fELF\x02\x01') and (kind, cpu) == (3, 183 if arm else 62)
    elif system == 'windows':
        offset, = struct.unpack_from('<I', data, 60)
        magic, cpu, flags, fmt = struct.unpack_from('<4sH16xHH', data, offset)
        valid = (data.startswith(b'MZ') and magic == b'PE\0\0' and fmt == 0x20b and
                 cpu == (0xaa64 if arm else 0x8664) and flags & 0x2002 == 0x2002)
    else:
        raise ValueError(f'Unsupported system: {system}')
    if not valid:
        raise ValueError(f'Expected a {system}-{arch} shared library')


def verify(root, archive, system, arch):
    library = 'lib/terminal.' + SUFFIX[system]
    expected = sorted((*FILES, 'plugin.json', library))
    files = [p for p in root.rglob('*') if p.is_symlink() or not p.is_dir()]
    if any(p.is_symlink() for p in files) or sorted(p.relative_to(root).as_posix() for p in files) != expected:
        raise ValueError('Unexpected package tree')
    with zipfile.ZipFile(archive) as bundle:
        if sorted(bundle.namelist()) != expected:
            raise ValueError('Unexpected archive entries')
        for info in bundle.infolist():
            path = root / info.filename
            mode = 0o100755 if info.filename == library else 0o100644
            if info.create_system != 3 or info.external_attr >> 16 != mode:
                raise ValueError(f'Incorrect ZIP permissions: {info.filename}')
            if os.name != 'nt' and stat.S_IMODE(path.stat().st_mode) != stat.S_IMODE(mode):
                raise ValueError(f'Incorrect installed permissions: {info.filename}')
            if not path.stat().st_size or path.read_bytes() != bundle.read(info):
                raise ValueError(f'Incorrect ZIP contents: {info.filename}')
        manifest = json.loads(bundle.read('plugin.json'))
        provider, = manifest['ui']['terminalProviders']
        image = bundle.read(library)
        check_image(image, system, arch)
        if provider['nativeView'] != {'library': library, 'sha256': hashlib.sha256(image).hexdigest()}:
            raise ValueError('Native view path or digest mismatch')
        if 'backend' in manifest or manifest['permissions'] != ['ui.contribute', 'terminal.provide']:
            raise ValueError('Unexpected backend or permissions')


def assemble(work, system, arch):
    root = work / 'package'
    library = 'lib/terminal.' + SUFFIX[system]
    image = (root / library).read_bytes()
    template = (ROOT / 'plugin.json.in').read_text(encoding='utf-8')
    text = template.replace('@LIBRARY@', library).replace('@SHA256@', hashlib.sha256(image).hexdigest())
    manifest = json.loads(text)
    (root / 'plugin.json').write_bytes(text.encode('utf-8'))
    for name in FILES:
        source = work if name.startswith('licenses/') else ROOT
        path = root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes((source / name).read_bytes())
    platform = 'macos' if system == 'darwin' else system
    archive = work / f"{manifest['id']}-{manifest['version']}-{platform}-{arch}.zip"
    with zipfile.ZipFile(archive, 'x') as bundle:
        for name in ('plugin.json', library, *FILES):
            mode = 0o100755 if name == library else 0o100644
            path = root / name
            path.chmod(stat.S_IMODE(mode))
            info = zipfile.ZipInfo(name)
            info.create_system = 3
            info.external_attr = mode << 16
            bundle.writestr(info, path.read_bytes(), zipfile.ZIP_DEFLATED)
    verify(root, archive, system, arch)
    return archive


if __name__ == '__main__':
    print(assemble(Path(sys.argv[1]), *sys.argv[2:]).name)
