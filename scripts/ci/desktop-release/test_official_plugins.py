import base64
import hashlib
import json
import os
from pathlib import Path, PureWindowsPath
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import official_plugins as p


class OfficialPackages(unittest.TestCase):
    def test_previous(self):
        rows = [dict(tag_name='desktop-v' + v, draft=False, prerelease=False)
                for v in ('1.0.9', '1.0.10', '1.0.11', '2.0.0')]
        self.assertEqual(p.previous(rows, '1.0.11')['tag_name'], 'desktop-v1.0.10')
        rows[1]['draft'] = True
        self.assertEqual(p.previous(rows, '1.0.11')['tag_name'], 'desktop-v1.0.9')

    def test_delta(self):
        old = {'a-1': {}, 'b-1': {}}
        pins = dict.fromkeys(old, '1' * 64)
        self.assertFalse(p.delta(old, old, pins, pins, False)['changed'])
        self.assertEqual(p.delta(old, old, {}, {}, True)['changed'], old)
        new = {'a-2': {}, 'b-1': {}}
        self.assertEqual(p.delta(new, old, pins, pins, False)['changed'], {'a-2': {}})
        self.assertFalse(p.delta(new, old, pins, {**pins, 'a-2': '2'*64}, False)['changed'])
        self.assertFalse(p.delta({'b-1': {}}, old, pins, pins, False)['changed'])
        with self.assertRaisesRegex(ValueError, 'Missing unchanged'):
            p.delta(old, old, pins, {}, False)
        with self.assertRaisesRegex(ValueError, 'Conflicting'):
            p.delta(old, old, pins, {**pins, 'a-1': '2'*64}, False)

    def test_inventory_retired_targets(self):
        entry = {
            'id': 'dev.lithe.test.fixture',
            'version': '0.1.1',
            'defaultBundled': True,
            'localArchive': 'fixture/dist/package',
            'target': 'windows-arm64',
        }
        catalog = {'schemaVersion': 1, 'plugins': [entry]}
        # Current catalog must still reject targets with no release runner.
        with self.assertRaisesRegex(ValueError, 'Invalid module identity or target'):
            p.inventory(catalog)
        # Historical catalogs may contain targets that were retired in later releases.
        self.assertEqual(
            p.inventory(catalog, require_runner=False),
            {'dev.lithe.test.fixture-0.1.1-windows-arm64.zip': {
                'target': 'windows-arm64',
                'module': 'fixture',
                'id': 'dev.lithe.test.fixture',
                'version': '0.1.1',
            }},
        )
        # Historical catalogs still reject malformed targets and duplicate entries.
        with self.assertRaisesRegex(ValueError, 'Invalid module identity or target'):
            p.inventory({'plugins': [{**entry, 'target': '../bad'}]}, require_runner=False)
        with self.assertRaisesRegex(ValueError, 'Duplicate module'):
            p.inventory({'plugins': [entry, dict(entry)]}, require_runner=False)

    def test_plan_allows_retired_target_in_previous_release(self):
        old_catalog = {'schemaVersion': 1, 'plugins': [
            {'id': 'dev.lithe.test.alpha', 'version': '0.1.1', 'defaultBundled': True,
             'localArchive': 'alpha/dist/package', 'target': 'linux-amd64'},
            {'id': 'dev.lithe.test.alpha', 'version': '0.1.1', 'defaultBundled': True,
             'localArchive': 'alpha/dist/package', 'target': 'windows-arm64'},
        ]}
        current_catalog = {'schemaVersion': 1, 'plugins': [
            {'id': 'dev.lithe.test.alpha', 'version': '0.1.1', 'defaultBundled': True,
             'localArchive': 'alpha/dist/package', 'target': 'linux-amd64'},
            {'id': 'dev.lithe.test.beta', 'version': '0.1.2', 'defaultBundled': True,
             'localArchive': 'beta/dist/package', 'target': 'linux-amd64'},
        ]}
        linux_digest = '1' * 64
        retired_digest = '2' * 64
        old_lock = {
            'dev.lithe.test.alpha-0.1.1-linux-amd64.zip': linux_digest,
            'dev.lithe.test.alpha-0.1.1-windows-arm64.zip': retired_digest,
        }
        releases = [
            {'id': 10, 'tag_name': 'desktop-v0.8.39', 'draft': False, 'prerelease': False},
            {'id': 11, 'tag_name': 'official-plugins-1', 'draft': False, 'prerelease': True},
        ]
        pages_map = {
            'releases': releases,
            'releases/10/assets': [{'name': p.LOCK}],
            'releases/11/assets': [
                {'name': 'dev.lithe.test.alpha-0.1.1-linux-amd64.zip', 'digest': 'sha256:' + linux_digest},
                {'name': 'dev.lithe.test.alpha-0.1.1-windows-arm64.zip', 'digest': 'sha256:' + retired_digest},
            ],
        }

        def fake_gh(*args):
            if args[0] == 'api' and 'git/trees/desktop-v0.8.39' in args[-1]:
                return json.dumps({'truncated': False, 'tree': [{'path': str(p.CATALOG)}]})
            if args[0] == 'api' and 'contents/module/official-plugins.json?ref=desktop-v0.8.39' in args[-1]:
                return json.dumps(old_catalog)
            if args[:4] == ('release', 'download', 'desktop-v0.8.39', '-p'):
                return json.dumps(old_lock)
            raise AssertionError(f'unexpected gh call: {args}')

        with tempfile.TemporaryDirectory() as folder:
            cwd = os.getcwd()
            try:
                os.chdir(folder)
                Path('module').mkdir()
                p.CATALOG.write_text(json.dumps(current_catalog))
                Path('module', p.LOCK).write_text('{}')
                out = Path(folder, 'github_output.txt')
                with patch.object(p, 'pages', side_effect=lambda ep: pages_map[ep]), \
                        patch.object(p, 'gh', side_effect=fake_gh), \
                        patch.dict(os.environ, VERSION='0.9.0', GITHUB_OUTPUT=str(out)):
                    p.plan()
                lines = dict(line.split('=', 1) for line in out.read_text().splitlines())
                plan_data = json.loads(lines['plan'])
                matrix = json.loads(lines['matrix'])
                self.assertEqual(list(plan_data['reused']), ['dev.lithe.test.alpha-0.1.1-linux-amd64.zip'])
                self.assertEqual(list(plan_data['changed']), ['dev.lithe.test.beta-0.1.2-linux-amd64.zip'])
                self.assertEqual(plan_data['pins'], {'dev.lithe.test.alpha-0.1.1-linux-amd64.zip': linux_digest})
                self.assertEqual(matrix, [{'target': 'linux-amd64', 'runner': 'ubuntu-24.04', 'arch': 'x64'}])
            finally:
                os.chdir(cwd)

    def test_publish(self):
        with tempfile.TemporaryDirectory() as folder:
            cwd = os.getcwd()
            try:
                os.chdir(folder)
                Path('signed').mkdir()
                name = 'fixture.zip'
                Path('signed', name).write_bytes(b'fixture')
                digest = hashlib.sha256(b'fixture').hexdigest()
                Path('signed', p.LOCK).write_text(json.dumps({name: digest}))
                volume = dict(id=1, tag_name='official-plugins-1', draft=False)
                with patch.object(p, 'gh') as gh, patch.object(p, 'pages') as pages, patch.dict(os.environ, GITHUB_SHA='test'):
                    p.publish({})
                    pages.assert_not_called()
                    pages.side_effect = [[volume], [dict(name=name, digest='sha256:' + digest)]]
                    p.publish({name: {}})
                    gh.assert_not_called()
                    pages.side_effect = [[volume], [dict(name=str(i)) for i in range(1000)]]
                    p.publish({name: {}})
                    self.assertEqual(gh.call_args_list[0].args[:3], ('release', 'create', 'official-plugins-2'))
                    self.assertEqual(gh.call_args_list[1].args, ('release', 'upload', 'official-plugins-2', str(Path('signed', name))))
            finally:
                os.chdir(cwd)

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

    def test_build_uses_resolved_bash(self):
        with tempfile.TemporaryDirectory() as folder:
            cwd = os.getcwd()
            try:
                os.chdir(folder)
                dist = Path('module', 'fixture', 'dist')
                dist.mkdir(parents=True)
                (dist / 'fixture.zip').write_bytes(b'zip')
                changed = {'fixture.zip': {'target': 'windows-amd64', 'module': 'fixture'}}
                with patch.object(p, 'resolve_bash', return_value=r'C:\Git\usr\bin\bash.exe'), \
                        patch.object(p.subprocess, 'run') as run, \
                        patch.dict(os.environ, TARGET='windows-amd64'):
                    p.build(changed)
                run.assert_called_once_with(
                    [r'C:\Git\usr\bin\bash.exe', 'scripts/build/ci.sh'],
                    cwd=Path('module', 'fixture'),
                    check=True,
                    timeout=2700,
                )
            finally:
                os.chdir(cwd)


if __name__ == '__main__':
    unittest.main()
