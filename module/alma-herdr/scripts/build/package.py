"""Lays out the package around its program, and zips only the files that ship."""

import json
import shutil
import sys
import zipfile
from pathlib import Path

MODULE = Path(__file__).resolve().parents[2]
# What the package has beside its program and manifest, and where it comes from.
FILES = {
    'icons/alma.png': 'assets/icon.png',
    'LICENSE.alma': 'catalog/LICENSE.alma',
}


def assemble(package, backend, output, target):
    manifest = (MODULE / 'plugin.json.in').read_bytes().replace(b'@BACKEND@', backend.encode())
    (package / 'plugin.json').write_bytes(manifest)
    for name, source in FILES.items():
        (package / name).parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(MODULE / source, package / name)
    plugin = json.loads(manifest)
    archive = f"{plugin['id']}-{plugin['version']}-{target}.zip"
    with zipfile.ZipFile(output / archive, 'x') as bundle:
        for name in ('plugin.json', *FILES, backend):
            # Windows does not know Unix modes. Written out, they make the program
            # one again wherever the archive is unpacked.
            info = zipfile.ZipInfo(name)
            info.create_system = 3
            info.external_attr = (0o100755 if name == backend else 0o100644) << 16
            bundle.writestr(info, (package / name).read_bytes(), zipfile.ZIP_DEFLATED)
    return archive


if __name__ == '__main__':
    directory, program, folder, built_for = sys.argv[1:]
    print(assemble(Path(directory), program, Path(folder), built_for))
