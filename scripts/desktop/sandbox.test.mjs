import assert from 'node:assert/strict';
import { mkdtemp, mkdir, readFile, rm, stat, writeFile } from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import test from 'node:test';
import { runProcess } from '../../.agents/skills/write-stable-tests/scripts/test-timing-lib.mjs';
import { writePrivateState } from './sandbox-state.mjs';
import { Sandbox, marketplaceOutcome, mentions, openDirectory, openedAt, problems, sameProject } from './sandbox.mjs';

const scripts = path.dirname(fileURLToPath(import.meta.url));
const desktop = path.join(scripts, '../../desktop');

const entry = (outcome, time) => ({ host: 'api.github.com', mode: 'normal', outcome, time });
const now = () => new Date().toISOString();

// new-user's second start: the recent-project list and the workspace session the first session
// left behind still name the project, and the log looks like a start that reports the unfinished
// session. Only the open time the second start writes shows it opened the project again.
test('a restored project is told from the files a second start left untouched', async () => {
    const root = await mkdtemp(path.join(os.tmpdir(), 'lithe-sandbox-restore-'));
    try {
        const project = path.join(root, 'projects/sandbox-project');
        const recent = path.join(root, 'recent-projects-v2.json');
        const session = path.join(root, 'workspace-session.json');
        const saved = Date.UTC(2026, 11, 15, 9, 0, 0);
        await mkdir(project, { recursive: true });
        await writeFile(recent, JSON.stringify([{ path: project, lastOpenedAt: saved, pinned: false }]));
        await writeFile(session, JSON.stringify({ projects: [project], active: project }));
        // The check the scenario runs: the files still name the project, yet the start that broke
        // workspace restoration opened nothing and wrote no open time.
        assert.ok(mentions(recent, project) && mentions(session, project));
        const startedAt = saved + 60_000;
        assert.ok(openedAt(recent, project) < startedAt, 'a start that opens nothing must not pass');

        await writeFile(recent, JSON.stringify([{ path: project, lastOpenedAt: startedAt + 700, pinned: false }]));
        assert.ok(openedAt(recent, project) >= startedAt, 'the open time of this start must pass');
        // A list that names the project without a time, or a file that is not a list, proves nothing.
        await writeFile(recent, JSON.stringify([{ path: project }]));
        assert.equal(openedAt(recent, project), 0);
        await writeFile(recent, '{"projects": []}\n');
        assert.equal(openedAt(recent, project), 0);
    } finally {
        await rm(root, { recursive: true, force: true });
    }
});

test('a project path is compared the way the file system does', () => {
    assert.ok(sameProject('/repo/projects/sandbox-project', '/repo/projects/sandbox-project'));
    assert.ok(sameProject('/repo/projects/../projects/sandbox-project', '/repo/projects/sandbox-project'));
    assert.equal(sameProject('/repo/projects/sandbox-project', '/repo/projects/other'), false);
    assert.equal(sameProject(undefined, '/repo/projects/sandbox-project'), false);
    assert.equal(sameProject('', ''), false);
});

test('control state replaces a stale file with a private file', async (t) => {
    const dir = await mkdtemp(path.join(os.tmpdir(), 'sandbox-state-'));
    t.after(() => rm(dir, { recursive: true, force: true }));
    const file = path.join(dir, 'running.json');
    await writeFile(file, 'stale', { mode: 0o644 });
    writePrivateState(file, 'synthetic');
    assert.equal(await readFile(file, 'utf8'), 'synthetic');
    if (process.platform !== 'win32') assert.equal((await stat(file)).mode & 0o777, 0o600);
});

test('a marketplace load is decided by the program, not by a finished tunnel', () => {
    const log = 'start app=0.8.33\ninfo something else\n';
    const entries = [entry('ok', now())];
    assert.equal(marketplaceOutcome({ log, entries }), null);
    const ready = log + 'INFO event=plugins.marketplace.load.finished\n';
    const fallback = [entry('refused', now()), ...entries];
    assert.deepEqual(marketplaceOutcome({ log: ready, entries: fallback }), { loaded: fallback });
    assert.deepEqual(marketplaceOutcome({ log: ready, entries: [] }), { loaded: [] });

    // An index that times out after its connection came up: the network broke a request and the
    // program has not answered yet, so the load is undecided and must not pass.
    const timedOut = [entry('ok', now()), entry('held', now())];
    assert.equal(marketplaceOutcome({ log, entries: timedOut }), null);
    // Even when the program never says why, the broken request does not turn into a load.
    assert.equal(marketplaceOutcome({ log, entries: [entry('refused', now())] }), null);

    // The program's own failure is the answer, whatever the network did.
    const failed = `${log}2026-12-15T09:00:00.000Z ERROR event=app.notification.operation_failed operation=plugin_marketplace error=marketplace_unreachable\n`;
    assert.deepEqual(marketplaceOutcome({ log: failed, entries }), { failed: failed.trim().split('\n').at(-1) });
    // Its failure for something else leaves the Marketplace undecided.
    const other = `${log}2026-12-15T09:00:00.000Z ERROR event=app.notification.operation_failed operation=plugin_marketplace_icon error=timeout\n`;
    assert.equal(marketplaceOutcome({ log: other, entries: [entry('held', now())] }), null);
});

// Relative paths: make sandbox runs the launcher from desktop/, so the directory make was started
// in travels as LITHE_SANDBOX_OPEN_BASE.
test('a relative --open names the directory the user ran make in', () => {
    assert.equal(openDirectory('.', '/repo'), '/repo');
    assert.equal(openDirectory('projects/sandbox-project', '/repo'), '/repo/projects/sandbox-project');
    assert.equal(openDirectory('/elsewhere/project', '/repo'), '/elsewhere/project');
    // A direct call has no base variable and resolves against its own working directory.
    const previous = process.env.LITHE_SANDBOX_OPEN_BASE;
    delete process.env.LITHE_SANDBOX_OPEN_BASE;
    try {
        assert.equal(openDirectory('.'), process.cwd());
        process.env.LITHE_SANDBOX_OPEN_BASE = '/repo';
        assert.equal(openDirectory('.'), '/repo');
    } finally {
        if (previous !== undefined) process.env.LITHE_SANDBOX_OPEN_BASE = previous;
        else delete process.env.LITHE_SANDBOX_OPEN_BASE;
    }
});

test('both Makefiles hand the invocation directory to the sandbox launcher', { timeout: 30_000 }, async () => {
    const root = await mkdtemp(path.join(os.tmpdir(), 'lithe-sandbox-make-'));
    const result = (await runProcess({ command: 'make', args: ['--version'], timeoutMs: 10_000, maxCapturedBytes: 4096 })).code;
    if (result !== 0) {
        await rm(root, { recursive: true, force: true });
        return; // no GNU make on this host
    }
    try {
        // A stand-in for the launcher: what it would run is not a package build, and it reports the
        // environment and working directory the Makefiles gave it.
        const bin = path.join(root, 'bin');
        const stubs = path.join(root, 'scripts');
        await mkdir(bin, { recursive: true });
        await mkdir(stubs, { recursive: true });
        // The stand-in prints the three values the launcher would read, without running node
        // again, which would be itself.
        const report = `printf '{"base":"%s","open":"%s","cwd":"%s"}\\n' "$LITHE_SANDBOX_OPEN_BASE" "$LITHE_SANDBOX_OPEN" "$PWD"`;
        await writeFile(path.join(bin, 'node'), `#!/usr/bin/env bash\n${report}\n`, { mode: 0o755 });
        await writeFile(path.join(stubs, 'package-desktop.sh'), '#!/usr/bin/env bash\nexit 0\n', { mode: 0o755 });

        const env = { ...process.env, PATH: `${bin}:${process.env.PATH}` };
        delete env.LITHE_SANDBOX_OPEN_BASE;
        delete env.LITHE_SANDBOX_OPEN;
        const sandbox = async (args, from) => {
            const run = await runProcess({
                command: 'make',
                args: ['--no-print-directory', '--silent', ...args, 'version=0.0.0', 'open=.', `SCRIPTS=${stubs}`],
                cwd: from, env, timeoutMs: 30_000, maxCapturedBytes: 64 * 1024,
            });
            assert.equal(run.code, 0, `${run.stdout}\n${run.stderr}`);
            return JSON.parse(run.stdout.trim().split('\n').at(-1));
        };
        // From the repository root: the forwarding target runs the launcher from desktop/, and the
        // base is still the repository the user named with open=.
        const fromRoot = await sandbox(['sandbox'], path.join(scripts, '../..'));
        assert.equal(fromRoot.open, '.');
        assert.equal(fromRoot.base, path.join(scripts, '../..'));
        assert.equal(fromRoot.cwd, desktop);
        // Called in desktop/: open=. names desktop/, as it always did.
        const fromDesktop = await sandbox(['sandbox'], desktop);
        assert.equal(fromDesktop.base, desktop);
        assert.equal(path.resolve(fromDesktop.base, fromDesktop.open), desktop);
        assert.equal(path.resolve(fromRoot.base, fromRoot.open), path.join(scripts, '../..'));
    } finally {
        await rm(root, { recursive: true, force: true });
    }
});

// A warning the program logs is what a scenario reports as a problem, except the one a forced quit
// leaves behind; a dropped log line is not a problem of the program.
test('only real warnings count as problems', () => {
    const log = [
        '2026-12-15T09:00:00.000Z INFO app.session.started ',
        '2026-12-15T09:00:01.000Z WARN event=log.dropped count=3',
        '2026-12-15T09:00:02.000Z WARN event=app.session.close_missing session=abc',
        '2026-12-15T09:00:03.000Z ERROR event=app.notification.operation_failed operation=plugin_marketplace error=x',
    ].join('\n');
    const found = problems(log);
    assert.equal(found.length, 2, found.join('\n'));
    assert.ok(found[0].includes('event=app.session.close_missing'));
    assert.ok(found[1].includes('operation=plugin_marketplace'));
    assert.equal(found.some((line) => line.includes('log.dropped')), false);
});

test('marketplaceLogs combines app.log failures and plugins.log load completion', async (t) => {
    const home = await mkdtemp(path.join(os.tmpdir(), 'lithe-sandbox-plugins-log-'));
    t.after(() => rm(home, { recursive: true, force: true }));
    const sandbox = new Sandbox({ dir: home, info: {}, home, proxy: { url: 'http://127.0.0.1:1' }, logFile: '', trust: true });
    const sessionDir = path.join(sandbox.sessionsDir(), '2026-12-16T00-00-00_00000001');
    await mkdir(sessionDir, { recursive: true });
    await writeFile(path.join(sessionDir, 'app.log'), '2026-12-16T00:00:00.000Z INFO event=app.session.started\n');
    await writeFile(path.join(sessionDir, 'plugins.log'), '2026-12-16T00:00:01.000Z INFO event=plugins.marketplace.load.finished\n');
    const entries = [entry('ok', now())];
    assert.deepEqual(marketplaceOutcome({ log: sandbox.marketplaceLogs(), entries }), { loaded: entries });

    await writeFile(
        path.join(sessionDir, 'app.log'),
        '2026-12-16T00:00:02.000Z ERROR event=app.notification.operation_failed operation=plugin_marketplace error=offline\n',
    );
    const outcome = marketplaceOutcome({ log: sandbox.marketplaceLogs(), entries });
    assert.ok(outcome && outcome.failed && outcome.failed.includes('operation=plugin_marketplace'));
});
