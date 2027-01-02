import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import test from 'node:test';
import { pathToFileURL } from 'node:url';
import path from 'node:path';
import {
  prepareLitheProfile, sameProfilePlugins, checkRelease, importStatus, lithePlugins, reduceLaunch, serverUsage, summarizeNative, summary, wincConfig,
} from './ide-compare-java.mjs';
import { frames, summarizeServer, validate } from './ide-compare-java-lsp.mjs';

test('offline report matches both published tables without plugin inputs', () => {
  const archive = path.resolve(import.meta.dirname, '../../../docs/benchmarks');
  const results = JSON.parse(execFileSync(process.execPath, [
    path.join(import.meta.dirname, 'ide-compare-java.mjs'), 'report', path.join(archive, '0.9.2-shared.json'),
  ], { encoding: 'utf8', timeout: 10000 }));
  const labels = {
    full: 'Lithe 0.9.2 + Java Support 4.5.2', lite: 'Lithe 0.9.2 + Java Support Lite 0.2.3',
    idea: 'IntelliJ IDEA 2026.2.4 + JDT LS', native: 'IntelliJ IDEA 2026.2.4 (built-in Java)',
    zed: 'Zed 1.31.0 + Java 6.8.30', openidea: 'OpenIDEA 0.1.63', winc: 'Winc 0.4.0',
  };
  assert.deepEqual(results.map(row => row.id).sort(), Object.keys(labels).sort());
  const mebibytes = bytes => Math.round(bytes / 1048576);
  for (const file of ['0.9.2.md', '0.9.2.en.md']) {
    const lines = readFileSync(path.join(archive, file), 'utf8').replace('（内置 Java）', '(built-in Java)').split('\n');
    for (const result of results) {
      const label = labels[result.id];
      const row = lines.find(line => line.startsWith('| ' + label + ' |'));
      assert.ok(row, file + ' missing ' + label);
      const values = [result.projectWindowMs.toFixed(1)];
      if (result.jdtInitializedMs !== null) values.push((result.jdtInitializedMs / 1000).toFixed(3));
      values.push(mebibytes(result.tailFootprint), mebibytes(result.peakFootprint), result.cpuSeconds.toFixed(2),
        result.git.medianMs, result.reload.medianMs);
      assert.deepEqual(row.split('|').slice(3, -1).map(cell => cell.trim()), values.map(String), file + ' / ' + label);
    }
  }
});

test('both configurations require the requested stable release', () => {
  const published = '516e90c3554cb938a744edf6b4d8f01ec73e2bc941dbc8dad7e1802b667e3ae1';
  for (const id of ['full', 'lite']) {
    checkRelease(id, '0.9.2', ['lithe_stable'], published);
    assert.throws(() => checkRelease(id, '0.9.2', ['dev'], published));
    assert.throws(() => checkRelease(id, '0.9.1', ['lithe_stable'], published));
    assert.throws(() => checkRelease(id, '0.9.2', ['lithe_stable'], 'local'));
  }
  assert.throws(() => checkRelease('idea', '2026.3 EAP', []));
  assert.throws(() => checkRelease('winc', '0.4.0', [], 'local'));
  const idea = '55784569d028407c2bdeb925920dc49e8d2438f79679031bdb2c88f34c081bf8';
  checkRelease('native', '2026.2.4', [], idea);
  checkRelease('idea', '2026.2.4', [], idea);
});

test('only selected Lithe profiles require distinct plugin IDs and pin their own versions', () => {
  const full = 'dev.lithe.test.alpha';
  const lite = 'dev.lithe.test.beta';
  assert.deepEqual(lithePlugins(['native', 'zed'], {}), {});
  assert.deepEqual(lithePlugins(['lite'], { 'prepare-lithe': 'provider.mjs', 'lite-plugin': lite }), { lite: { id: lite, version: '0.2.3' } });
  assert.deepEqual(lithePlugins(['lite', 'full'], { 'prepare-lithe': 'provider.mjs', 'full-plugin': full, 'lite-plugin': lite }), {
    full: { id: full, version: '4.5.2' }, lite: { id: lite, version: '0.2.3' },
  });
  assert.throws(() => lithePlugins(['full', 'lite'], { 'full-plugin': full }), /--lite-plugin/);
  assert.throws(() => lithePlugins(['full', 'lite'], { 'full-plugin': full, 'lite-plugin': full }), /distinct/);
  for (const id of ['', ' ', '../' + full, full + '/*']) {
    assert.throws(() => lithePlugins(['full'], { 'full-plugin': id }), /--full-plugin/);
  }
});

test('the external provider prepares each home and must confirm the requested profile', t => {
  const root = mkdtempSync(path.join(tmpdir(), 'ide-compare-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const provider = path.join(root, 'test provider.mjs');
  const expected = { id: 'dev.lithe.test.alpha', version: '4.5.2' };
  assert.throws(() => lithePlugins(['full'], { 'full-plugin': expected.id }), /--prepare-lithe/);
  writeFileSync(provider, `
    import { writeFileSync } from 'node:fs';
    import path from 'node:path';
    const [profile, home] = process.argv.slice(2);
    writeFileSync(path.join(home, 'receipt'), profile);
    console.log(JSON.stringify({ profile: 'full', id: 'dev.lithe.test.alpha', version: '4.5.2' }));
  `);
  prepareLitheProfile(provider, 'full', root, expected);
  assert.equal(readFileSync(path.join(root, 'receipt'), 'utf8'), 'full');
  assert.throws(() => prepareLitheProfile(provider, 'lite', root, expected), /does not match/);
  for (const other of [{ ...expected, id: 'dev.lithe.test.beta' }, { ...expected, version: '1.0.1' }]) {
    assert.throws(() => prepareLitheProfile(provider, 'full', root, other), /does not match/);
  }
  writeFileSync(provider, 'console.log("invalid")');
  assert.throws(() => prepareLitheProfile(provider, 'full', root, expected), SyntaxError);
  writeFileSync(provider, 'process.exit(1)');
  assert.throws(() => prepareLitheProfile(provider, 'full', root, expected), /Command failed/);
});

test('retries reject changed or unrecorded Lithe profiles but allow old non-Lithe runs', () => {
  const full = { id: 'dev.lithe.test.alpha', version: '4.5.2' };
  const results = { profilePlugins: { full } };
  assert.ok(sameProfilePlugins(results, { full }));
  assert.ok(sameProfilePlugins({}, {}));
  assert.equal(sameProfilePlugins({}, { full }), false);
  assert.equal(sameProfilePlugins(results, { full: { ...full, version: '1.0.1' } }), false);
  assert.equal(sameProfilePlugins(results, { full: { ...full, id: 'dev.lithe.test.beta' } }), false);
  assert.equal(sameProfilePlugins(results, { lite: full }), false);
});

test('Winc starts the configured JDT LS with Git and Maven enabled', () => {
  const root = path.resolve('fixture');
  const tools = { jdtls_launcher: 'shared-jdtls', java_home: 'jdk25', lombok: 'lombok.jar' };
  const { git, lsp } = wincConfig('profile', root, tools);
  assert.equal(git.enabled, true);
  assert.equal(lsp.autoStart, true);
  assert.equal(lsp.commands.java.command, tools.jdtls_launcher);
  assert.equal(lsp.commands.java.env.JAVA_HOME, tools.java_home);
  assert.ok(lsp.commands.java.args.includes('--jvm-arg=-Xmx2G'));
  assert.deepEqual(lsp.servers.jdtls.initializationOptions.workspaceFolders, [pathToFileURL(root).href]);
  assert.equal(lsp.servers.jdtls.settings.java.import.maven.enabled, true);
});

test('shared comparison requires the verified server and reads its own handshake and import progress', () => {
  const start = '2027-01-01T01:05:00.010';
  const log = [
    '!ENTRY org.eclipse.jdt.ls.core 1 0 2027-01-01 01:05:03.010', '!MESSAGE >> initialized',
    '!MESSAGE Importing Maven project', '!MESSAGE Progressive import: reporting 64 new projects',
    '!MESSAGE Progressive import: reporting 1 new project',
  ].join('\n');
  assert.deepEqual(importStatus(log, start), { initializedMs: 3000, importingMaven: true, projectsReported: 65 });
  assert.equal(importStatus('!MESSAGE >> initialize', start).initializedMs, null);
  const row = { id: 'idea', round: 0, servers: [] };
  assert.throws(() => summary([row], true), /verified/);
  row.servers.push({ heap: '2G', observed: { core: 'another version' } });
  assert.throws(() => summary([row], true), /verified/);
  assert.doesNotThrow(() => summary([{ id: 'native', round: 0 }], true));
});

test('JDT LS usage excludes the Maven JVM and distinguishes the launcher from Java', () => {
  const samples = [500, 1100, 20000, 44000].map((tMs, i) => ({
    type: 'sample', tMs, list: [
      { pid: 1, name: 'java', footprint: 900, cpuUs: 80000000 },
      { pid: 2, name: i ? 'java' : 'python', footprint: i * 100, cpuUs: i * 1000000 },
    ],
  }));
  assert.deepEqual(serverUsage(samples, 2), { javaFirstSeenMs: 1100, tailFootprint: 250, cpuSeconds: 3 });
  assert.throws(() => serverUsage(samples, 3), /Missing/);
});

test('only a missing process inspection before interactions can be filled with a verified retry', () => {
  const server = {
    observed: {
      core: 'b382afc38a89e41959a56aee532ae567c7f804c3e4d4f13444114468789ec032',
      jvm: 'c6721c8b330da5cf17890d385f0786a322ef986fbaf7e975d91b5461711426f0',
      lombok: '01f7b1a015e33e2b62d5f5f37053306357ab1415fd181fcba7794f5d198c1126',
    },
    heap: '2048m', initializedMs: 1234, importingMaven: true, projectsReported: 65,
  };
  const rows = [0, 1, 2].map(round => ({ id: 'openidea', round, launch: { projectWindowMs: round + 1 }, servers: [server] }));
  const retry = { ...rows[0], launch: { projectWindowMs: 9 }, git: [1] };
  rows[0] = { ...rows[0], retry, error: 'focus' };
  assert.equal(summary(rows, true)[0].projectWindowMs, 2);
  delete rows[0].servers;
  assert.equal(summary(rows, true)[0].projectWindowMs, 3);
  rows[0].git = [null];
  assert.throws(() => summary(rows, true), /verified/);
  delete rows[0].git;
  retry.servers = [{ ...server, projectsReported: 0 }];
  assert.throws(() => summary(rows, true), /Maven/);
});

test('IDEA native queries require the SDK, correct locations and all five searches', () => {
  const target = 'api/src/main/java/com/alibaba/nacos/api/naming/utils/NamingUtils.java:173';
  const sample = { target, timestamp: 40, sites: Array(13).fill(target) };
  const probe = { sdk: '21', firstDefinition: 40, firstCompleteSearch: 50, attempts: [], rounds: [sample] };
  const idea = { mavenImport: true, externalAdapter: false };
  const session = { id: 'native', round: 0, start: new Date(0).toISOString(), probe, idea };
  assert.throws(() => summarizeNative([session]), /Incomplete/);
  probe.rounds = Array(5).fill(sample);
  assert.throws(() => summarizeNative([{ ...session, idea: { ...idea, externalAdapter: true } }]), /setup/);
  assert.throws(() => summarizeNative([session]), /Incorrect/);
  probe.sdk = '17';
  assert.throws(() => summarizeNative([session]), /Incomplete/);
});

test('incomplete launches and a welcome window never count as project startup', () => {
  const root = { type: 'root', pid: 1 };
  const sample = {
    type: 'sample', windows: 1, windowList: [{ title: 'Welcome' }], tMs: 45000,
    list: [{ pid: 1, ppid: 0, name: 'editor', cpuUs: 500, footprint: 41 }], footprint: 41,
  };
  assert.throws(() => reduceLaunch([root, sample], 45), /project title/);
  const shown = { ...sample, windowList: [{ title: 'app · nacos' }], tMs: 600 };
  assert.throws(() => reduceLaunch([root, shown], 45), /Incomplete/);
  assert.equal(reduceLaunch([root, shown, sample], 45).projectWindowMs, 600);
});

test('retry fills interrupted positions only, preserving timeouts and original launches', () => {
  const rows = [1, 2, 3].map(n => ({
    id: 'editor', round: n - 1, launch: { projectWindowMs: n }, git: Array(5).fill(n), reload: Array(5).fill(n),
  }));
  rows[1].git = [null, 2];
  rows[1].reload = [2, 2, 2];
  assert.equal(summary(rows)[0].reload.medianMs, null);
  rows[1].retry = { id: 'editor', round: 1, launch: { projectWindowMs: 99 }, git: Array(5).fill(99), reload: [99, 99, 99, 1, 1] };
  const [report] = summary(rows);
  assert.equal(report.projectWindowMs, 2);
  assert.deepEqual(report.git, { observed: 14, attempts: 15, medianMs: null });
  assert.deepEqual(report.reload, { observed: 15, attempts: 15, medianMs: 2 });
});

test('a repeated launch or a different version cannot complete a comparison', () => {
  const first = { id: 'editor', round: 0, version: { short: '1.2.3', build: '1' }, launch: { projectWindowMs: 1 } };
  const second = { ...first, round: 1 };
  const upgrade = { ...first, round: 2, version: { short: '1.2.3', build: '2' } };
  assert.equal(summary([first, second])[0].projectWindowMs, null);
  assert.throws(() => summary([first, second, first]), /duplicate/);
  assert.throws(() => summary([first, second, upgrade]), /version/);
  assert.throws(() => summary([{ ...first, retry: second }]), /round/);
});

test('framing accepts fragmented and adjacent UTF-8 messages', () => {
  const seen = [];
  const read = frames(value => seen.push(value));
  const body = JSON.stringify({ text: '测试' });
  const frame = Buffer.from('Content-Length: ' + Buffer.byteLength(body) + '\r\n\r\n' + body);
  read(frame.subarray(0, 5));
  read(frame.subarray(5, -4));
  read(Buffer.concat([frame.subarray(-4), frame]));
  assert.deepEqual(seen, [{ text: '测试' }, { text: '测试' }]);
  assert.throws(() => frames(() => {})(Buffer.from('Bad\r\n\r\n')), /header/);
});

test('missing capabilities, failed correctness checks and incomplete runs cannot lower the median', () => {
  const success = { status: 'ok', ms: 5 };
  const run = {
    support: { hover: false }, readiness: [{ status: 'ok', atMs: 100 }],
    rounds: Array.from({ length: 5 }, () => ({ definition: success, references: success })),
  };
  run.rounds[2].references = { status: 'mismatch', ms: 0.1 };
  assert.deepEqual(summarizeServer([run]), {
    sessions: 1, firstDefinitionMs: 100, firstReferencesMs: 5, hoverMs: 'unsupported', definitionMs: 5, referencesMs: null,
  });
  assert.equal(summarizeServer([run, { rounds: [] }]).definitionMs, null);
});

test('require the target definition and distinct call sites, including tests', () => {
  const root = path.resolve('fixture');
  const uri = pathToFileURL(path.join(root, 'api/src/main/java/com/alibaba/nacos/api/naming/utils/NamingUtils.java')).href;
  const target = { uri, range: { start: { line: 172 } } };
  assert.equal(validate('definition', target, root), true);
  assert.equal(validate('definition', [], root), false);
  assert.equal(validate('definition', { ...target, uri: uri + '.bak' }, root), false);
  assert.equal(validate('references', Array(13).fill(target), root), false);
  assert.equal(validate('hover', { contents: 'unrelated' }, root), false);
});
