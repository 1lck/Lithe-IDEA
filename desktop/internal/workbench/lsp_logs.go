package workbench

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logstore"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// lspLogMaxRecords bounds the formatted records kept in memory for the LSP Logs tab;
	// older records are evicted from the front as live batches arrive.
	lspLogMaxRecords = 5000
	// lspLogMaxClearedRecords bounds per-server cleared record keys remembered across
	// filtered Clear View actions.
	lspLogMaxClearedRecords = 10000
	// lspLogFilterDebounce coalesces filter typing before querying Core again.
	lspLogFilterDebounce = 150 * time.Millisecond
	// lspLogQueryTimeout bounds one Core channel resolution or v2 log query.
	lspLogQueryTimeout = 10 * time.Second
)

var lspLogMinLevels = []core.LogLevel{
	core.LevelDebug,
	core.LevelInfo,
	core.LevelWarn,
	core.LevelError,
}

// lspLogRow is one visual row formatted from a Core v2 LogRecord.
type lspLogRow struct {
	level    core.LogLevel
	tag      string
	text     string
	width    float32
	measured bool
}

type lspLogLiveKey struct {
	ts      string
	seq     uint64
	channel string
}

type lspLogClearedSet struct {
	order []lspLogLiveKey
	set   map[lspLogLiveKey]struct{}
}

func lspLogRecordKey(rec core.LogRecord) lspLogLiveKey {
	return lspLogLiveKey{ts: rec.Ts, seq: rec.Seq, channel: rec.Channel}
}

func (s *lspLogClearedSet) add(rec core.LogRecord) {
	if s.set == nil {
		s.set = make(map[lspLogLiveKey]struct{})
	}
	key := lspLogRecordKey(rec)
	if _, ok := s.set[key]; ok {
		return
	}
	if len(s.order) >= lspLogMaxClearedRecords {
		evict := s.order[0]
		s.order[0] = lspLogLiveKey{}
		s.order = s.order[1:]
		delete(s.set, evict)
	}
	s.order = append(s.order, key)
	s.set[key] = struct{}{}
}

func (s *lspLogClearedSet) contains(rec core.LogRecord) bool {
	if s == nil || len(s.set) == 0 {
		return false
	}
	_, ok := s.set[lspLogRecordKey(rec)]
	return ok
}

// lspLogState is the state of the LSP Logs tab and of the status bar's server menu.
type lspLogState struct {
	// plugin is the server whose log is shown; empty selects the first.
	plugin string
	// minLevel is the minimum severity queried from Core; empty defaults to DEBUG.
	minLevel core.LogLevel
	// filter is the filter expression typed in the toolbar, evaluated by Core.
	filter string
	// wrap breaks long lines to the tab's width; otherwise each line stays one row and the
	// rows scroll sideways.
	wrap bool
	list ui.ListState
	// menu says the status bar item's menu is open.
	menu bool

	// active tracks whether the LSP Logs tab has an active view/subscription session.
	active         bool
	targetKey      string
	targetProvider string
	channel        string
	channels       map[string]string
	channelGen     uint64
	channelPending bool

	// watermarks and latestSequences track per-server Clear View positions without
	// affecting other servers or deleting collected diagnostic log files.
	// clearedRecords remembers specific records hidden when Clear View runs while a
	// level/text filter is active so widening the filter still reveals previously
	// filtered-out records.
	watermarks         map[string]map[string]uint64
	latestSequences    map[string]map[string]uint64
	cleared            map[string]bool
	clearedRecords     map[string]*lspLogClearedSet
	pendingClearGen    uint64
	pendingClearTarget string

	queryGen           uint64
	queryPending       bool
	needsRefresh       bool
	activeQuery        logstore.Query
	currentSessionPath string

	liveMu          sync.Mutex
	liveRev         uint64
	liveSubscribing bool
	unsubscribe     func()
	liveQueue       []logstore.Batch
	liveBusy        bool

	filterGen   uint64
	filterTimer *time.Timer
	debounce    time.Duration
	debounceSet bool

	records       []core.LogRecord
	recordRows    []int
	rows          []lspLogRow
	measuredCount int
	widest        float32
	version       uint64
	seen          uint64
	filterErrors  []core.LogFilterDiagnostic
	loadFailed    bool
}

func (v *lspLogState) effectiveMinLevel() core.LogLevel {
	switch v.minLevel {
	case core.LevelDebug, core.LevelInfo, core.LevelWarn, core.LevelError:
		return v.minLevel
	default:
		return core.LevelDebug
	}
}

func lspLogLevelsAtLeast(minLevel core.LogLevel) []core.LogLevel {
	switch minLevel {
	case core.LevelError:
		return []core.LogLevel{core.LevelError}
	case core.LevelWarn:
		return []core.LogLevel{core.LevelError, core.LevelWarn}
	case core.LevelInfo:
		return []core.LogLevel{core.LevelError, core.LevelWarn, core.LevelInfo}
	default:
		return []core.LogLevel{core.LevelError, core.LevelWarn, core.LevelInfo, core.LevelDebug}
	}
}

func lspLogLevelLabel(language i18n.Language, level core.LogLevel) string {
	switch level {
	case core.LevelError:
		return i18n.Shared(language, "native.error")
	case core.LevelWarn:
		return i18n.Shared(language, "native.warning")
	case core.LevelInfo:
		return i18n.Shared(language, "native.logInfoLevel")
	default:
		return i18n.Shared(language, "native.debug")
	}
}

func lspLogTarget(shown *pluginServer, shownFailed *failedPluginServer) (targetKey, providerID, pluginID, directChannel string) {
	if shown != nil && shown.session != nil {
		pluginID = shown.session.PluginID
		targetKey = pluginID
		if targetKey == "" {
			targetKey = shown.session.LanguageID
		}
		providerID = shown.session.Session.ProviderID
		if providerID == "" {
			if pluginID != "" {
				providerID = pluginservice.LanguageServerProviderIDForContext(pluginID, shown.session.ContextID)
			} else {
				providerID = shown.session.LanguageID
			}
		}
		directChannel = shown.session.Session.Channel
		return targetKey, providerID, pluginID, directChannel
	}
	if shownFailed != nil {
		targetKey = shownFailed.displayID()
		pluginID = shownFailed.pluginID
		providerID = shownFailed.providerID
		if providerID == "" {
			if pluginID != "" {
				contextID := ""
				if shownFailed.project != nil {
					contextID = shownFailed.project.pluginContext.ContextID
				}
				providerID = pluginservice.LanguageServerProviderIDForContext(pluginID, contextID)
			} else {
				providerID = shownFailed.languageID
			}
		}
		return targetKey, providerID, pluginID, shownFailed.channel
	}
	return "", "", "", ""
}

func (a *App) resolveLSPLogSelection(servers []*pluginServer, failed []*failedPluginServer) (*pluginServer, *failedPluginServer) {
	v := &a.editor.lsp
	for _, entry := range failed {
		if entry.displayID() == v.plugin {
			return nil, entry
		}
	}
	if shown := lspLogServer(servers, v.plugin); shown != nil {
		v.plugin = shown.session.PluginID
		return shown, nil
	}
	if len(failed) > 0 {
		v.plugin = failed[0].displayID()
		return nil, failed[0]
	}
	return nil, nil
}

func (a *App) syncLSPLogSelected(p *project) {
	if p == nil || a.project != p || p.terms.bench.GroupOf(lspLogMember) == nil {
		return
	}
	shown, shownFailed := a.resolveLSPLogSelection(a.lspServers(), a.lspFailedServers())
	if shown == nil && shownFailed == nil {
		a.stopLSPLog()
		return
	}
	targetKey, providerID, pluginID, directChannel := lspLogTarget(shown, shownFailed)
	a.syncLSPLogTarget(targetKey, providerID, pluginID, directChannel)
}

func (a *App) syncLSPLogTarget(targetKey, providerID, pluginID, directChannel string) {
	if targetKey == "" || providerID == "" {
		return
	}
	v := &a.editor.lsp
	sameTarget := v.active && v.targetKey == targetKey && v.targetProvider == providerID
	if sameTarget && (directChannel == "" || v.channel == directChannel) {
		return
	}
	v.active = true
	v.targetKey = targetKey
	v.targetProvider = providerID
	v.activeQuery = logstore.Query{}
	v.currentSessionPath = ""
	v.list = ui.ListState{}
	v.seen = 0
	v.loadFailed = false
	v.filterErrors = nil
	v.liveQueue = nil
	v.needsRefresh = false
	v.queryGen++
	v.queryPending = false
	v.pendingClearGen = 0
	v.pendingClearTarget = ""
	v.filterGen++
	if v.filterTimer != nil {
		v.filterTimer.Stop()
		v.filterTimer = nil
	}
	v.clearDisplayedRows()

	if a.logSink == nil {
		v.channelPending = false
		if directChannel != "" {
			v.channel = directChannel
		} else {
			v.channel = ""
		}
		a.invalidator.Invalidate()
		return
	}

	a.ensureLSPLogSubscribed()

	if directChannel != "" {
		if v.channels == nil {
			v.channels = make(map[string]string)
		}
		v.channels[providerID] = directChannel
		v.channelGen++
		v.channelPending = false
		v.channel = directChannel
		a.refreshLSPLog()
		return
	}
	if cached := v.channels[providerID]; cached != "" {
		v.channelGen++
		v.channelPending = false
		v.channel = cached
		a.refreshLSPLog()
		return
	}
	if a.kernel == nil {
		v.channelPending = false
		v.channel = ""
		return
	}

	v.channel = ""
	v.channelPending = true
	v.channelGen++
	gen := v.channelGen
	p := a.project
	kernel := a.kernel
	a.background(p, lspLogQueryTimeout, func(ctx context.Context) func(*App) {
		subject, err := kernel.ResolveEngineLogSubject(ctx, core.EngineLogSubjectRequest{
			Role:       "language_server",
			ProviderID: providerID,
			PluginID:   pluginID,
		})
		return func(a *App) {
			v := &a.editor.lsp
			if !v.active || gen != v.channelGen {
				return
			}
			v.channelPending = false
			if err != nil {
				a.backgroundFailed("lsp_log_channel", err)
				v.loadFailed = true
				a.invalidator.Invalidate()
				return
			}
			if v.channels == nil {
				v.channels = make(map[string]string)
			}
			v.channels[providerID] = subject.Channel
			v.channel = subject.Channel
			a.refreshLSPLog()
		}
	})
}

func (a *App) ensureLSPLogSubscribed() {
	sink := a.logSink
	if sink == nil {
		return
	}
	v := &a.editor.lsp
	v.liveMu.Lock()
	if v.unsubscribe != nil || v.liveSubscribing {
		v.liveMu.Unlock()
		return
	}
	rev := v.liveRev
	v.liveSubscribing = true
	v.liveMu.Unlock()

	a.background(nil, lspLogQueryTimeout, func(context.Context) func(*App) {
		cancel := sink.Subscribe(func(batch []logstore.Batch) {
			copied := slices.Clone(batch)
			a.post(func(a *App) {
				a.enqueueLSPLogLive(rev, copied)
			})
		})
		v.liveMu.Lock()
		stillValid := v.liveRev == rev
		if stillValid {
			v.unsubscribe = cancel
			v.liveSubscribing = false
		}
		v.liveMu.Unlock()
		if !stillValid {
			cancel()
		}
		return nil
	})
}

func (a *App) selectLSPLogServer(plugin string) {
	a.editor.lsp.plugin = plugin
	a.syncLSPLogSelected(a.project)
	a.invalidator.Invalidate()
}

func (a *App) setLSPLogMinLevel(level core.LogLevel) {
	v := &a.editor.lsp
	if v.effectiveMinLevel() == level {
		return
	}
	v.minLevel = level
	v.list = ui.ListState{}
	v.seen = 0
	if v.active && v.channel != "" {
		a.refreshLSPLog()
	}
	a.invalidator.Invalidate()
}

func (a *App) setLSPLogFilter(text string) {
	v := &a.editor.lsp
	v.filter = text
	delay := lspLogFilterDebounce
	if v.debounceSet {
		delay = v.debounce
	}
	if delay <= 0 {
		a.replaceLSPLogFilter(text)
		return
	}
	v.filterGen++
	gen := v.filterGen
	if v.filterTimer != nil {
		v.filterTimer.Stop()
	}
	v.filterTimer = time.AfterFunc(delay, func() {
		a.post(func(a *App) {
			v := &a.editor.lsp
			if !v.active || gen != v.filterGen {
				return
			}
			v.filterTimer = nil
			a.replaceLSPLogFilter(v.filter)
		})
	})
}

func (a *App) replaceLSPLogFilter(text string) {
	v := &a.editor.lsp
	v.filterGen++
	if v.filterTimer != nil {
		v.filterTimer.Stop()
		v.filterTimer = nil
	}
	v.filter = text
	v.list = ui.ListState{}
	v.seen = 0
	if v.active && v.channel != "" {
		a.refreshLSPLog()
	}
	a.invalidator.Invalidate()
}

func (a *App) retryLSPLog() {
	v := &a.editor.lsp
	if !v.active {
		return
	}
	if v.channel == "" {
		shown, shownFailed := a.resolveLSPLogSelection(a.lspServers(), a.lspFailedServers())
		if shown == nil && shownFailed == nil {
			a.stopLSPLog()
			return
		}
		targetKey, providerID, pluginID, directChannel := lspLogTarget(shown, shownFailed)
		v.targetKey = ""
		a.syncLSPLogTarget(targetKey, providerID, pluginID, directChannel)
		return
	}
	a.refreshLSPLog()
}

func (a *App) refreshLSPLog() {
	v := &a.editor.lsp
	if !v.active || v.channel == "" || a.logSink == nil || a.kernel == nil {
		return
	}
	v.queryGen++
	gen := v.queryGen
	v.queryPending = true
	v.pendingClearGen = 0
	v.pendingClearTarget = ""
	v.needsRefresh = false
	v.liveQueue = nil
	v.loadFailed = false
	targetKey := v.targetKey
	q := logstore.Query{
		Session:         "current",
		Expression:      v.filter,
		ChannelPrefixes: []string{v.channel},
		Levels:          lspLogLevelsAtLeast(v.effectiveMinLevel()),
		AfterSequences:  maps.Clone(v.watermarks[targetKey]),
	}

	p := a.project
	kernel := a.kernel
	sink := a.logSink
	a.background(p, lspLogQueryTimeout, func(ctx context.Context) func(*App) {
		parsed, err := kernel.ParseLogFilter(ctx, q.Expression)
		var collection logstore.Collection
		if err == nil && len(parsed.Errors) == 0 {
			collection, err = sink.QueryWindow(ctx, q)
		}
		return func(a *App) {
			a.finishLSPLogQuery(gen, targetKey, q, parsed.Errors, collection, err)
		}
	})
}

func (a *App) finishLSPLogQuery(gen uint64, targetKey string, q logstore.Query, filterErrors []core.LogFilterDiagnostic, collection logstore.Collection, err error) {
	v := &a.editor.lsp
	if !v.active || gen != v.queryGen {
		return
	}
	isPendingClear := v.pendingClearGen == gen && v.pendingClearTarget == targetKey
	if isPendingClear {
		v.pendingClearGen = 0
		v.pendingClearTarget = ""
	}
	v.queryPending = false
	if err != nil {
		v.filterErrors = nil
		v.liveQueue = nil
		v.loadFailed = true
		a.backgroundFailed("lsp_log_query", err)
		a.invalidator.Invalidate()
		return
	}
	v.filterErrors = filterErrors
	v.loadFailed = false
	if len(filterErrors) > 0 {
		v.clearDisplayedRows()
		a.invalidator.Invalidate()
		return
	}
	v.activeQuery = q
	v.currentSessionPath = collection.CurrentSessionPath
	v.mergeSequences(targetKey, collection.Result.SessionSequences)
	if isPendingClear {
		if !isLSPLogQueryFiltered(q) {
			v.advanceWatermark(targetKey)
		} else {
			v.markClearedRecords(targetKey, collection.Result.Records)
		}
		v.clearDisplayedRows()
		if v.cleared == nil {
			v.cleared = make(map[string]bool)
		}
		v.cleared[targetKey] = true
		a.invalidator.Invalidate()
		if v.needsRefresh {
			v.needsRefresh = false
			a.refreshLSPLog()
		}
		return
	}
	visible := v.filterClearedRecords(targetKey, collection.Result.Records)
	v.rebuildRecords(visible)
	if len(v.records) > 0 && v.cleared != nil {
		v.cleared[targetKey] = false
	}
	a.invalidator.Invalidate()
	if v.needsRefresh {
		v.needsRefresh = false
		a.refreshLSPLog()
	}
}

func (a *App) enqueueLSPLogLive(rev uint64, batch []logstore.Batch) {
	v := &a.editor.lsp
	v.liveMu.Lock()
	currentRev := v.liveRev
	v.liveMu.Unlock()
	if !v.active || rev != currentRev || len(batch) == 0 {
		return
	}
	if len(v.filterErrors) > 0 || v.loadFailed {
		v.liveQueue = nil
		return
	}
	if v.channelPending || v.channel == "" || v.queryPending {
		v.needsRefresh = true
		return
	}
	matched := make([]logstore.Batch, 0, len(batch))
	for _, entry := range batch {
		if entry.Channel == v.channel {
			matched = append(matched, entry)
		}
	}
	if len(matched) == 0 {
		return
	}
	v.liveQueue = append(v.liveQueue, matched...)
	a.processLSPLogLive()
}

func (a *App) processLSPLogLive() {
	v := &a.editor.lsp
	if !v.active || v.liveBusy || len(v.liveQueue) == 0 || v.channel == "" || a.logSink == nil {
		return
	}
	if len(v.filterErrors) > 0 || v.loadFailed {
		v.liveQueue = nil
		return
	}
	if v.queryPending || v.channelPending {
		v.liveQueue = nil
		v.needsRefresh = true
		return
	}
	batch := v.liveQueue
	v.liveQueue = nil
	v.liveBusy = true

	v.liveMu.Lock()
	rev := v.liveRev
	v.liveMu.Unlock()
	gen := v.queryGen
	targetKey := v.targetKey
	q := v.activeQuery
	q.ChannelPrefixes = slices.Clone(q.ChannelPrefixes)
	q.Levels = slices.Clone(q.Levels)
	q.AfterSequences = maps.Clone(q.AfterSequences)

	p := a.project
	sink := a.logSink
	a.background(p, lspLogQueryTimeout, func(ctx context.Context) func(*App) {
		result, err := sink.QueryWindowBatch(ctx, batch, q)
		return func(a *App) {
			a.finishLSPLogLive(rev, gen, targetKey, result, err)
		}
	})
}

func (a *App) finishLSPLogLive(rev, gen uint64, targetKey string, result core.LogQueryResult, err error) {
	v := &a.editor.lsp
	v.liveMu.Lock()
	currentRev := v.liveRev
	v.liveMu.Unlock()
	if rev != currentRev {
		return
	}
	v.liveBusy = false
	if !v.active {
		return
	}
	if gen != v.queryGen {
		a.processLSPLogLive()
		return
	}
	if err != nil {
		v.loadFailed = true
		v.liveQueue = nil
		a.backgroundFailed("lsp_log_live", err)
		a.invalidator.Invalidate()
		return
	}
	v.loadFailed = false
	v.mergeSequences(targetKey, result.SessionSequences)
	v.appendRecords(targetKey, v.filterClearedRecords(targetKey, result.Records))
	a.invalidator.Invalidate()
	a.processLSPLogLive()
}

func isLSPLogFiltered(minLevel core.LogLevel, filter string) bool {
	return minLevel != core.LevelDebug || strings.TrimSpace(filter) != ""
}

func isLSPLogQueryFiltered(q logstore.Query) bool {
	if strings.TrimSpace(q.Expression) != "" {
		return true
	}
	return len(q.Levels) != len(lspLogMinLevels)
}

func (v *lspLogState) advanceWatermark(targetKey string) {
	if v.watermarks == nil {
		v.watermarks = make(map[string]map[string]uint64)
	}
	watermarks := maps.Clone(v.latestSequences[targetKey])
	if watermarks == nil {
		watermarks = make(map[string]uint64)
	}
	if session := sessionDirName(v.currentSessionPath); session != "" {
		for _, rec := range v.records {
			if rec.Seq > watermarks[session] {
				watermarks[session] = rec.Seq
			}
		}
	}
	v.watermarks[targetKey] = watermarks
	v.activeQuery.AfterSequences = maps.Clone(watermarks)
	delete(v.clearedRecords, targetKey)
}

func (v *lspLogState) markClearedRecords(targetKey string, records []core.LogRecord) {
	if targetKey == "" || len(records) == 0 {
		return
	}
	if v.clearedRecords == nil {
		v.clearedRecords = make(map[string]*lspLogClearedSet)
	}
	cleared := v.clearedRecords[targetKey]
	if cleared == nil {
		cleared = &lspLogClearedSet{}
		v.clearedRecords[targetKey] = cleared
	}
	for _, rec := range records {
		cleared.add(rec)
	}
}

func (v *lspLogState) filterClearedRecords(targetKey string, records []core.LogRecord) []core.LogRecord {
	if len(records) == 0 || targetKey == "" || v.clearedRecords == nil {
		return records
	}
	cleared := v.clearedRecords[targetKey]
	if cleared == nil || len(cleared.set) == 0 {
		return records
	}
	filtered := make([]core.LogRecord, 0, len(records))
	for _, rec := range records {
		if cleared.contains(rec) {
			continue
		}
		filtered = append(filtered, rec)
	}
	return filtered
}

func (a *App) clearLSPLogView() {
	v := &a.editor.lsp
	if !v.active || v.targetKey == "" {
		return
	}
	targetKey := v.targetKey
	if len(v.filterErrors) > 0 && v.filterTimer == nil && !v.queryPending {
		return
	}
	filtered := isLSPLogFiltered(v.effectiveMinLevel(), v.filter)
	pending := v.queryPending || v.activeQuery.Session == "" || v.filterTimer != nil ||
		(filtered != isLSPLogQueryFiltered(v.activeQuery)) ||
		(strings.TrimSpace(v.filter) != strings.TrimSpace(v.activeQuery.Expression))
	if v.filterTimer != nil {
		v.filterTimer.Stop()
		v.filterTimer = nil
		v.filterGen++
	}
	if v.cleared == nil {
		v.cleared = make(map[string]bool)
	}
	if !pending {
		if !filtered {
			v.advanceWatermark(targetKey)
		} else {
			v.markClearedRecords(targetKey, v.records)
		}
		v.queryGen++
		v.queryPending = false
		v.pendingClearGen = 0
		v.pendingClearTarget = ""
		v.needsRefresh = false
		v.liveQueue = nil
		v.cleared[targetKey] = true
		v.list = ui.ListState{}
		v.seen = 0
		v.clearDisplayedRows()
		a.invalidator.Invalidate()
		return
	}
	v.cleared[targetKey] = true
	v.list = ui.ListState{}
	v.seen = 0
	v.clearDisplayedRows()
	if v.channel != "" {
		a.refreshLSPLog()
		v.pendingClearGen = v.queryGen
		v.pendingClearTarget = targetKey
	} else {
		v.queryGen++
		v.queryPending = false
		v.pendingClearGen = 0
		v.pendingClearTarget = ""
		v.needsRefresh = false
		v.liveQueue = nil
	}
	a.invalidator.Invalidate()
}

func (a *App) stopLSPLog() {
	v := &a.editor.lsp
	v.active = false
	v.channelGen++
	v.channelPending = false
	v.queryGen++
	v.queryPending = false
	v.pendingClearGen = 0
	v.pendingClearTarget = ""
	v.needsRefresh = false
	v.filterGen++
	if v.filterTimer != nil {
		v.filterTimer.Stop()
		v.filterTimer = nil
	}
	v.liveMu.Lock()
	v.liveRev++
	v.liveSubscribing = false
	unsub := v.unsubscribe
	v.unsubscribe = nil
	v.liveMu.Unlock()
	if unsub != nil {
		unsub()
	}
	v.liveQueue = nil
	v.liveBusy = false
	v.seen = 0
	v.loadFailed = false
	v.filterErrors = nil
	v.clearDisplayedRows()
}

func (a *App) resetLSPLog() {
	a.stopLSPLog()
	v := &a.editor.lsp
	v.plugin = ""
	v.targetKey = ""
	v.targetProvider = ""
	v.channel = ""
	v.channels = nil
	v.watermarks = nil
	v.latestSequences = nil
	v.cleared = nil
	v.clearedRecords = nil
	v.pendingClearGen = 0
	v.pendingClearTarget = ""
	v.currentSessionPath = ""
	v.activeQuery = logstore.Query{}
	v.filter = ""
	v.minLevel = ""
	v.list = ui.ListState{}
}

func (v *lspLogState) mergeSequences(targetKey string, sequences map[string]uint64) {
	if targetKey == "" || len(sequences) == 0 {
		return
	}
	if v.latestSequences == nil {
		v.latestSequences = make(map[string]map[string]uint64)
	}
	held := v.latestSequences[targetKey]
	if held == nil {
		held = make(map[string]uint64, len(sequences))
		v.latestSequences[targetKey] = held
	}
	for session, seq := range sequences {
		if seq > held[session] {
			held[session] = seq
		}
	}
}

func (v *lspLogState) clearDisplayedRows() {
	v.records = nil
	v.recordRows = nil
	v.rows = nil
	v.measuredCount = 0
	v.widest = 0
	v.version++
}

func (v *lspLogState) rebuildRecords(records []core.LogRecord) {
	if len(records) > lspLogMaxRecords {
		records = records[len(records)-lspLogMaxRecords:]
	}
	v.records = slices.Clone(records)
	v.recordRows = make([]int, 0, len(records))
	v.rows = make([]lspLogRow, 0, len(records))
	for _, rec := range records {
		formatted := formatLSPLogRecord(rec)
		v.recordRows = append(v.recordRows, len(formatted))
		v.rows = append(v.rows, formatted...)
	}
	v.measuredCount = 0
	v.widest = 0
	v.version++
}

func (v *lspLogState) appendRecords(targetKey string, incoming []core.LogRecord) {
	if len(incoming) == 0 {
		return
	}
	retained := make(map[lspLogLiveKey]struct{}, len(v.records))
	for _, rec := range v.records {
		retained[lspLogLiveKey{ts: rec.Ts, seq: rec.Seq, channel: rec.Channel}] = struct{}{}
	}
	var additions []core.LogRecord
	for _, rec := range incoming {
		key := lspLogLiveKey{ts: rec.Ts, seq: rec.Seq, channel: rec.Channel}
		if _, ok := retained[key]; ok {
			continue
		}
		retained[key] = struct{}{}
		additions = append(additions, rec)
	}
	if len(additions) == 0 {
		return
	}
	if len(additions) > lspLogMaxRecords {
		additions = additions[len(additions)-lspLogMaxRecords:]
	}
	for _, rec := range additions {
		formatted := formatLSPLogRecord(rec)
		v.records = append(v.records, rec)
		v.recordRows = append(v.recordRows, len(formatted))
		v.rows = append(v.rows, formatted...)
	}
	if removed := len(v.records) - lspLogMaxRecords; removed > 0 {
		dropRows := 0
		for _, count := range v.recordRows[:removed] {
			dropRows += count
		}
		evictedMaxWidth := false
		for _, row := range v.rows[:dropRows] {
			if row.measured && row.width >= v.widest {
				evictedMaxWidth = true
				break
			}
		}
		v.records = slices.Delete(v.records, 0, removed)
		v.recordRows = slices.Delete(v.recordRows, 0, removed)
		v.rows = slices.Delete(v.rows, 0, dropRows)
		v.measuredCount = max(0, v.measuredCount-dropRows)
		if evictedMaxWidth {
			v.widest = 0
			limit := min(v.measuredCount, len(v.rows))
			for i := 0; i < limit; i++ {
				v.widest = max(v.widest, v.rows[i].width)
			}
		}
	}
	if v.cleared != nil {
		v.cleared[targetKey] = false
	}
	v.version++
}

func (v *lspLogState) measureNewRows(canvas *gfx.Canvas) {
	if canvas == nil || v.measuredCount >= len(v.rows) {
		return
	}
	style := gfx.TextStyle{Size: lspLogFont, Weight: gfx.WeightRegular, Mono: true}
	for i := v.measuredCount; i < len(v.rows); i++ {
		row := &v.rows[i]
		width := canvas.TextWidthStyle(row.text, style)
		if row.tag != "" {
			width += canvas.TextWidthStyle(row.tag, style) + lspLogGap
		}
		row.width = width
		row.measured = true
		v.widest = max(v.widest, width)
	}
	v.measuredCount = len(v.rows)
}

func splitLSPLogLines(text string) []string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimRight(strings.ReplaceAll(line, "\t", lspLogTab), " \r")
		if line == "" {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

func formatExtraLSPLogFields(fields map[string]string, hasDiagnostic bool) string {
	if len(fields) == 0 {
		return ""
	}
	keys := slices.Sorted(maps.Keys(fields))
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		if key == "server" {
			continue
		}
		if hasDiagnostic && (key == "diagnostic" || key == "severity") {
			continue
		}
		val := strings.TrimRight(strings.ReplaceAll(strings.ReplaceAll(fields[key], "\r", ""), "\t", lspLogTab), " ")
		if val == "" {
			continue
		}
		parts = append(parts, key+"="+val)
	}
	return strings.Join(parts, " ")
}

func formatLSPLogRecord(record core.LogRecord) []lspLogRow {
	tag := ""
	if record.Level != "" {
		tag = "[" + string(record.Level) + "]"
	}
	prefix := ""
	if record.EpochMs > 0 {
		prefix = time.UnixMilli(record.EpochMs).Format("15:04:05.000") + " "
	}

	if diag, ok := record.Fields["diagnostic"]; ok {
		if lines := splitLSPLogLines(diag); len(lines) > 0 {
			extra := formatExtraLSPLogFields(record.Fields, true)
			firstText := prefix + lines[0]
			if extra != "" {
				firstText += " " + extra
			}
			rows := make([]lspLogRow, 0, len(lines))
			rows = append(rows, lspLogRow{level: record.Level, tag: tag, text: firstText})
			for _, line := range lines[1:] {
				rows = append(rows, lspLogRow{level: record.Level, text: line})
			}
			return rows
		}
	}

	msg := strings.TrimSpace(record.Msg)
	if msg == "" {
		msg = record.Event
	}
	msg = strings.TrimRight(strings.ReplaceAll(strings.ReplaceAll(msg, "\r", ""), "\t", lspLogTab), " ")
	extra := formatExtraLSPLogFields(record.Fields, false)
	firstText := prefix + msg
	if extra != "" {
		if firstText != "" {
			firstText += " "
		}
		firstText += extra
	}
	return []lspLogRow{{
		level: record.Level,
		tag:   tag,
		text:  firstText,
	}}
}

func sessionDirName(sessionPath string) string {
	const prefix = "sessions/"
	if strings.HasPrefix(sessionPath, prefix) {
		return sessionPath[len(prefix):]
	}
	return sessionPath
}
