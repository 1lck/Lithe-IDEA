import base64
import contextlib
import hashlib
import json
import os
from pathlib import Path, PureWindowsPath
import shutil
import struct
import subprocess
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
DRAFT = dict(id=3, tag_name='official-plugins-3', draft=True, prerelease=True)


def asset(name, digit):
    return dict(name=name, digest='sha256:' + digit * 64)


def run(number, names, expired=False, event='push', head_repository=None):
    return dict(id=number, head_sha=f'sha{number}', event=event, repository={'id': 1},
                head_repository=head_repository or {'id': 1},
                artifacts=[dict(name='unsigned-' + n, expired=expired) for n in names])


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
    def __init__(self, releases, assets=None, lock=None, runs=()):
        self.releases, self.assets, self.lock, self.runs, self.calls = releases, assets or {}, lock, runs, []

    def pages(self, endpoint):
        return self.releases if endpoint == 'releases' else self.assets.get(int(endpoint.split('/')[1]), [])

    def gh(self, *args):
        if args[:2] == ('release', 'download'):
            return json.dumps(self.lock)
        if args[0] == 'api' and '/workflows/' in args[1]:
            return json.dumps({'workflow_runs': self.runs})
        if args[0] == 'api':
            return json.dumps(next(r for r in self.runs if f"/runs/{r['id']}/" in args[1]))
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
        opt = {'id': 'dev.lithe.test.opt', 'version': '0.1.0', 'defaultBundled': False, 'optional': True,
               'localArchive': 'opt/dist/package', 'target': 'linux-amd64'}
        opt_zip = 'dev.lithe.test.opt-0.1.0-linux-amd64.zip'
        self.assertEqual(p.inventory({'plugins': [ALPHA, opt, {**ALPHA, 'id': 'dev.lithe.test.hidden', 'defaultBundled': False}]}),
                         {ALPHA_ZIP: dict(target='linux-amd64', module='alpha', id='dev.lithe.test.alpha', version='0.1.1'),
                          opt_zip: dict(target='linux-amd64', module='opt', id='dev.lithe.test.opt', version='0.1.0')})
        for bad in ({**ALPHA, 'optional': True}, {**opt, 'updateOnly': True}, {**ALPHA, 'updateOnly': True}):
            with self.assertRaisesRegex(ValueError, 'Conflicting module distribution flags'):
                p.inventory({'plugins': [bad]})
        for bad in ({**ALPHA, 'target': 'windows-arm64'}, {**ALPHA, 'target': '../bad'}, {**ALPHA, 'version': '../bad'}):
            with self.assertRaisesRegex(ValueError, 'Invalid module identity or target'):
                p.inventory({'plugins': [bad]})
        with self.assertRaisesRegex(ValueError, 'Duplicate module'):
            p.inventory({'plugins': [ALPHA, dict(ALPHA)]})

    def test_volumes(self):
        second = dict(VOLUME, id=2, tag_name='official-plugins-2')
        with GitHub(releases=[VOLUME, second, DESKTOP, DRAFT], assets={1: [asset('a.zip', '1')], 2: [asset('b.zip', '2')]}):
            self.assertEqual(p.volumes(p.pages('releases')), ({'a.zip': '1' * 64, 'b.zip': '2' * 64}, {1: 1, 2: 1}))
        with GitHub(releases=[VOLUME, second], assets={1: [asset('a.zip', '1')], 2: [asset('a.zip', '1')]}):
            with self.assertRaisesRegex(ValueError, 'Duplicate release asset'):
                p.volumes(p.pages('releases'))

    def test_plan_builds_only_what_no_trusted_run_built(self):
        def planned(published=(), runs=(), changed=()):
            def git(command, **_):
                self.assertEqual(command[:3] + command[4:6], ['git', 'diff', '--quiet', 'HEAD', '--'])
                return subprocess.CompletedProcess(command, int(any((command[3], path) in changed for path in command[6:])))

            out = Path('output.txt')
            out.write_text('')
            with GitHub([VOLUME, DRAFT], {1: list(published), 3: [asset(BETA_ZIP, '2')]}, runs=runs), \
                    patch.object(p.subprocess, 'run', git), patch.dict(os.environ, GITHUB_OUTPUT=str(out)):
                p.plan()
            values = {k: json.loads(v) for k, v in (line.split('=', 1) for line in out.read_text().splitlines())}
            return [m['name'] for m in values['matrix']], list(values['plan']), values['reuse']

        both = [ALPHA_ZIP, BETA_ZIP]
        with checkout([ALPHA, BETA]), patch.dict(os.environ, LITHE_MACOS_SDK_SHA256=''):
            with patch.dict(os.environ, LITHE_MACOS_SDK_SHA256='a' * 64):
                self.assertEqual(planned(runs=[run(1, both)]), ([BETA_ZIP], both, {ALPHA_ZIP: 1}))
                matching = run(2, [BETA_ZIP + '-' + 'a' * 64])
                self.assertEqual(planned(runs=[matching, run(1, both)]), ([], both, {ALPHA_ZIP: 1, BETA_ZIP: 2}))
            self.assertEqual(planned(runs=[run(1, both)], changed=[('sha1', 'scripts/ci/common/module-target.sh')]),
                             (both, both, {}))
            self.assertEqual(planned(), (both, both, {}))
            self.assertEqual(planned([asset(ALPHA_ZIP, '1')]), ([BETA_ZIP], [BETA_ZIP], {}))
            self.assertEqual(planned([asset(ALPHA_ZIP, '1'), asset(BETA_ZIP, '2')], [run(9, both)]), ([], [], {}))
            # A run that lost one build still provides the others. The newest one wins.
            self.assertEqual(planned(runs=[run(9, [ALPHA_ZIP]), run(8, [ALPHA_ZIP])]), ([BETA_ZIP], both, {ALPHA_ZIP: 9}))
            self.assertEqual(planned(runs=[run(9, [ALPHA_ZIP]), run(8, both)]), ([], both, {ALPHA_ZIP: 9, BETA_ZIP: 8}))
            self.assertEqual(planned(runs=[run(9, both)], changed={('sha9', 'module/beta')}), ([BETA_ZIP], both, {ALPHA_ZIP: 9}))
            for untrusted in (run(9, both, expired=True), run(9, both, event='pull_request'),
                              run(9, both, head_repository={'id': 2})):
                self.assertEqual(planned(runs=[untrusted]), (both, both, {}))

    def test_fetch(self):
        with patch.object(p, 'gh') as gh:
            p.fetch({ALPHA_ZIP: 9})
            gh.assert_called_once_with('run', 'download', '9', '-n', 'unsigned-' + ALPHA_ZIP, '-D', 'unsigned')

    def test_lock_needs_every_package_published(self):
        def locked(assets, previous=None):
            shutil.rmtree('signed', ignore_errors=True)
            files = {1: assets, 3: [asset(BETA_ZIP, '2')], 10: [asset(p.LOCK, '0')] if previous else []}
            with GitHub(releases=[DESKTOP, VOLUME, DRAFT], assets=files, lock=previous), \
                    patch.dict(os.environ, VERSION='0.9.0'):
                p.lock()
            return json.loads(Path('signed', p.LOCK).read_text())

        with checkout([ALPHA, BETA]):
            both = [asset(ALPHA_ZIP, '1'), asset(BETA_ZIP, '2'), asset('retired.zip', '3')]
            expected = {ALPHA_ZIP: '1' * 64, BETA_ZIP: '2' * 64}
            self.assertEqual(locked(both), expected)
            self.assertEqual(locked(both, {ALPHA_ZIP: '1' * 64, 'retired.zip': '3' * 64}), expected)
            # A draft holds beta, but only a published package can ship.
            with self.assertRaisesRegex(SystemExit, BETA_ZIP):
                locked([asset(ALPHA_ZIP, '1')])
            self.assertFalse(Path('signed').exists())
            with self.assertRaisesRegex(ValueError, 'Conflicting published digest'):
                locked(both, {ALPHA_ZIP: '4' * 64})
            with self.assertRaisesRegex(ValueError, 'Conflicting published digest'):
                locked([dict(asset(ALPHA_ZIP, '1'), digest=None), asset(BETA_ZIP, '2')])

    def test_publish_appends_to_the_newest_existing_volume(self):
        def published(github):
            with github:
                try:
                    p.publish({ALPHA_ZIP: {}, BETA_ZIP: {}})
                finally:
                    # No outcome may create, edit or replace a release or its files.
                    for call in github.calls:
                        self.assertEqual(call[:2], ('release', 'upload'))
                        self.assertNotIn('--clobber', call)
            return github.calls

        def upload(tag, name):
            return ('release', 'upload', tag, str(Path('signed', name)))

        first = {1: [asset(ALPHA_ZIP, '1')]}
        with checkout([]):
            Path('signed').mkdir()
            unsigned = GitHub([VOLUME], first)
            with self.assertRaisesRegex(SystemExit, 'Not signed: ' + BETA_ZIP):
                published(unsigned)
            self.assertEqual(unsigned.calls, [])
            Path('signed', BETA_ZIP).write_bytes(b'zip')
            self.assertEqual(published(GitHub([VOLUME, DRAFT], first)), [upload('official-plugins-1', BETA_ZIP)])
            self.assertEqual(published(GitHub([VOLUME, dict(VOLUME, id=2, tag_name='official-plugins-2')], first)),
                             [upload('official-plugins-2', BETA_ZIP)])
            self.assertEqual(published(GitHub([VOLUME], {1: [asset(ALPHA_ZIP, '1'), asset(BETA_ZIP, '2')]})), [])
            full = {1: [asset(f'{i}.zip', '1') for i in range(999)]}
            for github, message in ((GitHub([VOLUME], full), 'official-plugins-2 by hand'),
                                    (GitHub([DRAFT]), 'no published official-plugins-N')):
                with self.assertRaisesRegex(SystemExit, message):
                    published(github)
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

    def package(self, machine=62, mode=0o100755):
        dist = Path('module', 'alpha', 'dist')
        dist.mkdir(parents=True, exist_ok=True)
        path = dist / ALPHA_ZIP
        with zipfile.ZipFile(path, 'w') as archive:
            info = zipfile.ZipInfo('bin/alpha')
            info.create_system = 3
            info.external_attr = mode << 16
            archive.writestr(info, struct.pack('<16sHHIQ', b'\x7fELF\x02\x01', 3, machine, 1, 4096))
            archive.writestr('plugin.json', json.dumps(dict(ALPHA, backend={'launch': {'path': info.filename}})))
        return path

    def test_build(self):
        with checkout([ALPHA]):
            archive = self.package()
            with patch.object(p, 'resolve_bash', return_value=r'C:\Git\usr\bin\bash.exe'), \
                    patch.object(p.subprocess, 'check_output', return_value='linux\namd64\n'), \
                    patch.object(p.subprocess, 'run') as run, \
                    patch.dict(os.environ, TARGET='linux-amd64', PACKAGE=ALPHA_ZIP):
                p.build()
            run.assert_called_once_with([r'C:\Git\usr\bin\bash.exe', 'scripts/build/ci.sh'],
                                        cwd=Path('module', 'alpha'), check=True, timeout=2700)
            self.assertEqual(Path('unsigned', ALPHA_ZIP).read_bytes(), archive.read_bytes())

    def test_linux_cross_build_cannot_upload_host_code(self):
        with checkout([ALPHA, BETA]), patch.object(p.subprocess, 'run') as run, \
                patch.object(p.subprocess, 'check_output', return_value='linux\narm64\n'), \
                patch.dict(os.environ, TARGET='linux-amd64', PACKAGE=ALPHA_ZIP, LITHE_MODULE_TARGET=''):
            with self.assertRaisesRegex(ValueError, 'explicit Linux'):
                p.build()
            run.assert_not_called()
            os.environ['LITHE_MODULE_TARGET'] = 'linux-amd64'
            self.package(machine=183)
            with self.assertRaisesRegex(ValueError, 'linux-amd64 executable'):
                p.build()
            self.assertFalse(Path('unsigned').exists())
            self.assertEqual(run.call_args.args[0][1:], ['scripts/build/plugin.sh', 'package'])
            self.package(mode=0o100644)
            with self.assertRaisesRegex(ValueError, 'executable file'):
                p.build(all_modules=True)
            self.package()
            p.build(all_modules=True)
            self.assertEqual(run.call_count, 3)
            os.environ['PACKAGE'] = BETA_ZIP
            with self.assertRaisesRegex(ValueError, 'differs from the build matrix'):
                p.build()


if __name__ == '__main__':
    unittest.main()
