#!/usr/bin/env node
// Compares the performance of a release with the previous one and says whether
// each regression comes from the updated dependencies or from Lithe's own code.
//
// Usage:
//   node scripts/desktop/perf/release-bench.mjs --base DIR --head DIR --base-sha SHA --head-sha SHA
//     --head-core SHA --base-name VERSION --head-name VERSION --machine LABEL --out NEW_DIR
//
// Both directories are disposable checkouts: the head may already follow a
// newer Viva, and the attribution temporarily gives it the base's dependencies.
//
// Round one measures everything on both sides. Rounds two and three measure only
// what got worse, again on both sides and on the head's code with the base's
// dependencies, in opposite orders. A regression counts when all three show it.
// --only BenchmarkA,BenchmarkB limits a local run to those benchmarks.
//
// Regressions are warnings and exit 0. Exit 1 means the head was not measured
// completely, so the report cannot vouch for what is missing.
import { appendFileSync, cpSync, existsSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { parseArgs } from 'node:util';
import { attempt, commands, execute, revision, terminal, topLevel } from './dependency-bench.mjs';
import { changes, number } from './dependency-report.mjs';
import { historyRSS, readAvailable, rounds, scenarios } from './dependency-scenarios.mjs';

const dependencyFiles = ['desktop', terminal].flatMap(dir => [`${dir}/go.mod`, `${dir}/go.sum`]);
const coreStage = '.artifacts/desktop/lithe-core';
const history = '查看历史的峰值内存';
const read = file => (existsSync(file) ? readFileSync(file, 'utf8') : '');

function median(values) {
  const sorted = [...values].sort((a, b) => a - b);
  return (sorted[Math.floor((sorted.length - 1) / 2)] + sorted[Math.ceil((sorted.length - 1) / 2)]) / 2;
}

// Runs the plan, whole or for the benchmarks in `only`, on every side and keeps
// what succeeded. The sides take turns suite by suite, so a machine that slows
// down over the run slows them alike.
function measure(sides, only = null) {
  const plans = sides.map(([, dir]) => {
    mkdirSync(dir, { recursive: true });
    return commands(dir, process.platform, only).filter(({ name }) => name !== 'checks');
  });
  const errors = sides.map(() => []);
  for (const step of plans[0].keys()) {
    for (const [index, [side, dir]] of sides.entries()) {
      errors[index].push(...attempt([plans[index][step]], command => execute(side, dir, command)));
    }
  }
  return sides.map(([, dir], index) => ({ ...collect(dir, plans[index], only), errors: errors[index] }));
}

function collect(dir, plan, only) {
  const results = new Map(), missing = [];
  for (const suite of Object.keys(scenarios)) {
    if (!plan.some(({ name }) => name === suite)) continue;
    const found = readAvailable(suite, read(join(dir, `${suite}.txt`)));
    for (const [name, result] of found.results) results.set(name, result);
    missing.push(...found.missing.filter(name => !only || only.has(topLevel(name))));
  }
  if (!only || only.has('history')) {
    try {
      const samples = Array.from({ length: rounds }, (_, i) => historyRSS(read(join(dir, `history-${i + 1}.txt`)), process.platform));
      results.set(history, { rss: median(samples) });
    } catch {
      missing.push(history);
    }
  }
  return { results, missing };
}

export function moved(name, a, b) {
  if (name !== history) return changes(name, a, b);
  return Math.abs(b.rss - a.rss) > a.rss * 0.15 ? [{ unit: 'RSS-B', from: a.rss, to: b.rss, worse: b.rss > a.rss }] : [];
}

export function allMoved(before, after) {
  return [...after.results].flatMap(([name, result]) => before.results.has(name)
    ? moved(name, before.results.get(name), result).map(change => ({ name, ...change })) : []);
}

const same = ({ name, unit }) => other => other.name === name && other.unit === unit && other.worse;

// Splits one confirmed regression into the step the code made and the step the
// dependencies made.
export function source(change, { updated, before, mixed, after }) {
  if (!updated) return '实现';
  if (!mixed?.results.has(change.name)) return '无法拆分';
  const code = allMoved(before, mixed).some(same(change));
  const dependencies = allMoved(mixed, after).some(same(change));
  if (code && dependencies) return '实现和依赖';
  if (code) return '实现';
  return dependencies ? '依赖' : '两者叠加';
}

export function modules(text) {
  return new Map([...text.matchAll(/^\s*(?:require\s+)?([\w-]+\.[^\s]+)\s+(v\S+)/gm)].map(match => [match[1], match[2]]));
}

export function dependencyUpdates(base, head) {
  const rows = [];
  const add = (name, from, to) => { if (from !== to) rows.push({ name, from: from || '无', to: to || '无' }); };
  add('Viva', base.meta.viva, head.meta.viva);
  add('终端模块的 Viva', base.meta.terminalViva, head.meta.terminalViva);
  add('Rust Core', base.meta.core, head.meta.core);
  // Viva is named above by the fork commit its replace directive resolves to.
  const before = modules(base.goMod), after = modules(head.goMod);
  for (const name of new Set([...before.keys(), ...after.keys()])) {
    if (name !== 'github.com/vivaui/viva') add(name, before.get(name), after.get(name));
  }
  return rows;
}

// Gives the head's code the base's dependencies while run works, then restores it.
export function withBaseDependencies(base, head, run) {
  const saved = dependencyFiles.map(file => [join(head.root, file), read(join(head.root, file)), read(join(base.root, file))])
    .filter(([, own, other]) => own && other);
  const [stage, kept] = [join(head.root, coreStage), join(head.root, `${coreStage}.head`)];
  const swapCore = base.meta.core !== head.meta.core && existsSync(stage) && existsSync(join(base.root, coreStage));
  try {
    for (const [file, , other] of saved) writeFileSync(file, other);
    if (swapCore) {
      renameSync(stage, kept);
      cpSync(join(base.root, coreStage), stage, { recursive: true, preserveTimestamps: true });
    }
    return run({ ...head, env: { ...head.env, LITHE_CORE_REVISION: base.meta.core } });
  } finally {
    for (const [file, own] of saved) writeFileSync(file, own);
    if (existsSync(kept)) {
      rmSync(stage, { recursive: true, force: true });
      renameSync(kept, stage);
    }
  }
}

const percent = ({ from, to }) => (from ? `${to > from ? '+' : ''}${number(100 * (to - from) / Math.abs(from))}%` : '原为 0');
const value = ({ unit, from, to }) => `${number(from)} → ${number(to)} ${unit}`;

export function render({ names, base, head, updates, first, warnings, unconfirmed, repository }) {
  const table = (header, rows) => (rows.length ? [`|${header.join('|')}|`, `|${header.map(() => '---').join('|')}|`,
    ...rows.map(row => `|${row.map(cell => String(cell).replaceAll('|', '\\|')).join('|')}|`), ''] : []);
  const better = allMoved(first.base, first.head).filter(({ worse }) => !worse);
  const counts = Map.groupBy(warnings, warning => warning.source);
  const added = first.base.missing.filter(name => first.head.results.has(name));
  const failed = [...first.head.errors.map(error => `本版：${error}`), ...first.base.errors.map(error => `上一版：${error}`)];
  const compare = repository ? ` · [代码差异](https://github.com/${repository}/compare/${base.meta.sha}...${head.meta.sha})` : '';
  return ['# Lithe Desktop ' + `${names.head} 性能报告`, '',
    `与 ${names.base} 对比 · \`${base.meta.sha.slice(0, 12)}\` → \`${head.meta.sha.slice(0, 12)}\`${compare}`, '',
    warnings.length ? `**${warnings.length} 项变差**：${[...counts].map(([from, list]) => `${from} ${list.length}`).join('，')}`
      : `**没有复测后仍变差的项目**，比较了 ${[...first.head.results.keys()].filter(name => first.base.results.has(name)).length} 个场景`, '',
    ...table(['场景', '指标', '变化', '来源'], warnings.map(item => [item.name, value(item), percent(item), item.source])),
    '## 依赖更新', '', ...(updates.length ? table(['依赖', '上一版', '本版'], updates.map(({ name, from, to }) => [name, `\`${from}\``, `\`${to}\``])) : ['没有。', '']),
    ...(first.head.missing.length ? ['## 本版没有测到', '', '下列场景失败或样本不全，不能认为没有问题。', '',
      ...first.head.missing.map(name => `- ${name}`), ''] : []),
    ...(better.length ? ['## 变好（只测一轮）', '', ...table(['场景', '指标', '变化'], better.map(item => [item.name, value(item), percent(item)]))] : []),
    ...(unconfirmed.length ? ['## 复测没有重现', '', ...table(['场景', '第一轮', '变化'], unconfirmed.map(item => [item.name, value(item), percent(item)]))] : []),
    ...(added.length ? ['## 上一版没有数据', '', '多为新增的基准，从下一版起可以比较。', '', ...added.map(name => `- ${name}`), ''] : []),
    ...(failed.length ? ['## 运行失败的套件', '', ...failed.map(error => `- ${error}`), ''] : []),
    '## 怎么读', '',
    '- “实现”指换成上一版依赖后仍然变差；“依赖”指只有换上新依赖才变差；“两者叠加”指单看哪一步都没有超过门限；“无法拆分”指本版代码不能配上一版依赖运行。',
    '- 门限：耗时 15%，每次操作的分配字节 5%，分配次数 1%，保留内存和峰值内存 15%。变差的项目最多测三轮，每轮都超过门限、且两端样本基本不重叠才列为变差，表中数值取自最后一轮。',
    `- 在 ${head.meta.machine} 上无头运行，不包括真实窗口上屏、应用启动、macOS 和 Windows。`,
    '- 上一版的 Viva 和 Core 取自该版本标签里固定的修订；发版时若跟到更新的提交，这里不会体现。', ''].join('\n');
}

// Measures the candidates again and returns the ones that are still worse, with
// their source. The reversed pass swaps every order, so what a busy spell did to
// one version in one pass it cannot do again in the other.
function again({ base, head, updates, candidates, out, reversed }) {
  const only = new Set(candidates.map(({ name }) => (name === history ? 'history' : topLevel(name))));
  const at = label => join(out, `${label}-${reversed ? 'reversed' : 'again'}`);
  const withOld = () => (updates.length ? withBaseDependencies(base, head,
    side => measure([[side, at('head-with-base-dependencies')]], only)[0]) : null);
  let mixed = reversed ? null : withOld();
  const sides = [[base, at('base')], [head, at('head')]];
  const measured = measure(reversed ? sides.reverse() : sides, only);
  const [before, after] = reversed ? measured.reverse() : measured;
  if (reversed) mixed = withOld();
  const now = allMoved(before, after);
  return candidates.flatMap(change => {
    const confirmed = now.find(same(change));
    return confirmed ? [{ ...confirmed, source: source(change, { updated: updates.length > 0, before, mixed, after }) }] : [];
  });
}

function run(options) {
  const out = resolve(options.out);
  mkdirSync(out, { recursive: false }); // Never mix with a previous attempt.
  const base = revision(resolve(options.base), options['base-sha']);
  const head = revision(resolve(options.head), options['head-sha'], { followed: true, core: options['head-core'] });
  for (const side of [base, head]) {
    side.meta.machine = options.machine;
    side.goMod = read(join(side.root, 'desktop/go.mod'));
  }
  const updates = dependencyUpdates(base, head);
  const only = options.only ? new Set(options.only.split(',')) : null;
  const [before, after] = measure([[base, join(out, 'base')], [head, join(out, 'head')]], only);
  const first = { base: before, head: after };
  const worse = allMoved(first.base, first.head).filter(change => change.worse);

  let candidates = worse, unconfirmed = [];
  for (const reversed of [false, true]) {
    if (!candidates.length) break;
    const found = again({ base, head, updates, candidates, out, reversed });
    unconfirmed.push(...candidates.filter(change => !found.some(same(change))));
    candidates = found;
  }
  const warnings = candidates;

  const names = { base: options['base-name'], head: options['head-name'] };
  const markdown = render({ names, base, head, updates, first, warnings, unconfirmed, repository: process.env.GITHUB_REPOSITORY });
  writeFileSync(join(out, 'report.md'), markdown);
  console.log(`\n${markdown}`);
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, markdown);
  // GitHub shows ten annotations of a step; the report has them all.
  for (const item of warnings.slice(0, 9)) {
    console.log(`::warning title=性能变差（${item.source}）::${item.name}: ${value(item)} (${percent(item).replace('%', '%25')})`);
  }
  if (warnings.length > 9) console.log(`::warning title=性能变差::另有 ${warnings.length - 9} 项，见性能报告`);
  if (first.head.missing.length) {
    console.log(`::error title=性能没有测全::本版有 ${first.head.missing.length} 个场景没有数据，见性能报告`);
    process.exitCode = 1;
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const flags = ['base', 'head', 'base-sha', 'head-sha', 'head-core', 'base-name', 'head-name', 'machine', 'out'];
  const { values } = parseArgs({ options: Object.fromEntries([...flags, 'only'].map(key => [key, { type: 'string' }])) });
  const absent = flags.filter(key => !values[key]);
  if (absent.length) throw new Error(`missing ${absent.map(key => `--${key}`).join(', ')}`);
  run(values);
}
