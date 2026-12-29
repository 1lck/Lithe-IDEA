import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { commands } from './dependency-bench.mjs';
import { readAvailable, scenarios } from './dependency-scenarios.mjs';
import { allMoved, dependencyUpdates, render, source, withBaseDependencies } from './release-bench.mjs';

const root = fileURLToPath(new URL('../../../', import.meta.url));
const name = 'BenchmarkCoreCommand/GitDiff/2000lines';
const measured = (nsPerOp, allocsPerOp = 100, bytesPerOp = 1000) =>
  ({ results: new Map([[name, { nsPerOp, bytesPerOp, allocsPerOp, metrics: {} }]]), missing: [], errors: [] });

test('time, bytes and allocations are each reported past their threshold, in both directions', () => {
  const units = (a, b) => allMoved(a, b).map(({ unit, worse }) => `${unit} ${worse}`);
  assert.deepEqual(units(measured(1000), measured(1100)), []);
  assert.deepEqual(units(measured(1000), measured(1200)), ['ns/op true']);
  assert.deepEqual(units(measured(1200), measured(1000)), ['ns/op false']);
  assert.deepEqual(units(measured(1000, 100), measured(1000, 102)), ['allocs/op true']);
  assert.deepEqual(units(measured(1000, 100, 1000), measured(1000, 100, 1100)), ['B/op true']);
  assert.deepEqual(units(measured(1000, 0, 0), measured(1000, 1, 64)), ['B/op true', 'allocs/op true']);
});

test('a moved median is noise while the samples overlap', () => {
  const side = values => {
    const entry = measured(values[3]);
    entry.results.get(name).samplesOf = new Map([['ns/op', values]]);
    return entry;
  };
  const before = side([980, 990, 1000, 1010, 1020, 1900]);
  assert.equal(allMoved(before, side([1000, 1005, 1300, 1310, 1320, 1330])).length, 0);
  assert.equal(allMoved(before, side([1000, 1290, 1300, 1310, 1320, 1330])).length, 1);
});

test('a regression is traced to the code, the dependencies, both or neither step alone', () => {
  const change = { name, unit: 'ns/op', worse: true };
  const from = (a, b, c) => source(change, { updated: true, before: measured(a), mixed: measured(b), after: measured(c) });
  assert.equal(from(1000, 1500, 1500), '实现');
  assert.equal(from(1000, 1000, 1500), '依赖');
  assert.equal(from(1000, 1500, 2000), '实现和依赖');
  assert.equal(from(1000, 1120, 1240), '两者叠加');
  assert.equal(source(change, { updated: false }), '实现');
  const broken = { results: new Map(), missing: [name], errors: ['modules failed'] };
  assert.equal(source(change, { updated: true, before: measured(1000), mixed: broken, after: measured(1500) }), '无法拆分');
});

test('the head runs with the base dependencies and gets its own back, also after a failure', t => {
  const dir = mkdtempSync(join(tmpdir(), 'lithe-release-perf-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const side = label => {
    const at = join(dir, label);
    for (const file of ['desktop/go.mod', 'desktop/go.sum', '.artifacts/desktop/lithe-core/release/identity.txt']) {
      mkdirSync(dirname(join(at, file)), { recursive: true });
      writeFileSync(join(at, file), label);
    }
    return { root: at, env: { LITHE_CORE_REVISION: label }, meta: { core: label } };
  };
  const base = side('base'), head = side('head');
  const state = () => ['desktop/go.mod', '.artifacts/desktop/lithe-core/release/identity.txt'].map(file => readFileSync(join(head.root, file), 'utf8'));
  withBaseDependencies(base, head, mixed => {
    assert.equal(mixed.env.LITHE_CORE_REVISION, 'base');
    assert.deepEqual(state(), ['base', 'base']);
  });
  assert.deepEqual(state(), ['head', 'head']);
  assert.throws(() => withBaseDependencies(base, head, () => { throw new Error('does not build'); }), /does not build/);
  assert.deepEqual(state(), ['head', 'head']);
});

test('a side with a broken or absent benchmark keeps its other results', () => {
  const line = item => `${item}-4 10 100 ns/op 8 B/op 1 allocs/op\n`;
  const [first, second] = scenarios.terminal;
  const text = 'goos: linux\ngoarch: amd64\ncpu: test\n' + line(first).repeat(6) + line(second).repeat(5) + `--- FAIL: ${second}\nFAIL\n`;
  const { results, missing } = readAvailable('terminal', text);
  assert.deepEqual([...results.keys()], [first]);
  assert.equal(missing.length, scenarios.terminal.length - 1);
  assert.equal(readAvailable('terminal', '').results.size, 0);
});

test('the second round measures only the regressed benchmarks', () => {
  const plan = commands('out', 'linux', new Set(['BenchmarkCoreCommand']));
  assert.deepEqual(plan.map(item => item.name), ['modules']);
  assert.ok(plan[0].args.includes('^Benchmark(CoreCommand)$'));
  assert.equal(commands('out', 'linux', new Set(['history'])).length, 6);
});

test('the report names every warning with its source, the updates and what was not measured', () => {
  const meta = { sha: 'a'.repeat(40), core: 'c1', viva: 'viva@v1', machine: 'runner' };
  const base = { meta, goMod: 'require (\n\tgithub.com/x/y v1.0.0\n)\n' };
  const head = { meta: { ...meta, sha: 'b'.repeat(40), viva: 'viva@v2' }, goMod: 'require (\n\tgithub.com/x/y v1.1.0\n)\n' };
  const updates = dependencyUpdates(base, head);
  assert.deepEqual(updates.map(item => item.name), ['Viva', 'github.com/x/y']);
  const text = render({ names: { base: '1.0.0', head: '1.0.1' }, base, head, updates, repository: 'owner/repo',
    first: { base: measured(1000), head: { ...measured(1500), missing: ['BenchmarkRow'] } }, unconfirmed: [],
    warnings: [{ name, unit: 'ns/op', from: 1000, to: 1500, worse: true, source: '依赖' }] });
  assert.match(text, /\*\*1 项变差\*\*：依赖 1/);
  assert.match(text, /GitDiff\/2000lines\|1000 → 1500 ns\/op\|\+50%\|依赖\|/);
  assert.match(text, /\|Viva\|`viva@v1`\|`viva@v2`\|/);
  assert.match(text, /本版没有测到[\s\S]*- BenchmarkRow/);
  assert.match(text, /compare\/a{40}\.\.\.b{40}/);
});

test('a release starts the measurement of what it ships and never waits for it', () => {
  const read = name => readFileSync(join(root, '.github/workflows', name), 'utf8').replaceAll('\r\n', '\n');
  const yaml = read('desktop-release.yml');
  const jobs = Object.fromEntries(yaml.split('\njobs:\n')[1].split(/\n(?=  [\w-]+:\n)/).map(text => [text.trim().split(':')[0], text]));
  const start = jobs['start-performance'];
  assert.match(start, /continue-on-error: true/);
  assert.match(start, /gh workflow run desktop-release-performance\.yml/);
  assert.match(start, /VIVA_REVISION: \$\{\{ needs\.prepare\.outputs\.viva \}\}/);
  assert.match(start, /CORE_REVISION: \$\{\{ needs\.remote-server\.outputs\.revision \}\}/);
  // No release job runs the comparison, waits for it or reads its result.
  assert.doesNotMatch(yaml, /release-bench|release-performance\/|- (start-)?performance\n|needs\.(start-)?performance/);
  for (const [name, text] of Object.entries(jobs)) assert.doesNotMatch(text, /needs: \[[^\]]*performance/, name);

  const measure = read('desktop-release-performance.yml');
  // Every input the release passes is one the workflow declares and requires, and the other way round.
  const passed = [...start.matchAll(/-f (\w+)=/g)].map(match => match[1]).sort();
  const declared = [...measure.matchAll(/\n      (\w+):\n        description:.*\n        required: true/g)].map(match => match[1]).sort();
  assert.deepEqual(passed, declared);
  assert.match(measure, /runs-on: ubuntu-22\.04/);
  assert.match(measure, /ref: \$\{\{ inputs\.source \}\}\n          path: \.artifacts\/perf-head/);
  assert.match(measure, /LITHE_VIVA_REVISION: \$\{\{ inputs\.viva_revision \}\}/);
  assert.match(measure, /HEAD_CORE: \$\{\{ inputs\.core_revision \}\}/);
  assert.match(measure, /--head-core "\$HEAD_CORE"/);
  const priority = readFileSync(join(root, 'scripts/ci/common/release-priority.mjs'), 'utf8');
  assert.ok(priority.includes(`"${start.match(/\n    name: (.*)/)[1]}"`));
});
