"""Lay out the package, and put only its files into the archive."""

import shutil
import sys
import zipfile
from pathlib import Path

MODULE = Path(__file__).resolve().parents[2]
ICONS = ('icons/agents.svg',)


def translations(root):
    return sorted(path.name for path in (root / 'l10n').glob('*.json'))


def render(root, backend):
    (root / 'plugin.json').write_bytes(
        (MODULE / 'plugin.json.in').read_bytes().replace(b'@BACKEND@', backend.encode()))
    (root / 'l10n').mkdir()
    for name in translations(MODULE):
        shutil.copyfile(MODULE / 'l10n' / name, root / 'l10n' / name)
    for name in ICONS:
        dest = root / name
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(MODULE / name, dest)


def assemble(root, backend, archive):
    files = ['plugin.json', *(f'l10n/{name}' for name in translations(root)), *ICONS, backend]
    # Regular-file modes are written out, so unpacking restores the program's execute bit.
    with zipfile.ZipFile(archive, 'w', zipfile.ZIP_DEFLATED) as bundle:
        for name in files:
            info = zipfile.ZipInfo(name)
            info.create_system = 3
            info.external_attr = (0o100755 if name == backend else 0o100644) << 16
            info.compress_type = zipfile.ZIP_DEFLATED
            bundle.writestr(info, (root / name).read_bytes())


if __name__ == '__main__':
    action, directory, backend, *rest = sys.argv[1:]
    {'manifest': render, 'zip': assemble}[action](Path(directory), backend, *rest)
