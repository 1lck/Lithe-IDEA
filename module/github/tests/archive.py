import hashlib
import json
import stat
import sys
import zipfile
from pathlib import Path

root = Path(sys.argv[1])
with zipfile.ZipFile(sys.argv[2]) as bundle:
    manifest = json.loads(bundle.read('plugin.json'))
    view = manifest['ui']['toolWindows'][0]['nativeView']
    backend = manifest['backend']['launch']['path']
    expected = ['plugin.json', view['library'], backend]
    if sorted(bundle.namelist()) != sorted(expected):
        raise ValueError('Unexpected zip entries')
    tree = sorted(str(p.relative_to(root)) for p in root.rglob('*') if not p.is_dir() or p.is_symlink())
    if tree != sorted(expected) or any((root / name).is_symlink() for name in tree):
        raise ValueError('Unexpected files in package directory')
    for entry in bundle.infolist():
        if not stat.S_ISREG(entry.external_attr >> 16) or bundle.read(entry) != (root / entry.filename).read_bytes():
            raise ValueError(entry.filename)
    if not (bundle.getinfo(backend).external_attr >> 16) & stat.S_IXUSR:
        raise ValueError('Backend not executable')
    if hashlib.sha256(bundle.read(view['library'])).hexdigest() != view['sha256']:
        raise ValueError('Native digest mismatch')
