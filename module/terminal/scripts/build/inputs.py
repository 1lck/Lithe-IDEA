"""Stage only verified ABI inputs. Never include headers from the module root."""

import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]
REV = '44f3d49d5dcdbe554901099c19b717ec682cabae'
FORK = 'github.com/Lithe-IDEA/viva'
VERSION = 'v0.7.2-0.20261222104459-' + REV[:12]
VIVA_SHA = '2d2aecb2bae0d71a8657feda4a51298832290fc41cacc7e893e793ed0fddfd13'
TERMINAL_SHA = '9ef9081e7f177a70d745e58346d65094adcd7b514d89ab2f96c4e235297b16a5'


def verified(path, expected, desktop=False):
    data = path.read_bytes()
    if desktop:  # A Windows checkout may have core.autocrlf=true.
        data = data.replace(b'\r\n', b'\n')
    digest = hashlib.sha256(data).hexdigest()
    if digest != expected:
        raise ValueError(f'ABI input mismatch: {path}: {digest}, expected {expected}')
    return data


def go(*args):
    return subprocess.check_output(['go', *args], text=True).strip()


def stage_loader(work, desktop):
    # Exercise the real desktop OpenTerminal loader, without the Core resolver,
    # a live workspace or an installed plugin. Edit only a temporary module.
    loader = work / 'loader'
    loader.mkdir()
    src = desktop / 'internal/nativeplugin'
    # Take the whole loader, so a file added to it is never missing here. The probe
    # package imports nothing else of the desktop client, so the Core resolution stays out.
    for path in sorted(src.iterdir()):
        if path.name == 'terminal_resolution.go':
            continue
        if path.suffix in ('.go', '.c', '.h') and not path.name.endswith('_test.go'):
            (loader / path.name).write_bytes(path.read_bytes())
    header = 'lithe_native_terminal.h'
    (loader / header).write_bytes((work / 'motty_abi' / header).read_bytes())
    (loader / 'exports_test.go').write_bytes((ROOT / 'tests/exports_test.go.in').read_bytes())
    (loader / 'go.mod').write_bytes((desktop / 'go.mod').read_bytes())
    (loader / 'go.sum').write_bytes((desktop / 'go.sum').read_bytes() + b'\n' + (ROOT / 'go.sum').read_bytes())
    go('mod', 'edit', f'-replace=github.com/vivaui/viva={FORK}@{VERSION}', str(loader / 'go.mod'))


def stage(work, probe=False):
    repo = ROOT.parents[1]
    formal = ROOT.parent.name == 'module'
    default = repo if formal else repo / '.claude/worktrees/issue-3284'
    desktop = Path(os.environ.get('LITHE_HOST_DIR', default)) / 'desktop'
    header = desktop / 'internal/nativeplugin/lithe_native_terminal.h'
    terminal = verified(header, TERMINAL_SHA, desktop=True)
    # Lab builds use the experimental desktop header without changing that
    # checkout's old Go pin. In-tree builds must match the shipping desktop.
    mod = json.loads(go('mod', 'edit', '-json', str(desktop / 'go.mod')))
    pins = [r for r in mod.get('Replace') or [] if r['Old']['Path'] == 'github.com/vivaui/viva']
    if pins != [{'Old': {'Path': 'github.com/vivaui/viva'}, 'New': {'Path': FORK, 'Version': VERSION}}]:
        message = f'Desktop must use {FORK}@{VERSION} before loading this plugin'
        if formal:
            raise ValueError(message)
        print('Lab only:', message, file=sys.stderr)

    if formal:
        github = repo / 'module/github'
        if github.is_dir():
            graph = json.loads(go('mod', 'edit', '-json', str(github / 'tests/go.mod')))
            github_pins = [r for r in graph.get('Replace') or [] if r['Old']['Path'] == 'github.com/vivaui/viva']
            if github_pins != pins or f'viva_sha={VIVA_SHA}' not in (github / 'inputs.lock').read_text(encoding='utf-8').splitlines():
                raise ValueError('GitHub native module must be rebuilt with the desktop Viva pin and header')

    # go list downloads the selected replacement under go.sum, including
    # capi/viva.h. Do not use a branch, a floating SDK, or an ambient go.work.
    module = json.loads(go('list', '-mod=readonly', '-m', '-json', 'github.com/vivaui/viva'))
    replace = module['Replace']
    if (replace['Path'], replace.get('Version')) != (FORK, VERSION):
        raise ValueError(f'Expected Viva {REV}')
    viva = Path(go('list', '-mod=readonly', '-find', '-f', '{{.Module.Dir}}', 'github.com/vivaui/viva/gfx'))
    subprocess.run(['go', 'mod', 'verify'], check=True)
    data = verified(viva / 'capi/viva.h', VIVA_SHA)
    if os.environ.get('VIVA_DIR'):
        # Compatibility with lab invocations: never let a local tree switch gfx.
        verified(Path(os.environ['VIVA_DIR']) / 'capi/viva.h', VIVA_SHA)
    include = work / 'motty_abi'
    include.mkdir()
    (include / 'viva.h').write_bytes(data)
    (include / header.name).write_bytes(terminal)
    licenses = work / 'licenses'
    (licenses / 'viva').mkdir(parents=True)
    for name in ('LICENSE', 'NOTICE', 'THIRD_PARTY_NOTICES.md'):
        (licenses / 'viva' / name).write_bytes((viva / name).read_bytes())
    goroot = Path(go('env', 'GOROOT'))
    license_path = goroot / 'LICENSE'
    if not license_path.exists():  # Homebrew libexec
        license_path = goroot.parent / 'LICENSE'
    (licenses / 'go').mkdir()
    (licenses / 'go/LICENSE').write_bytes(license_path.read_bytes())
    if probe:
        stage_loader(work, desktop)
    print(f'Viva {REV} ABI 1.1 build 2, desktop terminal ABI 1: {header}')


if __name__ == '__main__':
    stage(Path(sys.argv[1]), sys.argv[2] in ('test', 'check'))
