// The two sides can BOTH omit a benchmark (or a package). Never infer coverage
// from the intersection of the files, the number of rows or just budget regexes.
import { parseBenchOutput, validateBenchOutput } from './editor-perf-report.mjs';

export const rounds = 6;
export const checks = {
  editorview: ['TestWheelFollowsFrameTime', 'TestWheelStopsAtBounds', 'TestWheelMotionDoesNotAllocate'],
  workbench: ['TestLogViewportPrefetchesAheadOfFastScroll', 'TestChromeTooltipSteadyPaint'],
  shortcuts: ['TestFindDoesNotAllocateDuringPaint'],
};
export const historyTest = 'TestVcsFileHistoryLoadsPaginatesAndClears';

function cases(prefix, ...axes) {
  return axes.reduce((paths, axis) => paths.flatMap(path => axis.map(item => `${path}/${item}`)), [`Benchmark${prefix}`]);
}

const sizes = ['100KiB', '10MiB'];
const grammar = ['go', 'java', 'markdown'];
const kinds = ['go', 'java', 'json', 'markdown', 'log', 'mixed'];
const history = ['typing', 'replace', 'branch', 'undo-redo', 'close-multiple']
  .flatMap(edit => ['off', 'on'].map(mode => `history-${edit}-minimap-${mode}`));
const files = ['1000files', '20000files'];
const rows = ['1000rows', '20000rows'];

export const scenarios = {
  editor: [
    ...['Build', 'TypePair', 'LineStart', 'LineOf', 'ViewportLines', 'Bytes']
      .flatMap(op => cases(`EditorRope${op}`, ['go'], sizes)),
    ...['ViewportCold', 'ViewportWarm', 'TypeInLine', 'TypeCatchUp']
      .flatMap(op => cases(`EditorSyntax${op}`, grammar, sizes)),
    ...cases('EditorSyntaxCandidates', grammar, ['100KiB', '1MiB']),
    ...cases('EditorSyntaxFullPass', grammar, ['100KiB']),
    ...cases('EditorSyntaxFirstUse', grammar),
    ...cases('EditorSyntaxSemanticBuild', ['go'], sizes), 'BenchmarkEditorSyntaxSemanticBuild/longline/100KiB',
    ...['Enter', 'UndoRedo', 'CaretMove', 'PageMove', 'Paste', 'Rewrap', 'Reload']
      .flatMap(op => cases(`EditorView${op}`, ['go'], sizes)),
    ...cases('EditorViewOpen', kinds, sizes), ...cases('EditorViewPrepareReload', kinds, sizes),
    ...cases('EditorViewPaint', ['plain', 'large-fold', 'go', 'indent-guides', 'java', 'wrap', 'minimap',
      'longline', 'longline-wrap', 'cjk', 'mixed', 'selection', 'markers', 'colors', 'gutter'], sizes),
    ...cases('EditorViewType', ['go', 'longline', 'longline-wrap', 'minimap', 'longline-wrap-minimap', 'colors', 'wrap'], sizes),
    ...cases('EditorViewMinimapEdit', ['type', 'enter', 'caret'], sizes),
    ...cases('EditorViewScroll', ['go', 'large-fold'], sizes),
    ...cases('EditorViewMemory', ['go', 'json', 'markdown', 'mixed', ...history], sizes),
    ...cases('EditorViewFrameJitter', ['idle', 'busy']), ...cases('EditorViewWrapSettle', sizes),
    ...cases('EditorViewWorstFrame', ['open-wrap', 'resize-wrap', 'jump-wrap', 'jump', 'fold'], sizes),
    ...cases('EditorViewPacedFrames', ['open-wrap', 'scroll'], sizes),
  ],
  workbench: [
    'BenchmarkWorkbenchStartup/welcome', ...cases('WorkbenchOpenProject/tree', files),
    ...cases('WorkbenchTreeExpand/folder100', rows), ...cases('WorkbenchTreeSelect/click', rows),
    ...cases('WorkbenchTreeScroll/wheel', rows), ...cases('WorkbenchSearch', ['cold', 'warm'], files),
    ...cases('WorkbenchOutputAppend', ['line', '64KiB'], ['0lines', '4000lines']),
    'BenchmarkWorkbenchOutputScroll/wheel/4000lines', ...cases('WorkbenchAgentStream/delta', ['10turns', '400turns']),
    ...cases('WorkbenchType', ['plain', 'breakpoint', 'breakpointBelow', 'breakpointEnd'], sizes),
    ...cases('WorkbenchTypeLayers', ['window', 'workbench', 'console', 'output'], sizes),
  ],
  special: [
    'BenchmarkConsoleBurst', 'BenchmarkAgentReplyFrame',
    ...cases('MarkdownNativeLineNumbers', ['40parts', '8000parts']),
    ...cases('MarkdownEditing', ['selection/5actions', 'slashInput/6headings', 'slashPaint/13items']),
    ...cases('GitLogSteady', ['Rows10k/query=', 'Rows10k/query=topic09', 'Selection10k', 'Paint10kRefs50kCommits']),
    ...cases('GitLogAppend100', ['Projection', 'Page'], ['1000', '5000', '10000']),
    ...cases('TypingAnswer', ['findInFiles', 'searchEverywhere', 'selectCommit']),
    ...cases('ChromeEditorScroll', ['default', 'rebound']), 'BenchmarkChromeTooltips',
    'BenchmarkProjectTreeResize1000', 'BenchmarkProjectTreeFirstExpand500', 'BenchmarkOpenProjectWithSyntheticBuildBackend',
    ...cases('VcsChangeLists', ['Paint', 'Scroll'], ['1000changes']),
    ...cases('ProjectPanels', ['Build', 'Services', 'Scratches'], ['Paint', 'Scroll'], ['1000rows']),
    ...cases('ProjectPanels', ['Services'], ['Paint', 'Scroll'], ['10000rows']),
    ...cases('GitPanels', ['CommitPaint/1000changes', 'CommitScroll/1000changes', 'DiffPaint/5000lines', 'DiffScroll/5000lines']),
    ...cases('LargeDocumentWindow', ['wheel', 'fling'], ['10MiB']), 'BenchmarkPluginProcessView/Paint/1000rows',
    ...['MenuChanges/2000of10000', 'DeletedSelection/2000of10000', 'OpenRemoval/10000paths', 'Parents/10000folders',
      'WriteConflict/2000paths'].map(name => `BenchmarkTreeBatch/${name}`),
    ...cases('StatusPathFocus', ['row', 'other'], ['20000rows']), 'BenchmarkCommitChangeLists/Paint/10000changes',
    'BenchmarkWatchedOpenDocuments', 'BenchmarkPrepareRename',
  ],
  encoding: cases('LargeDocumentEncoding', ['read', 'firstFrame', 'write'], ['gbk', 'utf-16le', 'utf-8-bom'], ['64MiB']),
  modules: [
    ...cases('FoldedViewport', ['Hidden4096', 'Hidden1000000']),
    ...cases('GutterViewport', ['Paint100000', 'Hit100000', 'Replace100000']),
    'BenchmarkCollapseWithCarets512', 'BenchmarkFirstFold1000000',
    ...cases('DesktopEvents', ['Write64KiB', 'Backend1', 'Backend128', 'Watch2048', 'terminal64KiB', 'process64KiB']),
    ...cases('SnapshotText', ['original2MiB', 'edited2MiB']), ...cases('PositionRoundTrip', ['ascii2MiB', 'mixed2MiB']),
    ...cases('MatchSelection', ['next4096', 'all4096']), ...cases('SelectionPaint', ['4096', '65536']), 'BenchmarkStreamSelection',
    'BenchmarkOccurrenceSequence', ...cases('Reselect', ['first', 'repeat', 'alternate']), 'BenchmarkMirrorLongLine',
    ...cases('ProcessGrid', ['opaque', 'fading']), 'BenchmarkProcessWidgets', 'BenchmarkProcessOutput', 'BenchmarkProcessLogPack',
    'BenchmarkDocBlockPaint', 'BenchmarkDocBlockScroll', 'BenchmarkDocBlockNavigate20',
    'BenchmarkTableScroll', 'BenchmarkTableKeyDown',
    ...cases('CoreToggleLineComment', ['100KiB', '1MiB', '8MiB']),
    ...cases('OutputEncodingBridge', ['ascii', 'utf8'], ['4096', '32768'], ['text', 'bytes']),
    ...cases('OutputEncodingBridge', ['mixed-1pct-gbk', 'gbk'], ['4096', '32768'], ['bytes']),
    'BenchmarkRankNamesMarketplace1000',
    ...['EverywhereSearchIndex', 'WorkspaceSearchIndex'].flatMap(op => cases(op, ['warm', 'rebuild'])),
    ...cases('CoreCommand', ['GitStatus/2000files', 'GitDiff/2000lines', 'GitHistoryPage/100', 'GitCommitFiles', 'GitReferences/100',
      'GitBlame/2000lines', 'GitGraph/5000', 'ListDirectories/2000files', 'ReadFile/2000lines', 'ProjectTreeRows/20000',
      'MarkdownOutline/500', 'MarkdownStats/500', 'MarkdownEditPlan', 'ServerConfigurationResolve', 'ServerConfigurationEdit', 'ClassifyNavigationTarget', 'HoverDoc', 'MergeCompletions/4000', 'WorkspaceOutputPage/32KiB']),
    ...cases('SettingsPagePaint', ['general', 'editor', 'fonts', 'keymap', 'plugins']),
    ...cases('LanguageServers', ['Paint', 'Scroll'], ['1000languages']),
    ...cases('ProjectStructure', ['Paint', 'Scroll'], ['1000modules']),
    'BenchmarkSettingsInstalledIconReopen',
    ...cases('PluginNativeView', ['Open', 'Paint', 'Scroll', 'Key'], ['inside', 'process'], ['2000rows']),
    ...cases('PluginNativeControls', ['Tree', 'Table'], ['inside', 'process']),
    'BenchmarkTokenizeJava',
    'BenchmarkHighlighterLine', 'BenchmarkHighlighterTypeLetter', 'BenchmarkHighlighterKeystroke',
  ],
  agentManager: [
    ...cases('AIWindowPagePaint', ['sessions', 'library', 'usage', 'agents', 'providers']),
    'BenchmarkAgentReplayBurst',
  ],
  markdown: ['BenchmarkMarkdownLiveTyping', 'BenchmarkMarkdownLiveScroll', 'BenchmarkMarkdownImageThumbnail'],
  terminal: [
    ...['PlainText', 'ColoredText', 'CJKText', 'Scrollback', 'ScrollbackWide', 'FullScreenRedraw', 'FullScreenRedrawStamped']
      .map(op => `BenchmarkWrite${op}`),
    'BenchmarkRow', 'BenchmarkWidth', 'BenchmarkOSC52ClipboardWrite', 'BenchmarkImagesUnused', 'BenchmarkEncodeKittyKey',
    'BenchmarkAppendMouse', 'BenchmarkSearchScrollback', 'BenchmarkSelectedText',
    'BenchmarkFillHistory', 'BenchmarkResizeHistory',
    ...cases('CopyHistory', ['10000lines'], ['4KiB', '256KiB', 'clipboard256KiB', 'selection']),
    ...['AtScrollback', 'Scrollback', 'ScrollbackOneMatch', 'ResultLimit', 'OSC8Scrollback'].map(op => `BenchmarkLinks${op}`),
    ...cases('LogicalLineNumbersLargeScrollback', ['live', 'scrolled']),
    ...cases('DecodeImage', ['png', 'jpeg'], ['1024', '2048']), ...cases('WordBounds', ['default', 'custom']),
  ],
};

function requiredMetrics(name) {
  const units = ['ns/op', 'B/op', 'allocs/op'];
  if (name.startsWith('BenchmarkEditorViewMemory/')) units.push('retained-B', 'retained/text-byte');
  if (name.includes('/history-')) units.push('edit-delta-B/doc');
  if (name.includes('/history-close-multiple-')) units.push('after-close-B');
  if (name.startsWith('BenchmarkEditorViewMinimapEdit/')) units.push('minimap-rows/op', 'minimap-px/op');
  if (name.startsWith('BenchmarkWorkbenchTypeLayers/')) units.push('dispatch-ns/op', 'paint-ns/op', 'publish-ns/op', 'paints/op', 'late-paints/op', 'late-ns/op', 'p95-ns');
  if (name.startsWith('BenchmarkGitLogAppend100/Page/')) units.push('publish-ns/op');
  if (name.startsWith('BenchmarkLargeDocumentWindow/')) units.push('p99-ns', 'worst-ns');
  if (name.startsWith('BenchmarkLargeDocumentEncoding/') || name.startsWith('BenchmarkCoreToggleLineComment/') ||
      name.startsWith('BenchmarkOutputEncodingBridge/')) units.push('MB/s');
  if (name === 'BenchmarkSettingsInstalledIconReopen') units.push('icon-reads/op');
  if (name === 'BenchmarkTokenizeJava') units.push('ns/line');
  return units;
}

export function readSuite(suite, text, names = scenarios[suite]) {
  const parsed = parseBenchOutput(text);
  validateBenchOutput(parsed, { what: suite, expectedCount: rounds });
  for (const key of ['goos', 'goarch', 'cpu']) {
    const headers = [...text.matchAll(new RegExp(`^${key}: (.*)$`, 'gm'))];
    if (!parsed.machine[key] || headers.some(match => match[1].trim() !== parsed.machine[key])) {
      throw new Error(`${suite}: missing or inconsistent ${key}`);
    }
  }
  const missing = names.filter(name => !parsed.results.has(name));
  if (missing.length) throw new Error(`${suite}: missing scenarios: ${missing.join(', ')}`);
  for (const [name, result] of parsed.results) {
    if (!names.includes(name)) throw new Error(`${suite}: unexpected scenario ${name}`);
    result.samplesOf = new Map();
    result.maxAllocs = 0;
    result.maxBytes = 0;
  }
  // Validate each sample, not just the medians: a missing metric and a
  // duplicate on another row must not add up to six valid observations.
  for (const line of text.split(/\r?\n/)) {
    if (!line.startsWith('Benchmark')) continue;
    const [raw, iterations, ...pairs] = line.trim().split(/\s+/);
    const name = raw.replace(/-\d+$/, '');
    const result = parsed.results.get(name);
    if (!result || !/^[1-9]\d*$/.test(iterations) || (suite === 'encoding' && iterations !== '1') || pairs.length % 2) {
      throw new Error(`${suite}: malformed sample or wrong iteration count: ${name}`);
    }
    const values = new Map();
    for (let i = 0; i < pairs.length; i += 2) {
      const unit = pairs[i + 1];
      if (values.has(unit) || !Number.isFinite(Number(pairs[i]))) throw new Error(`${name}: invalid ${unit}`);
      values.set(unit, Number(pairs[i]));
      result.samplesOf.set(unit, [...(result.samplesOf.get(unit) ?? []), Number(pairs[i])]);
    }
    for (const unit of requiredMetrics(name)) {
      if (!values.has(unit)) throw new Error(`${name}: missing ${unit}`);
    }
    if (values.get('ns/op') <= 0 || values.get('allocs/op') < 0 || values.get('B/op') < 0) {
      throw new Error(`${name}: invalid timing or allocation`);
    }
    result.maxAllocs = Math.max(result.maxAllocs, values.get('allocs/op'));
    result.maxBytes = Math.max(result.maxBytes, values.get('B/op'));
  }
  return parsed;
}

// What a suite did measure completely, for a side that may predate a benchmark
// or have a broken one. Each scenario is held to the same rules as readSuite.
export function readAvailable(suite, text) {
  const lines = text.split(/\r?\n/);
  const header = lines.filter(line => /^(goos|goarch|cpu): /.test(line)).join('\n');
  const results = new Map(), missing = [];
  for (const name of scenarios[suite]) {
    const own = lines.filter(line => line.startsWith('Benchmark') && line.split(/\s/)[0].replace(/-\d+$/, '') === name);
    try {
      results.set(name, readSuite(suite, [header, ...own].join('\n'), [name]).results.get(name));
    } catch {
      missing.push(name);
    }
  }
  return { results, missing };
}

export function validateChecks(text) {
  const expected = new Set(Object.entries(checks).flatMap(([pkg, tests]) => tests.map(name => `${pkg}/${name}`)));
  for (const line of text.trim().split(/\r?\n/)) {
    const { Action, Test, Package } = JSON.parse(line);
    if (Action === 'fail' || Action === 'skip') throw new Error(`${Action}: ${Test || Package}`);
    if (Action === 'pass' && Test) expected.delete(`${Package.split('/').at(-1)}/${Test}`);
  }
  if (expected.size) throw new Error(`missing passing tests: ${[...expected].join(', ')}`);
}

export function historyRSS(text, goos) {
  const match = goos === 'darwin' ? /^\s*(\d+)\s+maximum resident set size\s*$/m.exec(text)
    : /^\s*Maximum resident set size \(kbytes\):\s*(\d+)\s*$/m.exec(text);
  if (!Number(match?.[1]) || !text.includes(`--- PASS: ${historyTest} (`) || /--- (FAIL|SKIP)|^FAIL|^panic:/m.test(text)) {
    throw new Error(`missing peak RSS or failed ${historyTest}`);
  }
  return Number(match[1]) * (goos === 'darwin' ? 1 : 1024);
}
