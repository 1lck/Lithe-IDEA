"""Run with python3 backend/test_async.py <path-to-github-backend>."""

import asyncio
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest


# The test releases gh explicitly, including after stdout EOF but before exit.
FAKE_GH = r'''#!/usr/bin/env python3
import os, socket, sys
# Detail follow-up for comments answers at once; the gate only governs the first call.
if sys.argv[-1].split('?')[0].endswith('/comments'):
    os.write(1, b'HTTP/2 200 OK\r\n\r\n[]')
    sys.exit(0)
with socket.socket(socket.AF_UNIX) as gate:
    gate.settimeout(10)
    gate.connect(os.path.join(os.environ['HOME'], 'gate'))
    gate.sendall(f'{os.getpid()}\n'.encode())
    if gate.recv(1) == b'w':
        body = '{"number":7,"title":"slow","state":"open"}'
        if '?' in sys.argv[-1]:
            body = '[' + body + ']'
        os.write(1, ('HTTP/2 200 OK\r\n\r\n' + body).encode())
        os.close(1)
        gate.sendall(b'eof\n')
        gate.recv(1)
'''


class Backend(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name).resolve()
        gh = root / 'gh'
        gh.write_text(FAKE_GH)
        gh.chmod(0o700)
        self.children = asyncio.Queue()
        server = await asyncio.start_unix_server(
            lambda r, w: self.children.put_nowait((r, w)), str(root / 'gate'))
        self.addAsyncCleanup(server.wait_closed)
        self.addCleanup(server.close)
        self.proc = await asyncio.create_subprocess_exec(
            executable, env={'HOME': str(root), 'PATH': str(root)},
            stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE)
        self.addAsyncCleanup(self.stop)
        offer = {'versions': [0]}
        self.send('initialize', 1, capabilities={'experimental': {
            'litheFunctions': offer, 'litheLogging': offer}})
        self.assertIn('result', await self.reply(1))

    async def stop(self):
        self.proc.stdin.close()
        try:
            await asyncio.wait_for(self.proc.wait(), 3)
        except asyncio.TimeoutError:
            self.proc.kill()
            await asyncio.wait_for(self.proc.wait(), 3)
            raise
        self.assertEqual(self.proc.returncode, 0)

    def send(self, method, request_id=None, **params):
        msg = {'jsonrpc': '2.0', 'method': method, 'params': params}
        if request_id is not None:
            msg['id'] = request_id
        self.write(msg)

    def write(self, msg):
        data = json.dumps(msg).encode()
        self.proc.stdin.write(f'Content-Length: {len(data)}\r\n\r\n'.encode() + data)

    async def reply(self, request_id):
        msg = await self.receive()
        self.assertEqual(msg.get('id'), request_id, msg)
        return msg

    async def receive(self):
        stream = self.proc.stdout
        header = await asyncio.wait_for(stream.readuntil(b'\r\n\r\n'), 8)
        size = int(header.split(b':')[1])
        return json.loads(await asyncio.wait_for(stream.readexactly(size), 3))

    def submit(self, request_id, function='list'):
        self.send('lithe/function/invoke', request_id, functionID='github.' + function,
                  operationID='test', params={'kind': 'pulls', 'repo': 'demo/repo', 'number': 7})

    async def invoke(self, function='list', request_id=2):
        self.submit(request_id, function)
        return await self.started()

    async def started(self):
        reader, writer = await asyncio.wait_for(self.children.get(), 3)
        self.addCleanup(writer.close)
        pid = int(await asyncio.wait_for(reader.readline(), 3))
        return pid, reader, writer

    async def slow_result(self, function, delay_after_eof):
        _, reader, writer = await self.invoke(function)
        # Measure the old deadlines from gh readiness, not from process startup.
        loop = asyncio.get_running_loop()
        start = loop.time()
        if delay_after_eof:
            writer.write(b'w')
            self.assertEqual(await asyncio.wait_for(reader.readline(), 3), b'eof\n')
        release = loop.call_later(2.2, writer.write, b'x' if delay_after_eof else b'wx')
        try:
            msg = await self.reply(2)
        finally:
            release.cancel()
        elapsed = loop.time() - start
        self.assertIn('result', msg, msg)
        self.assertGreater(elapsed, 2)
        print(f'github.{function}: success after {elapsed:.3f}s', flush=True)
        return msg['result']

    async def test_slow_list(self):
        result = await self.slow_result('list', False)
        self.assertEqual(result['items'][0]['title'], 'slow')

    async def test_slow_detail_after_stdout_eof(self):
        result = await self.slow_result('detail', True)
        self.assertEqual(result['title'], 'slow')

    async def cancel(self, request_id):
        self.send('$/cancelRequest', id=request_id)
        self.assertEqual((await self.reply(request_id))['error']['code'], -32800)

    async def test_fast_before_slow(self):
        _, _, slow = await self.invoke()
        _, _, fast = await self.invoke('detail', '2')
        fast.write(b'wx')
        self.assertEqual((await self.reply('2'))['result']['title'], 'slow')
        slow.write(b'wx')
        self.assertIn('items', (await self.reply(2))['result'])

    async def test_cancel_isolated(self):
        pid, _, _ = await self.invoke()
        _, _, other = await self.invoke('detail', '2')
        self.submit(2)
        self.assertEqual((await self.reply(None))['error']['code'], -32600)
        await self.cancel(2)
        with self.assertRaises(ProcessLookupError):
            os.kill(pid, 0)
        other.write(b'wx')
        self.assertIn('title', (await self.reply('2'))['result'])

    async def test_capacity_queue_and_shutdown(self):
        running = [await self.invoke(request_id=i) for i in range(2, 6)]
        self.submit(6, 'detail')
        for i in range(7, 67):
            self.submit(i)
        self.assertEqual((await self.reply(None))['params']['code'], 'github.busy')
        self.assertEqual((await self.reply(66))['error']['data']['code'], 'github.busy')
        await self.cancel(6)
        self.submit(67)
        await self.cancel(2)
        pid, _, first = await self.started()
        first.write(b'wx')
        self.assertIn('items', (await self.reply(7))['result'])
        replacement, _, _ = await self.started()
        self.send('shutdown', 68)
        expected = {3, 4, 5, *range(8, 66), 67}  # 66 was rejected at capacity.
        for _ in range(len(expected)):
            msg = await self.receive()
            self.assertEqual(msg['error']['code'], -32800)
            expected.remove(msg['id'])
        self.assertIsNone((await self.reply(68))['result'])
        for child in [r[0] for r in running] + [pid, replacement]:
            with self.assertRaises(ProcessLookupError):
                os.kill(child, 0)

    async def test_cancel(self):
        pid, _, _ = await self.invoke()
        self.send('$/cancelRequest', id=2)
        self.assertEqual((await self.reply(2))['error']['code'], -32800)
        with self.assertRaises(ProcessLookupError):
            os.kill(pid, 0)

    async def test_cancel_pending_host_request(self):
        self.send('lithe/function/invoke', 2, functionID='github.list',
                  operationID='test', params={'kind': 'pulls'},
                  context={'contextID': 'demo', 'generation': 1})
        self.assertEqual((await self.reply(1))['method'], 'lithe/host/getCapabilities')
        self.send('$/cancelRequest', id=2)
        cancel = await self.reply(None)
        self.assertEqual(cancel['method'], '$/cancelRequest')
        self.assertEqual(cancel['params']['id'], 1)
        self.assertEqual((await self.reply(2))['error']['code'], -32800)

    async def test_out_of_order_host_replies(self):
        for i in (2, 3):
            self.send('lithe/function/invoke', i, functionID='github.list',
                      operationID='test', params={'kind': 'pulls'},
                      context={'contextID': 'demo', 'generation': i})
            self.assertEqual((await self.reply(i - 1))['method'], 'lithe/host/getCapabilities')
        method = 'lithe/host/workspace/getContext'
        result = {'services': {'workspace': {'methods': [method]}}}
        self.write({'jsonrpc': '2.0', 'id': 2, 'result': result})
        context = await self.reply(3)
        self.assertEqual(context['method'], method)
        self.assertEqual(context['params']['context']['generation'], 3)
        self.send('$/cancelRequest', id=2)
        self.assertEqual((await self.reply(None))['params']['id'], 1)
        self.assertEqual((await self.reply(2))['error']['code'], -32800)
        self.write({'jsonrpc': '2.0', 'id': 1, 'result': result})
        self.send('shutdown', 4)
        self.assertEqual((await self.reply(None))['params']['id'], 3)
        self.assertEqual((await self.reply(3))['error']['code'], -32800)
        self.assertIsNone((await self.reply(4))['result'])

    async def test_multi_disconnect(self):
        children = [await self.invoke(request_id=i) for i in range(2, 6)]
        self.submit(6)
        self.proc.stdin.close()
        await asyncio.wait_for(self.proc.wait(), 3)
        for pid, _, _ in children:
            with self.assertRaises(ProcessLookupError):
                os.kill(pid, 0)

    async def test_shutdown(self):
        pid, _, _ = await self.invoke()
        self.send('shutdown', 3)
        self.assertEqual((await self.reply(2))['error']['code'], -32800)
        self.assertIsNone((await self.reply(3))['result'])
        with self.assertRaises(ProcessLookupError):
            os.kill(pid, 0)
        self.send('exit')
        await asyncio.wait_for(self.proc.wait(), 3)

    async def test_disconnect(self):
        pid, _, _ = await self.invoke()
        self.proc.stdin.close()
        await asyncio.wait_for(self.proc.wait(), 3)
        with self.assertRaises(ProcessLookupError):
            os.kill(pid, 0)


if __name__ == '__main__':
    executable = str(Path(sys.argv.pop(1)).resolve())
    unittest.main()
