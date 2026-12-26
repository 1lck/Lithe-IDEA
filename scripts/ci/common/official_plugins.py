"""Build, sign and publish the official plugins, and lock the published ones for a desktop release.

The Official Plugins workflow runs plan, build and sign by itself. Only a maintainer starts publish,
which appends the signed packages to the existing official-plugins-N release with the highest
number. Nothing here creates a release. Desktop Release only runs lock.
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
WORKFLOW = 'official-plugins.yml'
ARTIFACT = 'signed-official-plugins'
MAX_ASSETS = 1000  # GitHub's limit for one release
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
    """Return the published packages with their digests, and the asset count of each volume."""
    published, counts = {}, {}
    for r in releases:
        match = VOLUME.fullmatch(r['tag_name'])
        if not match or r['draft']:
            continue
        assets = pages(f"releases/{r['id']}/assets")
        counts[int(match[1])] = len(assets)
        for a in assets:
            if a['name'] in published:
                raise ValueError('Duplicate release asset: ' + a['name'])
            published[a['name']] = (a.get('digest') or '').removeprefix('sha256:')
    return published, counts


def unpublished(published):
    return {k: v for k, v in inventory(json.loads(CATALOG.read_text())).items() if k not in published}


def plan():
    """List every package that is not published yet, so the newest signed set is always complete."""
    todo = unpublished(volumes(pages('releases'))[0])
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
                         + '\nRun the Official Plugins workflow on main with the action "publish".')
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


def signed_run():
    """Return the newest successful run on main that still has its signed packages."""
    runs = json.loads(gh('api', f'repos/{{owner}}/{{repo}}/actions/workflows/{WORKFLOW}/runs'
                                '?branch=main&status=success&per_page=50'))['workflow_runs']
    for run in runs:
        artifacts = json.loads(gh('api', f"repos/{{owner}}/{{repo}}/actions/runs/{run['id']}/artifacts"
                                         f'?name={ARTIFACT}'))['artifacts']
        if any(not a['expired'] for a in artifacts):
            return run
    raise SystemExit('No signed packages found. Run the Official Plugins workflow with the action "build".')


def publish():
    """Append the signed packages to the newest existing volume. Never create or replace anything."""
    published, counts = volumes(pages('releases'))
    todo = unpublished(published)
    if not todo:
        print('Every package is already published')
        return
    if not counts:
        raise SystemExit('There is no published official-plugins-N release to add to.')
    volume = max(counts)
    if counts[volume] + len(todo) > MAX_ASSETS:
        raise SystemExit(f'official-plugins-{volume} has {counts[volume]} files and cannot take {len(todo)} more. '
                         f'Create and publish official-plugins-{volume + 1} by hand, then run this again.')
    run = signed_run()
    # A published package can never be replaced, so do not publish one older than its sources.
    stale = [m for m in sorted({v['module'] for v in todo.values()}) if subprocess.run(
        ['git', 'diff', '--quiet', run['head_sha'], 'HEAD', '--', f'module/{m}', ':(exclude,glob)module/**/*.md']).returncode]
    if stale:
        raise SystemExit(f"Changed since the packages were built from {run['head_sha']}: {', '.join(stale)}. "
                         'Run the Official Plugins workflow with the action "build" first.')
    gh('run', 'download', str(run['id']), '-n', ARTIFACT, '-D', 'signed')
    missing = [n for n in todo if not Path('signed', n).is_file()]
    if missing:
        raise SystemExit(f"Run {run['id']} did not build: {', '.join(missing)}. "
                         'Run the Official Plugins workflow with the action "build" first.')
    for name in todo:
        gh('release', 'upload', f'official-plugins-{volume}', str(Path('signed', name)))
        print(f'Published {name} in official-plugins-{volume}')


if __name__ == '__main__':
    command = sys.argv[1]
    if command == 'sign':
        sign_all(json.loads(os.environ['PLAN']))
    else:
        {'plan': plan, 'build': build, 'publish': publish, 'lock': lock}[command]()
