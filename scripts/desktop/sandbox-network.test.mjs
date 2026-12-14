import assert from 'node:assert/strict';
import http from 'node:http';
import net from 'node:net';
import test from 'node:test';
import { CONTROL_PATH, startFaultProxy } from './sandbox-network.mjs';

// Every wait in this file ends by this deadline, well before the node:test timeout.
const DEADLINE_MS = 5_000;

function within(promise, what, ms = DEADLINE_MS) {
    let timer;
    return Promise.race([
        promise,
        new Promise((_, reject) => {
            timer = setTimeout(() => reject(new Error(`timed out waiting for ${what}`)), ms);
        }),
    ]).finally(() => clearTimeout(timer));
}

// origin is the far end: an HTTP server on the loopback interface that answers every request
// with body.
async function origin(t, body = 'hello from origin') {
    const server = http.createServer((request, response) => response.end(body));
    await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
    t.after(() => new Promise((resolve) => server.close(resolve)));
    return server.address().port;
}

// proxy starts a fault proxy for one test. logged(n) resolves once the log holds n connection
// entries (mode changes are not counted), from the log callback itself rather than a poll.
async function proxy(t, settings) {
    const entries = [];
    const waiters = [];
    const connections = () => entries.filter((entry) => entry.outcome).length;
    const log = (entry) => {
        entries.push(entry);
        for (const waiter of [...waiters]) {
            if (connections() >= waiter.count) {
                waiters.splice(waiters.indexOf(waiter), 1);
                waiter.resolve();
            }
        }
    };
    const started = await startFaultProxy({ log, ...settings });
    t.after(() => started.close());
    const logged = (count) => within(
        connections() >= count ? Promise.resolve() : new Promise((resolve) => waiters.push({ count, resolve })),
        `${count} logged connections`,
    );
    return { proxy: started, entries, logged };
}

// throughTunnel asks the proxy for a CONNECT tunnel to the origin and sends one GET through it.
// It resolves with what happened: the response body, or how the connection ended.
function throughTunnel(proxyPort, originPort, { onTunnel } = {}) {
    return new Promise((resolve) => {
        const socket = net.connect(proxyPort, '127.0.0.1');
        let received = '';
        let tunneled = false;
        socket.on('connect', () => socket.write(`CONNECT 127.0.0.1:${originPort} HTTP/1.1\r\nHost: 127.0.0.1:${originPort}\r\n\r\n`));
        socket.on('data', (chunk) => {
            received += chunk.toString('latin1');
            if (!tunneled && received.includes('\r\n\r\n')) {
                tunneled = true;
                assert.match(received, /^HTTP\/1\.1 200/);
                received = '';
                onTunnel?.(socket);
                socket.write('GET / HTTP/1.1\r\nHost: origin\r\nConnection: close\r\n\r\n');
            }
        });
        socket.on('error', (error) => resolve({ tunneled, error: error.code }));
        socket.on('close', () => {
            const body = received.split('\r\n\r\n')[1];
            resolve({ tunneled, body: received ? body : undefined });
        });
    });
}

function control(port, query = '') {
    return new Promise((resolve, reject) => {
        http.get(`http://127.0.0.1:${port}${CONTROL_PATH}${query}`, (response) => {
            let text = '';
            response.on('data', (chunk) => { text += chunk; });
            response.on('end', () => resolve({ status: response.statusCode, body: JSON.parse(text) }));
        }).on('error', reject);
    });
}

test('normal mode carries an HTTPS-style tunnel and logs it', { timeout: 10_000 }, async (t) => {
    const originPort = await origin(t);
    const { proxy: started, entries, logged } = await proxy(t);
    const result = await within(throughTunnel(started.port, originPort), 'tunnel');
    assert.equal(result.body, 'hello from origin');
    await logged(1);
    assert.equal(entries.at(-1).outcome, 'ok');
    assert.equal(entries.at(-1).host, '127.0.0.1');
    assert.ok(entries.at(-1).received > 0);
});

test('offline mode resets new connections without a tunnel', { timeout: 10_000 }, async (t) => {
    const originPort = await origin(t);
    const { proxy: started, entries, logged } = await proxy(t, { mode: 'offline' });
    const result = await within(throughTunnel(started.port, originPort), 'reset');
    await logged(1);
    assert.equal(result.tunneled, false);
    assert.equal(result.body, undefined);
    assert.equal(entries.at(-1).outcome, 'refused');
});

test('timeout mode holds a connection unanswered until its hold ends', { timeout: 10_000 }, async (t) => {
    const originPort = await origin(t);
    const { proxy: started, entries, logged } = await proxy(t, { mode: 'timeout', options: { holdMs: 200 } });
    const result = await within(throughTunnel(started.port, originPort), 'hold');
    await logged(1);
    assert.equal(result.tunneled, false);
    assert.equal(entries.at(-1).outcome, 'held');
    assert.ok(entries.at(-1).ms >= 200, `held ${entries.at(-1).ms} ms`);
});

test('timeout mode logs a held connection as soon as the client gives up', { timeout: 10_000 }, async (t) => {
    const originPort = await origin(t);
    // The hold outlasts the test, so only the client's own end can finish the entry in time.
    const { proxy: started, entries, logged } = await proxy(t, { mode: 'timeout', options: { holdMs: 60_000 } });
    const socket = net.connect(started.port, '127.0.0.1');
    t.after(() => socket.destroy());
    socket.on('connect', () => {
        socket.write(`CONNECT 127.0.0.1:${originPort} HTTP/1.1\r\nHost: 127.0.0.1:${originPort}\r\n\r\n`);
        socket.end();
    });
    await logged(1);
    assert.equal(entries.at(-1).outcome, 'held');
    assert.ok(entries.at(-1).ms < 60_000, `held ${entries.at(-1).ms} ms`);
});

test('slow mode waits before connecting and limits the rate', { timeout: 10_000 }, async (t) => {
    const body = 'x'.repeat(4_000);
    const originPort = await origin(t, body);
    const { proxy: started, entries, logged } = await proxy(t, { mode: 'slow', options: { latencyMs: 150, bytesPerSecond: 20_000 } });
    const result = await within(throughTunnel(started.port, originPort), 'slow tunnel');
    await logged(1);
    assert.equal(result.body, body);
    // 150 ms latency, then about 4 KiB of answer at 20 kB/s: never faster than the latency
    // plus one step of the rate limiter.
    assert.ok(entries.at(-1).ms >= 150 + 150, `took ${entries.at(-1).ms} ms`);
    assert.equal(entries.at(-1).mode, 'slow');
});

test('flaky mode resets the connections its random draw picks', { timeout: 10_000 }, async (t) => {
    const originPort = await origin(t);
    const draws = [0.1, 0.9];
    const { proxy: started, entries, logged } = await proxy(t, { mode: 'flaky', random: () => draws.shift() });
    const first = await within(throughTunnel(started.port, originPort), 'first');
    const second = await within(throughTunnel(started.port, originPort), 'second');
    await logged(2);
    assert.equal(first.tunneled, false);
    assert.equal(second.body, 'hello from origin');
    assert.deepEqual(entries.map((entry) => entry.outcome), ['refused', 'ok']);
});

test('switching to offline cuts an open tunnel; switching back lets new ones through', { timeout: 10_000 }, async (t) => {
    const originPort = await origin(t);
    // The origin never answers this tunnel's request, so the tunnel stays open until it is cut.
    const silent = net.createServer(() => {});
    await new Promise((resolve) => silent.listen(0, '127.0.0.1', resolve));
    t.after(() => new Promise((resolve) => silent.close(resolve)));
    const { proxy: started, entries, logged } = await proxy(t);
    let opened;
    const tunneled = new Promise((resolve) => { opened = resolve; });
    const cut = throughTunnel(started.port, silent.address().port, { onTunnel: opened });
    await within(tunneled, 'open tunnel');
    started.setMode('offline');
    const result = await within(cut, 'cut');
    assert.equal(result.tunneled, true);
    await logged(1);
    assert.ok(entries.some((entry) => entry.outcome === 'cut'));
    started.setMode('normal');
    const after = await within(throughTunnel(started.port, originPort), 'after recovery');
    assert.equal(after.body, 'hello from origin');
    await logged(2);
    assert.deepEqual(entries.filter((entry) => entry.event === 'mode').map((entry) => entry.mode), ['offline', 'normal']);
});

test('the control address reports and changes the mode and rejects unknown ones', { timeout: 10_000 }, async (t) => {
    const { proxy: started } = await proxy(t);
    assert.deepEqual(await within(control(started.port), 'read'), { status: 200, body: { mode: 'normal' } });
    assert.deepEqual(await within(control(started.port, '?mode=offline'), 'set'), { status: 200, body: { mode: 'offline' } });
    assert.equal(started.mode(), 'offline');
    const rejected = await within(control(started.port, '?mode=nowhere'), 'reject');
    assert.equal(rejected.status, 400);
    assert.equal(started.mode(), 'offline');
});

test('connections go on through an upstream proxy', { timeout: 10_000 }, async (t) => {
    const originPort = await origin(t);
    const { proxy: upstream, entries: upstreamEntries, logged } = await proxy(t);
    const { proxy: started } = await proxy(t, { upstream: upstream.url });
    const result = await within(throughTunnel(started.port, originPort), 'chained tunnel');
    assert.equal(result.body, 'hello from origin');
    await logged(1);
    assert.equal(upstreamEntries.at(-1).method, 'CONNECT');
    assert.equal(upstreamEntries.at(-1).port, originPort);
});

test('plain http requests are forwarded and refused by mode', { timeout: 10_000 }, async (t) => {
    const originPort = await origin(t);
    const { proxy: started, entries, logged } = await proxy(t);
    const get = () => new Promise((resolve) => {
        const request = http.request({ host: '127.0.0.1', port: started.port, path: `http://127.0.0.1:${originPort}/x`, agent: false });
        request.on('response', (response) => {
            let text = '';
            response.on('data', (chunk) => { text += chunk; });
            response.on('end', () => resolve({ status: response.statusCode, text }));
        });
        request.on('error', (error) => resolve({ error: error.code }));
        request.end();
    });
    assert.deepEqual(await within(get(), 'forward'), { status: 200, text: 'hello from origin' });
    started.setMode('offline');
    const refused = await within(get(), 'refuse');
    assert.ok(refused.error, `expected a connection error, got ${JSON.stringify(refused)}`);
    await logged(2);
    assert.deepEqual(entries.filter((entry) => entry.outcome).map((entry) => entry.outcome), ['ok', 'refused']);
});

test('an unknown starting mode is rejected', async () => {
    await assert.rejects(startFaultProxy({ mode: 'nowhere' }), /unknown network mode/);
});
