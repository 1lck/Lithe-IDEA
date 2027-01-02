#!/usr/bin/env node
// Run on two clean, already checked-out PR endpoints. No desktop checkout, ref
// mutation, secret, write token or persistent runner is needed.
import { execFileSync, spawnSync } from 'node:child_process';
import { appendFileSync, closeSync, existsSync, mkdirSync, openSync, readFileSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { parseArgs } from 'node:util';
import { checks, historyTest, readSuite, rounds, scenarios } from './dependency-scenarios.mjs';
import { digest, files, report } from './dependency-report.mjs';

const coreScript = 'scripts/desktop/build-desktop-core.sh';
const read = file => readFileSync(file, 'utf8');
const shaPattern = /^[0-9a-f]{40}$/;
const suites = ['editor', 'workbench'];
export const terminal = 'module/terminal-motty';
const agentManager = 'module/agent-manager';
const markdown = 'module/markdown';
const git = (cwd, ...args) => execFileSync('git', args, { cwd, timeout: 30000, encoding: 'utf8' });

export function dependencyChanged(paths) {
  return paths.some(path => /^(?:desktop\/|module\/terminal-motty\/)?go\.(?:mod|sum|work(?:\.sum)?)$/.test(path) ||
    ['rust-toolchain.toml', coreScript, 'desktop/vendor/modules.txt'].includes(path));
}

export function effectiveModule(module, expectedPath) {
  const source = module.Replace ?? module;
  if (module.Path !== expectedPath || !source.Path || !source.Version || module.Error || source.Error) {
    throw new Error(`${expectedPath} is unresolved or replaced with an unpinned local directory`);
  }
  return `${source.Path}@${source.Version}`;
}

export function effectiveViva(module) {
  return effectiveModule(module, 'github.com/vivaui/viva');
}

export function optionalModule(root, env, path) {
  const result = spawnSync('go', ['-C', 'desktop', 'list', '-m', '-json', path], { cwd: root, env, encoding: 'utf8', timeout: 120000 });
  if (result.status !== 0) return '';
  return effectiveModule(JSON.parse(result.stdout.trim()), path);
}

// A release follows newer dependencies than the checkout pins, so its head is
// not clean and names the Core it ships.
export function revision(root, sha, { followed = false, core: shipped = '' } = {}) {
  if (git(root, 'rev-parse', 'HEAD').trim() !== sha ||
      (!followed && git(root, 'status', '--porcelain', '--untracked-files=normal').trim())) {
    throw new Error(`expected a clean checkout of ${sha}`);
  }
  const script = read(join(root, coreScript));
  const core = shipped || /^PINNED_CORE_REVISION="([a-f0-9]{40})"$/m.exec(script)?.[1];
  const repository = /^PINNED_CORE_REPOSITORY="([^"]+)"$/m.exec(script)?.[1];
  if (!core || !repository) throw new Error(`cannot resolve Core pin at ${sha}`);
  const work = ['desktop/go.work', 'go.work'].find(file => existsSync(join(root, file)));
  const env = { ...process.env, LITHE_CORE_REVISION: core, LITHE_CORE_RUST_DIR: '', LITHE_DESKTOP_CORE_PROFILE: 'release',
    LITHE_EDITOR_PERF_INTERACTIVE_THREAD: '0', LITHE_EDITOR_PERF_LARGE_BYTES: '10MiB', GOTOOLCHAIN: 'local',
    GOFLAGS: '', GOWORK: work ? join(root, work) : 'off', LC_ALL: 'C' };
  const tool = (name, ...args) => execFileSync(name, args, { cwd: root, env, encoding: 'utf8', timeout: 120000 }).trim();
  const go = tool('go', '-C', 'desktop', 'version');
  const rust = tool('rustc', '--version');
  const viva = effectiveViva(JSON.parse(tool('go', '-C', 'desktop', 'list', '-m', '-json', 'github.com/vivaui/viva')));
  const limn = optionalModule(root, env, 'github.com/ekesti/limn');
  // Native modules pin their own Viva, which can differ from the app's.
  const terminalViva = existsSync(join(root, terminal, 'go.mod'))
    ? effectiveViva(JSON.parse(tool('go', '-C', terminal, 'list', '-m', '-json', 'github.com/vivaui/viva'))) : '';
  const meta = { sha, core, repository, go, rust, viva, ...(terminalViva ? { terminalViva } : {}), ...(limn ? { limn } : {}), profile: 'release' };
  for (const suite of suites) meta[suite] = digest(read(join(root, 'desktop/benchmarks', `${suite}-budgets.json`)));
  return { root, env, meta };
}

export const topLevel = name => name.split('/')[0];

// The whole plan, or only the benchmarks named in `only` (top-level names, and
// 'history' for the peak RSS test).
export function commands(out, platform = process.platform, only = null) {
  if (!['linux', 'darwin'].includes(platform)) throw new Error('history RSS measurement requires Linux or macOS');
  const count = String(rounds);
  const names = suite => [...new Set(scenarios[suite].map(topLevel))].filter(name => !only || only.has(name));
  const pattern = suite => `^Benchmark(${names(suite).map(name => name.slice('Benchmark'.length)).join('|')})$`;
  const bench = (name, entry, ...options) => ({ name, cmd: `scripts/desktop/perf/${entry}-bench.sh`,
    args: ['run', '--count', count, '--bench', pattern(name), ...options, '--out', join(out, `${name}.txt`)], stdout: `${name}.log` });
  const cmd = 'scripts/desktop/desktop-go.sh';
  const packages = (name, where, ...list) => ({ name, cmd, stdout: `${name}.txt`,
    args: ['test', ...where, '-run', '^$', '-bench', pattern(name), '-benchmem', '-count', count, '-benchtime', '200ms',
      '-timeout', '30m', ...list] });
  const plan = [
    ...suites.map(name => bench(name, name)),
    bench('special', 'workbench'),
    bench('encoding', 'workbench', '--large-bytes', '64MiB', '--benchtime', '1x'),
    packages('modules', [], './internal/editorview', './internal/logwindow', './internal/core', './internal/editor/textmate',
      './internal/editor/syntax', './internal/settingswindow', './internal/nativeplugin'),
    // Its workspace adds this checkout's desktop packages, which the module's windows are drawn with.
    { ...packages('agentManager', ['-C', `../${agentManager}`], './internal/aiwindow', './internal/live'), work: `${agentManager}/go.work` },
    { ...packages('markdown', ['-C', `../${markdown}`, '-tags', 'dev,vivahead'], '.'), work: `${markdown}/go.work` },
    packages('terminal', ['-C', `../${terminal}`], './internal/term'),
  ].filter(({ name }) => names(name).length > 0);
  // -exec times the test process, not the compiler, linker or Core build.
  const history = Array.from({ length: !only || only.has('history') ? rounds : 0 }, (_, i) => ({ name: `history-${i + 1}`, cmd,
    stdout: `history-${i + 1}.txt`,
    args: ['test', '-v', '-count=1', '-timeout=2m', '-exec', `/usr/bin/time ${platform === 'darwin' ? '-l' : '-v'}`,
      '-run', `^${historyTest}$`, './internal/workbench'] }));
  const tests = { name: 'checks', cmd, args: ['test', '-json', '-count=1', '-timeout=5m', '-run', `^(${Object.values(checks).flat().join('|')})$`,
    ...Object.keys(checks).map(name => `./internal/${name}`)], stdout: 'checks.jsonl' };
  // A cached Core library lacks the source editor fixtures used by the project structure window.
  const fixtures = names('modules').includes('BenchmarkProjectStructure')
    ? [{ name: 'core-fixtures', cmd: coreScript, args: ['--checkout-only'], stdout: 'core-fixtures.log' }]
    : [];
  return [...(only ? [] : [tests]), ...fixtures, ...plan, ...history];
}

export function execute({ root, env }, dir, { name, cmd, args, stdout, work }) {
  console.log(`Running ${name}`);
  const output = openSync(join(dir, stdout), 'wx');
  const log = openSync(join(dir, `${name}.stderr`), 'wx');
  try {
    const result = spawnSync(join(root, cmd), args, { cwd: root, env: work ? { ...env, GOWORK: join(root, work) } : env, stdio: ['ignore', output, log] });
    if (result.error) throw result.error;
    if (result.status !== 0) throw new Error(`${name} failed (${result.signal || result.status}); see ${stdout} and ${name}.stderr`);
  } finally {
    closeSync(output);
    closeSync(log);
  }
}

// One broken suite must not hide what the others measured: run them all, then
// name every failure. The comparison still fails.
export function attempt(list, run) {
  return list.flatMap(command => {
    try {
      run(command);
      return [];
    } catch (error) {
      return [error.message];
    }
  });
}

function collect(side, dir) {
  mkdirSync(dir);
  const manifest = join(dir, 'revision.json');
  writeFileSync(manifest, JSON.stringify(side.meta, null, 2));
  const failed = attempt(commands(dir), command => execute(side, dir, command));
  if (failed.length) throw new Error(failed.join('\n'));
  if (git(side.root, 'diff', '--name-only', 'HEAD').trim()) throw new Error('tracked files changed during benchmarks');
  const hashes = Object.fromEntries(files.map(file => [file, digest(read(join(dir, file)))]));
  writeFileSync(manifest, JSON.stringify({ ...side.meta, files: hashes }, null, 2));
}

const lineBandScenarios = [
  'BenchmarkEditorViewPaint/line-bands/100KiB',
  'BenchmarkEditorViewPaint/line-bands/10MiB',
  'BenchmarkEditorViewType/line-bands/100KiB',
  'BenchmarkEditorViewType/line-bands/10MiB',
];

// PR #3710 added line-bands paint/type benchmarks to editorview/perf_bench_test.go
// before registering them in dependency-scenarios.mjs. Require them on any base
// checkout that already defines them, without relaxing validation when absent.
export function reconcileBaseScenarios(baseRoot, baseScenarios) {
  const editor = baseScenarios.editor ?? [];
  if (editor.includes(lineBandScenarios[0])) return baseScenarios;
  const benchFile = join(baseRoot, 'desktop/internal/editorview/perf_bench_test.go');
  if (!existsSync(benchFile) || !read(benchFile).includes('name: "line-bands"')) return baseScenarios;
  return { ...baseScenarios, editor: [...editor, ...lineBandScenarios] };
}

async function run(options) {
  const out = resolve(options.out);
  mkdirSync(out, { recursive: false }); // Never mix with a previous attempt.
  try {
    const base = revision(resolve(options.base), options['base-sha']);
    const head = revision(resolve(options.head), options['head-sha']);
    // A PR may introduce a command and its benchmark together. The clean base
    // checkout defines what must have run there, independently of the samples.
    const { scenarios: rawBaseScenarios } = await import(pathToFileURL(join(base.root, 'scripts/desktop/perf/dependency-scenarios.mjs')));
    const baseScenarios = reconcileBaseScenarios(base.root, rawBaseScenarios);
    for (const [suite, names] of Object.entries(baseScenarios)) {
      for (const name of names) {
        if (!scenarios[suite]?.includes(name)) throw new Error(`removed benchmark: ${name}`);
      }
    }
    for (const side of [base, head]) side.meta.machine = options.machine;
    for (const suite of suites) {
      const name = `${suite}-budgets.json`;
      writeFileSync(join(out, name), read(join(base.root, 'desktop/benchmarks', name)));
      if (base.meta[suite] !== head.meta[suite]) throw new Error(`change ${name} separately from dependencies`);
    }
    const failed = attempt([['base', base], ['head', head]], ([name, side]) => {
      try {
        collect(side, join(out, name));
      } catch (error) {
        throw new Error(`${name}: ${error.message}`);
      }
    });
    if (failed.length) throw new Error(failed.join('\n'));
    for (const suite of suites) {
      execute(head, out, { name: `${suite}-compare`, cmd: `scripts/desktop/perf/${suite}-bench.sh`,
        args: ['compare', join(out, 'base', `${suite}.txt`), join(out, 'head', `${suite}.txt`)], stdout: `${suite}-compare.md` });
    }
    const result = report(out, { base: base.meta, head: head.meta, baseScenarios }, options);
    writeFileSync(join(out, 'report.md'), result.markdown);
    console.log(`Deterministic regressions: ${result.failures.length}; review: ${result.reviews.length}`);
    if (result.reviews.length) console.log('::warning::Repeat flagged scenarios on an idle reference machine and document the review before merging.');
    if (result.failures.length) process.exitCode = 1;
  } catch (error) {
    writeFileSync(join(out, 'failure.txt'), `${options['base-sha']} → ${options['head-sha']}\n${error.message}\n`);
    throw error;
  }
}

export function main([command, ...args]) {
  const flags = ['base-sha', 'head-sha', 'base', 'head', 'out', 'machine', 'release', 'fixed'];
  const { values } = parseArgs({ args, options: Object.fromEntries(flags.map(key => [key, { type: 'string' }])) });
  if (command === 'check-raw' && values.out) {
    for (const key of Object.keys(scenarios)) {
      const parsed = readSuite(key, read(join(values.out, `${key}.txt`)));
      console.log(`${key}: ${parsed.results.size} × ${rounds}`);
    }
    return;
  }
  const base = values['base-sha'], head = values['head-sha'];
  if (!shaPattern.test(base) || !shaPattern.test(head)) throw new Error('supply --base-sha and --head-sha (full SHA)');
  if (command === 'detect') {
    const paths = git(process.cwd(), 'diff', '--name-only', '-z', '--no-renames', base, head, '--').split('\0');
    const selected = dependencyChanged(paths);
    console.log(`dependency_perf=${selected}`);
    if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `dependency_perf=${selected}\n`);
    return;
  }
  if (command !== 'run' || !values.base || !values.head || !values.out || !values.machine) {
    throw new Error('run requires --base DIR --head DIR --machine LABEL --out NEW_DIR');
  }
  return run(values);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) await main(process.argv.slice(2));
