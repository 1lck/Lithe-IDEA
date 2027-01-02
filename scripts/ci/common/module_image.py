"""Validate native plugin image headers without executing target code."""
import struct


def check_image(data, platform, arch, library):
    try:
        _check_image(data, platform, arch, library)
    except struct.error as exc:
        raise ValueError(f'Expected {platform}-{arch} image header') from exc


def _check_image(data, platform, arch, library):
    # Only thin, little-endian, 64-bit images. A PIE executable can be ET_DYN,
    # so distinguish it from this plugin's entryless ELF shared object.
    if platform == 'macos':
        cpu = {'arm64': 0x100000c, 'amd64': 0x1000007}[arch]
        magic, machine, _, kind = struct.unpack_from('<IIII', data)
        valid = (magic, machine, kind) == (0xfeedfacf, cpu, 6 if library else 2)
    elif platform == 'linux':
        cpu = {'arm64': 183, 'amd64': 62}[arch]
        kind, machine, _, entry = struct.unpack_from('<HHIQ', data, 16)
        valid = (data.startswith(b'\x7fELF\x02\x01') and machine == cpu and
                 (kind == 3 and entry == 0 if library else kind in (2, 3) and entry != 0))
    elif platform == 'windows':
        cpu = {'arm64': 0xaa64, 'amd64': 0x8664}[arch]
        offset, = struct.unpack_from('<I', data, 0x3c)
        magic, machine, flags, fmt = struct.unpack_from('<4sH16xHH', data, offset)
        valid = (data.startswith(b'MZ') and magic == b'PE\0\0' and machine == cpu and
                 fmt == 0x20b and flags & 2 and bool(flags & 0x2000) == library)
    else:
        raise ValueError(f'Unknown platform: {platform}')
    if not valid:
        raise ValueError(f'Expected {platform}-{arch} {"library" if library else "executable"}')
