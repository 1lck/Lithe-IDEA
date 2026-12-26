"""Plan official module deltas, sign isolated build artifacts and append release assets."""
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


def inventory(catalog, *, require_runner=True):
    result = {}
    for p in catalog['plugins']:
        if not (p.get('defaultBundled') or p.get('updateOnly')):
            continue
        target = p['target']
        module = p['localArchive'].split('/')[0]
        if (require_runner and target not in RUNNERS) or not all(
                isinstance(s, str) and re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9._-]*', s)
                for s in (p['id'], p['version'], module, target)):
            raise ValueError('Invalid module identity or target')
        name = f"{p['id']}-{p['version']}-{target}.zip"
        if name in result:
            raise ValueError('Duplicate module: ' + name)
        result[name] = dict(target=target, module=module, id=p['id'], version=p['version'])
    return result


def delta(current, old, pins, existing, bootstrap):
    changed, reused = {}, {}
    for name, entry in current.items():
        expected = pins.get(name)
        if name in existing:
            digest = existing[name]
            if not re.fullmatch('[0-9a-f]{64}', digest) or (expected and digest != expected):
                raise ValueError('Conflicting published digest: ' + name)
            reused[name] = digest
        elif name in old and not bootstrap:
            raise ValueError('Missing unchanged release asset: ' + name)
        else:
            changed[name] = entry
    return dict(changed=changed, reused=reused, pins={k: v for k, v in pins.items() if k in current})


def plan():
    releases = pages('releases')
    last = previous(releases, os.environ['VERSION'])
    old, pins, existing = {}, {}, {}
    bootstrap = True
    if last:
        tag = last['tag_name']
        print('Previous stable desktop:', tag)
        tree = json.loads(gh('api', f'repos/{{owner}}/{{repo}}/git/trees/{tag}?recursive=1'))
        if tree.get('truncated'):
            raise ValueError('Previous release tree was truncated')
        if any(row['path'] == str(CATALOG) for row in tree['tree']):
            old = inventory(json.loads(gh('api', '-H', 'Accept: application/vnd.github.raw+json',
                f'repos/{{owner}}/{{repo}}/contents/{CATALOG}?ref={tag}')), require_runner=False)
        if any(a['name'] == LOCK for a in pages(f"releases/{last['id']}/assets")):
            pins = json.loads(gh('release', 'download', tag, '-p', LOCK, '-O', '-'))
            bootstrap = False
    for r in releases:
        if r['draft'] or not re.fullmatch(r'official-plugins-[1-9]\d*', r['tag_name']):
            continue
        for a in pages(f"releases/{r['id']}/assets"):
            if a['name'] in existing:
                raise ValueError('Duplicate release asset: ' + a['name'])
            existing[a['name']] = (a.get('digest') or '').removeprefix('sha256:')
    for name, value in json.loads(Path('module', LOCK).read_text()).items():
        if name in pins and pins[name] != value:
            raise ValueError('Cannot repin an existing asset: ' + name)
        pins[name] = value
    result = delta(inventory(json.loads(CATALOG.read_text())), old, pins, existing, bootstrap)
    targets = sorted({v['target'] for v in result['changed'].values()})
    matrix = [dict(target=t, runner=RUNNERS[t], arch='arm64' if t.endswith('arm64') else 'x64') for t in targets]
    print('Build:', list(result['changed']), 'Skip:', list(result['reused']))
    with open(os.environ['GITHUB_OUTPUT'], 'a') as output:
        print('matrix=' + json.dumps(matrix), file=output)
        print('plan=' + json.dumps(result), file=output)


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


def build(changed):
    out = Path('unsigned')
    out.mkdir()
    bash = resolve_bash()
    for name, entry in changed.items():
        if entry['target'] != os.environ['TARGET']:
            continue
        directory = Path('module', entry['module'])
        # Intel Mac runners need just over 30 minutes to build Core twice; the job itself stops at 60.
        subprocess.run([bash, 'scripts/build/ci.sh'], cwd=directory, check=True, timeout=2700)
        # Native package scripts may spell Darwin as macos. Normalize only the asset name.
        archive, = (directory / 'dist').glob('*.zip')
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


def finish(plan):
    out = Path('signed')
    out.mkdir()
    lock = plan['reused'].copy()
    if plan['changed']:
        from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
        from cryptography.hazmat.primitives.serialization import Encoding, PublicFormat
        raw = base64.b64decode(os.environ['SIGNING_KEY'].strip(), validate=True)
        if len(raw) not in (32, 64):
            raise ValueError('Expected an Ed25519 seed or private key')
        key = Ed25519PrivateKey.from_private_bytes(raw[:32])
        public = key.public_key().public_bytes(Encoding.Raw, PublicFormat.Raw).hex()
        key_id, = [k for k, v in json.loads(os.environ['PUBLISHERS']).items()
                   if v == public and re.fullmatch('[a-z0-9._-]+', k)]
        for name, entry in plan['changed'].items():
            sign(Path('unsigned', name), out / name, entry, key, key_id)
            lock[name] = hashlib.sha256((out / name).read_bytes()).hexdigest()
            if plan['pins'].get(name, lock[name]) != lock[name]:
                raise ValueError('Pinned package mismatch: ' + name)
    (out / LOCK).write_text(json.dumps(lock, sort_keys=True, indent=2) + '\n')


def publish(changed):
    if not changed:
        print('No new official plugins; skipping upload')
        return
    releases = pages('releases')
    volumes = {int(r['tag_name'].split('-')[-1]): r for r in releases
               if re.fullmatch('official-plugins-[1-9][0-9]*', r['tag_name']) and not r['draft']}
    volume = max(volumes, default=0)
    counts = {}
    lock = json.loads(Path('signed', LOCK).read_text())
    pending = set(changed)
    for n, release in volumes.items():
        assets = pages(f"releases/{release['id']}/assets")
        counts[n] = len(assets)
        for a in assets:
            if a['name'] in changed:
                if a.get('digest') != 'sha256:' + lock[a['name']]:
                    raise ValueError('Existing asset differs: ' + a['name'])
                pending.discard(a['name'])
    for name in sorted(pending):
        archive = Path('signed', name)
        if hashlib.sha256(archive.read_bytes()).hexdigest() != lock[name]:
            raise ValueError('Artifact changed: ' + name)
        if not volume or counts[volume] >= 1000:
            volume += 1
            tag = f'official-plugins-{volume}'
            gh('release', 'create', tag, '--prerelease', '--latest=false', '--target', os.environ['GITHUB_SHA'],
               '--title', f'Lithe Official Plugins {volume}', '--notes', 'Versioned official plugin packages for Lithe Desktop.')
            counts[volume] = 0
        gh('release', 'upload', f'official-plugins-{volume}', str(archive))
        counts[volume] += 1


if __name__ == '__main__':
    if sys.argv[1] == 'plan':
        plan()
    else:
        data = json.loads(os.environ['PLAN'])
        if sys.argv[1] == 'sign':
            finish(data)
        else:
            {'build': build, 'publish': publish}[sys.argv[1]](data['changed'])
