package workbench

import (
	"context"
	"errors"
	"os"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/sysinfo"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The memory monitor shows what this Lithe instance holds: the main process and every process
// that belongs to it, which Core picks out of the system's process table and sums by part
// (processMemory.summarize). The window only reads the table and names the processes it
// started: the language servers and the plugin services. The status bar item shows the total;
// on macOS it is only a chip icon, as the earlier client had, with the figures in its tooltip.
// A click opens the details, which are read more often while they are shown. Reading runs in
// the background and a failure only leaves the figures out: it never holds up the window.
//
// Every platform reports memory the same way: what is in memory, and apart from it what the
// system compressed or wrote out to disk. The processor and graphics use are the change of
// the processes' counters since the previous reading, which Core keeps in the baseline it
// returns and the next request sends back. Graphics use is read only while the details are
// shown, for the processes of the last baseline, as reading it costs more than the table.

const (
	// memorySampleInterval is how often the processes are read while the details are shut,
	// and memoryDetailInterval while they are open. A reading only starts from a paint of the
	// status item, so a window that does not paint does not read.
	memorySampleInterval = 10 * time.Second
	memoryDetailInterval = time.Second
	memorySampleTimeout  = 5 * time.Second
	// memoryPaintMargin is how long after a reading is due the paint that takes it is asked for,
	// as a paint can come a moment before the time it was asked for.
	memoryPaintMargin = 10 * time.Millisecond

	memoryPanelWidth  = 540
	memoryListHeight  = 220
	memoryBarHeight   = 6
	memoryBarGap      = 2
	memoryDotSize     = 8
	memoryRowHeight   = 22
	memoryChevronSlot = 14
	memoryChevronSize = 11
	memoryChildIndent = 22
	memoryHeaderGap   = 6
	memorySectionGap  = 10
	// memoryPercentWidth and memorySizeWidth are the widths of the figure columns, which line
	// the legend and the list up under their headings; with them the panel leaves a part's name
	// and process count, as "Language servers 2 processes", room to show in full.
	memoryPercentWidth = 44
	memorySizeWidth    = 80
	memoryColumnGap    = 6
)

// memoryEpoch starts the clock the readings are timed by, which only moves forward, so a
// change of the wall clock does not skew a percentage.
var memoryEpoch = time.Now()

// processMemoryKernel is the Core command the memory monitor asks.
type processMemoryKernel interface {
	SummarizeProcessMemory(ctx context.Context, request core.MemoryRequest) (core.MemorySummary, error)
}

// memoryState is the last reading.
type memoryState struct {
	open      bool
	sampling  bool
	sampledAt time.Time
	// summary is the last reading Core summed; read is true once one arrived and failed while
	// the last one failed, which hides the figures rather than leaving stale ones.
	summary core.MemorySummary
	read    bool
	failed  bool
	// names are the display names of the installed plugins, read as the details open; nil
	// until then, which names a process by its plugin ID.
	names *memoryNames
	// naming says the names are being read. The request of the last reading is kept meanwhile,
	// so they can be put on its figures without reading the processes again; readings counts
	// the readings kept, which tells such a naming that a newer one came first.
	naming   bool
	request  *core.MemoryRequest
	readings int
	// expanded records which grouped entries (by GroupID) are unfolded in the process list.
	expanded map[string]bool
}

// memoryNames are the display names the details give the processes started for plugins.
type memoryNames struct {
	// plugins maps a plugin ID to its manifest's name.
	plugins map[string]string
	// languages maps a plugin ID and a language ID to the title the plugin declares.
	languages map[[2]string]string
}

// memoryNamesOf collects the names of the installed plugins and of their language servers.
func memoryNamesOf(facts []settingswindow.PluginFacts) *memoryNames {
	names := &memoryNames{plugins: map[string]string{}, languages: map[[2]string]string{}}
	for _, item := range facts {
		names.plugins[item.ID] = pluginFactsName(item)
		for _, capability := range item.Capabilities {
			if capability.Kind == settingswindow.CapabilityLanguageServer && capability.Title != "" {
				names.languages[[2]string{item.ID, capability.ID}] = capability.Title
			}
		}
	}
	return names
}

// plugin is the name of the plugin with the ID, or the ID when its manifest was not read.
func (n *memoryNames) plugin(id string) string {
	if n != nil && n.plugins[id] != "" {
		return n.plugins[id]
	}
	return id
}

// languageServerRole names a language server inside its plugin's group: the language when
// known and distinct from the plugin name, else a concise generic role label.
func (n *memoryNames) languageServerRole(language i18n.Language, pluginID, languageID string) string {
	if languageID == "" {
		return i18n.Shared(language, "desktop.memory.roleLanguageServerGeneric")
	}
	title := languageID
	if n != nil && n.languages[[2]string{pluginID, languageID}] != "" {
		title = n.languages[[2]string{pluginID, languageID}]
	}
	if strings.EqualFold(title, n.plugin(pluginID)) {
		return i18n.Shared(language, "desktop.memory.roleLanguageServerGeneric")
	}
	return i18n.SharedFormat(language, "desktop.memory.roleLanguageServer", map[string]string{"language": title})
}

// toggleMemoryGroup folds or unfolds a grouped entry in the memory details list.
func (a *App) toggleMemoryGroup(groupID string) {
	if groupID == "" {
		return
	}
	if a.memory.expanded == nil {
		a.memory.expanded = map[string]bool{}
	}
	a.memory.expanded[groupID] = !a.memory.expanded[groupID]
}

// toggleMemoryDetails opens or shuts the details. Opening them reads at once, before the popover
// is painted, so the figures of that moment show and not the last ones; a reading that runs
// already serves as well. Opening also reads the plugin names again, so a plugin installed since
// is named. Shutting them reads nothing.
func (a *App) toggleMemoryDetails() {
	m := &a.memory
	m.open = !m.open
	if !m.open {
		return
	}
	if !m.sampling {
		m.sampledAt = time.Time{}
		a.sampleMemory(a.now())
	}
	a.readMemoryNames()
}

// readMemoryNames reads the installed plugins' manifests in the background for the names of
// the processes started for them, then names the last reading's processes by them. It does not
// read the processes again: names change no figure.
func (a *App) readMemoryNames() {
	if a.plugins == nil {
		return
	}
	a.memory.naming = true
	a.background(nil, pluginStateTimeout, func(ctx context.Context) func(*App) {
		entries, err := a.plugins.CurrentInstalled(ctx)
		facts, factsErr := installedPluginFacts(ctx, a.plugins, entries, nil)
		err = errors.Join(err, factsErr)
		names := memoryNamesOf(facts)
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("memory_plugin_names", err)
			}
			m := &a.memory
			request := m.request
			m.naming, m.request = false, nil
			if reflect.DeepEqual(names, m.names) {
				return
			}
			m.names = names
			if request != nil {
				a.nameMemoryReading(*request)
			}
		}
	})
}

// nameMemoryReading has Core sum the last reading's table again with the names now known. The
// table and its baseline are the same, so only the names change.
func (a *App) nameMemoryReading(request core.MemoryRequest) {
	request.Roles = a.memoryRoles()
	kernel, reading := a.kernel, a.memory.readings
	a.background(nil, memorySampleTimeout, func(ctx context.Context) func(*App) {
		summary, err := kernel.SummarizeProcessMemory(ctx, request)
		return func(a *App) {
			if err != nil {
				a.backgroundFailed("memory_names", err)
				return
			}
			if m := &a.memory; m.readings == reading && !m.failed {
				m.summary = summary
			}
		}
	})
}

// due is how long after now the next reading is due, zero or less when it is.
func (m *memoryState) due(now time.Time) time.Duration {
	if m.sampledAt.IsZero() {
		return 0
	}
	interval := memorySampleInterval
	if m.open {
		interval = memoryDetailInterval
	}
	return m.sampledAt.Add(interval).Sub(now)
}

// sampleMemory starts a background reading when the last one is old enough. The status item
// calls it as it is declared, so a hidden item reads nothing.
func (a *App) sampleMemory(now time.Time) {
	m := &a.memory
	if m.sampling || m.due(now) > 0 {
		return
	}
	m.sampling, m.sampledAt = true, now
	reading := memoryReading{host: int64(os.Getpid()), roles: a.memoryRoles(), previous: m.summary.Baseline}
	if m.open {
		reading.gpu = map[int]bool{int(reading.host): true}
		if reading.previous != nil {
			for _, process := range reading.previous.Processes {
				reading.gpu[int(process.ProcessID)] = true
			}
		}
	}
	if runtime.GOOS == "windows" {
		// Task Manager shows a process's processor use as a share of every logical processor.
		reading.logicalProcessors = runtime.NumCPU()
	}
	kernel, names := a.kernel, m.names
	a.background(nil, memorySampleTimeout, func(ctx context.Context) func(*App) {
		request, err := readMemoryRequest(reading)
		var summary core.MemorySummary
		if err == nil {
			summary, err = kernel.SummarizeProcessMemory(ctx, request)
		}
		return func(a *App) {
			a.memorySampled(summary, err)
			switch m := &a.memory; {
			case err != nil:
			case m.names != names:
				// The names arrived while the processes were read.
				a.nameMemoryReading(request)
			case m.naming:
				m.request = &request
			}
		}
	})
}

// memoryReading is what one reading sends Core besides the table: the host, the roles of the
// processes the window started, the baseline of the last reading, the processes whose
// graphics use is read, and the logical processors a processor percentage is a share of, or
// zero for one processor.
type memoryReading struct {
	host              int64
	roles             []core.MemoryRole
	previous          *core.MemoryBaseline
	gpu               map[int]bool
	logicalProcessors int
}

// memorySampled keeps a reading. Only the first failure after a reading is logged, so a
// table that cannot be read is not logged every few seconds.
func (a *App) memorySampled(summary core.MemorySummary, err error) {
	m := &a.memory
	m.sampling = false
	if err != nil {
		if !m.failed {
			a.backgroundFailed("memory_sample", err)
		}
		m.failed = true
		return
	}
	m.summary, m.read, m.failed = summary, true, false
	m.readings++
}

// readMemoryRequest reads the process table and makes the request that has Core sum what the
// instance of the host holds and how much it used since the previous reading.
func readMemoryRequest(reading memoryReading) (core.MemoryRequest, error) {
	before := time.Since(memoryEpoch)
	table, err := sysinfo.Processes(sysinfo.Options{GPU: reading.gpu})
	if err != nil {
		return core.MemoryRequest{}, err
	}
	// The table is timed by the middle of its reading, which takes some milliseconds.
	sampledAt := uint64((before + (time.Since(memoryEpoch)-before)/2) / time.Microsecond)
	request := core.MemoryRequest{
		HostProcessID: reading.host,
		Processes:     memoryProcesses(table),
		Roles:         reading.roles,
		SampledAt:     &sampledAt,
		Previous:      reading.previous,
	}
	if reading.logicalProcessors > 0 {
		request.LogicalProcessors = &reading.logicalProcessors
	}
	return request, nil
}

// memoryProcesses converts a native process table into the rows Core summarizes.
func memoryProcesses(table []sysinfo.Process) []core.MemoryProcess {
	processes := make([]core.MemoryProcess, 0, len(table))
	for _, row := range table {
		process := core.MemoryProcess{
			ProcessID:       int64(row.PID),
			ParentProcessID: int64(row.ParentPID),
			Name:            row.Name,
			Bytes:           row.MemoryBytes,
			CompressedBytes: row.CompressedBytes,
			GPUMemoryBytes:  row.GPUMemoryBytes,
			CPUTime:         row.CPUTime,
		}
		for _, engine := range row.GPUEngines {
			process.GPUEngines = append(process.GPUEngines, core.GPUEngineTime{Engine: engine.Name, BusyTime: engine.BusyTime})
		}
		// A zero is a fact the system did not give, which the request leaves out.
		if row.ResponsiblePID != 0 {
			responsible := int64(row.ResponsiblePID)
			process.ResponsibleProcessID = &responsible
		}
		if row.StartTime != 0 {
			start := row.StartTime
			process.StartTime = &start
		}
		processes = append(processes, process)
	}
	return processes
}

// memoryTabs returns every open workbench tab in this window so plugin processes started by
// another tab are attributed to their plugins rather than falling back to raw process names.
func (a *App) memoryTabs() []*App {
	if a.sessions != nil && len(a.sessions.list) > 0 {
		return a.sessions.list
	}
	return []*App{a}
}

// memoryRoles names every plugin process the window started: language servers, shared plugin
// host services, standalone build provider backends and VCS provider backends, each tagged with
// its plugin's group ID and display name so Core folds them under one plugin row.
func (a *App) memoryRoles() []core.MemoryRole {
	language := a.language()
	names := a.memory.names
	var roles []core.MemoryRole
	seenPID := map[int]bool{}
	add := func(pid int, kind, pluginID, roleName string) {
		if pid <= 0 || seenPID[pid] {
			return
		}
		seenPID[pid] = true
		roles = append(roles, core.MemoryRole{
			ProcessID: int64(pid),
			Kind:      kind,
			Name:      roleName,
			GroupID:   pluginID,
			GroupName: names.plugin(pluginID),
		})
	}
	tabs := a.memoryTabs()
	for _, tab := range tabs {
		for _, server := range tab.lspServers() {
			add(server.session.Session.ProcessID, core.MemoryRoleLanguageServer, server.session.PluginID,
				names.languageServerRole(language, server.session.PluginID, server.session.LanguageID))
		}
	}
	pluginServiceLabel := i18n.Shared(language, "desktop.memory.rolePluginService")
	for _, tab := range tabs {
		if tab.plugins == nil || tab.plugins.Host == nil {
			continue
		}
		for _, id := range tab.plugins.Host.RunningPlugins() {
			if session := tab.plugins.Host.Running(id); session != nil {
				add(session.Session.ProcessID, core.MemoryRolePluginService, id, pluginServiceLabel)
			}
		}
	}
	buildServiceLabel := i18n.Shared(language, "desktop.memory.roleBuildService")
	vcsServiceLabel := i18n.Shared(language, "desktop.memory.roleVcsService")
	for _, tab := range tabs {
		p := tab.project
		if p == nil {
			continue
		}
		p.buildSessions.mu.Lock()
		buildKeys := make([]string, 0, len(p.buildSessions.providers))
		for key := range p.buildSessions.providers {
			buildKeys = append(buildKeys, key)
		}
		sort.Strings(buildKeys)
		for _, key := range buildKeys {
			client := p.buildSessions.providers[key]
			if client == nil || client.Closed() {
				continue
			}
			pluginID, _, _ := strings.Cut(key, "\x00")
			add(client.Session().ProcessID, core.MemoryRolePluginService, pluginID, buildServiceLabel)
		}
		p.buildSessions.mu.Unlock()

		if p.vcs.sessions != nil {
			p.vcs.sessions.mu.Lock()
			vcsKeys := make([]string, 0, len(p.vcs.sessions.clients))
			for key := range p.vcs.sessions.clients {
				vcsKeys = append(vcsKeys, key)
			}
			sort.Strings(vcsKeys)
			for _, key := range vcsKeys {
				client := p.vcs.sessions.clients[key]
				if client == nil || client.Closed() {
					continue
				}
				pluginID, _, _ := strings.Cut(key, "\x00")
				add(client.Session().ProcessID, core.MemoryRolePluginService, pluginID, vcsServiceLabel)
			}
			p.vcs.sessions.mu.Unlock()
		}
	}
	return roles
}

// memorySize writes bytes as the monitor shows them: whole megabytes below a gigabyte, then
// gigabytes with two decimals below ten and one above. Both are binary units, as Activity
// Monitor and Task Manager count; a process that holds less than a megabyte is not shown as 0.
func memorySize(language i18n.Language, bytes uint64) string {
	const megabyte, gigabyte = 1 << 20, 1 << 30
	if bytes > 0 && bytes < megabyte {
		return i18n.Shared(language, "desktop.memory.belowMegabyte")
	}
	if rounded := (bytes + megabyte/2) / megabyte; rounded < 1024 {
		return i18n.SharedFormat(language, "desktop.memory.megabytes", map[string]string{"value": strconv.FormatUint(rounded, 10)})
	}
	gigabytes := float64(bytes) / gigabyte
	decimals := 2
	if gigabytes >= 9.995 {
		decimals = 1
	}
	return i18n.SharedFormat(language, "desktop.memory.gigabytes", map[string]string{"value": strconv.FormatFloat(gigabytes, 'f', decimals, 64)})
}

// category is the reading's sum of one part.
func (m *memoryState) category(kind string) core.MemoryCategory {
	for _, category := range m.summary.Categories {
		if category.Kind == kind {
			return category
		}
	}
	return core.MemoryCategory{Kind: kind}
}

// shown is true when the figures of the last reading can be shown.
func (m *memoryState) shown() bool { return m.read && !m.failed }

// memoryStatusText is the status bar readout: the total and the main process's share, or the
// item's name while there is no reading. macOS shows the icon instead.
func (a *App) memoryStatusText() string {
	m := &a.memory
	if !m.shown() {
		return a.text.Status.Memory
	}
	language := a.language()
	return i18n.SharedFormat(language, "desktop.memory.status", map[string]string{
		"total": memorySize(language, m.summary.TotalBytes), "lithe": memorySize(language, m.category(core.MemoryHost).Bytes),
	})
}

// memoryTooltip is what the status item's tooltip and accessibility value give.
func (a *App) memoryTooltip() string {
	m := &a.memory
	if !m.shown() {
		return a.text.Status.Memory
	}
	language := a.language()
	return i18n.SharedFormat(language, "desktop.memory.tooltip", map[string]string{
		"total": memorySize(language, m.summary.TotalBytes), "lithe": memorySize(language, m.category(core.MemoryHost).Bytes),
	})
}

// memoryShowsIcon is true where the status item is the chip icon alone.
func memoryShowsIcon() bool { return runtime.GOOS == "darwin" }

// memoryStatusItem declares the status item's content, the chip icon on macOS and the readout
// elsewhere, and reads the memory when the last reading is old enough.
func (a *App) memoryStatusItem() {
	a.sampleMemory(a.now())
	if memoryShowsIcon() {
		ui.Icon(icons.Cpu).Size(chromeMarkSize, chromeMarkSize).Color(a.colors.Subtle)
		return
	}
	a.chromeStatusLabel(a.memoryStatusText())
}

// memoryKindLabel names a part of the instance.
func memoryKindLabel(language i18n.Language, kind string) string {
	switch kind {
	case core.MemoryHost:
		return i18n.Shared(language, "desktop.memory.host")
	case core.MemoryLanguageServer:
		return i18n.Shared(language, "desktop.memory.languageServers")
	case core.MemoryPluginService:
		return i18n.Shared(language, "desktop.memory.services")
	case core.MemorySystemHelper:
		return i18n.Shared(language, "desktop.memory.systemHelpers")
	}
	return i18n.Shared(language, "desktop.memory.childProcesses")
}

// memoryColor is the color that marks a part in the bar, the legend and the list. No part
// is red, which would read as a fault; the system helpers take the purple of IDEA's expUI.
func (a *App) memoryColor(kind string) gfx.Color {
	switch kind {
	case core.MemoryHost:
		return a.colors.Accent
	case core.MemoryLanguageServer:
		return a.colors.Success
	case core.MemoryPluginService:
		return a.colors.Warning
	case core.MemorySystemHelper:
		return pick(a.colors.Dark, 0xB589EC, 0x834DF0)
	}
	return a.colors.Subtle
}

// memoryHelp is the explanation behind the details' ⓘ: what is counted, and which figure the
// system gives for each process.
func memoryHelp(language i18n.Language) string {
	help := i18n.Shared(language, "desktop.memory.help") + "\n\n" + i18n.Shared(language, "desktop.memory.helpFigures")
	switch runtime.GOOS {
	case "darwin":
		help += "\n\n" + i18n.Shared(language, "desktop.memory.helpMacOS")
	case "windows":
		help += "\n\n" + i18n.Shared(language, "desktop.memory.helpWindows")
	case "linux":
		help += "\n\n" + i18n.Shared(language, "desktop.memory.helpLinux")
	}
	return help
}

// memoryParts are the parts the details show: the main process always, the others while they
// hold something.
func (m *memoryState) parts() []core.MemoryCategory {
	parts := make([]core.MemoryCategory, 0, len(m.summary.Categories))
	for _, category := range m.summary.Categories {
		if category.Kind == core.MemoryHost || category.Bytes > 0 || category.ProcessCount > 0 {
			parts = append(parts, category)
		}
	}
	return parts
}

// memoryDetails is the popover the status item opens: the total, a bar of the parts and their
// sums, then the largest processes of the instance other than the main one.
func (a *App) memoryDetails(anchor ui.Box) {
	m := &a.memory
	if !m.open {
		return
	}
	// The details refresh on their own: the paint asked for takes the next reading, and one that
	// comes early asks for the rest of the time. A reading that runs repaints the window itself
	// when it ends.
	if !m.sampling {
		ui.Canvas().RequestFrameIn(max(m.due(a.now()), 0) + memoryPaintMargin)
	}
	language := a.language()
	spec := ui.PopoverSpec{Side: components.PopoverTop, Align: ui.End, Offset: chromeMenuOffset, Width: memoryPanelWidth, ConsumeOutsidePress: true}
	ui.Key("memoryDetails")
	ui.Popover(anchor, &m.open, spec, func() {
		ui.Column().FillWidth().Gap(memorySectionGap).Children(func() {
			a.memoryHeader(language)
			switch {
			case m.failed:
				ui.Text(i18n.Shared(language, "desktop.memory.unavailable")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			case !m.read:
				ui.Text(i18n.Shared(language, "desktop.memory.reading")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			default:
				parts := m.parts()
				columns := m.columns()
				a.memoryStats(language)
				ui.Part("bar")
				a.memoryBar(parts)
				ui.Part("legend")
				a.memoryLegend(language, parts, columns)
				ui.Divider()
				ui.Part("entries")
				a.memoryEntries(language, columns)
			}
		})
	})
}

// memoryHeader declares the details' title, the ⓘ with what is counted, and the total.
func (a *App) memoryHeader(language i18n.Language) {
	m := &a.memory
	ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(memoryHeaderGap).Children(func() {
		ui.Text(i18n.Shared(language, "desktop.memory.title")).Weight(gfx.WeightSemibold).Shrink(0)
		ui.Part("help")
		ui.Button(i18n.Shared(language, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
			Tooltip(memoryHelp(language))
		ui.Row().Grow(1)
		if m.shown() {
			ui.Text(memorySize(language, m.summary.TotalBytes)).Weight(gfx.WeightSemibold).Shrink(0)
		}
	})
}

// memoryBar declares the parts side by side, each as wide as its share of the total.
func (a *App) memoryBar(parts []core.MemoryCategory) {
	total := a.memory.summary.TotalBytes
	ui.Row().FillWidth().Height(memoryBarHeight).Gap(memoryBarGap).Children(func() {
		for i, part := range parts {
			if part.Bytes == 0 || total == 0 {
				continue
			}
			ui.KeyInt(i)
			ui.Row().Basis(0).Grow(float32(float64(part.Bytes) / float64(total))).MinWidth(memoryBarHeight).
				Height(memoryBarHeight).Radius(memoryBarHeight / 2).Background(a.memoryColor(part.Kind))
		}
	})
}

// memoryColumns are the figure columns the legend and the list show besides what is in
// memory. Core gives a figure for every part and entry or for none, so one summary decides.
type memoryColumns struct {
	cpu, gpu, compressed bool
}

// columns are the columns of the last reading's figures.
func (m *memoryState) columns() memoryColumns {
	usage := m.summary.MemoryUsage
	return memoryColumns{cpu: usage.CPUPercent != nil, gpu: usage.GPUPercent != nil, compressed: usage.CompressedBytes != nil}
}

// memoryPercent writes a use with its tenth, as Activity Monitor and Task Manager show it.
func memoryPercent(language i18n.Language, value *float64) string {
	if value == nil {
		return ""
	}
	return i18n.SharedFormat(language, "desktop.memory.percent", map[string]string{"value": strconv.FormatFloat(*value, 'f', 1, 64)})
}

// memoryStats declares the instance's figures beyond what is in memory, the total of which the
// header shows: what is compressed or swapped out, graphics memory, and the processor and
// graphics use. A figure the reading does not have is left out, and the line with all of them.
func (a *App) memoryStats(language i18n.Language) {
	usage := a.memory.summary.MemoryUsage
	var stats []string
	if usage.CompressedBytes != nil {
		stats = append(stats, i18n.SharedFormat(language, "desktop.memory.statCompressed", map[string]string{"value": memorySize(language, *usage.CompressedBytes)}))
	}
	if usage.GPUMemoryBytes != nil && *usage.GPUMemoryBytes > 0 {
		stats = append(stats, i18n.SharedFormat(language, "desktop.memory.statGPUMemory", map[string]string{"value": memorySize(language, *usage.GPUMemoryBytes)}))
	}
	if usage.CPUPercent != nil {
		stats = append(stats, i18n.SharedFormat(language, "desktop.memory.statCPU", map[string]string{"value": memoryPercent(language, usage.CPUPercent)}))
	}
	if usage.GPUPercent != nil {
		stats = append(stats, i18n.SharedFormat(language, "desktop.memory.statGPU", map[string]string{"value": memoryPercent(language, usage.GPUPercent)}))
	}
	if len(stats) == 0 {
		return
	}
	ui.Text(strings.Join(stats, i18n.Shared(language, "desktop.memory.statSeparator"))).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().FillWidth()
}

// memoryHeadings declares the names of the figure columns above the legend, right-aligned over
// the figures they name.
func (a *App) memoryHeadings(language i18n.Language, columns memoryColumns) {
	small := a.theme.Metrics.FontSizeS
	heading := func(text string, width float32) {
		ui.Text(text).FontSize(small).Color(a.colors.Subtle).Width(width).Shrink(0).TextEnd().Ellipsis()
	}
	ui.Row().FillWidth().Height(memoryRowHeight).Shrink(0).Items(ui.Center).Gap(memoryColumnGap).Children(func() {
		ui.Row().Grow(1)
		if columns.cpu {
			heading(i18n.Shared(language, "desktop.memory.columnCPU"), memoryPercentWidth)
		}
		if columns.gpu {
			heading(i18n.Shared(language, "desktop.memory.columnGPU"), memoryPercentWidth)
		}
		heading(i18n.Shared(language, "desktop.memory.columnInMemory"), memorySizeWidth)
		if columns.compressed {
			heading(i18n.Shared(language, "desktop.memory.columnCompressed"), memorySizeWidth)
		}
	})
}

// memoryLegend declares the column headings, then one row per part: its color, name, process
// count and figures.
func (a *App) memoryLegend(language i18n.Language, parts []core.MemoryCategory, columns memoryColumns) {
	ui.Column().FillWidth().Children(func() {
		ui.Part("headings")
		a.memoryHeadings(language, columns)
		for i, part := range parts {
			ui.KeyInt(i)
			a.memoryRow(language, memoryLine{
				kind: part.Kind, name: memoryKindLabel(language, part.Kind), processes: part.ProcessCount, bytes: part.Bytes, usage: part.MemoryUsage,
			}, columns)
		}
	})
}

// memoryEntries declares the largest processes of the instance other than the main one, each
// with what Core counts under it, and the sum of the ones past the list.
func (a *App) memoryEntries(language i18n.Language, columns memoryColumns) {
	summary := &a.memory.summary
	ui.Column().FillWidth().Gap(memorySectionGap).Children(func() {
		ui.Text(i18n.Shared(language, "desktop.memory.processes")).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightSemibold).Color(a.colors.Subtle)
		if len(summary.Entries) == 0 {
			ui.Text(i18n.Shared(language, "desktop.memory.noOtherProcesses")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			return
		}
		ui.Part("list")
		hasGroups := false
		for _, entry := range summary.Entries {
			if entry.GroupID != "" {
				hasGroups = true
				break
			}
		}
		ui.Scroll().Scrollbars().FillWidth().MaxHeight(memoryListHeight).Children(func() {
			var keys rowkey.Keys
			for _, entry := range summary.Entries {
				key := entry.GroupID
				if key == "" {
					key = strconv.FormatInt(entry.ProcessID, 10)
				}
				ui.Key(keys.Next(key))
				if entry.GroupID != "" {
					a.memoryGroupEntry(language, entry, columns)
					continue
				}
				a.memoryRow(language, memoryLine{
					kind: entry.Kind, name: entry.Name, processes: entry.ProcessCount, bytes: entry.Bytes, usage: entry.MemoryUsage,
					leadingSpace: hasGroups,
				}, columns)
			}
		})
		if summary.Omitted.Count > 0 {
			ui.Text(i18n.SharedFormat(language, "desktop.memory.omitted", map[string]string{
				"count": strconv.Itoa(summary.Omitted.Count), "value": memorySize(language, summary.Omitted.Bytes),
			})).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		}
	})
}

// memoryLine is what a row of the legend or the list shows.
type memoryLine struct {
	kind, name   string
	processes    int
	bytes        uint64
	usage        core.MemoryUsage
	leadingSpace bool
	indent       float32
}

// memoryGroupEntry declares one collapsible plugin group row and, when unfolded, its child
// role rows beneath it.
func (a *App) memoryGroupEntry(language i18n.Language, entry core.MemoryEntry, columns memoryColumns) {
	open := a.memory.expanded[entry.GroupID]
	action, chevron := i18n.Shared(language, "native.expandSection"), icons.ChevronRight
	if open {
		action, chevron = i18n.Shared(language, "native.collapseSection"), icons.ChevronDown
	}
	ui.Column().FillWidth().Children(func() {
		ui.Part("header")
		row := ui.Row().FillWidth().Height(memoryRowHeight).Shrink(0).Radius(4).Items(ui.Center).Gap(memoryColumnGap).
			HitWith(ui.ID(), action+" "+entry.Name, gfx.HitOptions{
				Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Expandable: true, Expanded: open, SkipFocus: true,
			}).
			Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active))
		row.Children(func() {
			a.memoryRowCells(language, memoryLine{
				kind: entry.Kind, name: entry.Name, processes: entry.ProcessCount, bytes: entry.Bytes, usage: entry.MemoryUsage,
			}, columns, &chevron)
		})
		if row.Clicked() {
			groupID := entry.GroupID
			ui.After(func() { a.toggleMemoryGroup(groupID) })
		}
		if open && len(entry.Children) > 0 {
			ui.Part("children")
			ui.Column().FillWidth().Children(func() {
				var childKeys rowkey.Keys
				for _, child := range entry.Children {
					ui.Key(childKeys.Next(strconv.FormatInt(child.ProcessID, 10)))
					a.memoryRow(language, memoryLine{
						kind: child.Kind, name: child.Name, processes: child.ProcessCount, bytes: child.Bytes, usage: child.MemoryUsage,
						indent: memoryChildIndent,
					}, columns)
				}
			})
		}
	})
}

// memoryRow declares a row of the legend or the list: the part's dot, the name, how many
// processes it sums when more than one, then the figures of the columns, right-aligned.
func (a *App) memoryRow(language i18n.Language, line memoryLine, columns memoryColumns) {
	ui.Row().FillWidth().Height(memoryRowHeight).Shrink(0).Items(ui.Center).Gap(memoryColumnGap).Children(func() {
		a.memoryRowCells(language, line, columns, nil)
	})
}

// memoryRowCells declares the cells inside one memory row: optional disclosure chevron or
// indent, the colored dot, label, process count and right-aligned figure columns.
func (a *App) memoryRowCells(language i18n.Language, line memoryLine, columns memoryColumns, chevron *gfx.Icon) {
	small := a.theme.Metrics.FontSizeS
	figure := func(text string, width float32) {
		ui.Text(text).FontSize(small).Width(width).Shrink(0).TextEnd()
	}
	ui.Row().Grow(1).MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
		if line.indent > 0 {
			ui.Row().Width(line.indent).Shrink(0)
		}
		if chevron != nil {
			ui.Row().Size(memoryChevronSlot, memoryChevronSlot).Shrink(0).Center().Children(func() {
				ui.Icon(*chevron).Size(memoryChevronSize, memoryChevronSize).Color(a.colors.Subtle)
			})
		} else if line.leadingSpace {
			ui.Row().Size(memoryChevronSlot, memoryChevronSlot).Shrink(0)
		}
		ui.Row().Size(memoryDotSize, memoryDotSize).Shrink(0).Radius(memoryDotSize / 2).Background(a.memoryColor(line.kind))
		ui.Text(line.name).FontSize(small).Shrink(1).MinWidth(0).Ellipsis()
		if line.processes > 1 {
			ui.Text(i18n.SharedFormat(language, "desktop.memory.processCount", map[string]string{"count": strconv.Itoa(line.processes)})).
				FontSize(small).Color(a.colors.Subtle).Shrink(0)
		}
	})
	if columns.cpu {
		figure(memoryPercent(language, line.usage.CPUPercent), memoryPercentWidth)
	}
	if columns.gpu {
		figure(memoryPercent(language, line.usage.GPUPercent), memoryPercentWidth)
	}
	figure(memorySize(language, line.bytes), memorySizeWidth)
	if columns.compressed {
		compressed := ""
		if line.usage.CompressedBytes != nil {
			compressed = memorySize(language, *line.usage.CompressedBytes)
		}
		figure(compressed, memorySizeWidth)
	}
}
