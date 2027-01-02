import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { attempt, commands, dependencyChanged, effectiveModule, effectiveViva, reconcileBaseScenarios } from './dependency-bench.mjs';
import { checks, historyRSS, historyTest, readSuite, scenarios, validateChecks } from './dependency-scenarios.mjs';
import { digest, files, report } from './dependency-report.mjs';

const root = fileURLToPath(new URL('../../../', import.meta.url));
const pass = Object.entries(checks).flatMap(([pkg, tests]) => tests.map(Test =>
  JSON.stringify({ Package: `desktop/internal/${pkg}`, Action: 'pass', Test }))).join('\n');
const history = `--- PASS: ${historyTest} (0.03s)\nMaximum resident set size (kbytes): 5000\n`;
const header = 'goos: linux\ngoarch: amd64\ncpu: Apple M4\n';
function sample(name, ns = 100, allocs = 0) {
  let extra = '';
  if (name.startsWith('BenchmarkEditorViewMemory/')) extra += ' 4096 retained-B 0.1 retained/text-byte';
  if (name.includes('/history-')) extra += ' -3 edit-delta-B/doc';
  if (name.includes('/history-close-multiple-')) extra += ' -25 after-close-B';
  if (name.startsWith('BenchmarkEditorViewMinimapEdit/')) extra += ' 373 minimap-rows/op 320000 minimap-px/op';
  if (name.startsWith('BenchmarkWorkbenchTypeLayers/')) extra += ' 20 dispatch-ns/op 70 paint-ns/op 10 publish-ns/op 1 paints/op 0.9 late-paints/op 60 late-ns/op 150 p95-ns';
  if (name.startsWith('BenchmarkGitLogAppend100/Page/')) extra += ' 80 publish-ns/op';
  if (name.startsWith('BenchmarkLargeDocumentWindow/')) extra += ' 150 p99-ns 220 worst-ns';
  if (name.startsWith('BenchmarkLargeDocumentEncoding/') || name.startsWith('BenchmarkCoreToggleLineComment/') ||
      name.startsWith('BenchmarkOutputEncodingBridge/')) extra += ' 320 MB/s';
  if (name === 'BenchmarkSettingsInstalledIconReopen') extra += ' 0 icon-reads/op';
  if (name === 'BenchmarkTokenizeJava') extra += ' 12000 ns/line';
  return `${name}-8 1 ${ns} ns/op${extra} ${allocs * 8} B/op ${allocs} allocs/op\n`;
}
function raw(key, ns, omit) {
  return header + scenarios[key].filter(name => name !== omit).map(name => sample(name, ns).repeat(6)).join('') + 'PASS\n';
}

function fixture(t, omit = {}) {
  const dir = mkdtempSync(join(root, '.dependency-test-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const budgets = {};
  for (const key of ['editor', 'workbench']) {
    const file = `${key}-budgets.json`;
    const text = readFileSync(join(root, 'desktop/benchmarks', file), 'utf8');
    budgets[key] = digest(text);
    writeFileSync(join(dir, file), text);
    writeFileSync(join(dir, `${key}-compare.md`), 'Base machine: Apple M4\nSummary:');
  }
  function side(label, letter, ns) {
    const path = join(dir, label);
    mkdirSync(path);
    const meta = { sha: letter.repeat(40), core: 'd'.repeat(40), repository: 'core', viva: `viva@${letter}`, terminalViva: `viva@${letter}`,
      limn: `github.com/ekesti/limn@v0.9.${letter}`,
      profile: 'release', machine: 'fixture', go: 'go1', rust: 'rust1', ...budgets };
    const hashes = {};
    for (const file of files) {
      const text = file === 'checks.jsonl' ? pass : file.startsWith('history-') ? history : raw(file.split('.')[0], ns, omit[label]);
      writeFileSync(join(path, file), text);
      hashes[file] = digest(text);
    }
    writeFileSync(join(path, 'revision.json'), JSON.stringify({ ...meta, files: hashes }));
    return meta;
  }
  const expected = { base: side('base', 'a', 1100), head: side('head', 'b', 1200) };
  return { dir, expected, side };
}

test('dependency-only changes include replace, workspace and Core; effective version follows Go resolution', () => {
  for (const path of ['desktop/go.mod', 'desktop/go.sum', 'desktop/go.work', 'desktop/go.work.sum', 'go.work', 'go.work.sum',
    'module/terminal-motty/go.mod', 'module/terminal-motty/go.sum', 'scripts/desktop/build-desktop-core.sh', 'rust-toolchain.toml']) assert.ok(dependencyChanged([path]), path);
  assert.equal(dependencyChanged(['desktop/internal/workbench/root.go', 'module/terminal-motty/tests/go.mod', 'module/dependencies/go.mod', 'docs/ci-builds.md']), false);
  const mod = { Path: 'github.com/vivaui/viva', Version: 'v1.0.1' };
  assert.equal(effectiveViva(mod), `${mod.Path}@v1.0.1`);
  assert.equal(effectiveViva({ ...mod, Replace: { Path: 'fork/viva', Version: 'v1.0.0' } }), 'fork/viva@v1.0.0');
  assert.throws(() => effectiveViva({ ...mod, Replace: { Path: '../viva' } }), /unpinned/);
  assert.equal(effectiveModule({ Path: 'github.com/ekesti/limn', Version: 'v0.9.0' }, 'github.com/ekesti/limn'), 'github.com/ekesti/limn@v0.9.0');
  assert.throws(() => effectiveModule({ Path: 'github.com/ekesti/limn', Replace: { Path: '../limn' } }, 'github.com/ekesti/limn'), /unpinned/);
});

test('the workbench runner selects the packages defining all required workbench benchmarks', { timeout: 5000 }, () => {
  const script = readFileSync(join(root, 'scripts/desktop/perf/workbench-bench.sh'), 'utf8');
  const packages = script.match(/^\s*PERF_PACKAGES=\(([^)]+)\)/m)?.[1].trim().split(/\s+/);
  assert.ok(packages, 'missing workbench package list');
  const missing = new Set(scenarios.workbench.map(name => name.split('/')[0]));
  for (const pkg of packages) {
    const dir = join(root, 'desktop', pkg);
    for (const file of readdirSync(dir).filter(name => name.endsWith('_test.go'))) {
      const source = readFileSync(join(dir, file), 'utf8');
      for (const [, name] of source.matchAll(/^func (BenchmarkWorkbench\w+)\(/gm)) missing.delete(name);
    }
  }
  assert.deepEqual([...missing], []);
});

test('plan selects both original entries, Git and Chrome, 64MiB x 1, deterministic tests and six isolated RSS samples', () => {
  const plan = commands('out', 'linux');
  for (const suite of Object.keys(scenarios)) {
    const command = plan.find(item => item.name === suite);
    if (['modules', 'agentManager', 'markdown', 'terminal'].includes(suite)) {
      assert.match(command.cmd, /desktop-go\.sh$/);
      const regex = new RegExp(command.args[command.args.indexOf('-bench') + 1]);
      for (const name of scenarios[suite]) assert.match(name.split('/')[0], regex);
      assert.equal(command.args[command.args.indexOf('-count') + 1], '6');
      continue;
    }
    assert.deepEqual(command.args.slice(0, 3), ['run', '--count', '6']);
    assert.match(command.cmd, suite === 'editor' ? /editor-bench.sh$/ : /workbench-bench.sh$/);
  }
  const special = plan.find(item => item.name === 'special');
  const regex = new RegExp(special.args[special.args.indexOf('--bench') + 1]);
  for (const name of scenarios.special) assert.match(name.split('/')[0], regex);
  assert.match(plan.find(item => item.name === 'encoding').args.join(' '), /LargeDocumentEncoding\)\$ --large-bytes 64MiB --benchtime 1x/);
  assert.equal(plan.filter(item => item.name.startsWith('history-')).length, 6);
  for (const name of ['TestWheelFollowsFrameTime', 'TestWheelStopsAtBounds', 'TestWheelMotionDoesNotAllocate',
    'TestLogViewportPrefetchesAheadOfFastScroll', 'TestChromeTooltipSteadyPaint', 'TestFindDoesNotAllocateDuringPaint']) {
    assert.ok(plan[0].args.join(' ').includes(name));
  }
  validateChecks(pass);
  assert.throws(() => validateChecks(pass.split('\n').slice(1).join('\n')), /TestWheelFollowsFrameTime/);
  assert.throws(() => validateChecks(pass.replace('pass', 'skip')), /skip/);
  assert.throws(() => validateChecks(pass.replace('pass', 'fail')), /fail/);
  assert.equal(historyRSS(history, 'linux'), 5120000);
  assert.equal(historyRSS(`--- PASS: ${historyTest} (0s)\n  5120000  maximum resident set size`, 'darwin'), 5120000);
  assert.throws(() => historyRSS(history.replace('PASS', 'SKIP'), 'linux'), /RSS/);
});

test('project structure prepares pinned Core fixtures even with a cached library', () => {
  for (const only of [null, new Set(['BenchmarkProjectStructure'])]) {
    const plan = commands('out', 'linux', only);
    const prep = plan.findIndex(item => item.name === 'core-fixtures');
    assert.ok(prep >= 0 && prep < plan.findIndex(item => item.name === 'modules'));
    assert.equal(plan[prep].cmd, 'scripts/desktop/build-desktop-core.sh');
    assert.deepEqual(plan[prep].args, ['--checkout-only']);
  }
  const unrelated = commands('out', 'linux', new Set(['BenchmarkCoreCommand']));
  assert.deepEqual(unrelated.map(item => item.name), ['modules']);
});

test('a failed suite is reported and the rest still run', () => {
  const ran = [];
  const failed = attempt(['a', 'b', 'c'], name => {
    ran.push(name);
    if (name !== 'b') throw new Error(`${name} failed`);
  });
  assert.deepEqual(ran, ['a', 'b', 'c']);
  assert.deepEqual(failed, ['a failed', 'c failed']);
});

test('requires the whole matrix, every metric and exactly six rows including when sub-benchmark failure is followed by PASS', () => {
  assert.deepEqual(Object.values(scenarios).map(list => list.length), [193, 36, 50, 9, 103, 6, 3, 34]);
  for (const [key, names] of Object.entries(scenarios)) {
    const text = raw(key, 100);
    assert.equal(readSuite(key, text).results.size, names.length);
    assert.throws(() => readSuite(key, raw(key, 100, names.at(-1))), /missing scenarios/);
    assert.throws(() => readSuite(key, text.replace(sample(names[0]), '')), /5\/6/);
    assert.throws(() => readSuite(key, text + sample(names[0])), /7\/6/);
    assert.throws(() => readSuite(key, text.replace(' 0 B/op', '')), /missing B\/op/);
    assert.throws(() => readSuite(key, text + `--- FAIL: ${names[0]}\nPASS\n`), /failures/);
  }
  assert.throws(() => readSuite('editor', raw('editor').replace(' -25 after-close-B', '')), /after-close-B/);
  assert.throws(() => readSuite('editor', raw('editor').replace(' 320000 minimap-px/op', '')), /minimap-px/);
  assert.throws(() => readSuite('workbench', raw('workbench').replace(' 150 p95-ns', '')), /p95-ns/);
  assert.throws(() => readSuite('special', raw('special').replace(' 80 publish-ns/op', '')), /publish-ns/);
  assert.throws(() => readSuite('special', raw('special').replace(' 220 worst-ns', '')), /worst-ns/);
  assert.throws(() => readSuite('modules', raw('modules').replace(' 320 MB/s', '')), /MB\/s/);
  assert.throws(() => readSuite('modules', raw('modules').replace(' 0 icon-reads/op', '')), /icon-reads/);
  assert.throws(() => readSuite('modules', raw('modules').replace(' 12000 ns/line', '')), /ns\/line/);
  assert.throws(() => readSuite('encoding', raw('encoding').replaceAll('64MiB', '10MiB')), /missing scenarios/);
  assert.throws(() => readSuite('encoding', raw('encoding').replace('-8 1 ', '-8 2 ')), /iteration/);
});

test('a new benchmark needs six head samples and no invented base result', t => {
  const added = 'BenchmarkCoreCommand/MarkdownEditPlan';
  const { dir, expected } = fixture(t, { base: added });
  assert.throws(() => report(dir, expected), /missing scenarios/);
  const baseScenarios = { ...scenarios, modules: scenarios.modules.filter(name => name !== added) };
  const { markdown } = report(dir, { ...expected, baseScenarios });
  assert.match(markdown, /MarkdownEditPlan\|— → 6\|.*新增场景/);
  const missing = fixture(t, { base: added, head: added });
  assert.throws(() => report(missing.dir, { ...missing.expected, baseScenarios }), /missing scenarios/);
});

test('an older checkout already has live editing but lacks the new thumbnail benchmark', t => {
  const { dir, expected } = fixture(t, { base: 'BenchmarkMarkdownImageThumbnail' });
  const baseScenarios = { ...scenarios };
  delete baseScenarios.markdown;
  const { markdown } = report(dir, { ...expected, baseScenarios });
  assert.match(markdown, /MarkdownImageThumbnail\|— → 6\|.*新增场景/);
});

test('reconcileBaseScenarios requires line-bands only when the base checkout defines them', t => {
  const dir = mkdtempSync(join(root, '.dependency-base-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const withoutBands = { ...scenarios, editor: scenarios.editor.filter(name => !name.includes('/line-bands/')) };
  assert.equal(reconcileBaseScenarios(dir, withoutBands).editor.length, withoutBands.editor.length);
  mkdirSync(join(dir, 'desktop/internal/editorview'), { recursive: true });
  writeFileSync(join(dir, 'desktop/internal/editorview/perf_bench_test.go'), '{name: "line-bands", kind: editorperf.Go}\n');
  const reconciled = reconcileBaseScenarios(dir, withoutBands);
  assert.equal(reconciled.editor.length, withoutBands.editor.length + 4);
  assert.ok(reconciled.editor.includes('BenchmarkEditorViewPaint/line-bands/100KiB'));
  assert.ok(reconciled.editor.includes('BenchmarkEditorViewType/line-bands/10MiB'));
});

test('reports current revisions and long-term drift under budget; stale evidence and missing raw files fail closed', t => {
  const { dir, expected, side } = fixture(t);
  side('old', 'c', 1000);
  const result = report(dir, expected, { fixed: join(dir, 'old') });
  assert.equal(result.failures.length, 0);
  assert.ok(result.reviews.includes('fixed: BenchmarkWorkbenchStartup/welcome 明显变慢；需复核'));
  assert.ok(!result.reviews.some(item => item.includes('base: BenchmarkWorkbenchStartup')));
  assert.match(result.markdown, /1000 → 1200 \(\+200, 20%\)/);
  assert.match(result.markdown, /viva@a/);
  assert.match(result.markdown, /viva@b/);
  assert.match(result.markdown, /Limn `github\.com\/ekesti\/limn@v0\.9\.b`/);
  assert.match(result.markdown, /release: 未提供/);
  assert.match(result.markdown, /ns≤50000000/);
  assert.match(result.markdown, /history-close-multiple-minimap-on\/10MiB.*after-close-B/);
  for (const key of ['sha', 'viva', 'core']) {
    assert.throws(() => report(dir, { ...expected, head: { ...expected.head, [key]: 'stale' } }), /stale/);
  }
  writeFileSync(join(dir, 'head/special.txt'), 'changed');
  assert.throws(() => report(dir, expected), /changed special/);
  rmSync(join(dir, 'head/special.txt'));
  assert.throws(() => report(dir, expected), /ENOENT/);
});

test('one allocation in six fails, existing overruns stay separate from new overruns', t => {
  const { dir, expected } = fixture(t);
  for (const side of ['base', 'head']) {
    const path = join(dir, side, 'editor.txt');
    const name = 'BenchmarkEditorViewPaint/go/100KiB';
    let text = readFileSync(path, 'utf8').replaceAll(sample(name, side === 'head' ? 1200 : 1100), sample(name, 100000000));
    if (side === 'head') {
      text = text.replace(sample(name, 100000000), sample(name, 100000000, 1));
      text = text.replaceAll(sample('BenchmarkEditorViewPaint/java/100KiB', 1200), sample('BenchmarkEditorViewPaint/java/100KiB', 90000000));
    }
    writeFileSync(path, text);
    const file = join(dir, side, 'revision.json');
    const meta = JSON.parse(readFileSync(file));
    meta.files['editor.txt'] = digest(text);
    writeFileSync(file, JSON.stringify(meta));
  }
  const result = report(dir, expected);
  assert.deepEqual(result.failures, ['base: BenchmarkEditorViewPaint/go/100KiB']);
  assert.match(result.markdown, /零分配回归；已有超预算/);
  assert.match(result.markdown, /新增超预算；明显变慢/);
  rmSync(join(dir, 'workbench-compare.md'));
  assert.throws(() => report(dir, expected), /workbench-compare/);
});

test('CI-deterministic allocation spikes and memory-release leaks fail even without a reference CPU', t => {
  const { dir, expected } = fixture(t);
  // Simulate a hot-path allocation spike (100 -> 130 allocs/op, +30% and +30 >= 20) on workbench tree scroll,
  // and a memory-release leak (-25 -> 524288 after-close-B) on history-close-multiple.
  const wbName = 'BenchmarkWorkbenchTreeScroll/wheel/1000rows';
  const memName = 'BenchmarkEditorViewMemory/history-close-multiple-minimap-off/10MiB';
  for (const side of ['base', 'head']) {
    const wbPath = join(dir, side, 'workbench.txt');
    const allocs = side === 'base' ? 100 : 130;
    const wbText = readFileSync(wbPath, 'utf8').replaceAll(sample(wbName, side === 'base' ? 1100 : 1200), sample(wbName, 1100, allocs));
    writeFileSync(wbPath, wbText);
    const edPath = join(dir, side, 'editor.txt');
    let edText = readFileSync(edPath, 'utf8');
    if (side === 'head') {
      edText = edText.replaceAll(`${memName}-8 1 1200 ns/op 4096 retained-B 0.1 retained/text-byte -3 edit-delta-B/doc -25 after-close-B 0 B/op 0 allocs/op\n`,
        `${memName}-8 1 1200 ns/op 4096 retained-B 0.1 retained/text-byte -3 edit-delta-B/doc 524288 after-close-B 0 B/op 0 allocs/op\n`);
    }
    writeFileSync(edPath, edText);
    const metaPath = join(dir, side, 'revision.json');
    const meta = JSON.parse(readFileSync(metaPath));
    meta.files['workbench.txt'] = digest(wbText);
    meta.files['editor.txt'] = digest(edText);
    writeFileSync(metaPath, JSON.stringify(meta));
  }
  const result = report(dir, expected);
  assert.ok(result.failures.includes(`base: ${wbName}`), result.failures.join(', '));
  assert.ok(result.failures.includes(`base: ${memName}`), result.failures.join(', '));
  assert.match(result.markdown, /FAIL 分配次数大幅回归/);
  assert.match(result.markdown, /FAIL 内存释放退化/);
});

test('required read-only PR lane binds both SHAs, runs beside native lanes and archives failed runs', () => {
  const yaml = readFileSync(join(root, '.github/workflows/desktop-ci.yml'), 'utf8').replaceAll('\r\n', '\n');
  const job = yaml.split('\n  dependency-perf:\n')[1].split(/\n  [\w-]+:\n/)[0];
  const pins = yaml.split('\n  pins:\n')[1].split(/\n  [\w-]+:\n/)[0];
  assert.match(yaml, /\n  pull_request:\n/);
  assert.doesNotMatch(yaml, /\n  pull_request_target:|contents: write/);
  assert.match(yaml, /gate:\n.*\n    needs: \[[^\]]*dependency-perf/);
  assert.match(job, /^    needs: \[prepare, linux-test\]$/m);
  assert.doesNotMatch(pins, /dependency-bench/);
  assert.doesNotMatch(yaml.split('\n  macos:\n')[1].split(/\n  [\w-]+:\n/)[0], /dependency-perf/);
  assert.equal(job.match(/persist-credentials: false/g).length, 3);
  for (const side of ['base', 'head']) {
    assert.ok(job.includes(`ref: \${{ github.event.pull_request.${side}.sha }}`));
    assert.ok(job.includes(`release-\${{ steps.core.outputs.${side} }}`));
  }
  assert.match(job, /dependency-bench.mjs detect/);
  assert.match(job, /dependency-bench.mjs run/);
  assert.match(job, /if: always\(\).*\n        uses: actions\/upload-artifact/);
  assert.doesNotMatch(job, /self-hosted|secrets\.|continue-on-error|cache\/save/);
});
