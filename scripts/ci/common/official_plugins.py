"""Build, sign and publish the official plugins, and lock the published ones for a desktop release.

The Official Plugins workflow builds new versions as they reach main. A maintainer then runs it by
hand to publish them: that signs the packages and appends them to the existing official-plugins-N
release with the highest number. Every run reuses packages that earlier runs built from the same
sources. Nothing here creates a release. Desktop Release only runs lock.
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
MAX_ASSETS = 1000  # GitHub's limit for one release
VOLUME = re.compile(r'official-plugins-([1-9]\d*)')
TARGETS = ('darwin-arm64', 'darwin-amd64', 'linux-amd64', 'linux-arm64', 'windows-amd64')
BUILD_INPUTS = ['scripts/ci/common/module-target.sh', 'scripts/ci/common/module_image.py',
                'scripts/ci/common/official_plugins.py', 'scripts/ci/common/desktop-packages.mjs',
                'scripts/ci/common/apple_sdk.py', '.github/workflows/official-plugins.yml',
                '.github/actions/setup-module-build', '.github/actions/setup-macos-cross',
                'scripts/desktop/*-cc.sh', 'scripts/desktop/desktop-go.sh',
                'scripts/desktop/build-desktop-core.sh', 'desktop/go.mod', 'desktop/go.sum',
                'desktop/internal/nativeplugin']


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
        modes = sum(bool(p.get(flag)) for flag in ('defaultBundled', 'optional', 'updateOnly'))
        if modes > 1:
            raise ValueError('Conflicting module distribution flags')
        if modes == 0:
            continue
        target = p['target']
        module = p['localArchive'].split('/')[0]
        if target not in TARGETS or not all(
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


def artifact_name(name):
    # A change of SDK (including switching from a Mac runner) requires a fresh Darwin build.
    sdk = os.environ.get('LITHE_MACOS_SDK_SHA256')
    if sdk and name.endswith(('-darwin-amd64.zip', '-darwin-arm64.zip')):
        return f'unsigned-{name}-{sdk}'
    return 'unsigned-' + name


def built(todo):
    """Map each package an earlier run already built from the same sources to that run."""
    found, unchanged = {}, {}
    runs = json.loads(gh('api', f'repos/{{owner}}/{{repo}}/actions/workflows/{WORKFLOW}/runs'
                                '?branch=main&per_page=30'))['workflow_runs']
    for run in runs:
        if len(found) == len(todo):
            break
        # A fork can also name its branch main, and its artifacts must never be signed.
        if (run['event'] not in ('push', 'workflow_dispatch')
                or run['head_repository']['id'] != run['repository']['id']):
            continue
        artifacts = json.loads(gh('api', f"repos/{{owner}}/{{repo}}/actions/runs/{run['id']}/artifacts"
                                         '?per_page=100'))['artifacts']
        names = {a['name'] for a in artifacts if not a['expired']}
        for name, entry in todo.items():
            if name in found or artifact_name(name) not in names:
                continue
            key = run['head_sha'], entry['module']
            if key not in unchanged:
                # An unknown commit fails too, and the package is built again.
                unchanged[key] = subprocess.run(['git', 'diff', '--quiet', run['head_sha'], 'HEAD', '--',
                                                 'module/' + entry['module'], *BUILD_INPUTS,
                                                 ':(exclude,glob)module/**/*.md']).returncode == 0
            if unchanged[key]:
                found[name] = run['id']
    return found


def plan():
    """List the unpublished packages, and which of them still have to be built."""
    published, _ = volumes(pages('releases'))
    todo = {k: v for k, v in inventory(json.loads(CATALOG.read_text())).items() if k not in published}
    reuse = built(todo) if todo else {}
    matrix = [dict(name=k, target=v['target'], artifact=artifact_name(k))
              for k, v in todo.items() if k not in reuse]
    print(f'Unpublished: {len(todo)}, already built: {len(reuse)}, to build: {[m["name"] for m in matrix]}')
    with open(os.environ['GITHUB_OUTPUT'], 'a') as output:
        for key, value in dict(matrix=matrix, plan=todo, reuse=reuse).items():
            print(f'{key}={json.dumps(value)}', file=output)


def fetch(reuse):
    for name, run in reuse.items():
        gh('run', 'download', str(run), '-n', artifact_name(name), '-D', 'unsigned')


def lock(output=Path('signed')):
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
                         + '\nRun the Official Plugins workflow on main to publish them.')
    result = {n: published[n] for n in names}
    for name, digest in result.items():
        if not re.fullmatch('[0-9a-f]{64}', digest) or pins.get(name, digest) != digest:
            raise ValueError('Conflicting published digest: ' + name)
    output.mkdir()
    (output / LOCK).write_text(json.dumps(result, sort_keys=True, indent=2) + '\n')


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


def verify_package(archive, entry):
    """Check what will be uploaded, including cross-built code we cannot run here."""
    from module_image import check_image

    system, arch = entry['target'].split('-')
    platform = 'macos' if system == 'darwin' else system
    with zipfile.ZipFile(archive) as bundle:
        manifest = json.loads(bundle.read('plugin.json'))
        if any(manifest[k] != entry[k] for k in ('id', 'version')):
            raise ValueError('Manifest differs from desktop catalog')
        images = set()
        if 'backend' in manifest:
            images.add(manifest['backend']['launch']['path'])
        ui = manifest.get('ui', {})
        for item in ui.get('toolWindows', []) + ui.get('terminalProviders', []):
            if 'nativeView' in item:
                view = item['nativeView']
                library = view['library']
                if hashlib.sha256(bundle.read(library)).hexdigest() != view['sha256']:
                    raise ValueError(f'Native digest mismatch: {library}')
                images.add(library)
        if not images or images != {n for n in bundle.namelist() if n.startswith(('bin/', 'lib/'))}:
            raise ValueError('Packaged programs differ from the manifest')
        for path in images:
            info = bundle.getinfo(path)
            if info.create_system != 3 or info.external_attr >> 16 != 0o100755:
                raise ValueError(f'Expected an executable file: {path}')
            check_image(bundle.read(info), platform, arch, path.startswith('lib/'))


def build_module(entry, native):
    directory = Path('module', entry['module'])
    script = ['scripts/build/ci.sh'] if native else ['scripts/build/plugin.sh', 'package']
    subprocess.run([resolve_bash(), *script], cwd=directory, check=True, timeout=2700)
    archive, = (directory / 'dist').glob('*.zip')
    verify_package(archive, entry)
    return archive


def build(all_modules=False):
    target = os.environ['TARGET']
    host = '-'.join(subprocess.check_output(['go', 'env', 'GOHOSTOS', 'GOHOSTARCH'], text=True).split())
    if host != target and (not host.startswith('linux-') or os.environ.get('LITHE_MODULE_TARGET') != target):
        raise ValueError(f'Expected a native {target} runner or an explicit Linux cross-build')
    packages = inventory(json.loads(CATALOG.read_text()))
    if all_modules:
        entries = [entry for entry in packages.values() if entry['target'] == target]
        if not entries:
            raise ValueError('No modules registered for ' + target)
        for entry in entries:
            build_module(entry, host == target)
        return
    name = os.environ['PACKAGE']
    entry = packages[name]
    if entry['target'] != target:
        raise ValueError('Package target differs from the build matrix')
    archive = build_module(entry, host == target)
    out = Path('unsigned')
    out.mkdir()
    # Some module archives spell Darwin as macos. Normalize only the asset name.
    shutil.copyfile(archive, out / name)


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


def publish(names):
    """Append the signed packages to the newest existing volume. Never create or replace anything."""
    published, counts = volumes(pages('releases'))
    todo = [n for n in names if n not in published]
    if not todo:
        print('Every package is already published')
        return
    if not counts:
        raise SystemExit('There is no published official-plugins-N release to add to.')
    volume = max(counts)
    if counts[volume] + len(todo) > MAX_ASSETS:
        raise SystemExit(f'official-plugins-{volume} has {counts[volume]} files and cannot take {len(todo)} more. '
                         f'Create and publish official-plugins-{volume + 1} by hand, then run this job again.')
    missing = [n for n in todo if not Path('signed', n).is_file()]
    if missing:
        raise SystemExit('Not signed: ' + ', '.join(missing))
    for name in todo:
        gh('release', 'upload', f'official-plugins-{volume}', str(Path('signed', name)))
        print(f'Published {name} in official-plugins-{volume}')


if __name__ == '__main__':
    command = sys.argv[1]
    if command == 'lock':
        lock(Path(sys.argv[2]) if len(sys.argv) == 3 else Path('signed'))
    elif command == 'fetch':
        fetch(json.loads(os.environ['REUSE']))
    elif command == 'build-modules':
        build(all_modules=True)
    elif command in ('sign', 'publish'):
        {'sign': sign_all, 'publish': publish}[command](json.loads(os.environ['PLAN']))
    else:
        {'plan': plan, 'build': build}[command]()
