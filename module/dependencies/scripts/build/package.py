"""Render the final manifest and assemble only the shipping files."""

import hashlib
import sys
import zipfile
from pathlib import Path

# Package icons the manifest names, relative to the package root.
ICONS = ('icons/dependencies.svg',)


def render(root, library, backend):
    digest = hashlib.sha256((root / library).read_bytes()).hexdigest()
    template = Path(__file__).resolve().parents[2] / 'plugin.json.in'
    manifest = (template.read_text(encoding='utf-8')
                .replace('@LIBRARY@', library)
                .replace('@BACKEND@', backend)
                .replace('@SHA256@', digest))
    (root / 'plugin.json').write_bytes(manifest.encode('utf-8'))


def assemble(root, library, backend, archive):
    # Windows stat() doesn't expose Unix modes. Store portable regular-file
    # metadata explicitly so Unix unpackers restore the backend execute bit.
    with zipfile.ZipFile(archive, 'x') as bundle:
        entries = [('plugin.json', 0o100644), (library, 0o100755), (backend, 0o100755)]
        entries += [(name, 0o100644) for name in ICONS]
        for name, mode in entries:
            info = zipfile.ZipInfo(name)
            info.create_system = 3
            info.external_attr = mode << 16
            bundle.writestr(info, (root / name).read_bytes(), zipfile.ZIP_DEFLATED)


if __name__ == '__main__':
    action, directory, lib, exe, *args = sys.argv[1:]
    {'manifest': render, 'zip': assemble}[action](Path(directory), lib, exe, *args)
