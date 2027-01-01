"""Produce the same plugin layout on all five desktop targets."""
from pathlib import Path
import json
import sys
import zipfile

module = Path(__file__).resolve().parents[2]
package = Path(sys.argv[3])
backend = "bin/" + sys.argv[1]
manifest = (module / "plugin.json.in").read_text(encoding="utf-8").replace("@BACKEND@", backend)
metadata = json.loads(manifest)
files = {"plugin.json": manifest.encode(), backend: (package / backend).read_bytes()}
for source in sorted((module / "l10n").glob("*.json")):
    files["l10n/" + source.name] = source.read_bytes()

archive = package.parent / f"{metadata['id']}-{metadata['version']}-{sys.argv[2]}.zip"
with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as output:
    for name, content in files.items():
        if name != backend:
            dest = package / name
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(content)
        entry = zipfile.ZipInfo(name)
        entry.create_system = 3
        entry.external_attr = (0o100755 if name == backend else 0o100644) << 16
        output.writestr(entry, content, compress_type=zipfile.ZIP_DEFLATED)
print(archive.name)
