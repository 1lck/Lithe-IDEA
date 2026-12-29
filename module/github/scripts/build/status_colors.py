"""Validate the panel palette and emit a read-only Zig module into the build directory."""
import json
from pathlib import Path
import re
import sys

STATES = ('reviewRequested', 'reReviewRequested', 'waitingForAuthor', 'updatedSinceReview',
          'reviewed', 'draft', 'unknown', 'ready', 'issueOpen', 'closed', 'merged')
CHANNELS = ('icon', 'foreground', 'background')


def unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f'duplicate key: {key}')
        result[key] = value
    return result


def validate(raw):
    colors = json.loads(raw, object_pairs_hook=unique)
    if not isinstance(colors, dict) or set(colors) != set(STATES):
        raise ValueError(f'expected exactly these states: {STATES}')
    for name, entry in colors.items():
        if not isinstance(entry, dict) or set(entry) != set(CHANNELS):
            raise ValueError(f'{name}: expected {CHANNELS}')
        for field, value in entry.items():
            if not isinstance(value, str) or not re.fullmatch('#[0-9a-fA-F]{6}', value):
                raise ValueError(f'{name}.{field}: expected #RRGGBB')
    return colors


def generate(colors):
    yield 'const c = @import("c");'
    yield 'pub const Style = struct { icon: c.VivaColor, foreground: c.VivaColor, background: c.VivaColor };'
    for name in STATES:
        yield f'pub const {name} = Style{{'
        for field in CHANNELS:
            r, g, b = bytes.fromhex(colors[name][field][1:])
            yield f'    .{field} = .{{ .r = {r}, .g = {g}, .b = {b}, .a = 255, .token = c.VIVA_COLOR_LITERAL }},'
        yield '};'


if __name__ == '__main__':
    source = Path('frontend/status-colors.json')
    try:
        palette = validate(source.read_text(encoding='utf-8'))
    except ValueError as error:
        sys.exit(f'{source}: {error}')
    if len(sys.argv) > 1:
        Path(sys.argv[1]).write_text('\n'.join(generate(palette)) + '\n', encoding='utf-8')
