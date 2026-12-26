import base64
import contextlib
import hashlib
import json
import os
from pathlib import Path, PureWindowsPath
import shutil
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import official_plugins as p


ALPHA = {'id': 'dev.lithe.test.alpha', 'version': '0.1.1', 'defaultBundled': True,
         'localArchive': 'alpha/dist/package', 'target': 'linux-amd64'}
BETA = {'id': 'dev.lithe.test.beta', 'version': '0.1.2', 'updateOnly': True,
        'localArchive': 'beta/dist/package', 'target': 'darwin-arm64'}
ALPHA_ZIP = 'dev.lithe.test.alpha-0.1.1-linux-amd64.zip'
BETA_ZIP = 'dev.lithe.test.beta-0.1.2-darwin-arm64.zip'
DESKTOP = dict(id=10, tag_name='desktop-v0.8.39', draft=False, prerelease=False)
VOLUME = dict(id=1, tag_name='official-plugins-1', draft=False, prerelease=True)
DRAFT = dict(id=2, tag_name='official-plugins-2', draft=True, prerelease=True)


def asset(name, digit, state='uploaded'):
    return dict(name=name, digest='sha256:' + digit * 64, state=state)


@contextlib.contextmanager
def checkout(plugins):
    cwd = os.getcwd()
    with tempfile.TemporaryDirectory() as folder:
        try:
            os.chdir(folder)
            Path('module').mkdir()
            p.CATALOG.write_text(json.dumps({'schemaVersion': 1, 'plugins': plugins}))
            Path('module', p.LOCK).write_text('{}')
            yield
        finally:
            os.chdir(cwd)


class GitHub:
    """Serves releases from memory and records the calls that change them."""
    def __init__(self, releases, assets=None, lock=None):
        self.releases, self.assets, self.lock, self.calls = releases, assets or {}, lock, []

    def pages(self, endpoint):
        return self.releases if endpoint == 'releases' else self.assets.get(int(endpoint.split('/')[1]), [])

    def gh(self, *args):
        if args[:2] == ('release', 'download'):
            return json.dumps(self.lock)
        self.calls.append(args)
        return ''

    def __enter__(self):
        self.patches = [patch.object(p, 'pages', self.pages), patch.object(p, 'gh', self.gh)]
        for item in self.patches:
            item.start()
        return self

    def __exit__(self, *_):
        for item in self.patches:
            item.stop()


class OfficialPackages(unittest.TestCase):
    def test_previous(self):
        rows = [dict(tag_name='desktop-v' + v, draft=False, prerelease=False)
                for v in ('1.0.9', '1.0.10', '1.0.11', '2.0.0')]
        self.assertEqual(p.previous(rows, '1.0.11')['tag_name'], 'desktop-v1.0.10')
        rows[1]['draft'] = True
        self.assertEqual(p.previous(rows, '1.0.11')['tag_name'], 'desktop-v1.0.9')

    def test_inventory(self):
        self.assertEqual(p.inventory({'plugins': [ALPHA, {**ALPHA, 'id': 'dev.lithe.test.hidden', 'defaultBundled': False}]}),
                         {ALPHA_ZIP: dict(target='linux-amd64', module='alpha', id='dev.lithe.test.alpha', version='0.1.1')})
        for bad in ({**ALPHA, 'target': 'windows-arm64'}, {**ALPHA, 'target': '../bad'}, {**ALPHA, 'version': '../bad'}):
            with self.assertRaisesRegex(ValueError, 'Invalid module identity or target'):
                p.inventory({'plugins': [bad]})
        with self.assertRaisesRegex(ValueError, 'Duplicate module'):
            p.inventory({'plugins': [ALPHA, dict(ALPHA)]})

    def test_volumes(self):
        with GitHub(releases=[VOLUME, dict(VOLUME, id=2, tag_name='official-plugins-2'), DESKTOP],
                    assets={1: [asset('a.zip', '1')], 2: [asset('b.zip', '2')]}):
            self.assertEqual(p.volumes(p.pages('releases')), ({'a.zip': '1' * 64, 'b.zip': '2' * 64}, None))
        with GitHub(releases=[VOLUME, DRAFT], assets={1: [asset('a.zip', '1')]}):
            self.assertEqual(p.volumes(p.pages('releases')), ({'a.zip': '1' * 64}, DRAFT))
        with GitHub(releases=[VOLUME, dict(VOLUME, id=2, tag_name='official-plugins-2')],
                    assets={1: [asset('a.zip', '1')], 2: [asset('a.zip', '1')]}):
            with self.assertRaisesRegex(ValueError, 'Duplicate release asset'):
                p.volumes(p.pages('releases'))
        with GitHub(releases=[DRAFT, dict(DRAFT, id=3, tag_name='official-plugins-3')]):
            with self.assertRaisesRegex(ValueError, 'official-plugins-2, official-plugins-3'):
                p.volumes(p.pages('releases'))

    def test_plan_builds_only_unpublished_packages(self):
        def planned(event, drafted=(), published=()):
            out = Path('output.txt')
            out.write_text('')
            with GitHub(releases=[VOLUME, DRAFT], assets={1: published, 2: drafted}), \
                    patch.dict(os.environ, GITHUB_EVENT_NAME=event, GITHUB_OUTPUT=str(out)):
                p.plan()
            values = dict(line.split('=', 1) for line in out.read_text().splitlines())
            matrix = json.loads(values['matrix'])
            self.assertEqual([m['name'] for m in matrix], list(json.loads(values['plan'])))
            return matrix

        with checkout([ALPHA, BETA]):
            beta = dict(name=BETA_ZIP, module='beta', target='darwin-arm64', runner='macos-15', arch='arm64')
            self.assertEqual(planned('push', published=[asset(ALPHA_ZIP, '1')]), [beta])
            self.assertEqual(planned('push', drafted=[asset(ALPHA_ZIP, '1')]), [beta])
            # An interrupted upload does not count as drafted.
            self.assertEqual(len(planned('push', drafted=[asset(ALPHA_ZIP, '1', state='starter')])), 2)
            # A manual run builds drafted packages again, but never published ones.
            self.assertEqual(planned('workflow_dispatch', published=[asset(ALPHA_ZIP, '1')],
                                     drafted=[asset(BETA_ZIP, '2')]), [beta])
            self.assertEqual(planned('push', published=[asset(ALPHA_ZIP, '1'), asset(BETA_ZIP, '2')]), [])

    def test_lock_needs_every_package_published(self):
        def locked(assets, previous=None):
            shutil.rmtree('signed', ignore_errors=True)
            files = {1: assets, 2: [asset(BETA_ZIP, '2')], 10: [asset(p.LOCK, '0')] if previous else []}
            with GitHub(releases=[DESKTOP, VOLUME, DRAFT], assets=files, lock=previous), \
                    patch.dict(os.environ, VERSION='0.9.0'):
                p.lock()
            return json.loads(Path('signed', p.LOCK).read_text())

        with checkout([ALPHA, BETA]):
            both = [asset(ALPHA_ZIP, '1'), asset(BETA_ZIP, '2'), asset('retired.zip', '3')]
            expected = {ALPHA_ZIP: '1' * 64, BETA_ZIP: '2' * 64}
            self.assertEqual(locked(both), expected)
            self.assertEqual(locked(both, {ALPHA_ZIP: '1' * 64, 'retired.zip': '3' * 64}), expected)
            # The draft holds beta, but only a published package can ship.
            with self.assertRaisesRegex(SystemExit, BETA_ZIP):
                locked([asset(ALPHA_ZIP, '1')])
            self.assertFalse(Path('signed').exists())
            with self.assertRaisesRegex(ValueError, 'Conflicting published digest'):
                locked(both, {ALPHA_ZIP: '4' * 64})
            with self.assertRaisesRegex(ValueError, 'Conflicting published digest'):
                locked([dict(asset(ALPHA_ZIP, '1'), digest=None), asset(BETA_ZIP, '2')])

    def test_draft_never_touches_published_releases(self):
        todo = {ALPHA_ZIP: {}, BETA_ZIP: {}}
        with GitHub(releases=[VOLUME], assets={1: [asset(ALPHA_ZIP, '1')]}) as github, \
                patch.dict(os.environ, GITHUB_SHA='abc'):
            p.draft(todo)
            self.assertEqual([c[:3] for c in github.calls], [
                ('release', 'create', 'official-plugins-2'), ('release', 'upload', 'official-plugins-2'),
                ('release', 'edit', 'official-plugins-2')])
            self.assertIn('--draft', github.calls[0])
            self.assertIn(str(Path('signed', BETA_ZIP)), github.calls[1])
        with GitHub(releases=[VOLUME, DRAFT], assets={1: [], 2: [asset(ALPHA_ZIP, '1')]}) as github, \
                patch.dict(os.environ, GITHUB_SHA='abc'):
            p.draft({BETA_ZIP: {}})
            self.assertEqual([c[:3] for c in github.calls], [
                ('release', 'upload', 'official-plugins-2'), ('release', 'edit', 'official-plugins-2')])
            text = github.calls[1][-1]
            self.assertIn('- dev.lithe.test.alpha 0.1.1: linux-amd64\n- dev.lithe.test.beta 0.1.2: darwin-arm64', text)
            # Nothing the workflow runs can publish the draft.
            self.assertFalse([c for c in github.calls if any(str(a).startswith('--draft=') for a in c)])
        with GitHub(releases=[VOLUME], assets={1: [asset(ALPHA_ZIP, '1'), asset(BETA_ZIP, '2')]}) as github:
            p.draft(todo)
            self.assertEqual(github.calls, [])

    def test_signature(self):
        from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
        key = Ed25519PrivateKey.generate()
        entry = dict(id='dev.lithe.test.fixture', version='0.1.0')
        with tempfile.TemporaryDirectory() as folder:
            src, dst = Path(folder, 'in.zip'), Path(folder, 'out.zip')
            with zipfile.ZipFile(src, 'w') as archive:
                archive.writestr('plugin.json', json.dumps(entry))
            p.sign(src, dst, entry, key, 'fixture')
            with zipfile.ZipFile(dst) as archive:
                doc = json.loads(archive.read('lithe-plugin-signature.json'))
                digest = hashlib.sha256(archive.read('plugin.json')).hexdigest()
                self.assertEqual(doc['files'], {'plugin.json': digest})
                payload = ('schemaVersion=1\nalgorithm=ed25519\nkeyID=fixture\n'
                           'pluginID=ZGV2LmxpdGhlLnRlc3QuZml4dHVyZQ\npluginVersion=MC4xLjA\n'
                           f'file=cGx1Z2luLmpzb24={digest}\n')
                key.public_key().verify(base64.b64decode(doc['signature']), payload.encode())

    def test_resolve_bash(self):
        self.assertEqual(p.resolve_bash(env={}, is_windows=False), 'bash')
        self.assertEqual(p.resolve_bash(env={'BASH_EXE': '/opt/bash'}, is_windows=False), '/opt/bash')

        git_bash = r'C:\Program Files\Git\usr\bin\bash.exe'
        # Prefer explicit BASH_EXE when it exists and is not WSL bash.
        self.assertEqual(
            p.resolve_bash(
                env={'BASH_EXE': git_bash},
                is_windows=True,
                which=lambda _: r'C:\Windows\System32\bash.exe',
                exists=lambda path: path == git_bash,
            ),
            git_bash,
        )
        # Reject WSL bash and derive Git Bash from git.exe.
        derived_bash = str(PureWindowsPath(r'D:\Tools\Git\cmd') / '..' / 'usr' / 'bin' / 'bash.exe')
        self.assertEqual(
            p.resolve_bash(
                env={},
                is_windows=True,
                which=lambda cmd: r'C:\Windows\System32\bash.exe' if cmd == 'bash' else r'D:\Tools\Git\cmd\git.exe',
                exists=lambda path: path == derived_bash,
            ),
            derived_bash,
        )
        # Fail closed when only WSL bash is available.
        with self.assertRaisesRegex(RuntimeError, 'WSL bash'):
            p.resolve_bash(
                env={'BASH_EXE': r'C:\Windows\System32\bash.exe'},
                is_windows=True,
                which=lambda cmd: r'C:\Windows\System32\bash.exe' if cmd == 'bash' else None,
                exists=lambda _: False,
            )

    def test_build(self):
        with checkout([ALPHA]):
            dist = Path('module', 'alpha', 'dist')
            dist.mkdir(parents=True)
            (dist / 'alpha-0.1.1-linux-x64.zip').write_bytes(b'zip')
            with patch.object(p, 'resolve_bash', return_value=r'C:\Git\usr\bin\bash.exe'), \
                    patch.object(p.subprocess, 'run') as run, \
                    patch.dict(os.environ, MODULE='alpha', PACKAGE=ALPHA_ZIP):
                p.build()
            run.assert_called_once_with([r'C:\Git\usr\bin\bash.exe', 'scripts/build/ci.sh'],
                                        cwd=Path('module', 'alpha'), check=True, timeout=2700)
            self.assertEqual(Path('unsigned', ALPHA_ZIP).read_bytes(), b'zip')


if __name__ == '__main__':
    unittest.main()
