// Compare verified raw results with one unchanged set of base budgets.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { isDeepStrictEqual } from 'node:util';
import { createHash } from 'node:crypto';
import { evaluate, limitFor, parseBudgets } from './editor-perf-report.mjs';
import { checks, historyRSS, historyTest, readSuite, rounds, scenarios, validateChecks } from './dependency-scenarios.mjs';

const read = path => readFileSync(path, 'utf8');
export const digest = text => createHash('sha256').update(text).digest('hex');
export const files = [...Object.keys(scenarios).map(key => `${key}.txt`), 'checks.jsonl',
  ...Array.from({ length: rounds }, (_, index) => `history-${index + 1}.txt`)];

export function loadSide(dir, expected, required = scenarios) {
  const meta = JSON.parse(read(join(dir, 'revision.json')));
  if (!/^[a-f0-9]{40}$/.test(meta.sha) || !/^[a-f0-9]{40}$/.test(meta.core) || !meta.viva || !meta.terminalViva || !meta.go ||
      !meta.rust || !meta.machine || meta.profile !== 'release') throw new Error(`${dir}: incomplete revision`);
  for (const [key, value] of Object.entries(expected)) {
    if (meta[key] !== value) throw new Error(`${dir}: stale or mismatched ${key}`);
  }
  const raw = {};
  for (const file of files) {
    raw[file] = read(join(dir, file));
    if (digest(raw[file]) !== meta.files[file]) throw new Error(`${dir}: changed ${file}`);
  }
  validateChecks(raw['checks.jsonl']);
  const suites = {};
  for (const key of Object.keys(scenarios)) {
    // The original Markdown module had both live benchmarks before its suite was registered.
    const names = key === 'markdown' && !required[key] ? ['BenchmarkMarkdownLiveTyping', 'BenchmarkMarkdownLiveScroll'] : required[key];
    suites[key] = readSuite(key, raw[`${key}.txt`], names);
    if (!isDeepStrictEqual(suites[key].machine, suites.editor.machine)) throw new Error(`${dir}: machine differs in ${key}`);
  }
  const rss = files.filter(file => file.startsWith('history-')).map(file => historyRSS(raw[file], suites.editor.machine.goos));
  rss.sort((a, b) => a - b);
  return { meta, suites, rss: (rss[2] + rss[3]) / 2 };
}

export const number = n => Number(n.toFixed(3));
function delta(a, b) {
  const relative = a > 0 ? `${number(100 * (b - a) / a)}%` : 'n/a';
  return `${number(a)} → ${number(b)} (${b > a ? '+' : ''}${number(b - a)}, ${relative})`;
}

function limits(row) {
  const { budget, sizeBytes } = row;
  if (!budget) return '—';
  return Object.entries({ ns: budget.nsMax, B: budget.bytesMax, allocs: budget.allocsMax, scale: budget.scaleMax,
    ...budget.metricsMax }).filter(([, value]) => value !== undefined)
    .map(([unit, limit]) => `${unit}≤${limitFor(limit, sizeBytes)}${unit === 'ns' && row.timeNote ? ' (CPU 不符，未判)' : ''}`).join('; ');
}

// Whether the samples of both sides lie apart, but for one outlier each. A
// median alone moves past any threshold on a busy machine.
function apart(low, high) {
  if (!low || !high) return true;
  const sort = values => [...values].sort((a, b) => a - b);
  return sort(low).at(-2) < sort(high)[1];
}

// Every measured value that moved past its noise floor, in either direction.
// The forced GC of the memory scenarios makes their time and allocations noise.
export function changes(name, a, b) {
  const found = [];
  const judge = (unit, from, to, floor, ratio) => {
    const diff = Math.abs(to - from);
    if (diff < floor || diff <= Math.abs(from) * ratio) return;
    const [before, after] = [a, b].map(side => side.samplesOf?.get(unit));
    if (to > from ? apart(before, after) : apart(after, before)) found.push({ unit, from, to, worse: to > from });
  };
  if (!name.startsWith('BenchmarkEditorViewMemory/')) {
    judge('ns/op', a.nsPerOp, b.nsPerOp, 20, 0.15);
    judge('B/op', a.bytesPerOp, b.bytesPerOp, 64, 0.05);
    judge('allocs/op', a.allocsPerOp, b.allocsPerOp, 1, 0.01);
  }
  for (const [unit, from] of Object.entries(a.metrics)) {
    const to = b.metrics[unit];
    if (to === undefined) continue;
    if (/^(retained-B|after-close-B|edit-delta-B\/doc)$/.test(unit)) judge(unit, from, to, 65536, 0.15);
    else if (/^(publish-ns\/op|p9\d-ns|worst-ns)$/.test(unit)) judge(unit, from, to, 20, 0.15);
    else if (/^minimap-(rows|px)\/op$/.test(unit)) judge(unit, from, to, 1, 0.01);
  }
  return found;
}

// Allocation maxima catch a single new allocation even when five other samples
// are zero. Timing is a signal to reproduce, not a significance test.
export function verdict(before, after) {
  const a = before.result;
  const b = after.result;
  const labels = [];
  const memory = after.name.startsWith('BenchmarkEditorViewMemory/');
  const zeroAllocFailure = (a.maxAllocs === 0 && b.maxAllocs > 0) || (a.maxBytes === 0 && b.maxBytes > 0);
  if (zeroAllocFailure) labels.push('FAIL 零分配回归');
  const allocSpikeFailure = !memory && a.allocsPerOp > 0 &&
    b.allocsPerOp - a.allocsPerOp >= 20 && (b.allocsPerOp - a.allocsPerOp) / a.allocsPerOp > 0.25;
  if (allocSpikeFailure) labels.push('FAIL 分配次数大幅回归');
  const prevClose = a.metrics['after-close-B'];
  const nextClose = b.metrics['after-close-B'];
  const releaseFailure = prevClose !== undefined && nextClose !== undefined &&
    nextClose > 262144 && nextClose - prevClose >= 262144 && nextClose - prevClose > Math.abs(prevClose) * 0.25;
  if (releaseFailure) labels.push('FAIL 内存释放退化');
  const failure = zeroAllocFailure || allocSpikeFailure || releaseFailure;
  const newOver = after.findings.some(f => !before.findings.some(old => old.split(' ')[0] === f.split(' ')[0]));
  if (newOver) labels.push('新增超预算');
  else if (after.status === 'over') labels.push('已有超预算');
  else if (before.status === 'over') labels.push('回到预算内');
  const moved = changes(after.name, a, b);
  const slower = moved.some(({ unit, worse }) => unit === 'ns/op' && worse);
  const growth = moved.filter(({ unit, worse }) => worse && unit !== 'ns/op').map(({ unit }) => unit);
  if (slower) labels.push('明显变慢');
  if (growth.length) labels.push(`${growth.join(', ')} 增长`);
  if (b.maxAllocs > a.maxAllocs) labels.push('分配峰值增加');
  const review = newOver || slower || growth.length > 0 || b.maxAllocs > a.maxAllocs;
  if (review && !failure) labels.push('需复核');
  if (moved.some(({ unit, worse }) => unit === 'ns/op' && !worse)) labels.push('耗时改善');
  return { failure, review, label: labels.join('；') || (memory ? '内存未见明显增长' : '阈值内/可能波动') };
}

export function describe(side) {
  const { sha, viva, terminalViva, limn, core, repository, go, rust, machine, profile } = side.meta;
  const { goos, goarch, cpu } = side.suites.editor.machine;
  const extra = limn ? ` · Limn \`${limn}\`` : '';
  return `\`${sha}\` · Viva \`${viva}\` · 终端模块 Viva \`${terminalViva}\`${extra} · Core \`${repository}@${core}\` (${profile}) · ${go}, ${rust} · ${machine} / ${goos}/${goarch} / ${cpu}`;
}

export function comparison(label, base, head, budgets) {
  for (const key of ['machine', 'go', 'rust', 'profile']) {
    if (base.meta[key] !== head.meta[key]) throw new Error(`${label}: different ${key}`);
  }
  if (!isDeepStrictEqual(base.suites.editor.machine, head.suites.editor.machine)) throw new Error(`${label}: machine mismatch`);
  const failures = [], reviews = [];
  const lines = [`## ${label} → head`, '', describe(base), '',
    `查看历史 ${historyTest}，独立测试进程峰值 RSS (B), ${rounds} → ${rounds}：${delta(base.rss, head.rss)}`, '',
    `确定性测试均通过：${Object.values(checks).flat().join(', ')}`, ''];
  if (head.rss > base.rss * 1.15) reviews.push(`${label}: 查看历史 RSS`);
  for (const suite of Object.keys(scenarios)) {
    const policy = budgets[suite] || {};
    const before = new Map(evaluate(base.suites[suite], policy).map(row => [row.name, row]));
    const rows = evaluate(head.suites[suite], policy);
    lines.push(`### ${suite} (${rows.length})`, '',
      '|场景|样本|ns/op|B/op|allocs/op|最大 allocs/op|专项指标|预算|判定|结论|',
      '|---|---|---|---|---|---|---|---|---|---|');
    for (const row of rows) {
      const prev = before.get(row.name);
      if (!prev) {
        const b = row.result;
        const metrics = Object.entries(b.metrics).map(([key, value]) => `${key}: ${number(value)}`).join('; ');
        lines.push(`|${row.name}|— → ${b.samples}|${number(b.nsPerOp)}|${number(b.bytesPerOp)}|${number(b.allocsPerOp)}|` +
          `${b.maxAllocs}|${metrics}|${limits(row)}|${[row.status, ...row.findings].join('; ')}|新增场景，无基线|`);
        if (row.status === 'over') reviews.push(`${label}: ${row.name} 新增场景超预算`);
        continue;
      }
      const a = prev.result, b = row.result;
      const result = verdict(prev, row);
      if (result.failure) failures.push(`${label}: ${row.name}`);
      else if (result.review) reviews.push(`${label}: ${row.name} ${result.label}`);
      const metrics = Object.keys(b.metrics).filter(key => key in a.metrics)
        .map(key => `${key}: ${delta(a.metrics[key], b.metrics[key])}`).join('; ');
      const status = r => [r.status, ...r.findings].join('; ');
      lines.push(`|${row.name}|${a.samples} → ${b.samples}|${delta(a.nsPerOp, b.nsPerOp)}|${delta(a.bytesPerOp, b.bytesPerOp)}|` +
        `${delta(a.allocsPerOp, b.allocsPerOp)}|${a.maxAllocs} → ${b.maxAllocs}|${metrics}|${limits(row)}|${status(prev)} → ${status(row)}|${result.label}|`);
    }
    lines.push('');
  }
  return { lines, failures, reviews };
}

export function report(dir, expected, references = {}) {
  const head = loadSide(join(dir, 'head'), expected.head);
  const base = loadSide(join(dir, 'base'), expected.base, expected.baseScenarios);
  const budgets = {};
  for (const suite of ['editor', 'workbench']) {
    const text = read(join(dir, `${suite}-budgets.json`));
    if (digest(text) !== expected.base[suite]) throw new Error(`changed ${suite} budgets`);
    budgets[suite] = parseBudgets(text);
    const output = read(join(dir, `${suite}-compare.md`));
    if (!output.includes('Summary:') || !output.includes('Base machine:')) throw new Error(`missing ${suite} compare`);
  }
  const sections = [comparison('base', base, head, budgets)];
  const lines = ['# 依赖性能对照', '', `Head: ${describe(head)}`, '',
    '全 PR 对照，非单独 Viva 归因。中位数：前 → 后 (绝对差，相对差)。200ms × 6，默认大文档 10MiB；编码 64MiB、1x × 6。',
    '内存场景强制 GC，不据此判断延迟。无头结果不是上屏时延。计时信号须空闲同机交替复测，未解释前不得合入。', '',
    ...['base', 'head'].map(side => `${side}: ` + files.map(file => `[${file}](${side}/${file})`).join(' ')), '',
    '[编辑器 compare](editor-compare.md) · [工作台 compare](workbench-compare.md)', ''];
  for (const key of ['release', 'fixed']) {
    const ref = references[key];
    if (ref) sections.push(comparison(key, loadSide(ref, {}), head, budgets));
    else lines.push(`- ${key}: 未提供，未验证累计变化`);
  }
  const failures = sections.flatMap(s => s.failures);
  const reviews = sections.flatMap(s => s.reviews);
  lines.push('', `**确定性失败 ${failures.length}，需复核 ${reviews.length}**`, '',
    ...failures.map(item => `- FAIL ${item}`), ...reviews.map(item => `- ${item}`), '', ...sections.flatMap(s => s.lines));
  return { markdown: lines.join('\n'), failures, reviews };
}
