#!/usr/bin/env node
// Starts a Lithe package that `package-desktop.sh --sandbox-version` built, with user data of its
// own and its network behind the fault proxy of sandbox-network.mjs, and runs scripted scenarios
// against it.
//
//   node scripts/desktop/sandbox.mjs run [--version X.Y.Z] [--scenario NAME] [--net MODE] [--keep] [--trust] [--open PATH]
//   node scripts/desktop/sandbox.mjs net [MODE]
//
// desktop/Makefile passes the same values as LITHE_SANDBOX_VERSION, LITHE_SANDBOX_SCENARIO,
// LITHE_SANDBOX_NET, LITHE_SANDBOX_KEEP, LITHE_SANDBOX_TRUST and LITHE_SANDBOX_OPEN
// (make sandbox version=0.8.33 scenario=new-user net=offline trust=1), and
// `make sandbox-net mode=offline` runs `net`. LITHE_SANDBOX_OPEN_BASE is the directory a
// relative --open is resolved against: make sandbox changes into desktop/ before it runs this,
// so both Makefiles export the directory make was started in.
//
// Without a scenario the program runs until it is closed, and `net` changes the network of the
// running sandbox. A scenario drives the program only through what a user's system does on its
// behalf: the command line, the hand-off of a second launch and lithe:// links. It reads the
// outcome from the files the program writes, its log and the proxy's request log, so it never
// takes the keyboard or the pointer and needs no Accessibility permission. What a scenario
// cannot do, such as clicking a button inside the window, it asks the person at the window to do
// and waits for in Lithe's log. --trust skips the one such step of new-user, the question whether
// to trust the project, by starting as a user who trusted it in an earlier session.
import { spawn, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { NETWORK_MODES, isNetworkMode, startFaultProxy } from './sandbox-network.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const base = path.join(root, '.artifacts/desktop/sandbox');
const running = path.join(base, 'running.json');

// Deadlines for what a scenario waits on. A slow machine opens a project within seconds; the
// marketplace waits on the network, and a held connection only ends when Lithe gives up; a
// person needs time to find the window.
const OPEN_DEADLINE_MS = 60_000;
const PERSON_DEADLINE_MS = 180_000;
const NETWORK_DEADLINE_MS = 90_000;
const EXIT_DEADLINE_MS = 10_000;
const POLL_MS = 250;
// How long the request log has to stay quiet, with no failure reported, before a Marketplace that
// reached the network counts as loaded: the catalog is read after the connections that carry it,
// and a load is not done while Lithe is still asking for something (marketplaceOutcome).
const MARKETPLACE_SETTLE_MS = 8_000;
// The Marketplace's own operation in the program's log. The icon and mirror operations are
// different operations under names that start the same way, so the word boundary is what tells
// them apart.
const MARKETPLACE_OPERATION = /\boperation=plugin_marketplace\b/;

// The marketplace link of a plugin that does not exist: following it fetches the store index
// like any listing, without this script depending on a real plugin.
const MARKETPLACE_LINK = 'lithe://plugins/dev.lithe.test.sandbox';

const SCENARIOS = {
    'new-user': {
        summary: 'first start on empty user data: open and trust a project, restart, the project is reopened',
        run: newUser,
    },
    marketplace: {
        summary: 'open the Marketplace with net=MODE (default offline), then on a normal network again',
        defaultNet: 'offline',
        run: marketplace,
    },
};

function usage(message) {
    if (message) console.error(message);
    console.error(`Usage:
  node scripts/desktop/sandbox.mjs run [--version X.Y.Z] [--scenario NAME] [--net MODE] [--keep] [--trust] [--open PATH]
  node scripts/desktop/sandbox.mjs net [MODE]

Scenarios:
${Object.entries(SCENARIOS).map(([name, scenario]) => `  ${name.padEnd(12)} ${scenario.summary}`).join('\n')}
Network modes: ${NETWORK_MODES.join(', ')}`);
    process.exit(2);
}

function parse(argv) {
    const [command, ...rest] = argv;
    const options = {
        version: process.env.LITHE_SANDBOX_VERSION || '',
        scenario: process.env.LITHE_SANDBOX_SCENARIO || '',
        net: process.env.LITHE_SANDBOX_NET || '',
        keep: ['1', 'true', 'yes'].includes(process.env.LITHE_SANDBOX_KEEP || ''),
        trust: ['1', 'true', 'yes'].includes(process.env.LITHE_SANDBOX_TRUST || ''),
        open: process.env.LITHE_SANDBOX_OPEN || '',
        positional: [],
    };
    for (let index = 0; index < rest.length; index += 1) {
        const argument = rest[index];
        const value = () => {
            if (index + 1 >= rest.length) usage(`${argument} needs a value.`);
            index += 1;
            return rest[index];
        };
        if (argument === '--version') options.version = value();
        else if (argument === '--scenario') options.scenario = value();
        else if (argument === '--net') options.net = value();
        else if (argument === '--open') options.open = value();
        else if (argument === '--keep') options.keep = true;
        else if (argument === '--trust') options.trust = true;
        else if (argument.startsWith('--')) usage(`Unknown option ${argument}.`);
        else options.positional.push(argument);
    }
    return { command, options };
}

function hostDirectory() {
    const goos = { darwin: 'darwin', win32: 'windows', linux: 'linux' }[process.platform];
    const goarch = { arm64: 'arm64', x64: 'amd64' }[process.arch];
    if (!goos || !goarch) throw new Error(`unsupported host ${process.platform}/${process.arch}`);
    return `${goos}-${goarch}`;
}

// Variables a program started from Finder, Explorer or a desktop session has too. Everything else
// in the shell that runs this script, such as JAVA_HOME, GOPATH or LITHE_*, belongs to the
// developer and would not be there for a new user, so the sandboxed program does not get it.
const PASSED_VARIABLES = {
    darwin: ['USER', 'LOGNAME', 'SHELL', 'LANG', '__CF_USER_TEXT_ENCODING'],
    linux: ['USER', 'LOGNAME', 'SHELL', 'LANG', 'DISPLAY', 'WAYLAND_DISPLAY', 'XAUTHORITY', 'XDG_RUNTIME_DIR', 'XDG_SESSION_TYPE', 'XDG_CURRENT_DESKTOP', 'DBUS_SESSION_BUS_ADDRESS'],
    // Windows keeps PATH: its system part cannot be told apart from what the developer added.
    win32: ['PATH', 'PATHEXT', 'SystemRoot', 'SystemDrive', 'windir', 'ComSpec', 'OS', 'USERNAME', 'USERDOMAIN', 'COMPUTERNAME',
        'PROCESSOR_ARCHITECTURE', 'PROCESSOR_IDENTIFIER', 'NUMBER_OF_PROCESSORS', 'ProgramData', 'ProgramFiles', 'ProgramFiles(x86)',
        'ProgramW6432', 'CommonProgramFiles', 'CommonProgramFiles(x86)', 'CommonProgramW6432', 'PUBLIC', 'ALLUSERSPROFILE'],
};
const SYSTEM_PATH = {
    darwin: '/usr/bin:/bin:/usr/sbin:/sbin',
    linux: '/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin',
};

// sandboxEnvironment gives the program the environment a new user's would have: home, data,
// cache and temporary directories in home, no variable of the developer's shell, and its HTTP
// traffic sent to the proxy. Go, Cargo and the signing tool ran before this with the real ones.
function sandboxEnvironment(home, proxyURL) {
    for (const directory of ['tmp', 'AppData/Local', 'AppData/Roaming']) {
        fs.mkdirSync(path.join(home, directory), { recursive: true });
    }
    const env = {};
    for (const name of PASSED_VARIABLES[process.platform] ?? []) {
        const value = Object.entries(process.env).find(([key]) => (process.platform === 'win32' ? key.toUpperCase() === name.toUpperCase() : key === name))?.[1];
        if (value !== undefined) env[name] = value;
    }
    if (SYSTEM_PATH[process.platform]) env.PATH = SYSTEM_PATH[process.platform];
    Object.assign(env, {
        HOME: home,
        USERPROFILE: home,
        CFFIXED_USER_HOME: home,
        ZDOTDIR: home,
        APPDATA: path.join(home, 'AppData/Roaming'),
        LOCALAPPDATA: path.join(home, 'AppData/Local'),
        XDG_CONFIG_HOME: path.join(home, '.config'),
        XDG_CACHE_HOME: path.join(home, '.cache'),
        XDG_DATA_HOME: path.join(home, '.local/share'),
        XDG_STATE_HOME: path.join(home, '.local/state'),
        TMPDIR: path.join(home, 'tmp'),
        TMP: path.join(home, 'tmp'),
        TEMP: path.join(home, 'tmp'),
        NO_PROXY: 'localhost,127.0.0.1,::1',
        no_proxy: 'localhost,127.0.0.1,::1',
        // The program keeps its secrets in this profile of its own instead of the platform
        // credential store, which belongs to the machine account and holds the installed
        // application's sign-ins too: signing out in a preview would delete the installed
        // application's token (desktop/internal/credentials/profile.go).
        LITHE_SANDBOX_PROFILE: home,
    });
    for (const name of ['HTTP_PROXY', 'HTTPS_PROXY', 'ALL_PROXY', 'http_proxy', 'https_proxy', 'all_proxy']) {
        env[name] = proxyURL;
    }
    return env;
}

// openDirectory is the project a user named with --open (make sandbox open=PATH). make sandbox
// changes into desktop/ before it starts this script, so both Makefiles pass the directory they
// were started in as LITHE_SANDBOX_OPEN_BASE: `make sandbox open=.` from the repository root then
// opens the repository and not the desktop module. A direct call has no such variable and
// resolves against the directory it is run from; an absolute path is its own answer.
function openDirectory(open, base = process.env.LITHE_SANDBOX_OPEN_BASE || process.cwd()) {
    return path.resolve(base, open);
}

// upstreamProxy is the proxy this machine already reaches the network through, so the sandbox's
// normal network is the same as the installed app's.
function upstreamProxy() {
    for (const name of ['HTTPS_PROXY', 'https_proxy', 'HTTP_PROXY', 'http_proxy']) {
        const value = process.env[name];
        if (value && /^http:\/\//i.test(value)) return value;
    }
    return null;
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// waitFor polls an observable outcome (a file, a log line) until it holds or the deadline passes.
// The program writes these from its own threads, so there is no event to wait on instead.
async function waitFor(what, deadlineMs, check) {
    const end = Date.now() + deadlineMs;
    for (;;) {
        const value = check();
        if (value) return value;
        if (Date.now() >= end) throw new Error(`timed out after ${deadlineMs / 1000} s waiting for ${what}`);
        await sleep(POLL_MS);
    }
}

function readJSON(file) {
    try {
        return JSON.parse(fs.readFileSync(file, 'utf8'));
    } catch {
        return null;
    }
}

// dataDirectory is where Lithe keeps its settings for a user whose home is home, as
// docs/development/desktop-getting-started.md lists it.
function dataDirectory(home) {
    return process.platform === 'darwin' ? path.join(home, 'Library/Application Support/Lithe Desktop')
        : process.platform === 'win32' ? path.join(home, 'AppData/Roaming/Lithe Desktop')
            : path.join(home, '.config/Lithe Desktop');
}

class Sandbox {
    constructor({ dir, info, home, proxy, logFile, trust }) {
        Object.assign(this, { dir, info, home, proxy, logFile, trust });
        this.env = sandboxEnvironment(home, proxy.url);
        this.child = null;
        this.sessionsBefore = new Set();
    }

    dataDir() {
        return dataDirectory(this.home);
    }

    // sessionsDir is where each start writes its log, under the log directory of
    // docs/development/desktop-getting-started.md.
    sessionsDir() {
        return path.join(
            process.platform === 'darwin' ? path.join(this.home, 'Library/Logs/Lithe Desktop')
                : process.platform === 'win32' ? path.join(this.home, 'AppData/Local/Lithe Desktop/Logs')
                    : path.join(this.home, '.local/state/lithe-desktop/logs'),
            'sessions',
        );
    }

    sessions() {
        try {
            return fs.readdirSync(this.sessionsDir()).sort();
        } catch {
            return [];
        }
    }

    // appLog is the log of the session started by the last start(), or '' before it exists.
    appLog() {
        const session = this.sessions().filter((name) => !this.sessionsBefore.has(name)).at(-1);
        if (!session) return '';
        try {
            return fs.readFileSync(path.join(this.sessionsDir(), session, 'app.log'), 'utf8');
        } catch {
            return '';
        }
    }

    requests() {
        try {
            return fs.readFileSync(this.logFile, 'utf8').split('\n').filter(Boolean).map((line) => JSON.parse(line)).filter((entry) => entry.outcome);
        } catch {
            return [];
        }
    }

    start(args = [], stdio = 'ignore') {
        this.sessionsBefore = new Set(this.sessions());
        this.child = spawn(this.info.program, args, { env: this.env, stdio });
        this.exited = new Promise((resolve) => this.child.once('exit', (code, signal) => resolve({ code, signal })));
        return this.child;
    }

    alive() {
        return this.child && this.child.exitCode === null && this.child.signalCode === null;
    }

    // handOff launches the program a second time, as a click on a link or `lithe PATH` in a
    // terminal does; it gives its arguments to the running copy and exits.
    handOff(args) {
        const result = spawnSync(this.info.program, args, { env: this.env, timeout: 20_000 });
        if (result.error) throw result.error;
        if (result.status !== 0) throw new Error(`hand-off exited ${result.status}: ${String(result.stderr).trim()}`);
    }

    // stop ends the program. Lithe has no quit request a script can send without the
    // Accessibility or Automation permission, so this is the end a crash or a forced quit is:
    // only what Lithe already wrote survives.
    async stop() {
        if (!this.alive()) return this.exited;
        this.child.kill('SIGTERM');
        const timer = setTimeout(() => this.child.kill('SIGKILL'), EXIT_DEADLINE_MS);
        const result = await this.exited;
        clearTimeout(timer);
        return result;
    }
}

function fixtureProject(dir) {
    const project = path.join(dir, 'projects', 'sandbox-project');
    fs.rmSync(project, { recursive: true, force: true });
    fs.mkdirSync(path.join(project, 'src'), { recursive: true });
    fs.writeFileSync(path.join(project, 'README.md'), '# Sandbox project\n\nOpened by scripts/desktop/sandbox.mjs.\n');
    fs.writeFileSync(path.join(project, 'src', 'notes.txt'), 'A file to open.\n');
    return fs.realpathSync(project);
}

// trustProject records project as trusted the way Lithe does when a person answers its question,
// so the program starts as for a user who trusted it in an earlier session.
function trustProject(sandbox, project) {
    const file = path.join(sandbox.dataDir(), 'toolchains', 'global.json');
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, `${JSON.stringify({ version: 1, tools: {}, trustedWorkspaces: [project] }, null, 2)}\n`);
}

function mentions(file, project) {
    return JSON.stringify(readJSON(file) ?? '').includes(JSON.stringify(project).slice(1, -1));
}

// sameProject compares two project roots the way a file system does: an absolute path, and on
// Windows one case.
function sameProject(a, b) {
    if (typeof a !== 'string' || typeof b !== 'string' || a === '' || b === '') return false;
    const normalize = (value) => {
        const resolved = path.resolve(String(value));
        return process.platform === 'win32' ? resolved.toLowerCase() : resolved;
    };
    return normalize(a) === normalize(b);
}

// openedAt is the time the recent-project list records for the last open of project, in
// milliseconds, or 0 when it does not name the project. The program writes it when it opens the
// project, so a value from after a start shows that start opened the project: the list and the
// workspace session naming the project only say what an earlier session saved, and a start that
// restores nothing leaves both files as they were.
function openedAt(file, project) {
    const entries = readJSON(file);
    if (!Array.isArray(entries)) return 0;
    const entry = entries.find((item) => item && sameProject(item.path, project));
    return entry && Number.isFinite(entry.lastOpenedAt) ? entry.lastOpenedAt : 0;
}

function problems(log) {
    return log.split('\n').filter((line) => / (WARN|ERROR) /.test(line) && !line.includes('event=log.dropped'));
}

async function newUser(sandbox, report) {
    const project = fixtureProject(sandbox.dir);
    const recent = path.join(sandbox.dataDir(), 'recent-projects-v2.json');
    const session = path.join(sandbox.dataDir(), 'workspace-session.json');
    if (sandbox.trust) trustProject(sandbox, project);
    sandbox.start([project]);
    await report.step('the program starts on empty user data and logs this version', async () => {
        const log = await waitFor('the session log', OPEN_DEADLINE_MS, () => sandbox.appLog());
        if (!log.includes(`app=${sandbox.info.version} `)) throw new Error(`the log header names another version: ${log.split('\n')[0]}`);
        return log.split('\n')[0];
    });
    if (!sandbox.trust) {
        await report.step('the person at the window trusts the project', async () => {
            console.log(`      Lithe asks whether to trust ${project}: choose Trust in its window (${PERSON_DEADLINE_MS / 1000} s).`);
            await waitFor('workspace.trust.grant in the log', PERSON_DEADLINE_MS, () => sandbox.appLog().includes('action=workspace.trust.grant'));
            return 'workspace.trust.grant';
        });
    }
    await report.step('the opened project becomes the recent and restored project', async () => {
        await waitFor('recent-projects-v2.json and workspace-session.json to name the project', OPEN_DEADLINE_MS, () => mentions(recent, project) && mentions(session, project));
        return project;
    });
    await report.step('the program is still running and logged no warning', async () => {
        await sleep(2_000);
        if (!sandbox.alive()) throw new Error(`the program exited: ${JSON.stringify(await sandbox.exited)}`);
        const found = problems(sandbox.appLog());
        if (found.length > 0) throw new Error(found.join('\n'));
        return `pid ${sandbox.child.pid}`;
    });
    await report.step('after a forced quit, a start without arguments reopens the project', async () => {
        await sandbox.stop();
        const startedAt = Date.now();
        sandbox.start();
        await waitFor('a second session log', OPEN_DEADLINE_MS, () => sandbox.appLog());
        // The recent list and the workspace session still naming the project says only what the
        // first session saved. What the second start writes there itself, the open time of the
        // project, is what shows it opened the project again rather than stopping at the welcome
        // screen with both files untouched.
        await waitFor('the second start to record opening the project', OPEN_DEADLINE_MS, () => openedAt(recent, project) >= startedAt);
        await sleep(3_000);
        if (!sandbox.alive()) throw new Error(`the program exited: ${JSON.stringify(await sandbox.exited)}`);
        if (!mentions(recent, project) || !mentions(session, project)) throw new Error('the project is no longer recent or restored');
        // A forced quit leaves the session log open, which the next start reports once.
        const log = sandbox.appLog();
        if (!log.includes('event=app.session.close_missing')) throw new Error('the start did not notice the unfinished previous session');
        const found = problems(log).filter((line) => !line.includes('event=app.session.close_missing'));
        if (found.length > 0) throw new Error(found.join('\n'));
        return `the project is kept and opened again (recent since ${new Date(openedAt(recent, project)).toISOString()}), `
            + 'and the unfinished session is reported as app.session.close_missing';
    });
    await report.step('nothing was written to the real user data', async () => {
        const real = path.join(dataDirectory(os.homedir()), 'recent-projects-v2.json');
        if (mentions(real, project)) throw new Error(`${real} names the sandbox project`);
        return `all data under ${sandbox.home}`;
    });
}

// marketplaceOutcome reads what a Marketplace load did from the two things a scenario can see:
// the program's own log, which is the only place that says whether the catalog loaded or why not,
// and the proxy's request log, which says what the network did on the way. A finished tunnel
// proves nothing on its own — the proxy marks a connection ok as soon as TCP is up, before TLS or
// an HTTP answer — so a load counts only when the program reports no failure, every request it
// made finished with ok, and the log has been quiet for settleMs. A request the network broke
// leaves the outcome undecided: only the program can say that the load failed, and until it does
// the step waits for it instead of passing.
function marketplaceOutcome({ log, entries, idleMs, settleMs = MARKETPLACE_SETTLE_MS }) {
    const failed = log.split('\n').find((line) => MARKETPLACE_OPERATION.test(line) && line.includes('event=app.notification.operation_failed'));
    if (failed) return { failed };
    if (entries.length === 0) return null;
    if (entries.some((entry) => entry.outcome !== 'ok')) return null;
    if (idleMs < settleMs) return null;
    return { loaded: entries };
}

async function marketplace(sandbox, report, mode) {
    sandbox.start();
    await waitFor('the session log', OPEN_DEADLINE_MS, () => sandbox.appLog());
    const before = sandbox.requests().length;
    // The proxy's entries of this start, and how long ago the last of them finished: a request
    // still open is in neither, which is why the outcome needs the program's own word as well.
    const view = (from) => {
        const entries = sandbox.requests().slice(from);
        const last = Math.max(0, ...entries.map((entry) => Date.parse(entry.time) || 0));
        return { log: sandbox.appLog(), entries, idleMs: last === 0 ? 0 : Date.now() - last };
    };
    // A broken request that the program never reports must not pass as a load either.
    const waitForOutcome = async (from, what) => {
        try {
            return await waitFor(what, NETWORK_DEADLINE_MS, () => marketplaceOutcome(view(from)));
        } catch (error) {
            const { entries } = view(from);
            const broken = entries.filter((entry) => entry.outcome !== 'ok');
            if (broken.length > 0) throw new Error(`the network broke ${broken.length} request(s) and Lithe reported no Marketplace failure:\n${summarize(entries)}`);
            throw error;
        }
    };
    let result;
    await report.step(`opening the Marketplace with net=${mode}, Lithe loads it or reports why not`, async () => {
        sandbox.handOff([MARKETPLACE_LINK]);
        result = await waitForOutcome(before, 'the Marketplace to load or fail');
        if (mode === 'normal' && !result.loaded) throw new Error(result.failed);
        const message = result.failed ? result.failed.replace(/^\S+ /, '').slice(0, 400) : 'loaded';
        return `${message}\n${summarize(sandbox.requests().slice(before)) || 'no request answered'}`;
    });
    await report.step(`Lithe keeps running with net=${mode}`, async () => {
        await sleep(3_000);
        if (!sandbox.alive()) throw new Error(`the program exited: ${JSON.stringify(await sandbox.exited)}`);
        return `pid ${sandbox.child.pid}`;
    });
    if (mode === 'normal') return;
    // A Marketplace that is already open keeps its failure until the person refreshes it, and a
    // link only raises it, so the recovery is shown on the next start.
    await report.step('on a normal network again, the next start loads the Marketplace', async () => {
        sandbox.proxy.setMode('normal');
        await sandbox.stop();
        const mark = sandbox.requests().length;
        sandbox.start();
        await waitFor('the session log', OPEN_DEADLINE_MS, () => sandbox.appLog());
        sandbox.handOff([MARKETPLACE_LINK]);
        const loaded = await waitForOutcome(mark, 'the Marketplace to load');
        if (!loaded.loaded) throw new Error(loaded.failed);
        await sleep(3_000);
        if (!sandbox.alive()) throw new Error(`the program exited: ${JSON.stringify(await sandbox.exited)}`);
        const failed = problems(sandbox.appLog()).filter((line) => MARKETPLACE_OPERATION.test(line));
        if (failed.length > 0) throw new Error(failed.join('\n'));
        return summarize(loaded.loaded);
    });
}

function summarize(requests) {
    const counts = new Map();
    for (const entry of requests) {
        const key = `${entry.host} ${entry.mode} ${entry.outcome}`;
        counts.set(key, (counts.get(key) || 0) + 1);
    }
    return [...counts].map(([key, count]) => `${count} × ${key}`).join('\n');
}

function reporter() {
    const results = [];
    return {
        results,
        async step(name, body) {
            const started = Date.now();
            try {
                const detail = await body();
                results.push({ name, ok: true, ms: Date.now() - started, detail });
                console.log(`PASS  ${name}\n      ${String(detail ?? '').split('\n').join('\n      ')}`);
            } catch (error) {
                results.push({ name, ok: false, ms: Date.now() - started, detail: error.message });
                console.log(`FAIL  ${name}\n      ${error.message}`);
                throw Object.assign(error, { reported: true });
            }
        },
    };
}

async function run(options) {
    if (!options.version) usage('Pass --version (make sandbox sets it).');
    const scenario = options.scenario ? SCENARIOS[options.scenario] : null;
    if (options.scenario && !scenario) usage(`Unknown scenario ${options.scenario}.`);
    const mode = options.net || scenario?.defaultNet || 'normal';
    if (!isNetworkMode(mode)) usage(`Unknown network mode ${mode}.`);
    const dir = path.join(base, options.version, hostDirectory());
    const info = readJSON(path.join(dir, 'sandbox.json'));
    if (!info || !fs.existsSync(info.program)) {
        usage(`No sandbox package for ${options.version} in ${dir}; run make sandbox version=${options.version}.`);
    }
    const other = readJSON(running);
    if (other && isProcessAlive(other.pid)) {
        throw new Error(`a sandbox already runs (pid ${other.pid}, ${other.version}); close it first`);
    }

    const home = path.join(dir, 'home');
    // Every start is a new user's unless --keep asks for the data of the last one; a scenario
    // always starts empty, since its checks assume it.
    const keep = options.keep && !scenario;
    if (!keep) fs.rmSync(home, { recursive: true, force: true });
    const logFile = path.join(dir, 'network.log');
    fs.writeFileSync(logFile, '');
    const proxy = await startFaultProxy({
        mode,
        upstream: upstreamProxy(),
        log: (entry) => fs.appendFileSync(logFile, `${JSON.stringify(entry)}\n`),
    });
    fs.mkdirSync(base, { recursive: true });
    // The control address, with the token it needs, goes only into this owner-only file: any
    // local process that reaches the port has no way to change the sandbox's network without it.
    fs.writeFileSync(running, `${JSON.stringify({
        pid: process.pid, version: options.version, dir, proxy: proxy.address, control: proxy.controlURL,
    }, null, 2)}\n`, { mode: 0o600 });
    fs.chmodSync(running, 0o600);
    const sandbox = new Sandbox({ dir, info, home, proxy, logFile, trust: options.trust });

    let failed = false;
    const cleanup = async () => {
        await sandbox.stop();
        await proxy.close();
        if (readJSON(running)?.pid === process.pid) fs.rmSync(running, { force: true });
    };
    for (const signal of ['SIGINT', 'SIGTERM']) {
        process.once(signal, () => cleanup().finally(() => process.exit(130)));
    }

    console.log(`Lithe sandbox ${options.version}
  program  ${info.program}
  home     ${home}${keep ? ' (kept from the last start)' : ' (empty: no settings, plugins, sign-ins or history)'}
  network  ${mode}, proxy ${proxy.address}, requests logged to ${logFile}`);
    try {
        if (!scenario) {
            console.log('  switch   make sandbox-net mode=offline   (normal, offline, slow, timeout, flaky)\n');
            const args = options.open ? [openDirectory(options.open)] : [];
            sandbox.start(args, 'inherit');
            const { code, signal } = await sandbox.exited;
            failed = code !== 0 && signal !== 'SIGTERM';
        } else {
            console.log(`  scenario ${options.scenario}: ${scenario.summary}\n`);
            const report = reporter();
            try {
                await scenario.run(sandbox, report, mode);
            } catch (error) {
                failed = true;
                if (!error.reported) console.log(`FAIL  ${error.message}`);
            }
            const file = path.join(dir, `scenario-${options.scenario}.json`);
            fs.writeFileSync(file, `${JSON.stringify({ scenario: options.scenario, version: options.version, net: mode, results: report.results }, null, 2)}\n`);
            console.log(`\n${failed ? 'FAILED' : 'PASSED'}  ${report.results.filter((result) => result.ok).length}/${report.results.length} steps; report ${file}`);
        }
    } finally {
        await cleanup();
    }
    process.exit(failed ? 1 : 0);
}

function isProcessAlive(pid) {
    try {
        process.kill(pid, 0);
        return true;
    } catch {
        return false;
    }
}

async function net(options) {
    const state = readJSON(running);
    if (!state || !isProcessAlive(state.pid)) usage('No sandbox is running; start one with make sandbox.');
    const mode = options.positional[0] || options.net;
    if (mode && !isNetworkMode(mode)) usage(`Unknown network mode ${mode}.`);
    // state.control carries the token this start needs, so a mode is one more query parameter.
    const url = mode ? `${state.control}&mode=${encodeURIComponent(mode)}` : state.control;
    const answer = await new Promise((resolve, reject) => {
        http.get(url, (response) => {
            let text = '';
            response.on('data', (chunk) => { text += chunk; });
            response.on('end', () => resolve(JSON.parse(text)));
        }).on('error', reject);
    });
    console.log(`Lithe sandbox ${state.version}: network ${answer.mode}`);
}

// Everything a scenario decides is a function of what the program wrote and what the network
// did, so sandbox.test.mjs runs the same code against fixtures instead of a packaged preview.
export { marketplaceOutcome, mentions, openDirectory, openedAt, parse, problems, sameProject };

// A run of the script itself, not an import of it: the command line, then the sandbox it starts.
const invokedDirectly = (() => {
    try {
        return fs.realpathSync(process.argv[1]) === fs.realpathSync(fileURLToPath(import.meta.url));
    } catch {
        return false;
    }
})();
if (invokedDirectly) {
    const { command, options } = parse(process.argv.slice(2));
    if (command === 'run') await run(options);
    else if (command === 'net') await net(options);
    else usage();
}
