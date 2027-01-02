// macOS release comparison. See docs/benchmarks/0.9.2.md for the workload and profile preparation.
import { spawn, spawnSync, execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { once } from 'node:events';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { isDeepStrictEqual, parseArgs } from 'node:util';
import {
  IDES, alive, buildSampler, bundleVersion, cloneProject, findApp, log, machineInfo, median,
  runningCopies, sleep, summarize, sweep, terminate, writeJson,
} from './ide-compare.mjs';
import { buildDriver, Driver } from './ide-compare-latency.mjs';

export const revision = '0663cd1ea4a89409c8facfc2f28f4b9cbedcb00f';
export const sourceFile = 'client/src/main/java/com/alibaba/nacos/client/naming/NacosNamingService.java';
// Executable inside the desktop-v0.9.2 darwin-arm64 release ZIP.
const litheRelease = '516e90c3554cb938a744edf6b4d8f01ec73e2bc941dbc8dad7e1802b667e3ae1';
const published = {
  full: litheRelease, lite: litheRelease,
  zed: '09fe495d7c950e55f9344032075b21c20c30dd76301ccb87f460808fbae0dfc3',
  openidea: 'c56377b505b56cbed3c36e0ee83396d698bf871d3779d9c4be892caa1fd84b95',
  idea: '55784569d028407c2bdeb925920dc49e8d2438f79679031bdb2c88f34c081bf8',
  winc: '74696d61a9da83784db784325ceab77598cf269b40c85bdbd916f5e7e2445722',
};
const intellij = { label: 'IntelliJ IDEA', bundles: ['IntelliJ IDEA.app'], executable: 'Contents/MacOS/idea' };
const editors = {
  full: IDES.lithe,
  zed: IDES.zed,
  openidea: { label: 'OpenIDEA', bundles: ['OpenIDEA.app'], executable: 'Contents/MacOS/openidea' },
  lite: IDES.lithe,
  idea: intellij,
  winc: { label: 'Winc', bundles: ['winc.app'], executable: 'Contents/MacOS/winc' },
  native: intellij,
};
const usesSharedServer = id => id !== 'native' && id !== 'lite';
const duration = 45;
const rounds = 3;
const tokens = ['orange', 'purple', 'summer', 'winter', 'flower'];
const run = (cmd, args) => execFileSync(cmd, args, { encoding: 'utf8', timeout: 30000 }).trim();

function checkBinary(id, hash) {
  if (!hash || hash !== published[id === 'native' ? 'idea' : id]) throw Error('Unexpected release executable for ' + id);
}

export function checkRelease(id, version, flags, digest) {
  if (!/^\d+\.\d+(\.\d+)*$/.test(version)) throw Error('Expected a stable version');
  checkBinary(id, digest);
  if (editors[id] !== IDES.lithe) return;
  if (version !== '0.9.2' || !flags.includes('lithe_stable') || flags.includes('dev')) {
    throw Error('Select the published Lithe 0.9.2 darwin-arm64 bundle with LITHE_IDE_COMPARE_LITHE_APP');
  }
}

const digest = file => createHash('sha256').update(fs.readFileSync(file)).digest('hex');
const pinned = {
  core: 'b382afc38a89e41959a56aee532ae567c7f804c3e4d4f13444114468789ec032',
  jvm: 'c6721c8b330da5cf17890d385f0786a322ef986fbaf7e975d91b5461711426f0',
  lombok: '01f7b1a015e33e2b62d5f5f37053306357ab1415fd181fcba7794f5d198c1126',
};

export function importStatus(log, start) {
  const initialized = log.match(/^!ENTRY org\.eclipse\.jdt\.ls\.core \d+ \d+ (.+)\r?\n!MESSAGE >> initialized\s*$/m);
  const imports = [...log.matchAll(/^!MESSAGE Progressive import: reporting (\d+) new project/gm)];
  return {
    initializedMs: initialized ? Date.parse(initialized[1].replace(' ', 'T')) - Date.parse(start) : null,
    importingMaven: log.includes('!MESSAGE Importing Maven project'),
    projectsReported: imports.reduce((sum, match) => sum + Number(match[1]), 0),
  };
}

// An IDE can have other JVMs (for example Maven). Attribute only the PID whose
// files and command line were verified, including its launcher before exec.
export function serverUsage(lines, pid) {
  const samples = lines.filter(row => row.type === 'sample');
  const times = samples.map(row => ({ tMs: row.tMs, process: row.list.find(p => p.pid === pid) }));
  const java = times.filter(row => row.process?.name === 'java');
  const tail = times.filter(row => row.tMs >= (duration - 30) * 1000);
  if (!java.length || !tail.length || !times.at(-1)?.process) throw Error('Missing verified JVM samples');
  return {
    javaFirstSeenMs: java[0].tMs,
    tailFootprint: median(tail.map(row => row.process?.footprint ?? 0)),
    cpuSeconds: times.at(-1).process.cpuUs / 1000000,
  };
}

// Check the files actually mapped by this launch's JVM, including editors with
// multiple Java processes. The workspace log records the server-side handshake.
function verifyServer(lines, home, record) {
  const samples = lines.filter(row => row.type === 'sample');
  const servers = [];
  for (const { pid, name } of samples.at(-1).list) {
    if (name !== 'java') continue;
    const ps = spawnSync('ps', ['-ww', '-p', String(pid), '-o', 'command='], { encoding: 'utf8' });
    if (ps.status === 1 && !ps.stdout.trim()) continue;
    if (ps.status !== 0) throw Error('Could not verify sampled JVM ' + pid);
    const command = ps.stdout.trim();
    if (!command.includes('org.eclipse.equinox.launcher') || !command.includes(home)) continue;
    const files = run('/usr/sbin/lsof', ['-Fn', '-p', String(pid)]).split('\n').filter(s => s.startsWith('n/')).map(s => s.slice(1));
    const core = files.find(file => /\/org\.eclipse\.jdt\.ls\.core_[^/]+\.jar$/.test(file));
    const jvm = files.find(file => file.endsWith('/libjvm.dylib'));
    const lombok = files.find(file => /\/lombok(?:-[\d.]+)?\.jar$/.test(file));
    const data = command.match(/ -data (.+?)(?= -|$)/)?.[1];
    const log = data && path.join(data, '.metadata/.log');
    const contents = log?.startsWith(home + '/') && fs.existsSync(log) ? fs.readFileSync(log, 'utf8') : '';
    const observed = { core: core && digest(core), jvm: jvm && digest(jvm), lombok: lombok && digest(lombok) };
    const heap = [...command.matchAll(/-Xmx(\d+[mMgG])/g)].at(-1)?.[1];
    servers.push({ observed, heap, ...importStatus(contents, record.start), ...serverUsage(samples, pid),
      processFirstSeenMs: samples.find(row => row.list.some(entry => entry.pid === pid)).tMs });
  }
  record.servers = servers;
  checkServer(servers);
}

function checkServer(servers) {
  if (servers?.length !== 1 || !isDeepStrictEqual(servers[0].observed, pinned) || !/^(2g|2048m)$/i.test(servers[0].heap)) {
    throw Error('Expected one verified JDT LS 1.61.0, JDK 25, Lombok 1.18.46 and a 2 GiB heap limit');
  }
  const [server] = servers;
  if (!Number.isFinite(server.initializedMs) || server.initializedMs <= 0 || !server.importingMaven || server.projectsReported !== 65) {
    throw Error('Missing JDT LS initialization or Nacos Maven import evidence');
  }
}

// Compile against the installed IDE, without writing into its signed bundle.
function buildIdeaPlugin(app, out, probe) {
  const contents = path.join(app, 'Contents');
  const classes = path.join(out, 'classes');
  const jar = path.join(out, 'benchmark.jar');
  const entry = probe ? 'NativeJavaProbe' : 'JavaServer';
  const extension = probe ? 'postStartupActivity' : 'platform.lsp.serverSupportProvider';
  const dependency = probe ? 'com.intellij.java' : 'com.intellij.modules.lsp';
  fs.mkdirSync(path.join(classes, 'META-INF'), { recursive: true });
  fs.writeFileSync(path.join(classes, 'META-INF/plugin.xml'), [
    '<idea-plugin>',
    '  <id>benchmark.' + (probe ? 'native.java' : 'shared.java') + '</id>',
    '  <name>' + (probe ? 'Benchmark Native Java' : 'Benchmark Java LSP') + '</name>',
    '  <version>1.0</version>', '  <vendor>Benchmark</vendor>',
    '  <depends>com.intellij.modules.platform</depends>',
    '  <depends>' + dependency + '</depends>',
    '  <extensions defaultExtensionNs="com.intellij">',
    '    <' + extension + ' implementation="benchmark.' + entry + '"/>',
    '  </extensions>', '</idea-plugin>', '',
  ].join('\n'));
  const libs = [path.join(contents, 'lib/*'), path.join(contents, 'plugins/java/lib/*')];
  run(path.join(contents, 'jbr/Contents/Home/bin/javac'), [
    '-proc:none', '-classpath', libs.join(path.delimiter), '-d', classes, path.join(import.meta.dirname, entry + '.java'),
  ]);
  run('jar', ['cf', jar, '-C', classes, '.']);
  return jar;
}

function configureIdea(home, project, jdk) {
  const url = jdk.replaceAll('&', '&amp;').replaceAll('"', '&quot;').replaceAll('<', '&lt;');
  const modules = run(path.join(jdk, 'bin', 'java'), ['--list-modules']).split('\n').map(line => line.split('@')[0]);
  const roots = modules.map(name => '<root url="jrt://' + url + '!/' + name + '" type="simple" />').join('\n');
  fs.writeFileSync(path.join(home, 'config/options/jdk.table.xml'),
    '<application><component name="ProjectJdkTable"><jdk version="2">' +
    '<name value="21"/><type value="JavaSDK"/><version value="21"/><homePath value="' + url + '"/>' +
    '<roots><classPath><root type="composite">' + roots + '</root></classPath></roots></jdk></component></application>');
  const settings = path.join(project, '.idea');
  fs.mkdirSync(settings, { recursive: true });
  fs.writeFileSync(path.join(settings, 'misc.xml'), '<project version="4">' +
    '<component name="ProjectRootManager" version="2" project-jdk-name="21" project-jdk-type="JavaSDK"/>' +
    '<component name="MavenProjectsManager"><option name="originalFiles"><list>' +
    '<option value="$PROJECT_DIR$/pom.xml"/></list></option></component></project>');
  fs.writeFileSync(path.join(settings, 'vcs.xml'), '<project version="4"><component name="VcsDirectoryMappings">' +
    '<mapping directory="$PROJECT_DIR$" vcs="Git"/></component></project>');
}

export function wincConfig(home, project, tools) {
  const settings = { java: { import: { maven: { enabled: true } } } };
  const server = {
    command: tools.jdtls_launcher,
    args: ['-data', path.join(home, 'state'), '-configuration', path.join(home, 'config'),
      '--jvm-arg=-Xmx2G', '--jvm-arg=-Duser.home=' + home, '--jvm-arg=-javaagent:' + tools.lombok],
    env: { JAVA_HOME: tools.java_home, HOME: home },
  };
  const initializationOptions = { settings, workspaceFolders: [pathToFileURL(project).href] };
  return {
    git: { enabled: true },
    lsp: {
      enabled: true, autoStart: true, initializeTimeout: 120,
      commands: { java: server }, servers: { jdtls: { settings, initializationOptions } },
    },
  };
}

export function litheProfiles(order, options) {
  const profiles = {};
  for (const profile of ['full', 'lite']) {
    if (!order.includes(profile)) continue;
    const fingerprint = options[profile + '-profile'];
    if (typeof fingerprint !== 'string' || !/^[a-f0-9]{64}$/.test(fingerprint)) {
      throw Error('Specify --' + profile + '-profile with the expected profile fingerprint');
    }
    profiles[profile] = fingerprint;
  }
  if (profiles.full && profiles.full === profiles.lite) throw Error('Use distinct fingerprints for full and lite');
  if (Object.keys(profiles).length && !options['prepare-lithe']) throw Error('Specify --prepare-lithe with the profile provider script');
  return profiles;
}

// A separately maintained provider prepares a fresh profile. The benchmark
// receives a receipt only. It never copies or inspects installed plugins.
export function prepareLitheProfile(provider, profile, home, expected) {
  const receipt = JSON.parse(run(process.execPath, [path.resolve(provider), profile, home]));
  if (!isDeepStrictEqual(receipt, { profile, fingerprint: expected })) {
    throw Error('Lithe profile does not match the requested configuration for ' + profile);
  }
}

export function sameLitheProfiles(results, expected) {
  return isDeepStrictEqual(results.profileFingerprints ?? {}, expected);
}

function prepare(id, home, project, templates, matched, legacy, plugin, provider, fingerprint) {
  const editor = editors[id];
  const file = path.join(project, sourceFile);
  const support = path.join(home, 'Library', 'Application Support');
  fs.mkdirSync(support, { recursive: true });
  const env = { HOME: home, CFFIXED_USER_HOME: home, JAVA_HOME: run('/usr/libexec/java_home', ['-v', '21']) };
  const tools = !legacy && usesSharedServer(id) && id !== 'full'
    ? JSON.parse(fs.readFileSync(path.join(templates, 'shared.json'))) : null;
  fs.mkdirSync(path.join(home, '.m2'));
  run('cp', ['-cR', path.join(templates, 'repository'), path.join(home, '.m2')]);
  // Every launch gets an independent copy of a clean, preconfigured profile. No
  // workspace, index, or project history is brought across from the last launch.
  if (id === 'zed') run('ditto', [path.join(templates, id), home]);
  if (editor === IDES.lithe) {
    const config = path.join(support, 'Lithe Desktop');
    prepareLitheProfile(provider, id, home, fingerprint);
    const geometry = matched ? { windowWidth: 1920, windowHeight: 1088 } : {};
    writeJson(path.join(config, 'settings.json'), { updatesManual: true, ...geometry });
    writeJson(path.join(config, 'toolchains', 'global.json'), { version: 1, tools: {}, trustedWorkspaces: [project] });
    writeJson(path.join(config, 'editor-sessions.json'), {
      [project]: { savedAt: new Date().toISOString(), layout: { group: 'editor:1' }, focused: 'editor:1',
        groups: [{ id: 'editor:1', files: [{ path: sourceFile, line: 0, column: 0 }], selected: sourceFile }] },
    });
    return { env, args: [project] };
  }
  if (editor === intellij) {
    IDES.goland.prepare(home, { product: 'IntelliJIdea', launcher: 'idea' });
    if (!legacy) configureIdea(home, project, env.JAVA_HOME);
    if (plugin) {
      const lib = path.join(home, 'plugins/benchmark/lib');
      fs.mkdirSync(lib, { recursive: true });
      fs.copyFileSync(plugin, path.join(lib, 'benchmark.jar'));
    }
    if (plugin && id === 'native') {
      env.BENCH_SOURCE = sourceFile;
      env.BENCH_RESULT = path.join(home, 'result.json');
    }
    if (!legacy && id === 'idea') {
      env.BENCH_JDTLS = tools.jdtls_launcher;
      env.BENCH_JDK = tools.java_home;
      env.BENCH_LOMBOK = tools.lombok;
      env.BENCH_PROFILE = home;
    }
    return { env: { ...env, IDEA_PROPERTIES: path.join(home, 'idea.properties') }, args: [project, file] };
  }
  if (id === 'zed') {
    const extension = fs.readFileSync(path.join(home, 'data/extensions/installed/java/extension.toml'), 'utf8');
    if (!/^version\s*=\s*"6\.8\.30"$/m.test(extension)) throw Error('Expected Zed Java 6.8.30');
    editor.prepare(home);
    // Zed Java's custom launcher path bypasses the extension's heap settings.
    const launcher = path.join(home, 'jdtls');
    if (!legacy) {
      fs.writeFileSync(launcher, [
        '#!/usr/bin/python3', 'import os, sys',
        'exe = ' + JSON.stringify(tools.jdtls_launcher),
        'args = ' + JSON.stringify(['--jvm-arg=-Xmx2G', '--jvm-arg=-Duser.home=' + home]),
        'os.execv(exe, [exe, *args, *sys.argv[1:]])', '',
      ].join('\n'), { mode: 0o755 });
    }
    const config = path.join(home, 'data', 'config', 'settings.json');
    const settings = JSON.parse(fs.readFileSync(config));
    settings.lsp = { jdtls: { settings: legacy ? JSON.parse(fs.readFileSync(path.join(templates, 'jdtls.json'))) : {
      java_home: tools.java_home, jdtls_launcher: launcher, lombok_jar: tools.lombok,
      max_memory: '2G', data_directory: path.join(home, 'state'), check_updates: 'never',
    } } };
    writeJson(config, settings);
    return { env, args: ['--user-data-dir', path.join(home, 'data'), project, file] };
  }
  if (id === 'openidea') {
    writeJson(path.join(support, 'ai.l0ng.openidea', 'project-trust.json'), { projects: [project], locations: [], restricted: [] });
    if (!legacy) {
      fs.writeFileSync(path.join(support, 'ai.l0ng.openidea/settings.toml'), [
        '[languageServers.java-analyzer]', 'enabled = false',
        '[languageServers.jdtls]', 'enabled = true', 'command = ' + JSON.stringify(tools.jdtls_launcher),
        '[languages.java]', 'jdk = ' + JSON.stringify(env.JAVA_HOME), 'jdtlsJdk = ' + JSON.stringify(tools.java_home),
        'jdtlsShared = true', 'jdtlsVmArgs = ' + JSON.stringify('-Xmx2G -Duser.home=' + home + ' -javaagent:' + tools.lombok),
      ].join('\n'));
    }
    return { env, args: [project] };
  }
  if (!legacy) {
    writeJson(path.join(support, 'winc/config.json'), wincConfig(home, project, tools));
    return { env, args: ['--new-instance', project, file] };
  }
  return { env, documents: [project, file] };
}

export function reduceLaunch(lines, seconds) {
  const root = lines.find(row => row.type === 'root');
  const samples = lines.filter(row => row.type === 'sample');
  if (!root || !samples.length || samples.at(-1).tMs < (seconds - 1) * 1000) throw Error('Incomplete sample window');
  const summary = summarize(samples, root.pid, seconds, 'nacos');
  if (summary.projectWindowMs === null) throw Error('No project title in sample window');
  return {
    samples: summary.samples, endMs: summary.endMs, projectWindowMs: summary.projectWindowMs,
    tailFootprint: summary.steadyFootprint, peakFootprint: summary.peakFootprint,
    tailCpuPercent: summary.idleCpuPercent, cpuSeconds: summary.cpuSecondsTotal,
    processesSeen: [...new Set(samples.flatMap(s => s.list.map(p => p.name)))].sort(),
  };
}

// Only the target token counts. An unrelated notification, caret blink, VCS spinner
// or the editor reporting a conflict cannot finish either measurement.
async function observe(driver, pid, token, legacy, change) {
  if (!legacy) await driver.send({ op: 'background' });
  await driver.send({ op: 'mark' });
  change();
  if (!legacy) await driver.send({ op: 'return', pid });
  const frame = await driver.send({ op: 'watch', pid, token, timeoutMs: 5000 });
  return frame.matched ? Math.round(frame.ms) : null;
}

async function interact(driver, pid, project, record, snapshot, legacy) {
  const window = await driver.send({ op: 'attach', pid, timeoutMs: 30000 });
  record.size = [window.w, window.h];
  if (snapshot) await driver.send({ op: 'snapshot', file: snapshot + '.png' });
  const visible = await driver.send({ op: 'watch', pid, token: 'nacosnamingservice', timeoutMs: 5000 });
  if (!visible.matched) throw Error('Java file not visible');
  const file = path.join(project, sourceFile);
  const original = fs.readFileSync(file, 'utf8');
  const git = (...args) => run('git', ['-C', project, ...args]);
  record.git = [];
  record.reload = [];
  for (const token of tokens) {
    const name = 'bench' + token;
    record.git.push(await observe(driver, pid, name, legacy, () => git('switch', '-q', name)));
    if (snapshot && token === tokens[0]) await driver.send({ op: 'snapshot', file: snapshot + '-git.png' });
  }
  for (const token of tokens) {
    const marker = 'sample' + token;
    // A folded license header can swallow an extra comment on line one.
    const changed = legacy ? '// ' + marker + '\n' + original : original.replace(/^package .+;$/m, '$& // ' + marker);
    if (changed === original) throw Error('Missing Java package statement');
    record.reload.push(await observe(driver, pid, marker, legacy, () => fs.writeFileSync(file, changed)));
    if (snapshot && token === tokens[0]) await driver.send({ op: 'snapshot', file: snapshot + '-edit.png' });
  }
  fs.writeFileSync(file, original);
}

async function readNativeProbe(record, pid, file) {
  const deadline = Date.parse(record.start) + 1200000;
  while (Date.now() < deadline) {
    if (fs.existsSync(file)) {
      record.probe = JSON.parse(fs.readFileSync(file, 'utf8'));
      if (record.probe.error) throw Error('IDEA probe failed: ' + record.probe.error);
      if (record.probe.rounds.length === 5) return;
    }
    if (!alive(pid)) throw Error('IDEA exited during native probe');
    await sleep(1000);
  }
  throw Error('IDEA did not return five rounds within 1200 seconds');
}

// IDEA's Maven process can keep downloading jars after the IDE closes. Its
// command line can omit the profile path, so track its direct Java children
// while the sampled IDE is still alive, before the OS reparents them.
function ideaJavaChildren(pid) {
  const processes = run('ps', ['-Axo', 'pid=,ppid=,comm=']);
  const children = [];
  for (const line of processes.split('\n')) {
    const match = line.trim().match(/^(\d+)\s+(\d+)\s+(.+)$/);
    if (match && Number(match[2]) === pid && path.basename(match[3]) === 'java') children.push(Number(match[1]));
  }
  return children;
}

async function measure({ id, app, out, round, project, home, launch, sampler, driver, pilot, seconds, legacy }) {
  const editor = editors[id];
  if (runningCopies(app, editor).length) throw Error('Close ' + editor.label + ' before benchmarking');
  const record = { id, round, load: os.loadavg(), version: bundleVersion(app) };
  const args = ['-n', '-a', app];
  for (const [key, value] of Object.entries(launch.env)) args.push('--env', key + '=' + value);
  args.push(...(launch.documents ?? ['--args', ...launch.args]));
  const raw = path.join(out, id + '-' + round);
  record.start = new Date().toISOString();
  const child = spawn(sampler, [
    '--exe', path.join(app, editor.executable), '--after', String(Date.parse(record.start) * 1000),
    '--interval', '500', '--fast-interval', '50', '--fast-until', '10', '--duration', String(seconds), '--find-timeout', '15',
  ], { stdio: ['ignore', 'pipe', 'inherit'], timeout: (seconds + 20) * 1000 });
  let buffer = '';
  child.stdout.setEncoding('utf8').on('data', chunk => { buffer += chunk; });
  const closed = once(child, 'close');
  let started = false;
  try {
    run('open', args);
    started = true;
    // IDEA may switch to README after import. OpenIDEA accepts only one path at launch.
    if (editor === intellij || id === 'openidea') {
      await sleep(8000);
      if (!runningCopies(app, editor).length) throw Error('Editor exited before file open');
      run('open', ['-a', app, path.join(project, sourceFile)]);
    }
    const [code] = await closed;
    fs.writeFileSync(raw + '.jsonl', buffer);
    const lines = buffer.trim().split('\n').filter(Boolean).map(line => JSON.parse(line));
    if (code !== 0) throw Error('Sampler exit ' + code);
    record.launch = reduceLaunch(lines, seconds);
    const { pid } = lines.find(row => row.type === 'root');
    log(id + ' ' + JSON.stringify(record.launch));
    if (!legacy && usesSharedServer(id)) verifyServer(lines, home, record);
    if (launch.env.BENCH_RESULT) {
      await readNativeProbe(record, pid, launch.env.BENCH_RESULT);
      const logText = fs.readFileSync(path.join(home, 'log/idea.log'), 'utf8');
      record.idea = {
        mavenImport: logText.includes('Importing Maven project using Workspace API'),
        mavenUpdateFinished: logText.includes('updateAllMavenProjects finished'),
        artifactResolutionExceptions: logText.match(/ArtifactResolutionException:/g)?.length ?? 0,
        externalAdapter: logText.includes('Benchmark Java LSP'),
      };
      summarizeNative([record]);
    } else {
      await interact(driver, pid, project, record, pilot ? raw : null, legacy);
    }
  } catch (error) {
    record.error = error.message;
    log(id + ' ' + error.message);
    const ideaLog = path.join(home, 'log/idea.log');
    if (legacy === false && pilot && fs.existsSync(ideaLog)) fs.copyFileSync(ideaLog, raw + '.log');
  } finally {
    child.kill();
    await closed;
    // A second application with the same executable can belong to the user.
    // Stop the sampled instance and its helpers, then sweep by unique work paths.
    const firstLine = buffer.indexOf('\n');
    const root = firstLine > 0 ? JSON.parse(buffer.slice(0, firstLine)) : null;
    if (started && root?.type === 'root' && runningCopies(app, editor).includes(root.pid)) {
      const { pid } = root;
      const children = editor === intellij ? ideaJavaChildren(pid) : [];
      record.forcedExit = await terminate(pid, [pid, ...children], 10);
    }
    record.swept = await sweep([home, project], []);
    fs.rmSync(path.join(home, 'config', 'idea.key'), { force: true });
    if (editor === IDES.lithe && record.launch) {
      const logs = path.join(home, 'Library', 'Logs', 'Lithe Desktop', 'sessions');
      const events = fs.globSync('*/lsp/*.log', { cwd: logs }).map(name => fs.readFileSync(path.join(logs, name), 'utf8')).join('\n');
      const initialized = events.match(/^(\S+) INFO .*event=lsp\.protocol\.initialized /m);
      record.lspInitializedMs = initialized ? Date.parse(initialized[1]) - Date.parse(record.start) : null;
    }
    writeJson(raw + '.json', record);
  }
  return record;
}

export function medianComplete(values, expected) {
  return values?.length === expected && values.every(Number.isFinite) ? median(values) : null;
}

function verifiedLaunch(row) {
  // A failed process inspection before the first interaction has no verified
  // launch. Keep it in the archive and require the retry to pass on its own.
  if (row.error && !row.servers && !row.git && !row.reload && row.retry) {
    checkServer(row.retry.servers);
    return row.retry;
  }
  checkServer(row.servers);
  if (row.retry) checkServer(row.retry.servers);
  return row;
}

export function summary(records, shared = false) {
  return Object.entries(Object.groupBy(records, row => row.id)).map(([id, rows]) => {
    const roundsSeen = new Set();
    const version = rows[0].version;
    for (const row of rows) {
      if (!Number.isInteger(row.round) || row.round < 0 || row.round >= rounds || roundsSeen.has(row.round)) {
        throw Error('Invalid or duplicate round for ' + id);
      }
      roundsSeen.add(row.round);
      for (const run of [row, row.retry].filter(Boolean)) {
        if (run.id !== id || run.round !== row.round || !isDeepStrictEqual(run.version, version)) {
          throw Error('Mixed editor, version or round for ' + id);
        }
        if (run.git?.length > tokens.length || run.reload?.length > tokens.length) throw Error('Extra samples for ' + id);
      }
    }
    const launches = shared && usesSharedServer(id) ? rows.map(verifiedLaunch) : rows;
    const launch = key => medianComplete(launches.map(row => row.launch?.[key]), rounds);
    const server = key => medianComplete(launches.map(row => row.servers?.[0]?.[key]), rounds);
    const interaction = key => {
      // A retry can complete a disrupted group, never replace a timeout or a slow launch.
      const values = rows.flatMap(row => {
        const samples = row[key] ?? [];
        return samples.concat((row.retry?.[key] ?? []).slice(samples.length));
      });
      return {
        observed: values.filter(Number.isFinite).length,
        attempts: values.length,
        medianMs: medianComplete(values, rounds * tokens.length),
      };
    };
    return {
      id, projectWindowMs: launch('projectWindowMs'), tailFootprint: launch('tailFootprint'),
      peakFootprint: launch('peakFootprint'), cpuSeconds: launch('cpuSeconds'),
      git: interaction('git'), reload: interaction('reload'),
      jdtInitializedMs: server('initializedMs'), jdtJavaMs: server('javaFirstSeenMs'),
      jdtTailFootprint: server('tailFootprint'), jdtCpuSeconds: server('cpuSeconds'),
      lspInitializedMs: medianComplete(launches.map(row => row.lspInitializedMs), rounds),
    };
  });
}

// Both stdio and IDEA must find the same Nacos declaration and distinct call sites.
export function validateLocations(op, actual) {
  const declaration = 'api/src/main/java/com/alibaba/nacos/api/naming/utils/NamingUtils.java';
  const expected = op === 'definition' ? [declaration + ':173'] : [
    declaration + ':219', sourceFile + ':181', sourceFile + ':240',
    ...[204, 215, 225, 236, 298, 325, 327].map(line => 'api/src/test/java/com/alibaba/nacos/api/naming/utils/NamingUtilsTest.java:' + line),
    ...[105, 130].map(line => 'naming/src/main/java/com/alibaba/nacos/naming/core/InstanceOperatorClientImpl.java:' + line),
    'naming/src/main/java/com/alibaba/nacos/naming/core/v2/service/impl/EphemeralClientOperationServiceImpl.java:58',
  ];
  return actual.length === expected.length && expected.every(location => actual.includes(location));
}

export function summarizeNative(records) {
  // Reuse the per-editor checks for mixed versions and duplicate launches.
  summary(records);
  const queries = [];
  for (const { id, probe, error, start, idea } of records) {
    if (id !== 'native' || error || probe?.error || probe?.sdk !== '21' || probe.rounds?.length !== 5) {
      throw Error('Incomplete IDEA native session');
    }
    if (!idea?.mavenImport || idea.externalAdapter !== false) throw Error('Unexpected native IDEA project setup');
    const first = [...probe.attempts, ...probe.rounds].find(sample => validateLocations('definition', [sample.target]));
    if (!Number.isFinite(Date.parse(start)) || !Number.isFinite(probe.firstCompleteSearch) ||
        first?.timestamp !== probe.firstDefinition || probe.firstDefinition < Date.parse(start) ||
        probe.firstCompleteSearch < probe.rounds[0].timestamp) throw Error('Invalid IDEA readiness timestamps');
    for (const query of probe.rounds) {
      if (!validateLocations('definition', [query.target]) || !validateLocations('references', query.sites)) {
        throw Error('Incorrect IDEA definition or references');
      }
      if (!(query.definitionMs > 0 && query.referencesMs > 0 && query.documentationMs > 0)) {
        throw Error('Missing IDEA query duration');
      }
      queries.push(query);
    }
  }
  const sinceLaunch = key => medianComplete(records.map(row => row.probe[key] - Date.parse(row.start)), rounds);
  const latency = key => medianComplete(queries.map(query => query[key]), rounds * 5);
  return {
    sessions: records.length,
    firstDefinitionMs: sinceLaunch('firstDefinition'), firstCompleteSearchMs: sinceLaunch('firstCompleteSearch'),
    firstReferencesMs: medianComplete(records.map(row => row.probe.rounds[0].referencesMs), rounds),
    definitionMs: latency('definitionMs'), referencesMs: latency('referencesMs'),
    documentationMs: queries.every(query => query.documented) ? latency('documentationMs') : null,
  };
}

async function main() {
  if (process.argv[2] === 'report') {
    const data = JSON.parse(fs.readFileSync(process.argv[3]));
    if (data.pilot !== false || data.revision !== revision || data.seconds !== duration) throw Error('Expected a formal Nacos run');
    for (const row of data.records) {
      checkBinary(row.id, data.binaries[row.id]);
    }
    const report = data.nativeProbe ? summarizeNative(data.records) : summary(data.records, data.legacy === false);
    console.log(JSON.stringify(report, null, 2));
    return;
  }
  const { values } = parseArgs({ options: {
    source: { type: 'string' }, templates: { type: 'string' }, out: { type: 'string' },
    ids: { type: 'string' }, pilot: { type: 'boolean' }, retry: { type: 'string' },
    'prepare-lithe': { type: 'string' }, 'full-profile': { type: 'string' }, 'lite-profile': { type: 'string' },
    matched: { type: 'boolean', default: false },
    legacy: { type: 'boolean', default: false },
    'native-probe': { type: 'boolean' },
  } });
  const { source, templates, out, ids, pilot, retry, matched, legacy, 'native-probe': nativeProbe } = values;
  if (!source || !templates || !out) throw Error('Required: --source NACOS --templates PROFILES --out NEW_DIRECTORY');
  if (run('git', ['-C', source, 'rev-parse', 'HEAD']) !== revision || run('git', ['-C', source, 'rev-parse', '--is-shallow-repository']) !== 'false') {
    throw Error('Expected Nacos 3.3.2 with full history');
  }
  if (nativeProbe && (ids || retry || legacy)) throw Error('Run --native-probe separately from desktop interactions');
  const defaults = Object.keys(editors).filter(id => !legacy || id !== 'native');
  const order = nativeProbe ? ['native'] : ids?.split(',') ?? defaults;
  if (legacy && order.includes('native')) throw Error('The native IDEA control needs the configured project SDK');
  if (new Set(order).size !== order.length) throw Error('Duplicate editor');
  const profileFingerprints = litheProfiles(order, values);
  const apps = {};
  const binaries = {};
  for (const id of order) {
    const editor = editors[id];
    if (!editor) throw Error('Unknown editor ' + id);
    const app = findApp(editor === IDES.lithe ? 'lithe' : editor === intellij ? 'idea' : id, editor);
    const executable = path.join(app, editor.executable);
    const build = editor === IDES.lithe ? run('go', ['version', '-m', executable]) : '';
    binaries[id] = digest(executable);
    checkRelease(id, bundleVersion(app).short, build.match(/-tags=(\S+)/)?.[1].split(',') ?? [], binaries[id]);
    apps[id] = app;
  }
  const results = retry ? JSON.parse(fs.readFileSync(retry)) : {
    machine: machineInfo(), revision, binaries, profileFingerprints, seconds: duration, pilot: Boolean(pilot), matched, legacy, nativeProbe, records: [],
  };
  if (retry && (pilot || results.nativeProbe || results.pilot !== false || (results.legacy ?? true) !== legacy ||
      (results.matched ?? false) !== matched || results.revision !== revision || results.seconds !== duration ||
      !sameLitheProfiles(results, profileFingerprints) ||
      !isDeepStrictEqual(results.binaries, binaries) || !isDeepStrictEqual(results.machine, machineInfo()))) {
    throw Error('Retry requires the same formal run configuration');
  }
  fs.mkdirSync(out, { mode: 0o700 });
  const sampler = buildSampler(out);
  const driverBinary = nativeProbe ? null : buildDriver(out);
  const plugins = {};
  if (nativeProbe) plugins.native = buildIdeaPlugin(apps.native, out, true);
  if (apps.idea && !legacy) plugins.idea = buildIdeaPlugin(apps.idea, out, false);
  if (retry) writeJson(path.join(out, 'results.json'), results);
  for (let round = 0; round < (pilot ? 1 : rounds); round++) {
    const offset = Math.floor(round * order.length / rounds);
    for (const id of [...order.slice(offset), ...order.slice(0, offset)]) {
      const previous = results.records.find(row => row.id === id && row.round === round);
      if (retry && (!previous?.error || !previous.launch || previous.retry)) continue;
      const work = fs.mkdtempSync(path.join(os.homedir(), '.idebench-'));
      const project = path.join(work, 'nacos');
      const home = path.join(work, 'profile');
      let driver;
      try {
        if (driverBinary) driver = new Driver(driverBinary, legacy ? [] : ['--focus-window']);
        cloneProject(source, revision, project);
        run('git', ['-C', project, 'switch', '-qc', 'benchstart']);
        for (const token of tokens) run('git', ['-C', project, 'branch', 'bench' + token]);
        const launch = prepare(id, home, project, templates, matched, legacy, plugins[id], values['prepare-lithe'], profileFingerprints[id]);
        if (!pilot) await sleep(5000);
        log('Round ' + (round + 1) + ' ' + id);
        const record = await measure({ id, app: apps[id], out, round, project, home, launch, sampler, driver, pilot, seconds: results.seconds, legacy });
        if (retry) previous.retry = record;
        else results.records.push(record);
        writeJson(path.join(out, 'results.json'), results);
        if (nativeProbe) log('IDEA query rounds: ' + (record.probe?.rounds.length ?? 0));
        else log(JSON.stringify({ git: record.git, reload: record.reload }));
      } finally {
        driver?.close();
        fs.rmSync(work, { recursive: true, force: true, maxRetries: 10 });
      }
    }
  }
}

if (process.argv[1] && fs.realpathSync(process.argv[1]) === fileURLToPath(import.meta.url)) await main();
