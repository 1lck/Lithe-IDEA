"""Extract the macOS SDK and compiler runtime on an authorized Ubuntu host."""

import hashlib
import lzma
import os
from pathlib import Path
import struct
import subprocess
import sys
import tempfile
from urllib.parse import urlsplit


# Apple Software Update, Command Line Tools 27.3. LLVM 19 needs the bundled 26.5 SDK.
PRODUCT = '142-28105'
CDN = (f'https://swcdn.apple.com/content/downloads/08/36/{PRODUCT}-A_F0FG4R1Z8A/'
       'izhlhjech0hbdntjjczgxtbxekul3hbw4l')
SDK = 'CLTools_macOSLMOS_SDK.pkg'
TOOLS = 'CLTools_Executables.pkg'
PACKAGES = {
    SDK: '66a9f690e2920f16ecde0b28f718285f577d69ec3fac1f40d4e9ac2d4cb3c04d',
    TOOLS: '79e98a9a124171de68b51f0bad7ae9fef2dd285a556d9ca54a6177db7bb9608e',
}


def urls():
    sdk = os.environ.get('LITHE_APPLE_SDK_URL')
    tools = os.environ.get('LITHE_APPLE_TOOLS_URL')
    if not sdk and not tools:
        return {name: f'{CDN}/{name}' for name in PACKAGES}
    result = {SDK: sdk, TOOLS: tools}
    for name, url in result.items():
        parsed = urlsplit(url or '')
        if (parsed.scheme != 'https' or parsed.netloc != 'swcdn.apple.com'
                or not parsed.path.endswith('/' + name) or parsed.query or parsed.fragment):
            raise ValueError(f'Configure both Apple Software Update URLs. Expected swcdn.apple.com/{name}')
    return result


def verified(path):
    if not path.is_file():
        return False
    with path.open('rb') as stream:
        digest = hashlib.sha256()
        while chunk := stream.read(1024 * 1024):
            digest.update(chunk)
        return digest.hexdigest() == PACKAGES[path.name]


def download(cache):
    packages = urls()
    cache.mkdir(mode=0o700, parents=True, exist_ok=True)
    missing = [name for name in PACKAGES if not verified(cache / name)]
    if not missing:
        return
    # Keep the cache local to this host. Parallel jobs only see verified, complete files.
    with tempfile.TemporaryDirectory(dir=cache) as tmp:
        subprocess.run(['curl', '--proto', '=https', '--parallel', '--fail-early', '--retry', '3',
                        '--max-time', '600', '-gfsSL', '--remote-name-all',
                        *[packages[name] for name in missing]], cwd=tmp, check=True)
        for name in missing:
            package = Path(tmp) / name
            if not verified(package):
                raise ValueError(f'Apple package SHA-256 mismatch: {name}')
            package.replace(cache / name)


def unpack_pbzx(source, output):
    # The XAR Payload is a cpio archive split into independent XZ or raw blocks.
    magic, block_size = struct.unpack('>4sQ', source.read(12))
    if magic != b'pbzx' or block_size != 16 * 1024 * 1024:
        raise ValueError('Unexpected Apple PBZX header')
    while header := source.read(16):
        size, length = struct.unpack('>QQ', header)
        if not 0 < length <= size <= block_size:
            raise ValueError('Invalid Apple PBZX block sizes')
        data = source.read(length)
        if len(data) != length:
            raise ValueError('Truncated Apple PBZX block')
        if length < size:
            data = lzma.decompress(data, format=lzma.FORMAT_XZ)
        if len(data) != size:
            raise ValueError('Apple PBZX block size mismatch')
        output.write(data)


def extract(package, member, root):
    with subprocess.Popen(['bsdtar', '-xOf', package, 'Payload'], stdout=subprocess.PIPE) as xar, \
            subprocess.Popen(['bsdtar', '-xf', '-', '-C', root, './' + member], stdin=subprocess.PIPE) as cpio:
        unpack_pbzx(xar.stdout, cpio.stdin)
    if xar.returncode or cpio.returncode:
        raise ValueError(f'Could not extract {member} from {package.name}')
    return root / member


def install(destination):
    cache = Path(os.environ.get('XDG_CACHE_HOME') or Path.home() / '.cache') / 'lithe/apple-clt' / PRODUCT
    download(cache)
    destination.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=destination.parent) as tmp:
        tools = 'Library/Developer/CommandLineTools'
        sdk = extract(cache / SDK, f'{tools}/SDKs/MacOSX26.5.sdk', Path(tmp))
        runtime = extract(cache / TOOLS, f'{tools}/usr/lib/clang/21/lib/darwin/libclang_rt.osx.a', Path(tmp))
        runtime.rename(sdk / runtime.name)
        sdk.rename(destination)


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit('Usage: python3 scripts/ci/common/apple_sdk.py <new SDKROOT directory>')
    install(Path(sys.argv[1]))
