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
import json, os, socket, sys
# Canned mode: answer from $HOME/canned and record argv, without the gate.
canned = os.path.join(os.environ['HOME'], 'canned')
if os.path.exists(canned):
    args = sys.argv[1:]
    with open(os.path.join(os.environ['HOME'], 'calls'), 'a') as calls:
        calls.write(json.dumps({'args': args, 'cwd': os.getcwd()}) + '\n')
    line = ' '.join(args)
    marker = os.path.join(os.environ['HOME'], 'move-on-fetch')
    if args[0] == 'fetch' and os.path.exists(marker):
        os.rename(marker, marker + '.done')
    for needle, output, code in json.load(open(canned)):
        if needle in line:
            if 'status --porcelain=v2' in line and os.path.exists(marker + '.done'):
                output = output.replace('branch.head main', 'branch.head changed')
            os.write(1, output.encode())
            sys.exit(code)
    sys.exit(1)
# Detail follow-up for comments answers at once; the gate only governs the first call.
if sys.argv[-1].split('?')[0].endswith('/comments'):
    os.write(1, b'HTTP/2 200 OK\r\n\r\n[]')
    sys.exit(0)
with socket.socket(socket.AF_UNIX) as gate:
    gate.settimeout(10)
    gate.connect(os.path.join(os.environ['HOME'], 'gate'))
    gate.sendall(f'{os.getpid()}\n'.encode())
    command = gate.recv(1)
    if command == b'v':
        keys = ('GH_CONFIG_DIR', 'XDG_CONFIG_HOME', 'GH_HOST', 'GIT_TERMINAL_PROMPT',
                'GH_TOKEN', 'GITHUB_TOKEN', 'HTTPS_PROXY')
        gate.sendall((json.dumps({k: os.environ[k] for k in keys if k in os.environ}) + '\n').encode())
        gate.recv(1)
    if command == b't':
        # The grandchild keeps stdout open. Its own connection is a lifetime
        # witness even when the direct child has already been reaped.
        import subprocess
        with subprocess.Popen([sys.executable, __file__, 'helper']) as helper:
            try:
                if gate.recv(1) == b'x':
                    os.write(1, b'HTTP/2 200 OK\r\n\r\n[]')
                    os._exit(0)  # Leave the helper holding stdout.
            finally:
                helper.kill()
                helper.wait(timeout=3)
    if command == b'w':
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
        root = self.root = Path(tmp.name).resolve()
        gh = root / 'gh'
        gh.write_text(FAKE_GH)
        gh.chmod(0o700)
        self.children = asyncio.Queue()
        server = await asyncio.start_unix_server(
            lambda r, w: self.children.put_nowait((r, w)), str(root / 'gate'))
        self.addAsyncCleanup(server.wait_closed)
        self.addCleanup(server.close)
        self.proc = await asyncio.create_subprocess_exec(
            executable, env={'HOME': str(root), 'PATH': os.pathsep.join(['relative', str(root)]),
                             'GH_CONFIG_DIR': str(root / 'config dir'), 'XDG_CONFIG_HOME': 'relative',
                             'GH_TOKEN': 'unused', 'GITHUB_TOKEN': 'unused', 'HTTPS_PROXY': 'unused'},
            cwd=str(root),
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

    async def test_path_and_child_environment(self):
        wrong = self.root / 'relative' / 'gh'
        wrong.parent.mkdir()
        wrong.write_text('#!/bin/sh\nexit 4\n')
        wrong.chmod(0o700)
        _, reader, writer = await self.invoke()
        writer.write(b'v')
        result = json.loads(await asyncio.wait_for(reader.readline(), 3))
        self.assertEqual(result, {'GH_CONFIG_DIR': str(self.root / 'config dir'),
                                  'GH_HOST': 'github.com', 'GIT_TERMINAL_PROMPT': '0'})
        await self.cancel(2)

    async def test_cancel_tree(self):
        _, _, parent = await self.invoke()
        parent.write(b't')
        _, helper, _ = await self.started()
        await self.cancel(2)
        self.assertEqual(await asyncio.wait_for(helper.read(1), 3), b'')

    async def test_exited_leader_with_inherited_stdout(self):
        _, _, parent = await self.invoke()
        parent.write(b't')
        _, helper, _ = await self.started()
        parent.write(b'x')
        self.assertEqual(await asyncio.wait_for(helper.read(1), 3), b'')
        self.assertEqual((await self.reply(2))['result']['items'], [])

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

    def can(self, *answers):
        """Switch gh to canned answers: (needle in argv, stdout, exit code)."""
        (self.root / 'canned').write_text(json.dumps(answers))

    def calls(self):
        path = self.root / 'calls'
        if not path.exists():
            return []
        return [json.loads(line) for line in path.read_text().splitlines()]

    async def call(self, function, request_id=2, context=None, **params):
        msg = {'functionID': 'github.' + function, 'operationID': 'test', 'params': params}
        if context:
            msg['context'] = context
        self.send('lithe/function/invoke', request_id, **msg)
        reply = await self.receive()
        if reply.get('method') == 'lithe/log':  # A failure is logged before its error.
            self.assertEqual(reply['params']['kind'], 'operationFailed')
            reply = await self.receive()
        self.assertEqual(reply.get('id'), request_id, reply)
        return reply

    async def test_comment(self):
        self.can(['issues/7/comments', 'HTTP/2 201 Created\r\n\r\n'
                  '{"html_url":"https://github.com/demo/repo/pull/7#issuecomment-1"}', 0])
        msg = await self.call('act', repo='demo/repo', action='comment', number=7, body='LGTM')
        self.assertEqual(msg['result'], {'ok': True, 'number': 7, 'url':
                         'https://github.com/demo/repo/pull/7#issuecomment-1', 'message': ''})
        args = self.calls()[0]['args']
        self.assertEqual(args[:7], ['api', '--hostname', 'github.com', '--method', 'POST',
                                    '--include', 'repos/demo/repo/issues/7/comments'])
        self.assertEqual(args[7:], ['-f', 'body=LGTM'])

    def merge_answers(self, response, code=0, **changes):
        pr = dict(number=7, state='open', merged=False, draft=False, mergeable=True,
                  head={'sha': 'a' * 40})
        pr.update(changes)
        self.can(['--method GET --include repos/demo/repo/pulls/7',
                  'HTTP/2 200 OK\r\n\r\n' + json.dumps(pr), 0],
                 ['pulls/7/merge', response, code])

    async def merge(self):
        return await self.call('act', repo='demo/repo', action='merge', number=7,
                               method='squash', headSha='a' * 40)

    async def test_merge_requires_current_positive_facts(self):
        for change in [dict(mergeable=None), dict(mergeable=False), dict(mergeable='true'),
                       dict(state='closed'), dict(merged=True), dict(draft=True), dict(draft=None),
                       dict(head={'sha': 'b' * 40})]:
            with self.subTest(change=change):
                self.merge_answers('HTTP/2 200 OK\r\n\r\n{"merged":true}', **change)
                start = len(self.calls())
                result = (await self.merge())['result']
                self.assertFalse(result['ok'])
                self.assertTrue(result['message'])
                self.assertEqual([c['args'][4:] for c in self.calls()[start:]],
                                 [['GET', '--include', 'repos/demo/repo/pulls/7']])

    async def test_merge_busy_until_cancelled(self):
        params = dict(repo='demo/repo', number=7, action='merge', method='squash', headSha='a' * 40)
        self.send('lithe/function/invoke', 3, functionID='github.act', operationID='first', params=params)
        await self.started()
        duplicate = await self.call('act', **{**params, 'repo': 'Demo/Repo', 'method': 'merge'})
        self.assertEqual(duplicate['error']['data']['code'], 'github.busy')
        await self.cancel(3)
        self.merge_answers('HTTP/2 200 OK\r\n\r\n{"merged":true}')
        self.assertTrue((await self.merge())['result']['ok'])

    async def test_checkout_busy_while_waiting_for_workspace(self):
        params = dict(repo='demo/repo', number=7, action='checkout', headRef='topic',
                      headSha='a' * 40, previewToken='b' * 64)
        context = dict(contextID='demo', generation=1)
        self.send('lithe/function/invoke', 3, functionID='github.act', operationID='first',
                  params=params, context=context)
        self.assertEqual((await self.reply(1))['method'], 'lithe/host/getCapabilities')
        duplicate = await self.call('act', context=context, **params)
        self.assertEqual(duplicate['error']['data']['code'], 'github.busy')
        self.send('$/cancelRequest', id=3)
        self.assertEqual((await self.reply(None))['params']['id'], 1)
        self.assertEqual((await self.reply(3))['error']['code'], -32800)
        self.assertEqual(self.calls(), [])

    async def test_merge_invalid_preflight_never_writes(self):
        for change in [dict(number=8), dict(head={}), dict(head={'sha': 'x' * 40})]:
            self.merge_answers('HTTP/2 200 OK\r\n\r\n{"merged":true}', **change)
            self.assertEqual((await self.merge())['error']['data']['code'], 'github.response')
        self.assertEqual([c['args'][4] for c in self.calls()], ['GET'] * 3)

    async def test_merge_pins_reviewed_sha_and_requires_merged(self):
        for body, ok in [({'merged': True}, True), ({'merged': False, 'message': 'Not merged'}, False),
                         ({}, False), ({'merged': 'true'}, False)]:
            with self.subTest(body=body):
                self.merge_answers('HTTP/2 200 OK\r\n\r\n' + json.dumps(body))
                result = (await self.merge())['result']
                self.assertEqual(result['ok'], ok)
                if 'message' in body:
                    self.assertEqual(result['message'], body['message'])
                self.assertEqual(self.calls()[-1]['args'][4:], ['PUT', '--include',
                    'repos/demo/repo/pulls/7/merge', '-f', 'merge_method=squash', '-f', 'sha=' + 'a' * 40])

    async def test_merge_rejected_keeps_reason(self):
        # gh exits non-zero on 4xx; the backend still returns GitHub's message.
        self.merge_answers('HTTP/2 405 Method Not Allowed\r\n\r\n'
                           '{"message":"Pull Request is not mergeable"}', 1)
        msg = await self.merge()
        self.assertFalse(msg['result']['ok'])
        self.assertEqual(msg['result']['message'], 'Pull Request is not mergeable')
        self.assertEqual([c['args'][4] for c in self.calls()], ['GET', 'PUT'])

    async def test_create_uses_default_branch(self):
        self.can(['--method GET --include repos/demo/repo', 'HTTP/2 200 OK\r\n\r\n'
                  '{"default_branch":"main"}', 0],
                 ['repos/demo/repo/pulls', 'HTTP/2 201 Created\r\n\r\n'
                  '{"number":9,"html_url":"https://github.com/demo/repo/pull/9"}', 0])
        msg = await self.call('act', repo='demo/repo', action='create', title=' Add inbox ',
                              head='inbox', base='', body='', draft=True)
        self.assertEqual(msg['result']['number'], 9)
        self.assertEqual(msg['result']['url'], 'https://github.com/demo/repo/pull/9')
        calls = [c['args'] for c in self.calls()]
        self.assertEqual(len(calls), 2)
        self.assertEqual(calls[1][-10:], ['-f', 'title=Add inbox', '-f', 'head=inbox',
                                          '-f', 'base=main', '-f', 'body=', '-F', 'draft=true'])

    async def test_invalid_writes_do_not_run_gh(self):
        self.can()
        cases = [dict(action='comment', number=7, body=' \n'),
                 dict(action='review', number=7, event='DISMISS', body='x'),
                 dict(action='review', number=7, event='REQUEST_CHANGES', body=''),
                 dict(action='merge', number=7, method='octopus', headSha='a' * 40),
                 dict(action='merge', number=7, method='merge'),
                 dict(action='merge', number=7, method='merge', headSha='x' * 40),
                 dict(action='checkout', number=7, headRef='test', headSha='a' * 40),
                 dict(action='checkoutPreview', number=7, headRef='bad\0ref', headSha='a' * 40),
                 dict(action='create', title='t', head='main', base='main'),
                 dict(action='create', title='t', head='bad..ref'),
                 dict(action='delete', number=7)]
        for i, case in enumerate(cases):
            msg = await self.call('act', request_id=10 + i, repo='demo/repo', **case)
            self.assertEqual(msg['error']['code'], -32602, case)
        self.assertEqual(self.calls(), [])

    async def test_files_and_pulls_state(self):
        self.can(['pulls/7/files', 'HTTP/2 200 OK\r\n\r\n[{"filename":"src/a.zig",'
                  '"status":"modified","additions":2,"deletions":1,"patch":"@@"}]', 0],
                 ['pulls?state=closed', 'HTTP/2 200 OK\r\n\r\n[{"number":8,"title":"Merged",'
                  '"state":"closed","merged_at":"2026-12-18T00:00:00Z","draft":false,'
                  '"user":{"login":"lee"},"head":{"ref":"feat"},"base":{"ref":"main"}}]', 0])
        files = (await self.call('list', kind='files', repo='demo/repo', number=7))['result']
        self.assertEqual(files['items'], [{'number': 1, 'title': 'src/a.zig', 'state': 'modified',
                         'url': 'https://github.com/demo/repo/pull/7/files', 'author': '+2 −1',
                         'repo': '', 'pull': False, 'headRef': '', 'baseRef': '', 'updatedAt': '',
                         'labels': [], 'assignees': [], 'reviewers': [], 'reviewStatus': '',
                         'draft': False, 'partial': False}])
        pulls = (await self.call('list', 3, kind='pulls', repo='demo/repo', state='closed'))['result']
        item = pulls['items'][0]
        self.assertEqual((item['state'], item['headRef'], item['baseRef']), ('merged', 'feat', 'main'))
        self.assertIn('state=closed', self.calls()[1]['args'][-1])

    async def test_files_fetch_all_pages(self):
        first = ('HTTP/2 200 OK\r\n'
                 'Link: <https://api.github.com/repos/demo/repo/pulls/7/files?per_page=100&page=2>; rel="next"\r\n\r\n'
                 '[{"filename":"src/a.zig","status":"modified","additions":2,"deletions":1,"patch":"@@"}]')
        second = ('HTTP/2 200 OK\r\n\r\n'
                  '[{"filename":"src/b.zig","status":"added","additions":1,"deletions":0,"patch":"@@"}]')
        self.can(['pulls/7/files?per_page=100&page=1', first, 0],
                 ['pulls/7/files?per_page=100&page=2', second, 0])
        files = (await self.call('list', kind='files', repo='demo/repo', number=7))['result']
        self.assertEqual([it['title'] for it in files['items']], ['src/a.zig', 'src/b.zig'])
        self.assertEqual([it['number'] for it in files['items']], [1, 2])
        self.assertFalse(files['hasNext'])
        self.assertEqual(len(self.calls()), 2)

    async def test_issue_comments_paging(self):
        self.can(['issues/4/comments?per_page=30&page=2', 'HTTP/2 200 OK\r\n\r\n[' +
                  '{"user":{"login":"dev"},"body":"second page","created_at":"2026-12-18T03:00:00Z"}]', 0],
                 ['issues/4/comments?per_page=30&page=1', 'HTTP/2 200 OK\r\n' +
                  'Link: <https://api.github.com/repos/demo/repo/issues/4/comments?per_page=30&page=2>; rel="next"\r\n\r\n[' +
                  '{"user":{"login":"lee"},"body":"first page","created_at":"2026-12-18T02:00:00Z"}]', 0],
                 ['repos/demo/repo/issues/4', 'HTTP/2 200 OK\r\n\r\n{"number":4,"title":"Broken tab",' +
                  '"state":"open","body":"desc","user":{"login":"lee"},"html_url":"https://github.com/demo/repo/issues/4"}', 0])
        first = (await self.call('detail', repo='demo/repo', kind='issues', number=4))['result']
        self.assertEqual(([c['body'] for c in first['comments']], first['moreComments']), (['first page'], True))
        self.assertIn('page=1', self.calls()[-1]['args'][-1])
        second = (await self.call('detail', 3, repo='demo/repo', kind='issues', number=4, page=2))['result']
        self.assertEqual(([c['body'] for c in second['comments']], second['moreComments']), (['second page'], False))
        # Loading page > 1 only fetches the next comment page without re-fetching detail.
        self.assertEqual(len(self.calls()), 3)
        self.assertIn('page=2', self.calls()[-1]['args'][-1])

    async def test_review_metadata_and_commits(self):
        pull = {'number': 7, 'title': 'Review', 'state': 'open', 'head': {'sha': 'a' * 40},
                'assignees': [{'login': 'lee'}], 'requested_reviewers': [{'login': 'maya'}],
                'milestone': {'title': 'Release'}, 'user': {'login': 'dev'}}
        graph = {'headRefOid': 'a' * 40,
                 'closingIssuesReferences': {'nodes': [{'number': 42, 'title': 'Keyboard focus',
                                                       'repository': {'nameWithOwner': 'demo/repo'}}]},
                 'commits': {'nodes': [
                     {'commit': {'oid': 'a' * 40, 'abbreviatedOid': 'abc1234', 'message': 'Focus\n\nDetails',
                                 'parents': {'nodes': [{'oid': 'b' * 40}]}}},
                     {'commit': {'oid': 'b' * 40, 'abbreviatedOid': 'def5678', 'message': 'Earlier',
                                 'parents': {'nodes': []}}},
                 ], 'pageInfo': {'hasPreviousPage': True}}}
        ok = 'HTTP/2 200 OK\r\n\r\n'
        self.can(['pulls/7/comments', ok + '[]', 0], ['issues/7/comments', ok + '[]', 0],
                 ['repos/demo/repo/pulls/7', ok + json.dumps(pull), 0],
                 ['api graphql', json.dumps({'data': {'repository': {'pullRequest': graph}}}), 0])
        detail = (await self.call('detail', repo='demo/repo', kind='pulls', number=7))['result']
        self.assertEqual(detail['reviewers'], ['maya'])
        self.assertEqual(detail['assignees'], ['lee'])
        self.assertEqual(detail['milestone'], 'Release')
        self.assertEqual(detail['linkedIssues'], ['#42 Keyboard focus'])
        # Newest first, full first line, parents kept for the graph.
        self.assertEqual(detail['commits'], [
            {'oid': 'b' * 40, 'sha': 'def5678', 'message': 'Earlier', 'parents': []},
            {'oid': 'a' * 40, 'sha': 'abc1234', 'message': 'Focus', 'parents': ['b' * 40]},
        ])
        self.assertTrue(detail['moreCommits'])
        self.assertIn('number=7', self.calls()[-1]['args'])

    async def test_review_threads_grouped_under_detail(self):
        self.can(['pulls/7/comments', 'HTTP/2 200 OK\r\n\r\n[' +
                  '{"id":11,"path":"src/a.zig","line":12,"body":"nit","created_at":"2026-12-18T00:00:00Z","user":{"login":"maya"}},' +
                  '{"id":12,"path":"src/a.zig","original_line":12,"body":"fixed","created_at":"2026-12-18T01:00:00Z","user":{"login":"dev"},"in_reply_to_id":11}]', 0],
                 ['issues/7/comments', 'HTTP/2 200 OK\r\n\r\n[{"user":{"login":"lee"},"body":"looks good","created_at":"2026-12-18T02:00:00Z"}]', 0],
                 ['repos/demo/repo/pulls/7', 'HTTP/2 200 OK\r\n\r\n{"number":7,"title":"Review the parser","state":"open",' +
                  '"body":"body","labels":[{"name":"parser"}],"user":{"login":"kim"},"head":{"label":"kim:parser"},"base":{"ref":"main"},"html_url":"https://github.com/demo/repo/pull/7"}', 0])
        detail = (await self.call('detail', repo='demo/repo', kind='pulls', number=7))['result']
        self.assertEqual(detail['labels'], ['parser'])
        self.assertEqual(detail['comments'][0]['body'], 'looks good')
        self.assertEqual(detail['threadsFailed'], False)
        self.assertEqual(detail['threads'][0], {'id': 11, 'path': 'src/a.zig', 'line': 12, 'author': 'maya',
                         'body': 'nit', 'created': '2026-12-18T00:00:00Z', 'replyTo': 0})
        self.assertEqual((detail['threads'][1]['line'], detail['threads'][1]['replyTo']), (12, 11))
        urls = [c['args'][-1] for c in self.calls()]
        self.assertTrue(any('pulls/7/comments?per_page=100' in u for u in urls), urls)

    async def test_thread_failure_keeps_conversation(self):
        self.can(['pulls/7/comments', 'HTTP/2 500 Internal Server Error\r\n\r\n{}', 1],
                 ['issues/7/comments', 'HTTP/2 200 OK\r\n\r\n[{"user":{"login":"lee"},"body":"kept","created_at":"2026-12-18T02:00:00Z"}]', 0],
                 ['repos/demo/repo/pulls/7', 'HTTP/2 200 OK\r\n\r\n{"number":7,"title":"Review","state":"open",' +
                  '"body":"","user":{"login":"kim"},"head":{"label":"kim:parser"},"base":{"ref":"main"},"html_url":"https://github.com/demo/repo/pull/7"}', 0])
        detail = (await self.call('detail', repo='demo/repo', kind='pulls', number=7))['result']
        self.assertEqual(detail['comments'][0]['body'], 'kept')
        self.assertEqual((detail['threads'], detail['threadsFailed']), ([], True))

    async def test_repository_inbox_review_status(self):
        def pr(number, title, updated, **extra):
            node = {'number': number, 'title': title, 'url': f'https://github.com/demo/repo/pull/{number}',
                    'updatedAt': updated, 'isDraft': False, 'headRefOid': 'a' * 40, 'headRefName': 'feat',
                    'baseRefName': 'main', 'author': {'login': 'maya'},
                    'assignees': {'pageInfo': {'hasNextPage': False}, 'nodes': []},
                    'labels': {'pageInfo': {'hasNextPage': False}, 'nodes': []},
                    'reviewRequests': {'pageInfo': {'hasNextPage': False}, 'nodes': []},
                    'reviews': {'pageInfo': {'hasPreviousPage': False}, 'nodes': []}}
            node.update(extra)
            return node
        review = lambda state, sha: {'author': {'login': 'dev'}, 'state': state,
                                     'submittedAt': '2026-12-18T00:00:00Z', 'commit': {'oid': sha}}
        graph = {'data': {'viewer': {'login': 'dev'}, 'repository': {
            'pullRequests': {'pageInfo': {'hasNextPage': False}, 'nodes': [
                pr(1, 'Needs my review', '2026-12-19T10:00:00Z',
                   labels={'pageInfo': {'hasNextPage': False}, 'nodes': [{'name': 'bug'}]},
                   reviewRequests={'pageInfo': {'hasNextPage': False},
                                   'nodes': [{'requestedReviewer': {'login': 'dev'}}]}),
                pr(2, 'Reviewed then updated', '2026-12-19T09:00:00Z',
                   headRefOid='c' * 40, reviews={'pageInfo': {'hasPreviousPage': False},
                                                 'nodes': [review('APPROVED', 'b' * 40)]}),
                pr(3, 'Draft', '2026-12-19T08:00:00Z', isDraft=True,
                   reviewRequests={'nodes': [{'requestedReviewer': {'login': 'dev'}}]}),
                pr(7, 'Other reviewer', '2026-12-19T05:00:00Z', reviewDecision='REVIEW_REQUIRED',
                   reviewRequests={'nodes': [{'requestedReviewer': {'login': 'someone'}}]}),
                pr(8, 'Reviewed', '2026-12-19T04:00:00Z',
                   reviews={'nodes': [review('APPROVED', 'a' * 40)]}),
                pr(9, 'Incomplete', '2026-12-19T03:00:00Z',
                   reviewRequests={'pageInfo': {'hasNextPage': True}, 'nodes': []}),
                pr(5, 'Waiting for author', '2026-12-19T07:00:00Z', headRefOid='d' * 40,
                   reviews={'pageInfo': {'hasPreviousPage': False},
                            'nodes': [review('CHANGES_REQUESTED', 'd' * 40)]}),
                pr(6, 'Re-review', '2026-12-19T06:00:00Z', headRefOid='d' * 40,
                   reviewRequests={'pageInfo': {'hasNextPage': False},
                                   'nodes': [{'requestedReviewer': {'login': 'dev'}}]},
                   reviews={'pageInfo': {'hasPreviousPage': True},
                            'nodes': [review('COMMENTED', 'd' * 40)]}),
            ]},
            'issues': {'pageInfo': {'hasNextPage': False}, 'nodes': [
                {'number': 4, 'title': 'Broken tab', 'url': 'https://github.com/demo/repo/issues/4',
                 'updatedAt': '2026-12-19T09:30:00Z', 'author': {'login': 'lee'},
                 'assignees': {'pageInfo': {'hasNextPage': False}, 'nodes': [{'login': 'dev'}]},
                 'labels': {'pageInfo': {'hasNextPage': False}, 'nodes': [{'name': 'bug'}]}},
            ]},
        }}}
        self.can(['api graphql', json.dumps(graph), 0])
        result = (await self.call('list', kind='inbox', repo='demo/repo'))['result']
        items = result['items']
        self.assertEqual([i['number'] for i in items], [1, 4, 2, 3, 5, 6, 7, 8, 9])
        by = {i['number']: i for i in items}
        self.assertEqual(result['viewer'], 'dev')
        self.assertEqual((by[1]['pull'], by[1]['reviewStatus'], by[1]['reviewers'], by[1]['labels'],
                          by[1]['headRef'], by[1]['baseRef'], by[1]['repo']),
                         (True, 'reviewRequested', ['dev'], ['bug'], 'feat', 'main', 'demo/repo'))
        self.assertEqual(by[2]['reviewStatus'], 'updatedSinceReview')
        self.assertEqual(by[3]['reviewStatus'], 'draft')
        self.assertEqual(by[5]['reviewStatus'], 'waitingForAuthor')
        self.assertEqual(by[6]['reviewStatus'], 'reReviewRequested')
        self.assertTrue(by[6]['partial'])
        self.assertEqual(by[7]['reviewStatus'], 'none')
        self.assertEqual(by[8]['reviewStatus'], 'reviewed')
        self.assertEqual(by[9]['reviewStatus'], 'unknown')
        self.assertEqual((by[4]['pull'], by[4]['reviewStatus'], by[4]['assignees']),
                         (False, '', ['dev']))
        args = self.calls()[0]['args']
        self.assertEqual(args[:5], ['api', 'graphql', '--hostname', 'github.com', '-f'])
        self.assertTrue(args[5].startswith('query='))
        self.assertEqual(args[6:], ['-f', 'owner=demo', '-f', 'name=repo'])

    async def test_state_replace_does_not_follow_predictable_temp_path(self):
        existing = self.root / 'unrelated'
        existing.write_bytes(b'intact')
        (self.root / 'github-repositories.json.tmp').symlink_to(existing)
        msg = await self.call('repos', action='add', repos=['demo/repo'])
        self.assertEqual(msg['result']['selected'], 'demo/repo')
        self.assertEqual(existing.read_bytes(), b'intact')

    async def test_repositories_persist(self):
        msg = await self.call('repos', action='get')
        self.assertEqual(msg['result'], {'registered': [], 'selected': ''})
        msg = await self.call('repos', action='add', repos=['demo/repo', 'other/tool', 'DEMO/REPO'])
        self.assertEqual(msg['result'], {'registered': ['demo/repo', 'other/tool'],
                                         'selected': 'demo/repo'})
        msg = await self.call('repos', action='select', repo='other/tool')
        self.assertEqual(msg['result']['selected'], 'other/tool')
        msg = await self.call('repos', action='remove', repo='demo/repo')
        self.assertEqual(msg['result'], {'registered': ['other/tool'], 'selected': 'other/tool'})
        msg = await self.call('repos', action='select', repo='')
        self.assertEqual(msg['result']['selected'], '')
        msg = await self.call('repos', action='get')
        self.assertEqual(msg['result'], {'registered': ['other/tool'], 'selected': ''})
        self.assertTrue((self.root / 'github-repositories.json').exists())
        msg = await self.call('repos', action='add', repos=['bad repo'])
        self.assertEqual(msg['error']['code'], -32602)

    async def test_remove_current_repository_returns_to_origin(self):
        await self.call('repos', action='add', repos=['demo/repo', 'other/tool'])
        invalid = await self.call('repos', action='remove', repo='')
        self.assertEqual(invalid['error']['code'], -32602)
        removed = await self.call('repos', action='remove', repo='demo/repo')
        self.assertEqual(removed['result'], {'registered': ['other/tool'], 'selected': ''})
        self.assertEqual((await self.call('repos', action='get'))['result'], removed['result'])

    async def test_inbox_without_project_uses_personal_search(self):
        self.can(['search/issues?q=involves%3A%40me+is%3Aopen+archived%3Afalse',
                  'HTTP/2 200 OK\n\n{"items":[]}', 0])
        result = (await self.call('list', kind='inbox', repo=''))['result']
        self.assertEqual((result['repo'], result['items']), ('', []))
        self.assertEqual(len(self.calls()), 1)

    async def test_closed_origin_requires_workspace_but_empty_list_is_valid(self):
        params = dict(kind='pulls', state='closed', page=1, repo='', number=0)
        missing = await self.call('list', **params)
        self.assertEqual(missing['error']['data']['code'], 'github.workspace')
        self.assertEqual(self.calls(), [])
        self.can(['repo view', '{"nameWithOwner":"demo/repo","url":"https://github.com/demo/repo"}', 0],
                 ['repos/demo/repo/pulls?state=closed&per_page=20&page=1', 'HTTP/2 200 OK\n\n[]', 0])
        context = {'contextID': 'demo', 'generation': 1}
        self.send('lithe/function/invoke', 'list', functionID='github.list', operationID='closed',
                  params=params, context=context)
        await self.answer_workspace(context)
        result = (await self.reply('list'))['result']
        self.assertEqual((result['repo'], result['items'], result['hasNext']), ('demo/repo', [], False))

    async def answer_workspace(self, context):
        method = 'lithe/host/workspace/getContext'
        req = await self.receive()
        self.assertEqual(req['method'], 'lithe/host/getCapabilities', req)
        self.assertEqual(req['params'], {})
        self.write({'jsonrpc': '2.0', 'id': req['id'], 'result': {'services': {'workspace': {'methods': [method]}}}})
        req = await self.receive()
        self.assertEqual(req['method'], method)
        self.assertEqual(req['params']['context'], context)
        self.write({'jsonrpc': '2.0', 'id': req['id'], 'result': {**context, 'authority': {'kind': 'local'},
                    'folders': [{'path': str(self.root)}]}})

    async def test_git_fallback_for_repository_detection(self):
        git = self.root / 'git'
        git.write_text(FAKE_GH)
        git.chmod(0o700)
        self.can(['repo view', '', 1], ['remote get-url origin', 'git@github.com:demo/repo.git\n', 0],
                 ['repos/demo/repo/pulls?', 'HTTP/2 200 OK\r\n\r\n[]', 0])
        context = {'contextID': 'demo', 'generation': 1}
        self.send('lithe/function/invoke', 'list', functionID='github.list', operationID='detect',
                  params={'kind': 'pulls'}, context=context)
        await self.answer_workspace(context)
        self.assertEqual((await self.reply('list'))['result']['repo'], 'demo/repo')
        self.assertEqual([c['args'][0] for c in self.calls()], ['repo', 'remote', 'api'])

    async def checkout(self, token=None, generation=1, **changes):
        context = {'contextID': 'demo', 'generation': generation}
        params = dict(repo='demo/repo', number=7, headRef='feature/test', headSha='a' * 40,
                      action='checkoutPreview' if token is None else 'checkout')
        if token is not None:
            params['previewToken'] = token
        params.update(changes)
        self.send('lithe/function/invoke', 'co', functionID='github.act', operationID='test',
                  params=params, context=context)
        await self.answer_workspace(context)
        reply = await self.receive()
        if reply.get('method') == 'lithe/log':
            self.assertEqual(reply['params']['kind'], 'operationFailed')
            self.assertNotIn('github.com', json.dumps(reply))
            reply = await self.reply('co')
        self.assertEqual(reply['id'], 'co')
        self.assertNotIn('github.com', json.dumps(reply))
        return reply

    def checkout_answers(self, origin='git@github.com:demo/repo.git', branch='main', head='b' * 40,
                         dirty='', refs='', fetched='a' * 40, fetch_code=0, switch_code=0):
        git = self.root / 'git'
        if not git.exists():
            git.write_text(FAKE_GH)
            git.chmod(0o700)
        self.can(['remote get-url origin', origin + '\n', 0],
                 ['status --porcelain=v2', f'# branch.oid {head}\n# branch.head {branch}\n{dirty}', 0],
                 ['for-each-ref', refs, 0], ['fetch ', '', fetch_code],
                 ['rev-parse --verify FETCH_HEAD^{commit}', fetched + '\n', 0],
                 ['checkout -b', '', switch_code])

    async def test_checkout_crlf_status_and_conflicts(self):
        for refs, allowed in [('', True), ('refs/heads/pr/7-feature-test\r\n', False)]:
            self.checkout_answers(head='b' * 40 + '\r', branch='main\r', refs=refs)
            self.assertEqual((await self.checkout())['result']['ok'], allowed)

    async def test_checkout_requires_matching_workspace(self):
        self.checkout_answers(origin='https://github.com/other/repo.git')
        msg = await self.checkout()
        self.assertEqual(msg['error']['data']['code'], 'github.workspace')
        self.assertEqual(self.calls(), [{'args': ['remote', 'get-url', 'origin'], 'cwd': str(self.root)}])

    async def test_checkout_preview_refuses_conflicts_and_dirty_tree(self):
        for changes in [dict(refs='refs/heads/pr\n'), dict(refs='refs/heads/pr/7-feature-test\n'),
                        dict(refs='refs/heads/pr/7-feature-test/child\n'), dict(dirty='? untracked\n')]:
            with self.subTest(changes=changes):
                self.checkout_answers(**changes)
                result = (await self.checkout())['result']
                self.assertFalse(result['ok'])
                self.assertTrue(result['message'])
                self.assertFalse(result.get('previewToken'))
        self.assertFalse(any(c['args'][0] in ('fetch', 'checkout', 'pr') for c in self.calls()))

    async def test_checkout_rechecks_reviewed_workspace_before_fetch(self):
        self.checkout_answers()
        token = (await self.checkout())['result']['previewToken']
        for changes in [dict(head='c' * 40), dict(branch='other'), dict(dirty='? file\n'),
                        dict(origin='https://github.com/demo/repo.git'), dict(refs='refs/heads/pr\n')]:
            self.checkout_answers(**changes)
            self.assertFalse((await self.checkout(token))['result']['ok'], changes)
        self.checkout_answers()
        for changes in [dict(number=8), dict(headRef='topic'), dict(headSha='d' * 40), dict(generation=2)]:
            self.assertFalse((await self.checkout(token, **changes))['result']['ok'], changes)
        self.assertFalse(any(c['args'][0] in ('fetch', 'checkout', 'pr') for c in self.calls()))

    async def test_checks_combines_legacy_statuses_and_details_url(self):
        self.can(['repos/demo/repo/pulls/7', 'HTTP/2 200 OK\r\n\r\n{"number":7,"head":{"sha":"' + 'a' * 40 + '"}}', 0],
                 ['check-runs?filter=latest', 'HTTP/2 200 OK\r\n\r\n{"check_runs":[{"id":101,"name":"CI","status":"completed","conclusion":"success","details_url":"https://ci.example.com/run/1","app":{"name":"Actions"}}]}', 0],
                 ['commits/' + 'a' * 40 + '/status', 'HTTP/2 200 OK\r\n\r\n{"statuses":[{"id":202,"context":"legacy/lint","state":"failure","target_url":"https://lint.example.com/2","description":"Lint failed"}]}', 0])
        res = (await self.call('list', kind='checks', repo='demo/repo', number=7))['result']
        self.assertEqual(len(res['items']), 2)
        self.assertEqual((res['items'][0]['title'], res['items'][0]['url']), ('CI', 'https://ci.example.com/run/1'))
        self.assertEqual((res['items'][1]['title'], res['items'][1]['state'], res['items'][1]['url']),
                         ('legacy/lint', 'failure', 'https://lint.example.com/2'))

    async def test_host_open_url_open_file_and_notify(self):
        context = {'contextID': 'demo', 'generation': 1}
        self.send('lithe/function/invoke', 2, functionID='github.openUrl', operationID='u1',
                  params={'url': 'https://github.com/demo/repo/pull/7'}, context=context)
        req = await self.reply(1)
        self.assertEqual(req['method'], 'lithe/host/browser/openExternal')
        self.assertEqual(req['params']['url'], 'https://github.com/demo/repo/pull/7')
        self.write({'jsonrpc': '2.0', 'id': 1, 'result': {'opened': True}})
        self.assertEqual((await self.reply(2))['result'], {'ok': True})

        self.send('lithe/function/invoke', 3, functionID='github.openFile', operationID='f1',
                  params={'path': 'src/a.zig', 'line': 12}, context=context)
        ctx_req = await self.reply(2)
        self.assertEqual(ctx_req['method'], 'lithe/host/workspace/getContext')
        self.write({'jsonrpc': '2.0', 'id': 2, 'result': {**context, 'folders': [{'rootID': 'root-1', 'path': str(self.root)}]}})
        open_req = await self.reply(3)
        self.assertEqual(open_req['method'], 'lithe/host/editor/open')
        self.assertEqual(open_req['params']['resource'], {'rootID': 'root-1', 'path': 'src/a.zig'})
        position = {'line': 12, 'column': 1}
        self.assertEqual(open_req['params']['range'], {'start': position, 'end': position})
        self.write({'jsonrpc': '2.0', 'id': 3, 'result': {'opened': True}})
        self.assertEqual((await self.reply(3))['result'], {'ok': True})

        self.send('lithe/function/invoke', 4, functionID='github.notify', operationID='n1',
                  params={'level': 'info', 'text': 'Merged.'}, context=context)
        toast_req = await self.reply(4)
        self.assertEqual(toast_req['method'], 'lithe/host/window/showInformation')
        self.assertEqual(toast_req['params']['text'], 'Merged.')
        self.write({'jsonrpc': '2.0', 'id': 4, 'result': {'selectedIndex': None}})
        self.assertEqual((await self.reply(4))['result'], {'ok': True})

    async def test_editor_route(self):
        context = {'contextID': 'demo', 'generation': 3}
        for i, (kind, label) in enumerate([('issues', 'Issue'), ('pulls', 'PR')], 1):
            self.send('lithe/function/invoke', i + 10, functionID='github.openEditor', operationID=f'e{i}',
                      params={'repo': 'Demo/Repo', 'kind': kind, 'number': 73}, context=context)
            req = await self.reply(i)
            self.assertEqual(req['method'], 'lithe/host/editor/openView')
            self.assertEqual(req['params'], {'context': context, 'viewID': 'dev.lithe.github.window',
                                             'title': f'{label} #73 · demo/repo'})
            self.write({'jsonrpc': '2.0', 'id': i, 'result': {'opened': True}})
            self.assertTrue((await self.reply(i + 10))['result']['ok'])
        for i, (repo, kind, ctx) in enumerate([('', 'issues', context), ('a/b', 'files', context),
                                               ('a/b', 'pulls', None)], 20):
            self.send('lithe/function/invoke', i, functionID='github.openEditor', operationID=f'e{i}',
                      params={'repo': repo, 'kind': kind, 'number': 73}, context=ctx)
            log = await self.receive()
            self.assertEqual(log['method'], 'lithe/log')
            self.assertEqual(log['params']['code'], 'github.invalid' if ctx else 'github.workspace')
            self.assertIn('error', await self.reply(i))

    async def test_show_diff_reconstructs_original_and_modified(self):
        context = {'contextID': 'demo', 'generation': 1}
        patch = '@@ -1,2 +1,3 @@\n const a = 1;\n-const b = 2;\n+const b = 3;\n+const c = 4;'
        self.send('lithe/function/invoke', 2, functionID='github.showDiff', operationID='d1',
                  params={'title': 'src/parse.zig', 'patch': patch,
                          'originalTitle': 'PR #5 (base)', 'modifiedTitle': 'PR #5 (head)'},
                  context=context)
        req = await self.reply(1)
        self.assertEqual(req['method'], 'lithe/host/editor/showDiff')
        self.assertEqual(req['params']['title'], 'src/parse.zig')
        self.assertEqual(req['params']['originalTitle'], 'PR #5 (base)')
        self.assertEqual(req['params']['modifiedTitle'], 'PR #5 (head)')
        self.assertEqual(req['params']['original'], 'const a = 1;\nconst b = 2;\n')
        self.assertEqual(req['params']['modified'], 'const a = 1;\nconst b = 3;\nconst c = 4;\n')
        self.write({'jsonrpc': '2.0', 'id': 1, 'result': {'opened': True}})
        self.assertEqual((await self.reply(2))['result'], {'ok': True})

    async def test_checkout_only_creates_reviewed_branch_at_exact_commit(self):
        self.checkout_answers(refs='refs/heads/pr/7-feature-testing\n')
        preview = (await self.checkout())['result']
        self.assertTrue(preview['ok'])
        self.assertEqual(preview['branch'], 'pr/7-feature-test')
        self.assertEqual(len(preview['previewToken']), 64)
        self.assertEqual(len(self.calls()), 3)
        result = (await self.checkout(preview['previewToken']))['result']
        self.assertEqual(result, {'ok': True, 'number': 7, 'url': '', 'message': ''})
        calls = [c['args'] for c in self.calls()]
        self.assertEqual(calls[:3], calls[3:6])
        self.assertEqual(calls[:3], calls[8:11])
        self.assertEqual(calls[6][-2:], ['origin', 'refs/pull/7/head'])
        self.assertIn('--refmap=', calls[6])
        self.assertEqual(calls[7], ['rev-parse', '--verify', 'FETCH_HEAD^{commit}'])
        self.assertEqual(calls[11:], [['checkout', '-b', 'pr/7-feature-test', '--no-overwrite-ignore',
                                      'a' * 40, '--']])

    async def test_checkout_rechecks_after_fetch_and_never_retries_forcefully(self):
        self.checkout_answers()
        token = (await self.checkout())['result']['previewToken']
        for changes in [dict(fetch_code=1), dict(fetched='c' * 40), dict(switch_code=1)]:
            self.checkout_answers(**changes)
            self.assertFalse((await self.checkout(token))['result']['ok'])
        self.checkout_answers()
        # Change the facts at the fetch boundary, not on a timer.
        (self.root / 'move-on-fetch').touch()
        self.assertFalse((await self.checkout(token))['result']['ok'])
        switches = [c['args'][:2] for c in self.calls() if c['args'][0] in ('checkout', 'pr')]
        self.assertEqual(switches, [['checkout', '-b']])

    async def test_publish_rejects_changed_branch_or_push_remote(self):
        git = self.root / 'git'
        git.write_text(FAKE_GH)
        git.chmod(0o700)
        context = {'contextID': 'demo', 'generation': 1}
        url = 'git@github.com:demo/repo.git\n'
        for branch, remote in [('other', url), ('', url), ('feat/new-ui', 'git@github.com:demo/other.git\n'),
                               ('feat/new-ui', url + url)]:
            self.can(['symbolic-ref --quiet HEAD', 'refs/heads/' + branch if branch else '', 0 if branch else 1],
                     ['remote get-url --push --all origin', remote, 0], ['push -u', '', 0])
            self.send('lithe/function/invoke', 'pub', functionID='github.act', operationID='pub',
                      params={'action': 'publish', 'repo': 'demo/repo', 'head': 'feat/new-ui'}, context=context)
            await self.answer_workspace(context)
            reply = await self.receive()
            if reply.get('method') == 'lithe/log':
                reply = await self.reply('pub')
            self.assertFalse(reply['result']['ok'])
            self.assertFalse(any(call['args'][0] == 'push' for call in self.calls()))

    async def test_branch_detection_and_publish(self):
        git_bin = self.root / 'git'
        git_bin.write_text(FAKE_GH)
        git_bin.chmod(0o700)
        self.can(
            ['rev-parse --abbrev-ref HEAD', 'feat/new-ui\n', 0],
            ['rev-parse --abbrev-ref --symbolic-full-name @{u}', '', 128],
            ['symbolic-ref --short refs/remotes/origin/HEAD', 'origin/main\n', 0],
            ['remote get-url --push --all origin', 'git@github.com:demo/repo.git\n', 0],
            ['symbolic-ref --quiet HEAD', 'refs/heads/feat/new-ui\n', 0],
            ['push -u --no-follow-tags origin refs/heads/feat/new-ui:refs/heads/feat/new-ui', '', 0],
        )
        context = {'contextID': 'demo', 'generation': 1}
        method = 'lithe/host/workspace/getContext'
        self.send('lithe/function/invoke', 2, functionID='github.branch', operationID='br1',
                  params={}, context=context)
        self.assertEqual((await self.reply(1))['method'], 'lithe/host/getCapabilities')
        self.write({'jsonrpc': '2.0', 'id': 1, 'result': {'services': {'workspace': {'methods': [method]}}}})
        self.assertEqual((await self.reply(2))['method'], method)
        self.write({'jsonrpc': '2.0', 'id': 2, 'result': {**context, 'authority': {'kind': 'local'},
                    'folders': [{'path': str(self.root)}]}})
        self.assertEqual((await self.reply(2))['result'], {'branch': 'feat/new-ui', 'published': False, 'base': 'main'})

        self.send('lithe/function/invoke', 3, functionID='github.act', operationID='pub1',
                  params={'action': 'publish', 'repo': 'demo/repo', 'head': 'feat/new-ui'}, context=context)
        self.assertEqual((await self.reply(3))['method'], 'lithe/host/getCapabilities')
        self.write({'jsonrpc': '2.0', 'id': 3, 'result': {'services': {'workspace': {'methods': [method]}}}})
        self.assertEqual((await self.reply(4))['method'], method)
        self.write({'jsonrpc': '2.0', 'id': 4, 'result': {**context, 'authority': {'kind': 'local'},
                    'folders': [{'path': str(self.root)}]}})
        self.assertEqual((await self.reply(3))['result'], {'ok': True, 'number': 0, 'url': '', 'message': ''})
        self.assertEqual(self.calls()[-1]['args'], ['push', '-u', '--no-follow-tags', 'origin', 'refs/heads/feat/new-ui:refs/heads/feat/new-ui'])

    async def test_disconnect(self):
        pid, _, _ = await self.invoke()
        self.proc.stdin.close()
        await asyncio.wait_for(self.proc.wait(), 3)
        with self.assertRaises(ProcessLookupError):
            os.kill(pid, 0)


if __name__ == '__main__':
    executable = str(Path(sys.argv.pop(1)).resolve())
    unittest.main()
