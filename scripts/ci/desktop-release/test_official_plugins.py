import base64
import hashlib
import json
import os
from pathlib import Path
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


if __name__ == '__main__':
    unittest.main()
