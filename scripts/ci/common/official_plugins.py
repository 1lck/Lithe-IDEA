"""Build, sign and draft the official plugins, and lock the published ones for a desktop release.

The Official Plugins workflow runs plan, build, sign and draft. Its packages stay in a draft
release until a maintainer publishes it. Desktop Release only runs lock.
"""
import base64
import hashlib
import json
import os
from pathlib import Path, PureWindowsPath
import re
import shutil
import stat
import subprocess
import sys
import zipfile

CATALOG = Path('module/official-plugins.json')
LOCK = 'official-plugins.lock.json'
VOLUME = re.compile(r'official-plugins-([1-9]\d*)')
RUNNERS = {'darwin-arm64': 'macos-15', 'darwin-amd64': 'macos-15-intel',
           'linux-amd64': 'ubuntu-24.04', 'linux-arm64': 'ubuntu-24.04-arm',
           'windows-amd64': 'windows-2025'}


def gh(*args):
    return subprocess.check_output(['gh', *args], text=True, timeout=180).strip()


def pages(endpoint):
    return [row for page in json.loads(gh('api', '--paginate', '--slurp',
            'repos/{owner}/{repo}/' + endpoint + '?per_page=100')) for row in page]


def previous(releases, version):
    def parts(v):
        return tuple(map(int, v.split('.')))
    eligible = [r for r in releases if not r['draft'] and not r['prerelease']
                and re.fullmatch(r'desktop-v\d+\.\d+\.\d+', r['tag_name'])
                and parts(r['tag_name'][9:]) < parts(version)]
    return max(eligible, key=lambda r: parts(r['tag_name'][9:]), default=None)


def inventory(catalog):
    result = {}
    for p in catalog['plugins']:
        if not (p.get('defaultBundled') or p.get('updateOnly')):
            continue
        target = p['target']
        module = p['localArchive'].split('/')[0]
        if target not in RUNNERS or not all(
                isinstance(s, str) and re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9._-]*', s)
                for s in (p['id'], p['version'], module)):
            raise ValueError('Invalid module identity or target')
        name = f"{p['id']}-{p['version']}-{target}.zip"
        if name in result:
            raise ValueError('Duplicate module: ' + name)
        result[name] = dict(target=target, module=module, id=p['id'], version=p['version'])
    return result


def volumes(releases):
    """Return the published packages with their digests, and the draft release if there is one."""
    published, drafts = {}, []
    for r in releases:
        if not VOLUME.fullmatch(r['tag_name']):
            continue
        if r['draft']:
            drafts.append(r)
            continue
        for a in pages(f"releases/{r['id']}/assets"):
            if a['name'] in published:
                raise ValueError('Duplicate release asset: ' + a['name'])
            published[a['name']] = (a.get('digest') or '').removeprefix('sha256:')
    if len(drafts) > 1:
        raise ValueError('Publish or delete the extra drafts: ' + ', '.join(sorted(r['tag_name'] for r in drafts)))
    return published, drafts[0] if drafts else None


def plan():
    """List the packages to build: the ones not published yet.

    A push leaves alone what the draft already holds. A manual run builds it again, so a module
    changed since then under the same unpublished version is not published from old sources.
    """
    published, draft = volumes(pages('releases'))
    done = set(published)
    if draft and os.environ['GITHUB_EVENT_NAME'] != 'workflow_dispatch':
        done |= {a['name'] for a in pages(f"releases/{draft['id']}/assets") if a['state'] == 'uploaded'}
    todo = {k: v for k, v in inventory(json.loads(CATALOG.read_text())).items() if k not in done}
    matrix = [dict(name=k, module=v['module'], target=v['target'], runner=RUNNERS[v['target']],
                   arch='arm64' if v['target'].endswith('arm64') else 'x64') for k, v in todo.items()]
    print('Build:', list(todo))
    with open(os.environ['GITHUB_OUTPUT'], 'a') as output:
        print('matrix=' + json.dumps(matrix), file=output)
        print('plan=' + json.dumps(todo), file=output)


def lock():
    """Freeze the digests of the published packages this desktop version ships with."""
    releases = pages('releases')
    published, _ = volumes(releases)
    pins = json.loads(Path('module', LOCK).read_text())
    last = previous(releases, os.environ['VERSION'])
    if last and any(a['name'] == LOCK for a in pages(f"releases/{last['id']}/assets")):
        for name, digest in json.loads(gh('release', 'download', last['tag_name'], '-p', LOCK, '-O', '-')).items():
            if pins.setdefault(name, digest) != digest:
                raise ValueError('Cannot repin an existing asset: ' + name)
    names = inventory(json.loads(CATALOG.read_text()))
    missing = [n for n in names if n not in published]
    if missing:
        raise SystemExit('These official plugins are not published yet:\n  ' + '\n  '.join(missing)
                         + '\nPublish the official-plugins-N draft release. If there is none, run the'
                           ' Official Plugins workflow on main first.')
    result = {n: published[n] for n in names}
    for name, digest in result.items():
        if not re.fullmatch('[0-9a-f]{64}', digest) or pins.get(name, digest) != digest:
            raise ValueError('Conflicting published digest: ' + name)
    Path('signed').mkdir()
    Path('signed', LOCK).write_text(json.dumps(result, sort_keys=True, indent=2) + '\n')


def _is_wsl_bash(path):
    normalized = path.replace('/', '\\').lower()
    return (normalized.endswith('\\system32\\bash.exe')
            or normalized.endswith('\\syswow64\\bash.exe')
            or '\\windowsapps\\' in normalized)


def resolve_bash(env=None, is_windows=None, which=shutil.which, exists=os.path.isfile):
    if env is None:
        env = os.environ
    if is_windows is None:
        is_windows = os.name == 'nt'
    if not is_windows:
        return env.get('BASH_EXE') or 'bash'
    override = env.get('BASH_EXE')
    if override and exists(override) and not _is_wsl_bash(override):
        return override
    candidate = which('bash')
    if candidate and not _is_wsl_bash(candidate):
        return candidate
    candidates = []
    git_exe = which('git')
    if git_exe:
        git_dir = PureWindowsPath(git_exe).parent
        for rel in (
            PureWindowsPath('..', 'usr', 'bin', 'bash.exe'),
            PureWindowsPath('..', 'bin', 'bash.exe'),
            PureWindowsPath('..', '..', 'usr', 'bin', 'bash.exe'),
            PureWindowsPath('..', '..', 'bin', 'bash.exe'),
        ):
            candidates.append(str(git_dir / rel))
    candidates.extend([
        r'C:\Program Files\Git\usr\bin\bash.exe',
        r'C:\Program Files\Git\bin\bash.exe',
    ])
    for path in candidates:
        if exists(path) and not _is_wsl_bash(path):
            return path
    raise RuntimeError('Git Bash executable not found; refusing to invoke WSL bash')


def build():
    out = Path('unsigned')
    out.mkdir()
    directory = Path('module', os.environ['MODULE'])
    # Intel Mac runners need just over 30 minutes to build Core twice; the job itself stops at 60.
    subprocess.run([resolve_bash(), 'scripts/build/ci.sh'], cwd=directory, check=True, timeout=2700)
    # Native package scripts may spell Darwin as macos. Normalize only the asset name.
    archive, = (directory / 'dist').glob('*.zip')
    shutil.copyfile(archive, out / os.environ['PACKAGE'])


def sign(source, dest, entry, key, key_id):
    def token(text):
        return base64.urlsafe_b64encode(text.encode()).decode().rstrip('=')
    hashes = {}
    with zipfile.ZipFile(source) as src, zipfile.ZipFile(dest, 'x') as dst:
        if sum(f.file_size for f in src.infolist()) > 512 << 20:
            raise ValueError('Oversized plugin')
        for f in src.infolist():
            name = f.filename
            if (name in hashes or name == 'lithe-plugin-signature.json' or '\\' in name or ':' in name
                    or any(p in ('', '.', '..') for p in name.split('/'))
                    or stat.S_IFMT(f.external_attr >> 16) not in (0, stat.S_IFREG)):
                raise ValueError('Invalid archive entry')
            data = src.read(f)
            hashes[name] = hashlib.sha256(data).hexdigest()
            if name == 'plugin.json':
                manifest = json.loads(data)
                if any(manifest[k] != entry[k] for k in ('id', 'version')):
                    raise ValueError('Manifest differs from desktop catalog')
            dst.writestr(f, data)
        if 'plugin.json' not in hashes:
            raise ValueError('Missing plugin.json')
        payload = (f'schemaVersion=1\nalgorithm=ed25519\nkeyID={key_id}\n'
                   f"pluginID={token(entry['id'])}\npluginVersion={token(entry['version'])}\n"
                   + ''.join(f'file={token(k)}={hashes[k]}\n' for k in sorted(hashes)))
        signature = key.sign(payload.encode())
        key.public_key().verify(signature, payload.encode())
        doc = dict(schemaVersion=1, algorithm='ed25519', keyID=key_id, pluginID=entry['id'],
                   pluginVersion=entry['version'], files=hashes, signature=base64.b64encode(signature).decode())
        dst.writestr(zipfile.ZipInfo('lithe-plugin-signature.json'), json.dumps(doc, sort_keys=True))


def sign_all(todo):
    from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
    from cryptography.hazmat.primitives.serialization import Encoding, PublicFormat
    out = Path('signed')
    out.mkdir()
    raw = base64.b64decode(os.environ['SIGNING_KEY'].strip(), validate=True)
    if len(raw) not in (32, 64):
        raise ValueError('Expected an Ed25519 seed or private key')
    key = Ed25519PrivateKey.from_private_bytes(raw[:32])
    public = key.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw).hex()
    key_id, = [k for k, v in json.loads(os.environ['PUBLISHERS']).items()
               if v == public and re.fullmatch('[a-z0-9._-]+', k)]
    for name, entry in todo.items():
        sign(Path('unsigned', name), out / name, entry, key, key_id)


def notes(names):
    plugins = {}
    for name in sorted(names):
        match = re.fullmatch(r'(.+?)-(\d+\.\d+\.\d+.*)-((?:darwin|linux|windows)-(?:amd64|arm64))\.zip', name)
        if match:
            plugins.setdefault(match[1] + ' ' + match[2], []).append(match[3])
    return '\n'.join(['Signed official plugin packages for Lithe Desktop.', '',
                      *(f"- {plugin}: {', '.join(targets)}" for plugin, targets in plugins.items()), '',
                      'Last updated from ' + os.environ['GITHUB_SHA']])


def draft(todo):
    """Put the signed packages into the draft release. Published releases are never changed."""
    releases = pages('releases')
    published, current = volumes(releases)
    names = sorted(set(todo) - set(published))
    if not names:
        print('Every package is already published')
        return
    if current:
        tag = current['tag_name']
        held = {a['name'] for a in pages(f"releases/{current['id']}/assets")}
    else:
        numbers = [int(m[1]) for r in releases if (m := VOLUME.fullmatch(r['tag_name']))]
        tag, held = f'official-plugins-{max(numbers, default=0) + 1}', set()
        gh('release', 'create', tag, '--draft', '--prerelease', '--latest=false', '--target', os.environ['GITHUB_SHA'],
           '--title', 'Lithe Official Plugins ' + tag.rsplit('-', 1)[1], '--notes', 'Uploading packages.')
    for name in names:
        gh('release', 'upload', tag, str(Path('signed', name)), '--clobber')
    gh('release', 'edit', tag, '--target', os.environ['GITHUB_SHA'], '--notes', notes(held | set(names)))
    print(f'{tag} is ready. Publish it on the Releases page to make it available.')


if __name__ == '__main__':
    command = sys.argv[1]
    if command in ('sign', 'draft'):
        {'sign': sign_all, 'draft': draft}[command](json.loads(os.environ['PLAN']))
    else:
        {'plan': plan, 'build': build, 'lock': lock}[command]()
