import hashlib
import io
import lzma
import os
from pathlib import Path
import struct
import tempfile
import unittest
from unittest.mock import patch

import apple_sdk as sdk


class AppleSDK(unittest.TestCase):
    def test_pbzx_supports_xz_and_raw_blocks_and_rejects_truncation(self):
        raw = b'content' * 100
        xz = lzma.compress(raw)
        payload = (struct.pack('>4sQQQ', b'pbzx', 1 << 24, len(raw), len(xz)) + xz
                   + struct.pack('>QQ', 3, 3) + b'end')
        out = io.BytesIO()
        sdk.unpack_pbzx(io.BytesIO(payload), out)
        self.assertEqual(out.getvalue(), raw + b'end')
        with self.assertRaisesRegex(ValueError, 'Truncated'):
            sdk.unpack_pbzx(io.BytesIO(payload[:-1]), io.BytesIO())

    def test_requires_two_apple_urls(self):
        with patch.dict(os.environ, LITHE_APPLE_SDK_URL='', LITHE_APPLE_TOOLS_URL=''):
            default = sdk.urls()
            os.environ['LITHE_APPLE_SDK_URL'] = default[sdk.SDK]
            with self.assertRaisesRegex(ValueError, 'both Apple'):
                sdk.urls()
            os.environ['LITHE_APPLE_TOOLS_URL'] = default[sdk.TOOLS].replace('apple.com', 'apple.com.example')
            with self.assertRaisesRegex(ValueError, 'both Apple'):
                sdk.urls()
            os.environ['LITHE_APPLE_TOOLS_URL'] = default[sdk.TOOLS]
            self.assertEqual(sdk.urls(), default)

    def test_verify_before_reuse_and_repair_only_corrupt_package(self):
        packages = {name: hashlib.sha256(name.encode()).hexdigest() for name in sdk.PACKAGES}
        with tempfile.TemporaryDirectory() as folder, patch.object(sdk, 'PACKAGES', packages), \
                patch.dict(os.environ, LITHE_APPLE_SDK_URL='', LITHE_APPLE_TOOLS_URL=''), \
                patch.object(sdk.subprocess, 'run') as run:
            cache = Path(folder)
            for name in packages:
                (cache / name).write_text(name)
            sdk.download(cache)
            run.assert_not_called()
            (cache / sdk.TOOLS).write_bytes(b'corrupt')

            def fetch(args, cwd, check):
                self.assertTrue(check)
                self.assertNotIn(sdk.urls()[sdk.SDK], args)
                self.assertIn(sdk.urls()[sdk.TOOLS], args)
                (Path(cwd) / sdk.TOOLS).write_text(data)

            run.side_effect = fetch
            data = 'bad download'
            with self.assertRaisesRegex(ValueError, 'SHA-256 mismatch'):
                sdk.download(cache)
            self.assertEqual((cache / sdk.TOOLS).read_bytes(), b'corrupt')
            data = sdk.TOOLS
            sdk.download(cache)
            self.assertTrue(sdk.verified(cache / sdk.TOOLS))
            self.assertEqual(set(os.listdir(cache)), set(packages))


if __name__ == '__main__':
    unittest.main()
