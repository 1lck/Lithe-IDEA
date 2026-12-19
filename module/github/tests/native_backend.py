"""Exercise the packaged backend with native Git. No GitHub login or network."""
import asyncio
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile


async def probe(proc, root):
    async def exchange(**message):
        data = json.dumps({'jsonrpc': '2.0', **message}, ensure_ascii=False).encode()
        proc.stdin.write(f'Content-Length: {len(data)}\r\n\r\n'.encode() + data)
        await proc.stdin.drain()
        header = await proc.stdout.readuntil(b'\r\n\r\n')
        length = int(header.split(b':', 1)[1].strip())
        if not 0 < length <= 65536:
            raise ValueError('Invalid backend frame length')
        reply = json.loads(await proc.stdout.readexactly(length))
        if 'error' in reply or reply.get('jsonrpc') != '2.0':
            raise ValueError(reply)
        return reply

    offer = {'versions': [0]}
    init = await exchange(id='init', method='initialize', params={'capabilities': {'experimental': {
        'litheFunctions': offer, 'litheLogging': offer}}})
    if init.get('id') != 'init' or 'result' not in init:
        raise ValueError(init)
    context = {'contextID': 'local', 'generation': 1}
    req = await exchange(id='branch', method='lithe/function/invoke', params={
        'functionID': 'github.branch', 'operationID': 'native', 'context': context, 'params': {}})
    method = 'lithe/host/workspace/getContext'
    if req.get('method') != 'lithe/host/getCapabilities':
        raise ValueError(req)
    req = await exchange(id=req['id'], result={'services': {'workspace': {'methods': [method]}}})
    if req.get('method') != method or req['params']['context'] != context:
        raise ValueError(req)
    reply = await exchange(id=req['id'], result={**context, 'authority': {'kind': 'local'},
                                                 'folders': [{'path': str(root)}]})
    if reply.get('id') != 'branch' or reply['result']['branch'] != 'native-probe':
        raise ValueError(reply)
    reply = await exchange(id='end', method='shutdown', params={})
    if reply.get('id') != 'end' or reply['result'] is not None:
        raise ValueError(reply)
    proc.stdin.close()
    if await proc.wait() != 0:
        raise RuntimeError('Backend did not exit cleanly')


async def main(package):
    exe = package / 'bin' / ('github-backend.exe' if os.name == 'nt' else 'github-backend')
    with tempfile.TemporaryDirectory(prefix='native 测试 ') as folder:
        root = Path(folder).resolve()
        for args in (['init', '-b', 'native-probe'], ['-c', 'user.name=Probe', '-c',
                     'user.email=probe@example.invalid', 'commit', '--no-gpg-sign', '--allow-empty', '-m', 'probe']):
            subprocess.run(['git', *args], cwd=root, check=True, timeout=15)
        proc = await asyncio.create_subprocess_exec(str(exe), cwd=root, stdin=asyncio.subprocess.PIPE,
                                                    stdout=asyncio.subprocess.PIPE)
        try:
            await asyncio.wait_for(probe(proc, root), 25)
        finally:
            if proc.returncode is None:
                proc.kill()
                await asyncio.wait_for(proc.wait(), 5)
    print('Native backend: initialize, workspace, Git branch and shutdown passed')


if __name__ == '__main__':
    asyncio.run(main(Path(sys.argv[1]).resolve()))
