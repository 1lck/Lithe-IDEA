// The network a sandboxed Lithe sees: an HTTP proxy on the loopback interface that the sandbox
// points HTTP_PROXY and HTTPS_PROXY at. Lithe's default proxy policy ("system") takes the proxy
// from those variables, and so do the plugin backends, Git and the other tools it starts, so
// every request that honours them passes here and is degraded as the current mode says. Traffic
// that ignores the variables (a tool with its own proxy settings, a raw socket) is not
// controlled; the request log shows what was.
//
// Modes:
//   normal   forward as is
//   offline  reset every new connection and cut the open ones, as a lost network does
//   slow     wait before each connection, then carry bytes at a low rate both ways
//   timeout  accept connections and never answer; open connections stop carrying bytes
//   flaky    reset a share of new connections, forward the rest
//
// The mode can change while Lithe runs (setMode, or the control address below), so one run can
// go online, offline and back.
//
// Both ways in are closed to anything but this start's own processes. The proxy asks every caller
// for a credential it generates per start, because on a machine with more than one account the
// loopback interface is not a boundary: any process of any local user can reach the port, and
// when the machine reaches the network through an authenticated upstream proxy (upstream), such a
// caller would otherwise borrow the developer's own proxy credentials. The control address asks
// for a second per-start token, so a local process that finds the port cannot cut the preview's
// connections by switching it offline.
import crypto from 'node:crypto';
import http from 'node:http';
import net from 'node:net';

export const NETWORK_MODES = Object.freeze(['normal', 'offline', 'slow', 'timeout', 'flaky']);

// CONTROL_PATH answers GET with the mode and sets it from ?mode=&token=. It is reached directly,
// not as a proxied request: the caller has to name the port and the token that start wrote down.
export const CONTROL_PATH = '/__sandbox/network';

// PROXY_USER is the user name of the proxy credential. The password is the token of the start,
// so the address handed to HTTP_PROXY (http://sandbox:<token>@127.0.0.1:<port>) is the one the
// clients of the preview authenticate with without being configured separately.
export const PROXY_USER = 'sandbox';

const DEFAULTS = Object.freeze({
    // A slow mobile link: about a quarter second before anything moves, then 32 KiB/s.
    latencyMs: 800,
    bytesPerSecond: 32 * 1024,
    // Share of new connections flaky mode resets.
    flakyFailRate: 0.3,
    // A connection timeout mode holds is closed after this long, so a client without a timeout
    // of its own does not keep sockets in this process forever.
    holdMs: 120_000,
});

// Bytes are released in TICK_MS steps, so a slow connection moves smoothly, not in bursts.
const TICK_MS = 50;

// A start's secrets: two independent 128-bit tokens, one for the proxy and one for the control
// address, so knowing one says nothing about the other.
const token = () => crypto.randomBytes(16).toString('hex');

// sameSecret compares two secrets without telling an observer how far they agree.
function sameSecret(given, expected) {
    const digest = (value) => crypto.createHash('sha256').update(String(value), 'utf8').digest();
    return crypto.timingSafeEqual(digest(given), digest(expected));
}

export function isNetworkMode(value) {
    return NETWORK_MODES.includes(value);
}

// startFaultProxy listens on 127.0.0.1 and resolves once it does. log receives one object for
// every finished connection and mode change. upstream, an http:// proxy URL, is where connections
// go on, for a machine that only reaches the network through a proxy.
export async function startFaultProxy({
    mode = 'normal',
    log = () => {},
    upstream = null,
    random = Math.random,
    options = {},
} = {}) {
    if (!isNetworkMode(mode)) throw new Error(`unknown network mode: ${mode}`);
    const settings = { ...DEFAULTS, ...options };
    const upstreamURL = upstream ? new URL(upstream) : null;
    if (upstreamURL && upstreamURL.protocol !== 'http:') {
        throw new Error(`only an http:// upstream proxy is supported, not ${upstreamURL.protocol}`);
    }
    let current = mode;
    const open = new Set();
    const proxyToken = token();
    const controlToken = token();

    // authenticated reports whether a request carries this start's proxy credential, the one the
    // address handed to HTTP_PROXY names.
    function authenticated(header) {
        const match = typeof header === 'string' ? /^Basic\s+(\S+)$/i.exec(header.trim()) : null;
        if (!match) return false;
        return sameSecret(Buffer.from(match[1], 'base64').toString('utf8'), `${PROXY_USER}:${proxyToken}`);
    }

    const effective = () => (current === 'flaky' ? (random() < settings.flakyFailRate ? 'offline' : 'normal') : current);

    function finish(connection, outcome, error) {
        if (connection.done) return;
        connection.done = true;
        open.delete(connection);
        clearTimeout(connection.holdTimer);
        for (const socket of connection.sockets) socket.destroy();
        log({
            time: new Date().toISOString(),
            method: connection.method,
            host: connection.host,
            port: connection.port,
            mode: connection.mode,
            outcome,
            sent: connection.sent,
            received: connection.received,
            ms: Date.now() - connection.started,
            ...(error ? { error: error.code || error.message } : {}),
        });
    }

    function track(method, host, port, client) {
        const connection = {
            method, host, port, mode: effective(), started: Date.now(),
            sent: 0, received: 0, sockets: [client], frozen: current === 'timeout', done: false,
        };
        open.add(connection);
        client.on('error', (error) => finish(connection, connection.outcome || 'error', error));
        client.on('close', () => finish(connection, connection.outcome || 'closed'));
        return connection;
    }

    function refuse(connection) {
        connection.outcome = 'refused';
        const [client] = connection.sockets;
        if (typeof client.resetAndDestroy === 'function') client.resetAndDestroy();
        finish(connection, 'refused');
    }

    // deny answers a caller that did not authenticate and lets it close the connection: nothing
    // is connected for it, so a local caller without the token reaches no upstream proxy.
    function deny(connection) {
        connection.outcome = 'unauthorized';
        const [client] = connection.sockets;
        connection.holdTimer = setTimeout(() => finish(connection, 'unauthorized'), settings.holdMs);
        connection.holdTimer.unref?.();
        client.end('HTTP/1.1 407 Proxy Authentication Required\r\n'
            + `Proxy-Authenticate: Basic realm="${PROXY_USER}"\r\n`
            + 'Connection: close\r\nContent-Length: 0\r\n\r\n');
    }

    function hold(connection) {
        connection.outcome = 'held';
        connection.holdTimer = setTimeout(() => finish(connection, 'held'), settings.holdMs);
        connection.holdTimer.unref?.();
        // The server's sockets stay half open, so a client that gives up ends its side without
        // closing the socket; ms then shows how long it waited.
        const [client] = connection.sockets;
        if (client.readableEnded) finish(connection, 'held');
        else client.once('end', () => finish(connection, 'held'));
    }

    // forward moves bytes from one socket to the other through the connection's current state:
    // at full speed, at the slow rate, or not at all while frozen.
    function forward(connection, from, to, counter) {
        const pending = [];
        let timer = null;
        let ended = false;
        const rate = () => (connection.mode === 'slow' ? settings.bytesPerSecond : Infinity);
        const schedule = () => {
            if (timer || connection.done) return;
            timer = setTimeout(tick, TICK_MS);
        };
        const tick = () => {
            timer = null;
            if (connection.done) return;
            if (connection.frozen) {
                schedule();
                return;
            }
            let budget = rate() === Infinity ? Infinity : Math.max(1, Math.floor((rate() * TICK_MS) / 1000));
            let full = false;
            while (budget > 0 && pending.length > 0 && !full) {
                let chunk = pending[0];
                if (chunk.length > budget) {
                    pending[0] = chunk.subarray(budget);
                    chunk = chunk.subarray(0, budget);
                } else {
                    pending.shift();
                }
                budget -= chunk.length;
                connection[counter] += chunk.length;
                full = !to.write(chunk);
            }
            if (pending.length > 0) {
                if (full) to.once('drain', schedule);
                else schedule();
                return;
            }
            if (ended) to.end();
            else if (full) to.once('drain', () => from.resume());
            else from.resume();
        };
        from.on('data', (chunk) => {
            pending.push(chunk);
            from.pause();
            if (rate() === Infinity && !connection.frozen) {
                clearTimeout(timer);
                tick();
            } else {
                schedule();
            }
        });
        from.on('end', () => {
            ended = true;
            if (pending.length === 0 && !timer) to.end();
        });
    }

    // connectUpstream opens a TCP stream to host:port, through the upstream proxy if there is one.
    function connectUpstream(host, port, onReady, onError) {
        if (!upstreamURL) {
            const socket = net.connect({ host, port }, () => onReady(socket, Buffer.alloc(0)));
            socket.on('error', onError);
            return socket;
        }
        const socket = net.connect({ host: upstreamURL.hostname, port: Number(upstreamURL.port || 80) });
        socket.on('error', onError);
        socket.once('connect', () => {
            const target = `${host.includes(':') ? `[${host}]` : host}:${port}`;
            const auth = upstreamURL.username
                ? `Proxy-Authorization: Basic ${Buffer.from(`${decodeURIComponent(upstreamURL.username)}:${decodeURIComponent(upstreamURL.password)}`).toString('base64')}\r\n`
                : '';
            socket.write(`CONNECT ${target} HTTP/1.1\r\nHost: ${target}\r\n${auth}\r\n`);
        });
        let header = Buffer.alloc(0);
        const onData = (chunk) => {
            header = Buffer.concat([header, chunk]);
            const end = header.indexOf('\r\n\r\n');
            if (end < 0) {
                if (header.length > 16 * 1024) onError(new Error('upstream proxy sent an oversized answer'));
                return;
            }
            socket.off('data', onData);
            const status = /^HTTP\/1\.[01] (\d{3})/.exec(header.subarray(0, end).toString('latin1'));
            if (!status || status[1] !== '200') {
                onError(new Error(`upstream proxy answered ${status ? status[1] : 'garbage'}`));
                return;
            }
            onReady(socket, header.subarray(end + 4));
        };
        socket.on('data', onData);
        return socket;
    }

    // tunnel joins client to host:port once the mode allows it. ready is written to the client
    // before the first byte from the far end, and head is what the client already sent.
    function tunnel(connection, client, head, ready) {
        if (connection.mode === 'offline') return refuse(connection);
        if (connection.mode === 'timeout') return hold(connection);
        const start = () => {
            if (connection.done) return;
            const remote = connectUpstream(connection.host, connection.port, (socket, rest) => {
                if (connection.done) return;
                if (ready) client.write(ready);
                if (rest.length) client.write(rest);
                if (head.length) socket.write(head);
                forward(connection, client, socket, 'sent');
                forward(connection, socket, client, 'received');
                connection.outcome = 'ok';
            }, (error) => {
                if (!connection.done && ready && !connection.outcome) {
                    client.end('HTTP/1.1 502 Bad Gateway\r\nConnection: close\r\n\r\n');
                }
                finish(connection, 'error', error);
            });
            connection.sockets.push(remote);
            // Once the tunnel is up, the far end's close only ends its direction: what is still
            // queued for the client is delivered first, and the client's close finishes the
            // connection.
            remote.on('close', () => {
                if (connection.outcome !== 'ok') finish(connection, 'error');
            });
        };
        if (connection.mode === 'slow') {
            connection.startTimer = setTimeout(start, settings.latencyMs);
            client.once('close', () => clearTimeout(connection.startTimer));
        } else {
            start();
        }
    }

    const server = http.createServer((request, response) => {
        if (request.url.startsWith(CONTROL_PATH)) {
            const query = new URL(request.url, 'http://control').searchParams;
            if (!sameSecret(query.get('token') ?? '', controlToken)) {
                response.writeHead(403, { 'content-type': 'application/json' });
                response.end(JSON.stringify({ error: 'the control address needs the token of this start' }));
                return;
            }
            const requested = query.get('mode');
            if (requested !== null) {
                if (!isNetworkMode(requested)) {
                    response.writeHead(400, { 'content-type': 'application/json' });
                    response.end(JSON.stringify({ error: `unknown mode ${requested}`, modes: NETWORK_MODES }));
                    return;
                }
                proxy.setMode(requested);
            }
            response.writeHead(200, { 'content-type': 'application/json' });
            response.end(JSON.stringify({ mode: current }));
            return;
        }
        // A plain http:// request through the proxy. Lithe sends almost none: the sockets of an
        // HTTPS request arrive as CONNECT below.
        let target;
        try {
            target = new URL(request.url);
        } catch {
            response.writeHead(400).end();
            return;
        }
        const connection = {
            method: request.method, host: target.hostname, port: Number(target.port || 80), mode: effective(),
            started: Date.now(), sent: 0, received: 0, sockets: [request.socket], frozen: current === 'timeout', done: false,
        };
        open.add(connection);
        response.on('close', () => finish(connection, connection.outcome || 'closed'));
        if (!authenticated(request.headers['proxy-authorization'])) {
            connection.outcome = 'unauthorized';
            response.writeHead(407, {
                'proxy-authenticate': `Basic realm="${PROXY_USER}"`,
                'content-type': 'application/json',
                connection: 'close',
            });
            response.end(JSON.stringify({ error: 'the proxy needs the credential of this start' }));
            return;
        }
        if (connection.mode === 'offline') return refuse(connection);
        if (connection.mode === 'timeout') return hold(connection);
        const send = () => {
            if (connection.done) return;
            const headers = Object.fromEntries(Object.entries(request.headers).filter(([name]) => !/^proxy-/i.test(name)));
            const outgoing = http.request(upstreamURL
                ? { host: upstreamURL.hostname, port: Number(upstreamURL.port || 80), path: request.url, method: request.method, headers }
                : { host: target.hostname, port: connection.port, path: `${target.pathname}${target.search}`, method: request.method, headers });
            outgoing.on('response', (answer) => {
                connection.outcome = 'ok';
                response.writeHead(answer.statusCode, answer.rawHeaders);
                forward(connection, answer, response, 'received');
            });
            outgoing.on('error', (error) => {
                if (!response.headersSent) response.writeHead(502).end();
                finish(connection, 'error', error);
            });
            forward(connection, request, outgoing, 'sent');
        };
        if (connection.mode === 'slow') setTimeout(send, settings.latencyMs);
        else send();
    });

    server.on('connect', (request, client, head) => {
        const match = /^\[?([^\]]+?)\]?:(\d+)$/.exec(request.url);
        if (!match) {
            client.end('HTTP/1.1 400 Bad Request\r\n\r\n');
            return;
        }
        const connection = track('CONNECT', match[1], Number(match[2]), client);
        if (!authenticated(request.headers['proxy-authorization'])) return deny(connection);
        tunnel(connection, client, head, 'HTTP/1.1 200 Connection Established\r\n\r\n');
    });

    await new Promise((resolve, reject) => {
        server.once('error', reject);
        server.listen(0, '127.0.0.1', resolve);
    });

    const port = server.address().port;
    const proxy = {
        port,
        // address names the proxy on this machine; url is the address to hand a client, which
        // authenticates with the token of this start.
        address: `http://127.0.0.1:${port}`,
        url: `http://${PROXY_USER}:${proxyToken}@127.0.0.1:${port}`,
        token: proxyToken,
        // control is where the network mode is read and changed, and the URL to ask is
        // controlURL: the token travels in the query, so the address alone changes nothing.
        control: `http://127.0.0.1:${port}${CONTROL_PATH}`,
        controlToken,
        controlURL: `http://127.0.0.1:${port}${CONTROL_PATH}?token=${controlToken}`,
        mode: () => current,
        setMode(next) {
            if (!isNetworkMode(next)) throw new Error(`unknown network mode: ${next}`);
            if (next === current) return;
            current = next;
            log({ time: new Date().toISOString(), event: 'mode', mode: next });
            for (const connection of [...open]) {
                if (next === 'offline') {
                    connection.outcome = 'cut';
                    finish(connection, 'cut');
                } else {
                    connection.frozen = next === 'timeout';
                    if (next !== 'flaky' && connection.mode !== 'timeout' && connection.mode !== 'offline') connection.mode = next;
                }
            }
        },
        async close() {
            for (const connection of [...open]) finish(connection, connection.outcome || 'closed');
            await new Promise((resolve) => server.close(resolve));
        },
    };
    return proxy;
}
