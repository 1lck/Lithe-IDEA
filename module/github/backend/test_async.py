"""Run with python3 backend/test_async.py <path-to-github-backend>."""

import asyncio
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest


# The test releases Git explicitly, including after stdout EOF but before exit.
FAKE_GIT = r'''#!/usr/bin/env python3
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
                    os.write(1, b'git@github.com:demo/repo.git\n')
                    os._exit(0)  # Leave the helper holding stdout.
            finally:
                helper.kill()
                helper.wait(timeout=3)
    if command == b'w':
        os.write(1, b'git@github.com:demo/repo.git\n')
        os.close(1)
        gate.sendall(b'eof\n')
        gate.recv(1)
'''


class Backend(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = self.root = Path(tmp.name).resolve()
        git = root / 'git'
        git.write_text(FAKE_GIT)
        git.chmod(0o700)
        self.context = {'contextID': 'demo', 'generation': 1}
        self.responses = []
        self.requests = []
        self.secret = 'fixture-only'
        self.credentials = []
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
        self.view_topics = []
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

    async def submit(self, request_id, function='list'):
        self.send('lithe/function/invoke', request_id, functionID='github.' + function,
                  operationID='test', context=self.context, params={'kind': 'pulls', 'number': 7})
        await self.answer_workspace(self.context)

    async def invoke(self, function='list', request_id=2):
        await self.submit(request_id, function)
        return await self.started()

    async def started(self):
        reader, writer = await asyncio.wait_for(self.children.get(), 3)
        self.addCleanup(writer.close)
        pid = int(await asyncio.wait_for(reader.readline(), 3))
        return pid, reader, writer

    async def slow_result(self, function, delay_after_eof):
        _, reader, writer = await self.invoke(function)
        if delay_after_eof:
            writer.write(b'w')
            self.assertEqual(await asyncio.wait_for(reader.readline(), 3), b'eof\n')
        # A protocol barrier proves the scheduler is responsive while Git is blocked.
        self.assertIn('result', await self.call('repos', request_id='barrier', action='get'))
        writer.write(b'x' if delay_after_eof else b'wx')
        return (await self.api_reply(2))['result']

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
        self.assertEqual((await self.api_reply('2'))['result']['title'], 'slow')
        slow.write(b'wx')
        self.assertIn('items', (await self.api_reply(2))['result'])

    async def test_cancel_isolated(self):
        pid, _, _ = await self.invoke()
        _, _, other = await self.invoke('detail', '2')
        self.send('lithe/function/invoke', 2, functionID='github.list', operationID='duplicate')
        self.assertEqual((await self.reply(None))['error']['code'], -32600)
        await self.cancel(2)
        with self.assertRaises(ProcessLookupError):
            os.kill(pid, 0)
        other.write(b'wx')
        self.assertIn('title', (await self.api_reply('2'))['result'])

    async def test_capacity_queue_and_shutdown(self):
        running = [await self.invoke(request_id=i) for i in range(2, 6)]
        await self.submit(6, 'detail')
        for i in range(7, 66):
            await self.submit(i)
        self.send('lithe/function/invoke', 66, functionID='github.list', operationID='limit')
        self.assertEqual((await self.reply(None))['params']['code'], 'github.busy')
        self.assertEqual((await self.reply(66))['error']['data']['code'], 'github.busy')
        await self.cancel(6)
        await self.submit(67)
        await self.cancel(2)
        pid, _, first = await self.started()
        first.write(b'wx')
        self.assertIn('items', (await self.api_reply(7))['result'])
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
        wrong = self.root / 'relative' / 'git'
        wrong.parent.mkdir()
        wrong.write_text('#!/bin/sh\nexit 4\n')
        wrong.chmod(0o700)
        _, reader, writer = await self.invoke()
        writer.write(b'v')
        result = json.loads(await asyncio.wait_for(reader.readline(), 3))
        self.assertEqual(result, {'GIT_TERMINAL_PROMPT': '0'})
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
        self.assertEqual((await self.api_reply(2))['result']['items'][0]['title'], 'slow')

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
        await self.submit(6)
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
        self.responses = answers
        (self.root / 'canned').write_text(json.dumps(answers))

    def respond(self, req, result):
        self.write({'jsonrpc': '2.0', 'id': req['id'], 'result': result})

    async def api_reply(self, request_id):
        for _ in range(30):
            req = await self.receive()
            method = req.get('method', '')
            if method == 'lithe/host/views/notify':
                self.assertIn(req['params'], [{'topic': 'preferences'}, {'topic': 'account'}, {'topic': 'reviews'}])
                self.view_topics.append(req['params']['topic'])
                self.respond(req, {'notified': 2})
                continue
            if method == 'lithe/log':
                self.assertEqual(req['params']['kind'], 'operationFailed')
                self.assertNotIn('fixture-only', str(req))
                continue
            if not method:
                self.assertEqual(req.get('id'), request_id, req)
                self.assertNotIn('fixture-only', str(req))
                self.assertNotIn('private-device', str(req))
                return req
            p = req['params']
            if method.startswith('lithe/host/credentials/'):
                op = method.rsplit('/', 1)[1]
                self.assertEqual(p['key'], 'github.com' + '.device.v1')
                self.credentials.append(op)
                if op == 'get':
                    self.respond(req, {'secret': self.secret} if self.secret else None)
                else:
                    self.assertIn(op, ['set', 'delete'])
                    self.secret = p.get('secret')
                    self.respond(req, None)
                continue
            self.assertEqual(method, 'lithe/host/network/request')
            self.assertEqual(p['context'], self.context)
            path = p['url']
            payload = json.loads(p['body']) if p['body'] else {}
            if path.startswith('https://github.com/login/'):
                self.assertNotIn('Authorization', p['headers'])
                self.assertEqual(payload['client_id'], 'Ov23li60nlOOHwDY3MO6')
            else:
                self.assertTrue(path.startswith('https://api.github.com/'))
                self.assertEqual(p['headers']['Authorization'], 'Bearer fixture-only')
                path = path[len('https://api.github.com/'):]
            self.requests.append((p['method'], path, payload))
            for needle, output, code in self.responses:
                if needle in p['method'] + ' ' + path:
                    break
            else:
                self.assertFalse(self.responses, path)
                row = {'number': 7, 'title': 'slow', 'state': 'open'}
                output = json.dumps([] if '/comments' in path else [row] if '?' in path else row)
                code = 0
            status, headers = 200, {}
            if output.startswith('HTTP/'):
                header, output = output.replace('\r\n', '\n').split('\n\n', 1)
                status = int(header.split()[1])
                for line in header.splitlines()[1:]:
                    key, value = line.split(': ', 1)
                    headers[key] = [value]
            self.assertEqual(code == 0, 200 <= status < 300)
            self.respond(req, {'status': status, 'headers': headers, 'encoding': 'utf8', 'body': output})
        self.fail('too many host calls')

    def calls(self):
        path = self.root / 'calls'
        if not path.exists():
            return []
        return [json.loads(line) for line in path.read_text().splitlines()]

    async def call(self, function, request_id=2, context=None, **params):
        msg = {'functionID': 'github.' + function, 'operationID': 'test', 'params': params}
        msg['context'] = self.context if context is None else context
        self.send('lithe/function/invoke', request_id, **msg)
        return await self.api_reply(request_id)

    async def test_comment(self):
        self.can(['issues/7/comments', 'HTTP/2 201 Created\r\n\r\n'
                  '{"html_url":"https://github.com/demo/repo/pull/7#issuecomment-1"}', 0])
        msg = await self.call('act', repo='demo/repo', action='comment', number=7, body='LGTM')
        self.assertEqual(msg['result'], {'ok': True, 'number': 7, 'url':
                         'https://github.com/demo/repo/pull/7#issuecomment-1', 'message': ''})
        self.assertEqual(self.requests, [('POST', 'repos/demo/repo/issues/7/comments', {'body': 'LGTM'})])

    def merge_answers(self, response, code=0, **changes):
        pr = dict(number=7, state='open', merged=False, draft=False, mergeable=True,
                  head={'sha': 'a' * 40})
        pr.update(changes)
        self.can(['GET repos/demo/repo/pulls/7',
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
                start = len(self.requests)
                result = (await self.merge())['result']
                self.assertFalse(result['ok'])
                self.assertTrue(result['message'])
                self.assertEqual(self.requests[start:], [('GET', 'repos/demo/repo/pulls/7', {})])

    async def test_merge_busy_until_cancelled(self):
        params = dict(repo='demo/repo', number=7, action='merge', method='squash', headSha='a' * 40)
        self.send('lithe/function/invoke', 3, functionID='github.act', operationID='first', params=params, context=self.context)
        pending = await self.receive()
        self.assertEqual(pending['method'], 'lithe/host/credentials/get')
        duplicate = await self.call('act', **{**params, 'repo': 'Demo/Repo', 'method': 'merge'})
        self.assertEqual(duplicate['error']['data']['code'], 'github.busy')
        self.send('$/cancelRequest', id=3)
        self.assertEqual((await self.reply(None))['params']['id'], pending['id'])
        self.assertEqual((await self.reply(3))['error']['code'], -32800)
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
        self.assertEqual([r[0] for r in self.requests], ['GET'] * 3)

    async def test_merge_pins_reviewed_sha_and_requires_merged(self):
        for body, ok in [({'merged': True}, True), ({'merged': False, 'message': 'Not merged'}, False),
                         ({}, False), ({'merged': 'true'}, False)]:
            with self.subTest(body=body):
                self.merge_answers('HTTP/2 200 OK\r\n\r\n' + json.dumps(body))
                result = (await self.merge())['result']
                self.assertEqual(result['ok'], ok)
                if 'message' in body:
                    self.assertEqual(result['message'], body['message'])
                self.assertEqual(self.requests[-1], ('PUT', 'repos/demo/repo/pulls/7/merge',
                                                    {'merge_method': 'squash', 'sha': 'a' * 40}))

    async def test_merge_rejected_keeps_reason(self):
        # The managed transport returns HTTP failures as responses.
        self.merge_answers('HTTP/2 405 Method Not Allowed\r\n\r\n'
                           '{"message":"Pull Request is not mergeable"}', 1)
        msg = await self.merge()
        self.assertFalse(msg['result']['ok'])
        self.assertEqual(msg['result']['message'], 'Pull Request is not mergeable')
        self.assertEqual([r[0] for r in self.requests], ['GET', 'PUT'])

    async def test_create_uses_default_branch(self):
        self.can(['GET repos/demo/repo', 'HTTP/2 200 OK\r\n\r\n'
                  '{"default_branch":"main"}', 0],
                 ['repos/demo/repo/pulls', 'HTTP/2 201 Created\r\n\r\n'
                  '{"number":9,"html_url":"https://github.com/demo/repo/pull/9"}', 0])
        msg = await self.call('act', repo='demo/repo', action='create', title=' Add inbox ',
                              head='inbox', base='', body='', draft=True)
        self.assertEqual(msg['result']['number'], 9)
        self.assertEqual(msg['result']['url'], 'https://github.com/demo/repo/pull/9')
        self.assertEqual(len(self.requests), 2)
        self.assertEqual(self.requests[-1], ('POST', 'repos/demo/repo/pulls',
                                             dict(title='Add inbox', head='inbox', base='main', body='', draft=True)))

    async def test_create_sets_what_was_chosen(self):
        made = ['repos/demo/repo/pulls', '{"number":9,"html_url":"https://github.com/demo/repo/pull/9"}', 0]
        create = dict(repo='demo/repo', action='create', title='Add inbox', head='inbox', base='main')
        chosen = dict(labels=['bug', 'good first issue'], assignees=['maya'], milestone=4, reviewers=['lee'])
        self.can(['pulls/9/requested_reviewers', 'HTTP/2 422 Unprocessable\r\n\r\n{"message":"Reviews may only be requested from collaborators."}', 1],
                 ['issues/9/labels', '[]', 0], ['issues/9', '{}', 0], made)
        result = (await self.call('act', **create, **chosen))['result']
        self.assertEqual(self.requests[1:], [
            ('POST', 'repos/demo/repo/issues/9/labels', {'labels': chosen['labels']}),
            ('PATCH', 'repos/demo/repo/issues/9', {'assignees': ['maya'], 'milestone': 4}),
            ('POST', 'repos/demo/repo/pulls/9/requested_reviewers', {'reviewers': ['lee']})])
        # The pull request exists, so it is no failure, and the user learns what is missing.
        self.assertEqual((result['ok'], result['number'], result['url']), (True, 9, 'https://github.com/demo/repo/pull/9'))
        self.assertIn('reviewers: Reviews may only be requested from collaborators', result['message'])
        self.can(made)
        self.assertEqual((await self.call('act', **create))['result']['message'], '')
        self.assertEqual(len(self.requests), 5)  # nothing was chosen, so one request more

    async def test_choices_for_a_new_pull_request(self):
        nodes = lambda *rows: {'nodes': list(rows)}
        repo = {'viewerPermission': 'WRITE', 'defaultBranchRef': {'name': 'main'}, 'labels': nodes({'name': 'bug', 'color': 'd73a4a'}),
                'assignableUsers': nodes({'login': 'maya'}), 'milestones': nodes({'number': 4, 'title': '1.0'}),
                'pullRequestTemplates': [{'filename': 'template.md', 'body': '## Why'}, {'filename': 'empty.md', 'body': ''}]}
        self.can(['POST graphql', json.dumps({'data': {'repository': repo}}), 0])
        self.assertEqual((await self.call('options', repo='demo/repo'))['result'], {
            'base': 'main', 'assign': True, 'labels': ['bug'], 'labelColors': ['d73a4a'], 'users': ['maya'],
            'milestones': [{'number': 4, 'title': '1.0'}], 'templates': [{'name': 'template.md', 'body': '## Why'}]})
        self.can(['POST graphql', json.dumps({'data': {'repository': {**repo, 'viewerPermission': 'READ'}}}), 0])
        self.assertFalse((await self.call('options', repo='demo/repo'))['result']['assign'])
        found = {'aheadBy': 1, 'behindBy': 2, 'commits': nodes({'message': 'Fix it\n\nBecause.\n'})}
        self.can(['POST graphql', json.dumps({'data': {'repository': {'ref': {'compare': found}}}}), 0])
        self.assertEqual((await self.call('commits', repo='demo/repo', head='fix', base='main'))['result'],
                         {'ahead': 1, 'behind': 2, 'commits': [{'title': 'Fix it', 'body': 'Because.'}]})
        self.assertEqual({k: self.requests[-1][2]['variables'][k] for k in ('base', 'head')}, {'base': 'refs/heads/main', 'head': 'fix'})
        self.can(['POST graphql', json.dumps({'data': {'repository': {'ref': {'compare': None}}}, 'errors': [{'type': 'NOT_FOUND'}]}), 0])
        self.assertIn('error', await self.call('commits', 2, repo='demo/repo', head='gone', base='main'))
        for bad in (dict(head='main', base='main'), dict(head='fix', base=''), dict(head='../x', base='main')):
            self.assertEqual((await self.call('commits', 3, repo='demo/repo', **bad))['error']['code'], -32602)

    async def test_invalid_writes_never_reach_host(self):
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
                 dict(action='create', title='t', head='x', reviewers=['a b']),
                 dict(action='create', title='t', head='x', labels='bug'),
                 dict(action='delete', number=7)]
        for i, case in enumerate(cases):
            msg = await self.call('act', request_id=10 + i, repo='demo/repo', **case)
            self.assertEqual(msg['error']['code'], -32602, case)
        self.assertEqual(self.calls(), [])

    def graph(self, **pull):
        return json.dumps({'data': {'repository': {'pullRequest': pull}}})

    async def test_files_and_pulls_state(self):
        row = {'path': 'src/a.zig', 'changeType': 'MODIFIED', 'additions': 2, 'deletions': 1, 'viewerViewedState': 'VIEWED'}
        self.can(['POST graphql', self.graph(files={'nodes': [row], 'pageInfo': {'hasNextPage': False}}), 0],
                 ['pulls?state=closed', 'HTTP/2 200 OK\r\n\r\n[{"number":8,"title":"Merged",'
                  '"state":"closed","merged_at":"2026-12-18T00:00:00Z","draft":false,'
                  '"user":{"login":"lee"},"head":{"ref":"feat"},"base":{"ref":"main"}}]', 0])
        files = (await self.call('list', kind='files', repo='demo/repo', number=7))['result']
        self.assertEqual(files['items'], [{'number': 1, 'title': 'src/a.zig', 'state': 'modified',
                         'url': 'https://github.com/demo/repo/pull/7/files', 'author': '',
                         'repo': '', 'pull': False, 'headRef': '', 'baseRef': '', 'updatedAt': '',
                         'labels': [], 'labelColors': [], 'assignees': [], 'reviewers': [], 'reviewStatus': '',
                         'draft': False, 'partial': False, 'additions': 2, 'deletions': 1,
                         'conflict': False, 'checks': '', 'oldPath': '', 'viewed': True, 'size': 0}])
        pulls = (await self.call('list', 3, kind='pulls', repo='demo/repo', state='closed'))['result']
        item = pulls['items'][0]
        self.assertEqual((item['state'], item['headRef'], item['baseRef']), ('merged', 'feat', 'main'))
        self.assertIn('state=closed', self.requests[1][1])

    async def test_files_fetch_all_pages(self):
        def page(path, change, **info):
            row = {'path': path, 'changeType': change, 'additions': 1, 'deletions': 0, 'viewerViewedState': 'DISMISSED'}
            return self.graph(files={'nodes': [row], 'pageInfo': {'hasNextPage': bool(info), **info}})
        self.responses = [['POST graphql', page('src/a.zig', 'RENAMED', endCursor='next'), 0]]
        original = self.respond

        def respond(req, result):
            original(req, result)
            if len(self.requests) == 1:
                self.responses = [['POST graphql', page('src/b.zig', 'DELETED'), 0]]
        self.respond = respond
        files = (await self.call('list', kind='files', repo='demo/repo', number=7))['result']
        self.assertEqual([(it['number'], it['title'], it['state'], it['viewed']) for it in files['items']],
                         [(1, 'src/a.zig', 'renamed', False), (2, 'src/b.zig', 'removed', False)])
        self.assertFalse(files['hasNext'])
        self.assertEqual([r[2]['variables']['after'] for r in self.requests], [None, 'next'])

    async def test_files_of_one_commit(self):
        sha = 'c' * 40
        rows = [dict(filename='b.zig', previous_filename='a.zig', status='renamed', additions=1, deletions=0, patch='@@ -1 +1 @@')]
        self.can([f'commits/{sha}?per_page=10&page=2', json.dumps({'files': rows}), 0],
                 [f'commits/{sha}?per_page=10&page=1', 'HTTP/2 200 OK\r\nLink: <x>; rel="next"\r\n\r\n' + json.dumps({'files': rows}), 0],
                 [f'commits/{sha}?per_page=1&page=2', json.dumps({'files': rows}), 0])
        files = (await self.call('list', kind='files', repo='demo/repo', number=7, sha=sha))['result']['items']
        self.assertEqual([(it['number'], it['title'], it['oldPath'], it['additions']) for it in files],
                         [(1, 'b.zig', 'a.zig', 1), (2, 'b.zig', 'a.zig', 1)])
        patch = (await self.call('detail', 3, kind='files', repo='demo/repo', pr=7, number=2, sha=sha))['result']
        self.assertEqual((patch['title'], patch['body']), ('b.zig', '@@ -1 +1 @@'))
        for bad in (dict(kind='pulls'), dict(kind='files', sha='main')):
            self.assertIn('error', await self.call('list', 4, **{'repo': 'demo/repo', 'number': 7, 'sha': sha, **bad}))

    async def test_timeline_shrinks_a_page_that_is_too_large(self):
        who = {'login': 'maya'}
        note = {'path': 'a.zig', 'line': None, 'originalLine': 4, 'body': 'nit', 'author': who, 'createdAt': 't3', 'replyTo': {'id': 'x'}}
        nodes = [{'__typename': 'PullRequestCommit', 'commit': {'oid': 'a' * 40, 'messageHeadline': 'Fix', 'committedDate': 't1',
                  'author': {'name': 'Lee', 'user': None}, 'statusCheckRollup': {'state': 'FAILURE'}}},
                 {'__typename': 'LabeledEvent', 'actor': who, 'createdAt': 't2', 'label': {'name': 'bug'}},
                 {'__typename': 'PullRequestReview', 'author': who, 'body': 'See below', 'state': 'CHANGES_REQUESTED', 'submittedAt': 't3',
                  'url': 'https://github.com/r', 'comments': {'totalCount': 2, 'nodes': [note]}},
                 {'__typename': 'IssueComment', 'author': None, 'body': 'Hi', 'createdAt': 't4', 'url': 'https://github.com/c'}]
        page = self.graph(timelineItems={'pageInfo': {'hasPreviousPage': True, 'startCursor': 'older'}, 'nodes': nodes})
        self.review_setup()
        self.responses = [['POST graphql', 'too large', 0]]
        self.send('lithe/function/invoke', 9, functionID='github.list', operationID='t', context=self.context,
                  params={'kind': 'timeline', 'repo': 'demo/repo', 'number': 7, 'before': 'cursor'})
        await self.serve(lambda: self.requests)
        self.responses = [['POST graphql', page, 0]]
        await self.serve(lambda: 9 in self.replies)
        result = self.replies[9]['result']
        self.assertEqual([(r[2]['variables']['size'], r[2]['variables']['before']) for r in self.requests],
                         [(20, 'cursor'), (5, 'cursor')])
        self.assertEqual(result['before'], 'older')
        commit, label, review, comment = result['events']
        self.assertEqual((commit['actor'], commit['text'], commit['state'], commit['sha']), ('Lee', 'Fix', 'failure', 'a' * 40))
        self.assertEqual((label['actor'], label['text']), ('maya', 'bug'))
        self.assertEqual((review['state'], review['moreNotes']), ('CHANGES_REQUESTED', True))
        self.assertEqual(review['notes'], [{'path': 'a.zig', 'line': 4, 'author': 'maya', 'body': 'nit', 'created': 't3', 'reply': True}])
        self.assertEqual((comment['actor'], comment['body']), ('', 'Hi'))

    async def test_timeline_asks_for_nothing_the_sign_in_may_not_read(self):
        # The sign-in has repo and read:user. GitHub refuses a whole query over one field of a team.
        nodes = [{'__typename': 'ReviewRequestedEvent', 'actor': {'login': 'maya'}, 'createdAt': 't1', 'requestedReviewer': asked}
                 for asked in ({'login': 'lee'}, {})]
        self.can(['POST graphql', self.graph(timelineItems={'pageInfo': {}, 'nodes': nodes}), 0])
        events = (await self.call('list', kind='timeline', repo='demo/repo', number=7))['result']['events']
        self.assertEqual([e['text'] for e in events], ['lee', ''])
        self.assertNotIn('Team', self.requests[-1][2]['query'])
        self.can(['POST graphql', '{"errors":[{"type":"INSUFFICIENT_SCOPES","message":"read:org"}]}', 0])
        refused = await self.call('list', 2, kind='timeline', repo='demo/repo', number=7)
        self.assertEqual(refused['error']['data']['code'], 'github.scope')

    async def test_artifacts_of_the_head_commit(self):
        runs = [dict(id=1, name='CI', conclusion='failure'), dict(id=2, name='Nightly', conclusion='skipped'),
                dict(id=3, name='Docs', conclusion=None)]
        self.can(['pulls/7', json.dumps({'number': 7, 'head': {'sha': 'a' * 40}}), 0],
                 ['actions/runs?head_sha=' + 'a' * 40, json.dumps({'workflow_runs': runs}), 0],
                 ['runs/1/artifacts', json.dumps({'artifacts': [dict(id=9, name='app', expired=True, created_at='t', size_in_bytes=2048)]}), 0],
                 ['runs/3/artifacts', json.dumps({'artifacts': []}), 0])
        items = (await self.call('list', kind='artifacts', repo='demo/repo', number=7))['result']['items']
        self.assertEqual([(it['number'], it['title'], it['state'], it['author'], it['size'], it['url']) for it in items],
                         [(9, 'app', 'expired', 'CI', 2048, 'https://github.com/demo/repo/actions/runs/1/artifacts/9')])
        self.assertFalse(any('runs/2' in r[1] for r in self.requests))

    async def test_state_and_viewed_files(self):
        answer = lambda name, n: json.dumps({'data': {name: {'pullRequest': {'number': n}}}})
        node = dict(repo='demo/repo', number=7, nodeId='PR_x-1=')
        for action, name in [('ready', 'markPullRequestReadyForReview'), ('draft', 'convertPullRequestToDraft'),
                             ('viewed', 'markFileAsViewed'), ('unviewed', 'unmarkFileAsViewed')]:
            self.can(['POST graphql', answer(name, 7), 0])
            extra = {'path': 'a b.zig'} if 'viewed' in action else {}
            self.assertTrue((await self.call('act', action=action, **node, **extra))['result']['ok'], action)
            query = self.requests[-1][2]
            self.assertIn(name, query['query'])
            self.assertEqual(query['variables'], {'id': 'PR_x-1=', **extra})
        # GitHub answers 200 to what it refuses, and a wrong node is not a success.
        self.can(['POST graphql', '{"data":null,"errors":[{"message":"Not allowed"}]}', 0])
        refused = (await self.call('act', action='ready', **node))['result']
        self.assertEqual((refused['ok'], refused['message']), (False, 'Not allowed'))
        self.can(['POST graphql', answer('markPullRequestReadyForReview', 8), 0])
        self.assertFalse((await self.call('act', action='ready', **node))['result']['ok'])
        self.can(['PATCH repos/demo/repo/issues/7', '{"number":7,"html_url":"https://github.com/demo/repo/pull/7"}', 0])
        for action, state in [('close', 'closed'), ('reopen', 'open')]:
            self.assertTrue((await self.call('act', action=action, repo='demo/repo', number=7))['result']['ok'])
            self.assertEqual(self.requests[-1][2], {'state': state})
        for bad in (dict(action='ready', nodeId='a"b'), dict(action='ready', nodeId=''), dict(action='viewed', path='')):
            self.assertIn('error', await self.call('act', **{**node, **bad}))

    async def test_avatar_is_read_without_the_sign_in(self):
        for status, encoding, ok in [(200, 'base64', True), (404, 'utf8', False)]:
            self.send('lithe/function/invoke', 2, functionID='github.avatar', operationID='t', context=self.context,
                      params={'login': 'maya-1'})
            req = await self.receive()
            self.assertEqual(req['params']['url'], 'https://avatars.githubusercontent.com/maya-1?s=96')
            self.assertNotIn('Authorization', req['params']['headers'])
            self.respond(req, {'status': status, 'headers': {}, 'encoding': encoding, 'body': 'iVBO'})
            self.assertEqual((await self.reply(2))['result'], {'ok': ok, 'data': 'iVBO' if ok else ''})
        self.assertIn('error', await self.call('avatar', login='../x'))

    async def test_issue_comments_paging(self):
        self.can(['issues/4/comments?per_page=10&page=2', 'HTTP/2 200 OK\r\n\r\n[' +
                  '{"user":{"login":"dev"},"body":"second page","created_at":"2026-12-18T03:00:00Z"}]', 0],
                 ['issues/4/comments?per_page=10&page=1', 'HTTP/2 200 OK\r\n' +
                  'Link: <https://api.github.com/repos/demo/repo/issues/4/comments?per_page=10&page=2>; rel="next"\r\n\r\n[' +
                  '{"user":{"login":"lee"},"body":"first page","created_at":"2026-12-18T02:00:00Z"}]', 0],
                 ['repos/demo/repo/issues/4', 'HTTP/2 200 OK\r\n\r\n{"number":4,"title":"Broken tab",' +
                  '"state":"open","body":"desc","user":{"login":"lee"},"html_url":"https://github.com/demo/repo/issues/4"}', 0],
                 # GraphQL refuses it, so REST answers.
                 ['POST graphql', json.dumps({'data': {'repository': {'issue': None}}, 'errors': [{'type': 'FORBIDDEN'}]}), 0])
        first = (await self.call('detail', repo='demo/repo', kind='issues', number=4))['result']
        self.assertEqual(([c['body'] for c in first['comments']], first['moreComments']), (['first page'], True))
        self.assertIn('page=1', self.requests[-1][1])
        second = (await self.call('detail', 3, repo='demo/repo', kind='issues', number=4, page=2))['result']
        self.assertEqual(([c['body'] for c in second['comments']], second['moreComments']), (['second page'], False))
        # Loading page > 1 only fetches the next comment page without re-fetching detail.
        self.assertEqual(len(self.requests), 4)
        self.assertIn('page=2', self.requests[-1][1])

    async def test_issue_opens_with_one_request(self):
        issue = {'id': 'I_4', 'title': 'Broken tab', 'state': 'OPEN', 'body': 'desc', 'updatedAt': 't', 'author': {'__typename': 'User', 'login': 'lee'},
                 'labels': {'nodes': [{'name': 'bug', 'color': 'd73a4a'}]}, 'assignees': {'nodes': [{'login': 'maya'}]}, 'milestone': {'title': '1.0'},
                 'comments': {'pageInfo': {'hasNextPage': True}, 'nodes': [
                     {'body': 'first page', 'createdAt': 'c', 'author': {'__typename': 'Bot', 'login': 'helper'}},
                     {'body': 'ghost', 'createdAt': 'c', 'author': None}]}}
        self.can(['POST graphql', json.dumps({'data': {'repository': {'issue': issue}}}), 0])
        detail = (await self.call('detail', repo='demo/repo', kind='issues', number=4))['result']
        self.assertEqual([detail[k] for k in ('id', 'title', 'state', 'author', 'url', 'labelColors', 'assignees', 'milestone', 'moreComments')],
                         ['I_4', 'Broken tab', 'open', 'lee', 'https://github.com/demo/repo/issues/4', ['d73a4a'], ['maya'], '1.0', True])
        self.assertEqual(detail['comments'], [{'author': 'helper[bot]', 'body': 'first page', 'created': 'c'},
                                              {'author': '', 'body': 'ghost', 'created': 'c'}])
        self.assertEqual(len(self.requests), 1)

    def pull(self, **changes):
        nodes = lambda *rows: {'nodes': list(rows)}
        counts = {'totalCount': 2, 'checkRunCountsByState': [{'state': 'FAILURE', 'count': 1}], 'statusContextCountsByState': []}
        return {'id': 'PR_7', 'title': 'Review', 'state': 'OPEN', 'body': 'Why', 'updatedAt': 't', 'isDraft': False, 'mergeable': 'MERGEABLE',
                'author': {'__typename': 'User', 'login': 'dev'}, 'additions': 3, 'deletions': 2, 'changedFiles': 1, 'headRefOid': 'a' * 40,
                'headRefName': 'topic', 'baseRefName': 'main', 'headRepositoryOwner': {'login': 'fork'}, 'milestone': {'title': 'Release'},
                'labels': nodes({'name': 'ui', 'color': '0075ca'}), 'assignees': nodes({'login': 'lee'}),
                'reviewRequests': nodes({'requestedReviewer': {'login': 'maya'}}, {'requestedReviewer': {}}),
                'head': nodes({'commit': {'statusCheckRollup': {'contexts': counts}}}), 'closingIssuesReferences': nodes(),
                'commits': nodes({'commit': {'oid': 'a' * 40, 'abbreviatedOid': 'abc1234', 'message': 'Focus', 'parents': nodes()}}), **changes}

    async def test_pull_request_opens_with_one_request(self):
        self.can(['POST graphql', self.graph(**self.pull()), 0])
        detail = (await self.call('detail', repo='demo/repo', kind='pulls', number=7))['result']
        self.assertEqual({k: detail[k] for k in ('id', 'title', 'state', 'body', 'author', 'url', 'branch', 'headRef', 'baseRef', 'headSha', 'mergeable',
                                                 'additions', 'deletions', 'changedFiles', 'reviewers', 'assignees', 'milestone', 'labels',
                                                 'labelColors', 'checksTotal', 'checksFailed', 'linkedIssues', 'moreCommits')},
                         {'id': 'PR_7', 'title': 'Review', 'state': 'open', 'body': 'Why', 'author': 'dev', 'url': 'https://github.com/demo/repo/pull/7',
                          'branch': 'fork:topic → main', 'headRef': 'topic', 'baseRef': 'main', 'headSha': 'a' * 40, 'mergeable': 'mergeable',
                          'additions': 3, 'deletions': 2, 'changedFiles': 1, 'reviewers': ['maya'], 'assignees': ['lee'], 'milestone': 'Release',
                          'labels': ['ui'], 'labelColors': ['0075ca'], 'checksTotal': 2, 'checksFailed': 1, 'linkedIssues': [], 'moreCommits': False})
        self.assertEqual([c['sha'] for c in detail['commits']], ['abc1234'])
        for changes, state, mergeable in [({'isDraft': True, 'mergeable': 'CONFLICTING'}, 'draft', 'conflicting'),
                                          ({'state': 'MERGED', 'mergeable': 'UNKNOWN', 'headRepositoryOwner': None}, 'merged', '')]:
            self.can(['POST graphql', self.graph(**self.pull(**changes)), 0])
            detail = (await self.call('detail', repo='demo/repo', kind='pulls', number=7))['result']
            self.assertEqual((detail['state'], detail['mergeable']), (state, mergeable))
        self.assertEqual(detail['branch'], 'topic → main')
        self.assertEqual(len(self.requests), 3)

    async def test_what_was_read_shows_again_at_once(self):
        read = dict(repo='demo/repo', kind='pulls', number=7)
        self.can(['POST graphql', self.graph(**self.pull()), 0], ['issues/7/comments', '{}', 0])
        first = (await self.call('detail', **read, cached=True))['result']
        self.assertEqual((await self.call('detail', **{**read, 'repo': 'Demo/Repo'}, cached=True))['result'], first)
        self.assertEqual(len(self.requests), 1)
        # A refresh always asks GitHub.
        await self.call('detail', **read)
        self.assertEqual(len(self.requests), 2)
        # So does everything after a write to it, and a write to another leaves it alone.
        await self.call('act', repo='demo/repo', action='comment', number=7, body='x')
        await self.call('detail', **read, cached=True)
        self.assertEqual(len(self.requests), 4)
        self.can(['issues/70/comments', '{}', 0])
        await self.call('act', repo='demo/repo', action='comment', number=70, body='x')
        await self.call('detail', **read, cached=True)
        self.assertEqual(len(self.requests), 5)
        # Another sign-in never sees it, and neither does one that was revoked.
        self.can(['', 'HTTP/2 401 Unauthorized\n\n{}', 1])
        self.assertEqual((await self.call('detail', **read))['result'], {'signedOut': True})
        self.assertEqual((await self.call('detail', **read, cached=True))['result'], {'signedOut': True})
        self.assertEqual(len(self.requests), 7)

    async def test_unsettled_answer_is_stale(self):
        self.can(['POST graphql', self.graph(**self.pull(mergeable='UNKNOWN')), 0])
        first = (await self.call('detail', repo='demo/repo', kind='pulls', number=7, cached=True))['result']
        self.assertNotIn('stale', first)
        self.assertEqual((await self.call('detail', repo='demo/repo', kind='pulls', number=7, cached=True))['result'], {'stale': True, **first})

    async def test_read_that_a_write_overtook_is_not_kept(self):
        read = dict(repo='demo/repo', kind='pulls', number=7)
        self.send('lithe/function/invoke', 2, functionID='github.detail', operationID='slow', context=self.context, params=read)
        self.respond(await self.receive(), {'secret': self.secret})
        waiting = await self.receive()
        self.can(['issues/7/comments', '{}', 0])
        await self.call('act', 3, repo='demo/repo', action='comment', number=7, body='x')
        self.respond(waiting, {'status': 200, 'headers': {}, 'encoding': 'utf8', 'body': self.graph(**self.pull(title='Before'))})
        self.assertEqual((await self.reply(2))['result']['title'], 'Before')
        self.can(['POST graphql', self.graph(**self.pull(title='After')), 0])
        self.assertEqual((await self.call('detail', **read, cached=True))['result']['title'], 'After')

    async def test_patches_come_by_the_page(self):
        rows = [{'filename': f'src/{i}.zig', 'patch': f'@@ -1 +1 @@\n+{i}'} for i in range(2)]
        del rows[1]['patch']
        want = [{'number': 11, 'title': 'src/0.zig', 'body': '@@ -1 +1 @@\n+0'}, {'number': 12, 'title': 'src/1.zig', 'body': ''}]
        read = dict(repo='demo/repo', kind='patches', number=7, page=2, cached=True)
        self.can(['pulls/7/files?per_page=10&page=2', json.dumps(rows), 0], [f'commits/{"c" * 40}?per_page=10&page=2', json.dumps({'files': rows}), 0])
        for sha, requests in [('a', 1), ('a', 1), ('b', 2)]:  # kept for the commit they are of
            self.assertEqual((await self.call('list', **read, headSha=sha * 40))['result'], {'patches': want})
            self.assertEqual(len(self.requests), requests)
        self.assertEqual((await self.call('list', **read, sha='c' * 40))['result'], {'patches': want})
        for bad in (dict(headSha='x'), dict(number=0), dict(sha='x')):
            self.assertEqual((await self.call('list', **{**read, **bad}))['error']['code'], -32602)

    async def test_too_large_page_of_patches_is_empty(self):
        self.send('lithe/function/invoke', 2, functionID='github.list', operationID='big', context=self.context,
                  params=dict(repo='demo/repo', kind='patches', number=7, headSha='a' * 40, cached=True))
        self.respond(await self.receive(), {'secret': self.secret})
        req = await self.receive()
        self.write({'jsonrpc': '2.0', 'id': req['id'], 'error': {'code': -32000, 'message': 'x', 'data': {'code': 'plugin.host.limitExceeded'}}})
        self.assertEqual((await self.reply(2))['result'], {'patches': []})

    async def test_too_large_detail_falls_back(self):
        self.send('lithe/function/invoke', 2, functionID='github.detail', operationID='big', context=self.context,
                  params=dict(repo='demo/repo', kind='pulls', number=7))
        self.respond(await self.receive(), {'secret': self.secret})
        req = await self.receive()
        self.assertTrue(req['params']['url'].endswith('/graphql'))
        self.write({'jsonrpc': '2.0', 'id': req['id'], 'error': {'code': -32000, 'message': 'x', 'data': {'code': 'plugin.host.limitExceeded'}}})
        self.assertEqual((await self.api_reply(2))['result']['title'], 'slow')
        self.assertEqual(self.requests[0][:2], ('GET', 'repos/demo/repo/pulls/7'))

    async def test_login_is_known_without_asking_again(self):
        self.can(['GET user', '{"login":"octo"}', 0])
        for _ in range(2):
            self.assertEqual((await self.call('account', action='status'))['result'], {'login': 'octo'})
        self.assertEqual(len(self.requests), 1)
        path = self.root / 'github-identity.json'
        self.assertNotIn('fixture-only', path.read_text())
        # A refresh asks, and so does another sign-in or a file that is broken.
        await self.call('account', action='status', previousLogin='octo')
        self.assertEqual(len(self.requests), 2)
        path.write_text(json.dumps({'login': 'octo', 'mark': '0' * 16}))
        await self.call('account', action='status')
        self.assertEqual(len(self.requests), 3)
        path.write_text('{')
        await self.call('account', action='status')
        self.assertEqual(len(self.requests), 4)
        # Without a sign-in there is nobody to remember.
        self.secret = None
        self.assertEqual((await self.call('account', action='status'))['result'], {'login': ''})
        self.assertFalse(path.exists())

    async def test_review_metadata_and_commits(self):
        pull = {'number': 7, 'title': 'Review', 'state': 'open', 'head': {'sha': 'a' * 40}, 'base': {'ref': 'main'},
                'node_id': 'PR_7', 'updated_at': 't', 'additions': 3, 'deletions': 2, 'changed_files': 1,
                'assignees': [{'login': 'lee'}], 'requested_reviewers': [{'login': 'maya'}],
                'milestone': {'title': 'Release'}, 'user': {'login': 'dev'}}
        counts = {'totalCount': 9, 'checkRunCountsByState': [{'state': 'SUCCESS', 'count': 3}, {'state': 'TIMED_OUT', 'count': 1},
                                                             {'state': 'IN_PROGRESS', 'count': 1}, {'state': 'SKIPPED', 'count': 2}],
                  'statusContextCountsByState': [{'state': 'ERROR', 'count': 1}, {'state': 'EXPECTED', 'count': 1}]}
        graph = {'headRefOid': 'a' * 40,
                 'head': {'nodes': [{'commit': {'statusCheckRollup': {'contexts': counts}}}]},
                 'closingIssuesReferences': {'nodes': [{'number': 42, 'title': 'Keyboard focus',
                                                       'repository': {'nameWithOwner': 'demo/repo'}}]},
                 'commits': {'nodes': [
                     {'commit': {'oid': 'a' * 40, 'abbreviatedOid': 'abc1234', 'message': 'Focus\n\nDetails',
                                 'parents': {'nodes': [{'oid': 'b' * 40}]}}},
                     {'commit': {'oid': 'b' * 40, 'abbreviatedOid': 'def5678', 'message': 'Earlier',
                                 'parents': {'nodes': []}}},
                 ], 'pageInfo': {'hasPreviousPage': True}}}
        ok = 'HTTP/2 200 OK\r\n\r\n'
        # This GraphQL answer has no title, so REST reads the pull request and GraphQL only the rest.
        self.can(['repos/demo/repo/pulls/7', ok + json.dumps(pull), 0],
                 ['POST graphql', json.dumps({'data': {'repository': {'pullRequest': graph}}}), 0])
        detail = (await self.call('detail', repo='demo/repo', kind='pulls', number=7))['result']
        self.assertEqual([detail[k] for k in ('id', 'updatedAt', 'additions', 'deletions', 'changedFiles', 'baseRef')],
                         ['PR_7', 't', 3, 2, 1, 'main'])
        self.assertEqual([detail[k] for k in ('checksTotal', 'checksFailed', 'checksPending')], [9, 2, 2])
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
        self.assertEqual(self.requests[-1][2]['variables']['number'], 7)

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
                pr(3, 'Draft', '2026-12-19T08:00:00Z', isDraft=True, additions=687, deletions=65, mergeable='CONFLICTING',
                   commits={'nodes': [{'commit': {'statusCheckRollup': {'state': 'ERROR'}}}]},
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
        # This sign-in may not read the checks of one of them.
        graph['errors'] = [{'path': ['repository', 'pullRequests', 'nodes', 0, 'commits', 'nodes', 0, 'commit', 'statusCheckRollup']}]
        self.can(['POST graphql', json.dumps(graph), 0])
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
        self.assertEqual([by[3][k] for k in ('additions', 'deletions', 'conflict', 'checks')], [687, 65, True, 'failure'])
        self.assertEqual([by[1][k] for k in ('additions', 'deletions', 'conflict', 'checks')], [0, 0, False, ''])
        self.assertEqual(by[5]['reviewStatus'], 'waitingForAuthor')
        self.assertEqual(by[6]['reviewStatus'], 'reReviewRequested')
        self.assertTrue(by[6]['partial'])
        self.assertEqual(by[7]['reviewStatus'], 'none')
        self.assertEqual(by[8]['reviewStatus'], 'reviewed')
        self.assertEqual(by[9]['reviewStatus'], 'unknown')
        self.assertEqual((by[4]['pull'], by[4]['reviewStatus'], by[4]['assignees']),
                         (False, '', ['dev']))
        method, path, payload = self.requests[0]
        self.assertEqual((method, path), ('POST', 'graphql'))
        self.assertIn('query', payload['query'])
        self.assertEqual(payload['variables'], dict(owner='demo', name='repo', pullCursor=None,
                                                    issueCursor=None, pulls=True, issues=True))
        graph['errors'].append({'path': ['repository']})
        self.responses = [['POST graphql', json.dumps(graph), 0]]
        self.assertIn('error', await self.call('list', kind='inbox', repo='demo/repo'))

    async def test_graphql_advances_only_unfinished_connection(self):
        first = dict(pullRequests=dict(nodes=[], pageInfo=dict(hasNextPage=False)),
                     issues=dict(nodes=[], pageInfo=dict(hasNextPage=True, endCursor='next:9')))
        last = dict(issues=dict(nodes=[dict(number=7, title='Later', url='https://github.com/demo/repo/issues/7')]))
        self.send('lithe/function/invoke', 2, functionID='github.list', operationID='pages',
                  params=dict(repo='demo/repo', kind='inbox'), context=self.context)
        self.respond(await self.receive(), {'secret': 'fixture-only'})
        for i, repo in enumerate((first, last)):
            req = await self.receive()
            self.assertEqual(req['method'], 'lithe/host/network/request')
            query = json.loads(req['params']['body'])
            self.assertIn('endCursor', query['query'])
            self.assertEqual(query['variables']['pulls'], i == 0)
            self.assertEqual(query['variables']['issueCursor'], 'next:9' if i else None)
            data = dict(data=dict(viewer={'login': 'dev'}, repository=repo))
            self.respond(req, dict(status=200, headers={}, body=json.dumps(data), encoding='utf8'))
        result = (await self.reply(2))['result']
        self.assertEqual(result['items'][0]['title'], 'Later')
        self.assertFalse(result['hasNext'])

    async def test_network_denial_encoding_redirect_and_limits(self):
        for result in [None, dict(status=200, body='x' * 131073, encoding='utf8'),
                       dict(status=200, body='W10=', encoding='base64'),
                       dict(status=302, body='[]', encoding='utf8')]:
            self.send('lithe/function/invoke', 2, functionID='github.list', operationID='deny',
                      params=dict(repo='demo/repo', kind='pulls'), context=self.context)
            self.respond(await self.receive(), {'secret': 'fixture-only'})
            req = await self.receive()
            self.assertEqual(req['method'], 'lithe/host/network/request')
            if result is None:
                self.write({'jsonrpc': '2.0', 'id': req['id'], 'error': {'code': -32000, 'message': 'fixture-only'}})
            else:
                self.respond(req, result)
            self.assertIn('error', await self.api_reply(2))
        over = await self.call('act', repo='demo/repo', number=7, action='comment', body='"' * 65536)
        self.assertEqual(over['error']['data']['code'], 'github.limit')
        self.assertFalse(self.requests)
        self.assertFalse(self.calls())

    async def test_missing_context_and_denied_store_are_not_signed_out(self):
        result = await self.call('account', context={}, action='login')
        self.assertEqual(result['error']['data']['code'], 'github.workspace')
        self.send('lithe/function/invoke', 2, functionID='github.account', operationID='denied',
                  params=dict(action='status'), context=self.context)
        req = await self.receive()
        self.assertEqual(req['method'], 'lithe/host/credentials/get')
        self.write({'jsonrpc': '2.0', 'id': req['id'], 'error': {'code': -32000, 'message': 'denied'}})
        self.assertIn('error', await self.api_reply(2))
        self.assertFalse(self.requests)

    async def test_state_replace_does_not_follow_predictable_temp_path(self):
        existing = self.root / 'unrelated'
        existing.write_bytes(b'intact')
        (self.root / 'github-repositories.json.tmp').symlink_to(existing)
        msg = await self.call('repos', action='add', repos=['demo/repo'])
        self.assertEqual(msg['result']['selected'], 'demo/repo')
        self.assertEqual(existing.read_bytes(), b'intact')

    async def test_reject_old_preferences_without_migration(self):
        path = self.root / 'github-repositories.json'
        for old in ['{"registered":[{"owner":"Demo","name":"Repo"}]}',
                    '{"registered":["demo/repo"],"selected":{"owner":"demo","name":"repo"}}']:
            path.write_text(old)
            self.assertIn('error', await self.call('repos', action='get'))
            self.assertIn('error', await self.call('repos', action='add', repos=['new/repo']))
            self.assertEqual(path.read_text(), old)

    async def test_palette_conflicts(self):
        edit = dict(action='color', status='ready', previous='', color='#168abc')
        updated = await self.call('repos', **edit)
        self.assertEqual(updated['result']['colors'], {'ready': '#168abc'})
        self.assertIn('error', await self.call('repos', **edit))
        for key, value in [('color', '#fff'), ('status', 'other')]:
            self.assertIn('error', await self.call('repos', **{**edit, key: value, 'previous': '#168abc'}))
        changed = await self.call('repos', action='add', repos=['second/tool'])
        self.assertEqual(changed['result']['colors'], updated['result']['colors'])
        reset = await self.call('repos', **{**edit, 'previous': '#168abc', 'color': ''})
        self.assertNotIn('colors', reset['result'])

    async def test_preserve_unreadable_or_foreign_preferences(self):
        path = self.root / 'github-repositories.json'
        for raw in ['{', ' ' * 65537, '{"registered":["bad"]}', '{"registered":[],"future":true}']:
            path.write_text(raw)
            self.assertIn('error', await self.call('repos', action='add', repos=['a/b']))
            self.assertEqual(path.read_text(), raw)
        path.unlink()
        target = self.root / 'other-file'
        target.write_text('{"registered":["demo/private"]}')
        path.symlink_to(target)
        self.assertIn('error', await self.call('repos', action='get'))
        path.unlink()
        lock = self.root / 'github-repositories.json.lock'
        if lock.exists():
            lock.unlink()
        lock.symlink_to(target)
        self.assertIn('error', await self.call('repos', action='add', repos=['a/b']))
        self.assertFalse(path.exists())

    async def test_view_invalidations_follow_changes_only(self):
        self.can(['GET user', '{"login":"octo"}', 0])
        for params in [{}, {'previousLogin': 'Octo'}]:
            self.assertIn('result', await self.call('account', action='status', **params))
        self.assertEqual(self.view_topics, [])
        self.assertIn('result', await self.call('account', action='status', previousLogin='other'))
        self.assertEqual(self.view_topics, ['account'])
        self.assertIn('result', await self.call('repos', action='add', repos=['demo/repo']))
        self.assertIn('result', await self.call('repos', action='get'))
        self.assertIn('error', await self.call('repos', action='add', repos=['invalid']))
        self.assertEqual(self.view_topics, ['account', 'preferences'])

    async def test_account_and_scoped_logout(self):
        self.can(['GET user', '{"login":"octo"}', 0])
        self.assertEqual((await self.call('account', action='status'))['result'], {'login': 'octo'})
        for login in ['--all', 'other', '']:
            self.assertIn('error', await self.call('account', action='logout', login=login))
        self.assertNotIn('delete', self.credentials)
        await self.call('account', action='logout', login='octo')
        self.assertEqual(self.credentials[-1], 'delete')
        self.assertEqual((await self.call('account', action='status'))['result'], {'login': ''})
        self.secret = 'fixture-only'
        self.can(['GET ', 'HTTP/2 401 Unauthorized\n\n{}', 1])
        self.assertEqual((await self.call('account', action='status'))['result'], {'login': ''})
        self.assertEqual((await self.call('list', kind='pulls', repo='demo/repo'))['result'], {'signedOut': True})
        self.assertEqual(self.view_topics, ['account', 'account'])

    async def device(self, uri='https://github.com/login/device'):
        self.responses = [('POST https://github.com/login/device/code', json.dumps(dict(
            user_code='TEST-ONLY', device_code='private-device', verification_uri=uri,
            expires_in=60, interval=1)), 0)]
        return await self.call('account', action='login')

    async def test_device_wait_validates_before_store(self):
        self.secret = None
        self.assertEqual((await self.device())['result'], {'userCode': 'TEST-ONLY'})
        self.responses = [('POST https://github.com/login/oauth/access_token',
                           '{"access_token":"fixture-only","token_type":"bearer"}', 0),
                          ('GET user', '{"login":"octo"}', 0)]
        self.assertTrue((await self.call('account', action='wait', userCode='TEST-ONLY'))['result']['ok'])
        self.assertEqual(self.requests[1][2]['device_code'], 'private-device')
        self.assertEqual(self.requests[1][2]['grant_type'], 'urn:ietf:params:oauth:grant-type:device_code')
        self.assertEqual(self.credentials, ['set'])
        self.assertEqual(self.secret, 'fixture-only')
        self.assertFalse(self.calls())

    async def test_device_rejects_redirect_denial_and_replay(self):
        self.assertIn('error', await self.device('https://example.org/login/device'))
        await self.device()
        self.responses = [('POST https://github.com/login/oauth/access_token', '{"error":"access_denied"}', 0)]
        for _ in range(2):
            self.assertIn('error', await self.call('account', action='wait', userCode='TEST-ONLY'))
        self.assertFalse(self.credentials)

    async def test_device_cannot_be_claimed_by_a_different_workspace_generation(self):
        await self.device()
        stale = {**self.context, 'generation': self.context['generation'] + 1}
        result = await self.call('account', context=stale, action='wait', userCode='TEST-ONLY')
        self.assertEqual(result['error']['data']['code'], 'github.auth')
        self.assertEqual(len(self.requests), 1)
        self.assertFalse(self.credentials)

    async def test_cancel_pending_device(self):
        await self.device()
        self.send('lithe/function/invoke', 'wait', functionID='github.account', context=self.context,
                  operationID='auth', params={'action': 'wait', 'userCode': 'TEST-ONLY'})
        poll = await self.receive()
        self.assertEqual(poll['method'], 'lithe/host/network/request')
        self.send('$/cancelRequest', id='wait')
        self.assertEqual((await self.reply(None))['params']['id'], poll['id'])
        self.assertEqual((await self.reply('wait'))['error']['code'], -32800)
        self.respond(poll, {'status': 200, 'encoding': 'utf8', 'body': '{"access_token":"late"}'})
        self.assertIn('result', await self.call('repos', action='get'))
        self.assertFalse(self.credentials)

    async def test_compare_reports_additional_commits(self):
        data = dict(ahead_by=12, behind_by=0, commits=[{'commit': {'message': 'First'}}], files=[])
        self.can(['compare/main...fix?per_page=10&page=1', json.dumps(data), 0])
        result = (await self.call('compare', repo='demo/repo', head='fix', base='main'))['result']
        self.assertTrue(result['partial'])
        self.assertEqual(result['ahead'], 12)
        self.assertEqual(len(self.requests), 1)

    async def test_compare_default_base_and_patch(self):
        data = dict(ahead_by=1, behind_by=2, commits=[{'commit': {'message': 'Fix\nDetails'}}],
                    files=[dict(filename='a.zig', additions=1, deletions=1, patch='-old\n+new')])
        self.can(['compare/main...fix/ui', json.dumps(data), 0], ['GET repos/demo/repo', '{"default_branch":"main"}', 0])
        result = (await self.call('compare', repo='demo/repo', head='fix/ui', base=''))['result']
        self.assertEqual(result['base'], 'main')
        self.assertEqual(result['files'][0]['patch'], '-old\n+new')
        self.assertEqual(result['commits'], ['Fix'])
        self.assertFalse(result['partial'])
        self.assertEqual([r[0] for r in self.requests], ['GET', 'GET'])
        self.assertIn('error', await self.call('compare', repo='demo/repo', head='../bad'))
        self.assertEqual(len(self.requests), 2)

    async def test_preferences_lock_conflict_and_retry(self):
        import fcntl
        with (self.root / 'github-repositories.json.lock').open('wb') as other:
            fcntl.flock(other, fcntl.LOCK_EX | fcntl.LOCK_NB)
            busy = await self.call('repos', action='add', repos=['a/b'])
            self.assertEqual(busy['error']['data']['code'], 'github.busy')
            (self.root / 'github-repositories.json').write_text('{"registered":["old/repo"]}')
        result = (await self.call('repos', action='add', repos=['a/b']))['result']
        self.assertEqual(result['registered'], ['old/repo', 'a/b'])
        self.assertEqual((self.root / 'github-repositories.json').stat().st_mode & 0o777, 0o600)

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

    async def test_inbox_rejects_denied_workspace_before_personal_search(self):
        self.send('lithe/function/invoke', 2, functionID='github.list', operationID='inbox',
                  context=self.context, params={'kind': 'inbox'})
        req = await self.receive()
        self.assertEqual(req['method'], 'lithe/host/getCapabilities')
        self.respond(req, {'services': {}})
        result = await self.api_reply(2)
        self.assertEqual(result['error']['data']['code'], 'github.workspace')
        self.assertFalse(self.credentials or self.requests or self.calls())

    async def test_inbox_without_origin_uses_personal_search(self):
        self.can(['search/issues?q=involves%3A%40me+is%3Aopen+archived%3Afalse',
                  'HTTP/2 200 OK\n\n{"items":[]}', 0])
        self.send('lithe/function/invoke', 2, functionID='github.list', operationID='inbox',
                  context=self.context, params={'kind': 'inbox'})
        await self.answer_workspace(self.context)
        result = (await self.api_reply(2))['result']
        self.assertEqual((result['repo'], result['items']), ('', []))
        self.assertEqual(len(self.requests), 1)

    async def test_closed_origin_requires_workspace_but_empty_list_is_valid(self):
        params = dict(kind='pulls', state='closed', page=1, repo='', number=0)
        missing = await self.call('list', context={}, **params)
        self.assertEqual(missing['error']['data']['code'], 'github.workspace')
        self.assertEqual(self.calls(), [])
        self.can(['remote get-url origin', 'git@github.com:demo/repo.git', 0],
                 ['repos/demo/repo/pulls?state=closed&per_page=20&page=1', 'HTTP/2 200 OK\n\n[]', 0])
        context = {'contextID': 'demo', 'generation': 1}
        self.send('lithe/function/invoke', 'list', functionID='github.list', operationID='closed',
                  params=params, context=context)
        await self.answer_workspace(context)
        result = (await self.api_reply('list'))['result']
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

    async def test_git_repository_detection(self):
        git = self.root / 'git'
        git.write_text(FAKE_GIT)
        git.chmod(0o700)
        self.can(['remote get-url origin', 'git@github.com:demo/repo.git\n', 0],
                 ['repos/demo/repo/pulls?', 'HTTP/2 200 OK\r\n\r\n[]', 0])
        context = {'contextID': 'demo', 'generation': 1}
        self.send('lithe/function/invoke', 'list', functionID='github.list', operationID='detect',
                  params={'kind': 'pulls'}, context=context)
        await self.answer_workspace(context)
        self.assertEqual((await self.api_reply('list'))['result']['repo'], 'demo/repo')
        self.assertEqual([c['args'][0] for c in self.calls()], ['remote'])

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
            git.write_text(FAKE_GIT)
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

    async def test_pull_request_page_collects_its_target(self):
        context = {'contextID': 'demo', 'generation': 3}
        empty = {'number': 0}

        async def open_page(i, host, **target):
            self.send('lithe/function/invoke', i, functionID='github.openEditor', operationID=f'p{i}',
                      params={'onPage': True, **target}, context=context)
            req = await self.reply(host)
            self.assertEqual(req['method'], 'lithe/host/editor/openView')
            self.assertEqual(req['params'], {'context': context, 'viewID': 'dev.lithe.github.window',
                                             'title': 'Pull Requests'})

        async def collect(i, context_id='demo'):
            self.send('lithe/function/invoke', i, functionID='github.page', operationID=f'p{i}',
                      params={}, context={'contextID': context_id, 'generation': 4})
            return (await self.reply(i))['result']

        # What the list knew goes with it, unless it is too long to keep.
        item = {'title': 'Keyboard "keys"', 'labels': ['ui']}
        await open_page(11, 1, repo='Demo/Repo', kind='pulls', number=73, item=item)
        self.write({'jsonrpc': '2.0', 'id': 1, 'result': {'opened': True}})
        # A page that is already open learns about it only from this.
        notice = await self.reply(2)
        self.assertEqual((notice['method'], notice['params']), ('lithe/host/views/notify', {'topic': 'page'}))
        self.assertTrue((await self.reply(11))['result']['ok'])
        self.assertEqual(await collect(12, 'other'), empty)
        self.assertEqual(await collect(13), {'item': item, 'repo': 'Demo/Repo', 'kind': 'pulls', 'number': 73})
        self.assertEqual(await collect(14), empty)

        await open_page(15, 3)
        self.write({'jsonrpc': '2.0', 'id': 3, 'result': {'opened': True}})
        self.assertEqual((await self.reply(4))['params'], {'topic': 'page'})
        self.assertTrue((await self.reply(15))['result']['ok'])
        self.assertEqual(await collect(16), empty)

        await open_page(19, 5, repo='demo/repo', kind='issues', number=8, item={'title': 'x' * 8192})
        self.write({'jsonrpc': '2.0', 'id': 5, 'result': {'opened': True}})
        self.assertEqual((await self.reply(6))['params'], {'topic': 'page'})
        self.assertTrue((await self.reply(19))['result']['ok'])
        self.assertEqual(await collect(20), {'item': {}, 'repo': 'demo/repo', 'kind': 'issues', 'number': 8})

        # A page that did not open must not jump there later.
        await open_page(17, 7, repo='demo/repo', kind='issues', number=8)
        self.write({'jsonrpc': '2.0', 'id': 7, 'error': {'code': -32000, 'message': 'no window'}})
        self.assertEqual((await self.receive())['method'], 'lithe/log')
        self.assertIn('error', await self.reply(17))
        self.assertEqual(await collect(18), empty)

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
        git.write_text(FAKE_GIT)
        git.chmod(0o700)
        context = {'contextID': 'demo', 'generation': 1}
        url = 'git@github.com:demo/repo.git\n'
        for branch, remote in [('other', url), ('', url), ('feat/new-ui', 'git@github.com:demo/other.git\n'),
                               ('feat/new-ui', url + url)]:
            self.can(['symbolic-ref --quiet HEAD', 'refs/heads/' + branch if branch else '', 0 if branch else 1],
                     ['remote get-url --push --all origin', remote, 0], ['push -u', '', 0])
            self.send('lithe/function/invoke', 'pub', functionID='github.act', operationID='pub',
                      params={'action': 'publishPreview', 'repo': 'demo/repo', 'head': 'feat/new-ui'}, context=context)
            await self.answer_workspace(context)
            reply = await self.receive()
            if reply.get('method') == 'lithe/log':
                reply = await self.reply('pub')
            self.assertFalse(reply['result']['ok'])
            self.assertFalse(any(call['args'][0] == 'push' for call in self.calls()))

    async def test_branch_detection_and_publish(self):
        git_bin = self.root / 'git'
        git_bin.write_text(FAKE_GIT)
        git_bin.chmod(0o700)
        self.can(
            ['symbolic-ref --quiet --short HEAD', 'feat/new-ui\n', 0],
            ['rev-parse --verify refs/remotes/origin/feat/new-ui', '', 128],
            ['symbolic-ref --short refs/remotes/origin/HEAD', 'origin/main\n', 0],
            ['for-each-ref --sort=-committerdate', 'HEAD\nfix/b\nmain\n', 0],
            ['remote get-url --push --all origin', 'git@github.com:demo/repo.git\n', 0],
            ['symbolic-ref --quiet HEAD', 'refs/heads/feat/new-ui\n', 0],
            ['rev-parse --verify HEAD^{commit}', 'a' * 40 + '\n', 0],
            ['push --no-follow-tags origin ' + 'a' * 40 + ':refs/heads/feat/new-ui', '', 0],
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
        self.assertEqual((await self.reply(2))['result'], {'branch': 'feat/new-ui', 'published': False, 'base': 'main',
                                                              'branches': ['fix/b', 'main']})

        params = {'repo': 'demo/repo', 'head': 'feat/new-ui'}
        self.assertIn('error', await self.call('act', action='publish', context=context, **params))

        async def run(action, ctx=context, **extra):
            self.send('lithe/function/invoke', 'pub', functionID='github.act', operationID='pub1',
                      params={**params, 'action': action, **extra}, context=ctx)
            await self.answer_workspace(ctx)
            return (await self.reply('pub'))['result']

        preview = await run('publishPreview')
        self.assertEqual(preview['branch'], params['head'])
        self.assertEqual(preview['headSha'], 'a' * 40)
        token = preview['previewToken']
        changed = await run('publish', {**context, 'generation': 2}, previewToken=token)
        self.assertFalse(changed['ok'])
        self.assertFalse(any(c['args'][0] == 'push' for c in self.calls()))
        self.assertTrue((await run('publish', previewToken=token))['ok'])
        self.assertEqual(self.calls()[-1]['args'], ['push', '--no-follow-tags', 'origin', 'a' * 40 + ':refs/heads/feat/new-ui'])

    # Reviews. serve plays Lithe and Agent Manager until done() holds: GitHub answers from
    # self.responses, the agent from self.agent, which maps a function to what it answers in turn.
    # An answer that is None stays unanswered.
    def review_setup(self, **agent):
        self.replies, self.relayed, self.progress, self.shown, self.withheld = {}, [], [], [], []
        self.providers = [{'pluginID': 'dev.lithe.agent-manager', 'version': 1}]
        self.agent = {'start': [{'runId': 'run-1'}], 'wait': [{'state': 'completed', 'text': ' Looks wrong. '}],
                      'cancel': [{'cancelled': True}] * 9, 'show': [{'shown': True}] * 9,
                      'agents': [{'agents': [{'id': 'a/b', 'name': 'Codex'}]}], **agent}
        pull = dict(number=7, title='Fix it', body='Because "x"', user={'login': 'ann'}, base={'ref': 'main'},
                    head={'sha': 'a' * 40, 'label': 'ann:fix', 'ref': 'fix'})
        files = [dict(filename='a.go', status='modified', additions=1, deletions=2, patch='@@ -1 +1 @@\n-old\n+new'),
                 dict(filename='logo.png', status='added', additions=0, deletions=0)]
        self.can(['pulls/7/files', json.dumps(files), 0], ['GET repos/demo/repo/pulls/8/files', json.dumps(files), 0],
                 ['POST repos/demo/repo/pulls/7/reviews', '{"html_url":"https://github.com/demo/repo/pull/7#r"}', 0],
                 ['GET repos/demo/repo/pulls/8', json.dumps({**pull, 'number': 8}), 0],
                 ['GET repos/demo/repo/pulls/7', json.dumps(pull), 0])

    async def serve(self, done):
        for _ in range(200):
            if done():
                return
            req = await self.receive()
            self.assertNotIn('fixture-only', str(req.get('result')))
            method, p = req.get('method', ''), req.get('params', {})
            if not method:
                self.replies[req['id']] = req
            elif method in ('lithe/log', '$/cancelRequest'):
                pass
            elif method == 'lithe/host/views/notify':
                self.view_topics.append(p['topic'])
                self.respond(req, {'notified': 1})
            elif method == 'lithe/host/credentials/get':
                self.respond(req, {'secret': self.secret} if self.secret else None)
            elif method.startswith('lithe/host/progress/'):
                self.assertEqual(p['context'], self.context)
                self.progress.append((method.rsplit('/', 1)[1], p))
                name = f'progress-{len(self.progress)}'
                self.respond(req, {'progressID': name, 'subscriptionID': name} if method.endswith('create') else None)
            elif method.startswith('lithe/host/window/show'):
                self.shown.append(p['text'])
                self.respond(req, {})
            elif method == 'lithe/host/functions/providers':
                self.respond(req, {'providers': self.providers})
            elif method == 'lithe/host/functions/invoke':
                self.assertEqual(p['context'], self.context)
                name = p['functionID'].rsplit('.', 1)[1]
                self.relayed.append((name, p['params']))
                answer = self.agent[name].pop(0)
                if answer is None:
                    self.withheld.append(req)
                elif 'error' in answer:
                    self.write({'jsonrpc': '2.0', 'id': req['id'], 'error': {
                        'code': -32070, 'message': 'failed', 'data': {
                            'code': 'plugin.function.failed', 'details': {'pluginErrorCode': answer['error']}}}})
                else:
                    self.respond(req, {'value': answer})
            else:
                self.assertEqual(method, 'lithe/host/network/request')
                path = p['url'].removeprefix('https://api.github.com/')
                self.requests.append((p['method'], path, json.loads(p['body']) if p['body'] else {}))
                output = next(o for needle, o, _ in self.responses if needle in p['method'] + ' ' + path)
                if output == 'too large':
                    self.write({'jsonrpc': '2.0', 'id': req['id'], 'error': {
                        'code': -32000, 'message': '', 'data': {'code': 'plugin.host.limitExceeded'}}})
                else:
                    status = 200
                    if output.startswith('422 '):
                        status, output = 422, output[4:]
                    self.respond(req, {'status': status, 'headers': {}, 'encoding': 'utf8', 'body': output})
        self.fail('too many host calls')

    async def review(self, action, request_id=None, **params):
        self.review_id = request_id = request_id or getattr(self, 'review_id', 100) + 1
        self.send('lithe/function/invoke', request_id, functionID='github.review', operationID='test',
                  context=self.context, params={'action': action, **params})
        await self.serve(lambda: request_id in self.replies)
        return self.replies[request_id]

    async def start_review(self, *numbers):
        items = [{'repo': 'demo/repo', 'number': n, 'title': 't'} for n in numbers or (7,)]
        return (await self.review('start', items=items))['result']['records']

    async def records(self):
        return (await self.review('list'))['result']['records']

    async def test_review_is_kept_for_the_user_and_sent_as_edited(self):
        self.review_setup(wait=[{'state': 'starting'}, {'state': 'running'}, {'state': 'waiting'},
                                {'state': 'running'}, {'state': 'completed', 'text': ' Looks wrong. '}])
        self.assertEqual([r['state'] for r in await self.start_review()], ['queued'])
        await self.serve(lambda: self.shown)
        record, = await self.records()
        self.assertEqual((record['state'], record['headSha'], record['title'], record['body']), ('ready', 'a' * 40, 'Fix it', ''))
        self.assertEqual((await self.review('get', id=record['id']))['result']['body'], 'Looks wrong.')
        self.assertFalse([r for r in self.requests if r[0] == 'POST'])
        self.assertEqual([p['state'] for n, p in self.relayed if n == 'wait'], ['', 'starting', 'running', 'waiting', 'running'])
        start = dict(self.relayed)['start']
        self.assertEqual((start['title'], start['unattended']), ('Review demo/repo#7 · Fix it', True))
        for part in ('Because "x"', '+new', 'a.go (modified, +1 −2)', '- logo.png', 'a' * 40, '## AI review'):
            self.assertIn(part, start['prompt'])
        self.assertEqual([n for n, _ in self.progress][::len(self.progress) - 1], ['create', 'end'])
        # The user edits it and sends it with a decision.
        sent = await self.call('act', repo='demo/repo', number=7, action='review', event='REQUEST_CHANGES',
                               body='Edited', headSha='a' * 40, reviewId=record['id'])
        self.assertTrue(sent['result']['ok'])
        self.assertEqual(self.requests[-1][2], {'event': 'REQUEST_CHANGES', 'body': 'Edited', 'commit_id': 'a' * 40})
        record, = await self.records()
        self.assertEqual((record['state'], record['event']), ('posted', 'REQUEST_CHANGES'))
        self.assertEqual((await self.review('remove', repo='demo/repo', number=7))['result']['records'], [])

    async def test_review_is_sent_by_itself_only_as_a_comment(self):
        self.review_setup()
        saved = (await self.review('save', prompt='Be strict.', format='One line.', agent='a/b', ask=True, auto=True))['result']
        self.assertEqual(saved['settings'], {'prompt': 'Be strict.', 'format': 'One line.', 'agent': 'a/b', 'ask': True, 'auto': True})
        await self.start_review()
        await self.serve(lambda: self.shown)
        self.assertEqual(self.requests[-1], ('POST', 'repos/demo/repo/pulls/7/reviews',
                                             {'event': 'COMMENT', 'body': 'Looks wrong.', 'commit_id': 'a' * 40}))
        self.assertEqual((await self.records())[0]['state'], 'posted')
        start = dict(self.relayed)['start']
        self.assertEqual((start['agent'], start['unattended']), ('a/b', False))
        self.assertTrue(start['prompt'].startswith('Be strict.'))
        self.assertIn('One line.', start['prompt'])
        # What equals the default is not stored, so it follows the default.
        defaults = saved['defaults']
        self.assertEqual((await self.review('save', **defaults, agent='', ask=False, auto=False))['result']['settings'],
                         {'prompt': '', 'format': '', 'agent': '', 'ask': False, 'auto': False})

    async def test_review_github_refuses_stays_to_read(self):
        self.review_setup()
        self.responses = [['POST repos/demo/repo/pulls/7/reviews', '422 {"message":"Commit is gone"}', 1], *self.responses]
        await self.review('save', prompt='', format='', agent='', ask=False, auto=True)
        await self.start_review()
        await self.serve(lambda: self.shown)
        record, = await self.records()
        self.assertEqual(record['state'], 'ready')
        self.assertIn('Commit is gone', record['reason'])
        self.assertEqual((await self.review('get', id=record['id']))['result']['body'], 'Looks wrong.')

    async def test_reviews_queue_and_stop(self):
        self.review_setup(start=[{'runId': f'run-{i}'} for i in range(3)], wait=[None] * 3)
        self.responses = [['files', '[]', 0], *[
            [f'GET repos/demo/repo/pulls/{n}', json.dumps({'number': n, 'title': 't', 'head': {'sha': 'a' * 40}}), 0]
            for n in (1, 2, 3)]]
        await self.start_review(1, 2, 3)
        await self.serve(lambda: len(self.withheld) == 2)
        states = {r['number']: r['state'] for r in await self.records()}
        self.assertEqual(states, {1: 'running', 2: 'running', 3: 'queued'})
        again = await self.review('start', items=[{'repo': 'Demo/Repo', 'number': 3}])
        self.assertEqual(again['result'], {'ok': False, 'message': 'These pull requests are already being reviewed.'})
        # One stops in the panel, one in the status bar, and the last finds room.
        first = next(r for r in await self.records() if r['number'] == 1)
        await self.review('cancel', id=first['id'])
        await self.serve(lambda: len(self.withheld) == 3)
        second = next(i for i, (n, p) in enumerate(self.progress, 1) if n == 'create' and p['title'].endswith('#2'))
        self.send('lithe/host/subscriptions/notify', subscriptionID=f'progress-{second}', sequence=1, event={'cancelled': True})
        await self.serve(lambda: [n for n, _ in self.relayed].count('cancel') == 2)
        self.respond(self.withheld[2], {'value': {'state': 'failed', 'reason': 'No credit'}})
        await self.serve(lambda: self.shown)
        found = {r['number']: (r['state'], r['reason']) for r in await self.records()}
        self.assertEqual(found, {1: ('cancelled', ''), 2: ('cancelled', ''), 3: ('failed', 'No credit')})
        self.assertEqual([n for n, _ in self.progress].count('end'), 3)

    async def test_review_says_what_is_missing(self):
        self.review_setup(start=[{'error': 'agent.untrustedWorkspace'}])
        self.providers = []
        await self.start_review()
        await self.serve(lambda: self.shown)
        self.assertIn('depends on the Lithe Agent Manager', (await self.records())[0]['reason'])
        missing = (await self.review('agents'))['result']
        self.assertFalse(missing['ok'])
        self.assertIn('depends on the Lithe Agent Manager', missing['message'])
        self.providers = [{'pluginID': 'dev.lithe.agent-manager', 'version': 1}]
        self.assertEqual((await self.review('agents'))['result'], {'agents': [{'id': 'a/b', 'name': 'Codex'}]})
        self.shown.clear()
        await self.start_review()
        await self.serve(lambda: self.shown)
        self.assertIn('Trust the workspace', (await self.records())[0]['reason'])
        self.secret = None
        self.shown.clear()
        await self.start_review()
        await self.serve(lambda: self.shown)
        self.assertIn('sign-in', (await self.records())[0]['reason'])

    async def test_review_reads_large_pages_file_by_file(self):
        self.review_setup()
        def row(i):
            return [dict(filename=f'f{i}.go', status='modified', additions=1, deletions=0, patch=f'+p{i}')]
        singles = [[f'files?per_page=1&page={i}', 'too large' if i == 3 else json.dumps(row(i)), 0] for i in range(10, 0, -1)]
        self.responses = [['files?per_page=10&page=1', 'too large', 0], ['files?per_page=10&page=2', json.dumps(row(11)), 0],
                          *singles, *self.responses]
        await self.start_review()
        await self.serve(lambda: self.shown)
        prompt = dict(self.relayed)['start']['prompt']
        for i in (1, 2, 4, 10, 11):
            self.assertIn(f'+p{i}\n', prompt)
        self.assertNotIn('+p3\n', prompt)
        self.assertIn('too large', prompt)

    async def test_review_of_a_process_that_is_gone(self):
        self.review_setup()
        (self.root / 'github-reviews.json').write_text(json.dumps({'records': [
            {'id': 'old', 'repo': 'demo/repo', 'number': 7, 'state': 'running', 'owner': 'gone'}]}))
        record, = await self.records()
        self.assertEqual((record['state'], bool(record['reason'])), ('failed', True))

    async def test_explain_shows_the_conversation(self):
        self.review_setup()
        self.assertEqual((await self.review('explain', repo='demo/repo', number=7))['result'], {'ok': True})
        self.assertEqual([n for n, _ in self.relayed], ['start', 'show'])
        self.assertIn('do not change or commit files', self.relayed[0][1]['prompt'])
        self.assertFalse(self.relayed[0][1]['unattended'])
        self.assertEqual(self.relayed[0][1]['title'], 'Explain demo/repo#7 · Fix it')
        self.assertNotIn('Format of the reply', self.relayed[0][1]['prompt'])
        self.assertEqual(await self.records(), [])

    async def test_questions_and_fixes_are_conversations(self):
        self.review_setup(start=[{'runId': 'run-1'}, {'runId': 'run-2'}])
        for action, title, changes in [('ask', 'Questions about demo/repo#7', False), ('fix', 'Fix demo/repo#7', True)]:
            self.assertEqual((await self.review(action, repo='demo/repo', number=7))['result'], {'ok': True})
            started = self.relayed[-2][1]
            self.assertIn(title, started['title'])
            self.assertEqual('do not change or commit files' not in started['prompt'], changes)
        self.assertEqual(await self.records(), [])
        self.assertIn('error', await self.review('review', repo='demo/repo', number=7))

    async def test_open_shows_the_run_of_a_review(self):
        self.review_setup(show=[{'shown': True}, {'error': 'agent.runNotFound'}])
        await self.start_review()
        await self.serve(lambda: self.shown)
        record, = await self.records()
        self.assertEqual((await self.review('open', id=record['id']))['result'], {'shown': True})
        self.assertEqual(self.relayed[-1], ('show', {'runId': 'run-1'}))
        self.assertIn('no longer open', (await self.review('open', id=record['id']))['result']['message'])

    async def test_disconnect(self):
        pid, _, _ = await self.invoke()
        self.proc.stdin.close()
        await asyncio.wait_for(self.proc.wait(), 3)
        with self.assertRaises(ProcessLookupError):
            os.kill(pid, 0)


if __name__ == '__main__':
    executable = str(Path(sys.argv.pop(1)).resolve())
    unittest.main()
