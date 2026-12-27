package workbench

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// memoryKernel answers processMemory.summarize with the summary or the error the test chose and
// keeps the requests the window sent.
type memoryKernel struct {
	*core.Client
	mu       sync.Mutex
	requests []core.MemoryRequest
	summary  core.MemorySummary
	err      error
}

func (k *memoryKernel) SummarizeProcessMemory(_ context.Context, request core.MemoryRequest) (core.MemorySummary, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.requests = append(k.requests, request)
	return k.summary, k.err
}

// answer sets what the next requests are answered.
func (k *memoryKernel) answer(summary core.MemorySummary, err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.summary, k.err = summary, err
}

// last is the last request the window sent, and how many it sent.
func (k *memoryKernel) last() (core.MemoryRequest, int) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.requests) == 0 {
		return core.MemoryRequest{}, 0
	}
	return k.requests[len(k.requests)-1], len(k.requests)
}

const mib = 1 << 20

func pointerTo[T any](value T) *T { return &value }

// memoryUsage is a figure set of the fixture: what is compressed or swapped out, in mebibytes,
// and the processor and graphics use.
func memoryUsage(compressed uint64, cpu, gpu float64) core.MemoryUsage {
	return core.MemoryUsage{CompressedBytes: pointerTo(compressed * mib), CPUPercent: pointerTo(cpu), GPUPercent: pointerTo(gpu)}
}

// memorySummaryFixture is an instance with a main process, two language-server processes,
// three system helpers and no plugin service, of which the list shows three entries and sums
// two more. Every part and entry has its compressed memory and its processor and graphics use,
// and the main process holds graphics memory.
func memorySummaryFixture(language i18n.Language) core.MemorySummary {
	total := memoryUsage(640, 12.5, 3)
	total.GPUMemoryBytes = pointerTo(uint64(96 * mib))
	host := memoryUsage(120, 8, 3)
	host.GPUMemoryBytes = total.GPUMemoryBytes
	return core.MemorySummary{
		TotalBytes:  1536 * mib,
		MemoryUsage: total,
		Categories: []core.MemoryCategory{
			{Kind: core.MemoryHost, Bytes: 302 * mib, ProcessCount: 1, MemoryUsage: host},
			{Kind: core.MemoryLanguageServer, Bytes: 1012 * mib, ProcessCount: 2, MemoryUsage: memoryUsage(500, 4, 0)},
			{Kind: core.MemoryPluginService, MemoryUsage: memoryUsage(0, 0, 0)},
			{Kind: core.MemorySystemHelper, Bytes: 210 * mib, ProcessCount: 3, MemoryUsage: memoryUsage(24, 0.5, 0)},
			{Kind: core.MemoryChildProcess, Bytes: 12 * mib, ProcessCount: 2, MemoryUsage: memoryUsage(0, 0, 0)},
		},
		Entries: []core.MemoryEntry{
			{
				Kind: core.MemoryLanguageServer, Name: "Quill Tools", ProcessID: 41, Bytes: 1012 * mib, ProcessCount: 2,
				GroupID: "io.example.quill", MemoryUsage: memoryUsage(500, 4, 0),
				Children: []core.MemoryEntry{
					{Kind: core.MemoryLanguageServer, Name: i18n.SharedFormat(language, "desktop.memory.roleLanguageServer", map[string]string{"language": "Quill"}), ProcessID: 41, Bytes: 960 * mib, ProcessCount: 1, MemoryUsage: memoryUsage(480, 3.8, 0)},
					{Kind: core.MemoryPluginService, Name: i18n.Shared(language, "desktop.memory.roleBuildService"), ProcessID: 42, Bytes: 52 * mib, ProcessCount: 1, MemoryUsage: memoryUsage(20, 0.2, 0)},
				},
			},
			{
				Kind: core.MemoryPluginService, Name: "Ink", ProcessID: 43, Bytes: 48 * mib, ProcessCount: 1,
				GroupID: "io.example.ink", MemoryUsage: memoryUsage(4, 0, 0),
				Children: []core.MemoryEntry{
					{Kind: core.MemoryPluginService, Name: i18n.Shared(language, "desktop.memory.rolePluginService"), ProcessID: 43, Bytes: 48 * mib, ProcessCount: 1, MemoryUsage: memoryUsage(4, 0, 0)},
				},
			},
			{Kind: core.MemorySystemHelper, Name: "PageRenderer", ProcessID: 52, Bytes: 180 * mib, ProcessCount: 1, MemoryUsage: memoryUsage(15, 0.4, 0)},
			{Kind: core.MemorySystemHelper, Name: "PageNetwork", ProcessID: 53, Bytes: 30 * mib, ProcessCount: 2, MemoryUsage: memoryUsage(5, 0.1, 0)},
		},
		Omitted: core.MemoryOmitted{Count: 2, Bytes: 12 * mib},
		Baseline: &core.MemoryBaseline{SampledAt: 2_000_000, Processes: []core.BaselineProcess{
			{ProcessID: int64(os.Getpid()), StartTime: pointerTo(uint64(1_000)), CPUTime: pointerTo(uint64(250_000)),
				GPUEngines: []core.GPUEngineTime{{Engine: "accelerator-1", BusyTime: 30_000}}},
			{ProcessID: 41, StartTime: pointerTo(uint64(1_500)), CPUTime: pointerTo(uint64(90_000))},
		}},
	}
}

// openMemoryDetails clicks the status item and waits until the details show want.
func openMemoryDetails(h *harness, want string) {
	h.t.Helper()
	item := center(h.button(itemMemory))
	if err := h.driver.Click(item.X, item.Y); err != nil {
		h.t.Fatal(err)
	}
	h.await("the memory details", func() bool { return h.app.memory.open && h.shows(want) })
}

// TestMemoryDetailsShowTheSummaryOfTheWholeInstance checks that the window sends Core the
// process table with itself as the host, timed and with the host's processor time, and sends
// back the baseline of the reading before; and that the details show Core's sums: the total
// with the instance's other figures, every part that holds something with its process count,
// the largest entries and the rest summed, each with its use and compressed memory.
func TestMemoryDetailsShowTheSummaryOfTheWholeInstance(t *testing.T) {
	fixture := memorySummaryFixture(i18n.Chinese)
	kernel := &memoryKernel{Client: core.NewClient(), summary: fixture}
	h := newHarness(t, kernel)
	h.open(t.TempDir())
	h.await("the first reading", func() bool { return h.app.memory.read })

	request, sent := kernel.last()
	if sent == 0 {
		t.Fatal("the status item did not read the memory")
	}
	if request.HostProcessID != int64(os.Getpid()) {
		t.Fatalf("host = %d, want this process %d", request.HostProcessID, os.Getpid())
	}
	if request.SampledAt == nil {
		t.Fatal("the request does not say when the table was read")
	}
	if sent == 1 && request.Previous != nil {
		t.Fatalf("the first request sends a baseline %+v though there was no reading before", request.Previous)
	}
	host := false
	for _, process := range request.Processes {
		if process.ProcessID == request.HostProcessID {
			host = process.Bytes > 0 && process.Name != "" && process.CPUTime != nil
		}
	}
	if !host {
		t.Fatalf("the table of %d processes has no named row with memory and processor time for the host", len(request.Processes))
	}
	if got, want := h.app.memoryTooltip(), "内存：共 1.50 GB，其中 Lithe 主进程 302 MB。"; got != want {
		t.Fatalf("tooltip = %q, want %q", got, want)
	}

	openMemoryDetails(h, "Quill Tools")
	for _, want := range []string{
		"1.50 GB", "压缩/换出 640 MB · 显存 96 MB · CPU 12.5% · GPU 3.0%",
		"内存中", "压缩/换出", "CPU", "GPU",
		"Lithe 主进程", "302 MB", "8.0%", "120 MB", "语言服务器", "1012 MB", "4.0%", "500 MB",
		"系统辅助进程", "3 个进程", "210 MB", "0.5%", "24 MB",
		"其他子进程", "Quill Tools", "Ink", "PageRenderer", "180 MB", "0.4%", "15 MB", "PageNetwork", "0.1%", "另有 2 项，共 12 MB",
	} {
		if !h.shows(want) {
			t.Errorf("the details do not show %q", want)
		}
	}
	if h.shows("Quill 语言服务器") || h.shows("构建服务") {
		t.Error("a collapsed plugin group shows its child roles before it is unfolded")
	}
	if h.shows("插件服务") {
		t.Error("the details show the plugin services, which hold nothing")
	}
	// Clicking a multi-process plugin row unfolds its roles; clicking a single-process plugin
	// row unfolds its single role too.
	clickMemoryGroup(h, "Quill Tools")
	h.await("Quill Tools children unfolded", func() bool { return h.shows("Quill 语言服务器") && h.shows("构建服务") })
	clickMemoryGroup(h, "Ink")
	h.await("Ink child unfolded", func() bool { return h.shows("插件服务") })
	clickMemoryGroup(h, "Quill Tools")
	h.await("Quill Tools folded back", func() bool { return !h.shows("Quill 语言服务器") && !h.shows("构建服务") })
	// The popover can display the previous summary while the fresh sample runs.
	h.await("the memory reading requested by the details", func() bool {
		_, after := kernel.last()
		return after > sent
	})
	request, _ = kernel.last()
	if !reflect.DeepEqual(request.Previous, fixture.Baseline) {
		t.Fatalf("the request after a reading sends baseline %+v, want the one Core returned %+v", request.Previous, fixture.Baseline)
	}
}

// TestMemoryPercentWritesATenth checks that a use is written with its tenth and that a use the
// reading does not have is left blank.
func TestMemoryPercentWritesATenth(t *testing.T) {
	for _, test := range []struct {
		value *float64
		want  string
	}{
		{nil, ""},
		{pointerTo(0.0), "0.0%"},
		{pointerTo(12.345), "12.3%"},
		{pointerTo(100.0), "100.0%"},
	} {
		if got := memoryPercent(i18n.English, test.value); got != test.want {
			t.Errorf("memoryPercent(%v) = %q, want %q", test.value, got, test.want)
		}
	}
}

// TestMemoryDetailsHideTheFiguresWhileTheReadingFails checks that a failed reading hides the
// figures instead of keeping stale ones, and that the next reading shows them again, with only
// the columns it has figures for.
func TestMemoryDetailsHideTheFiguresWhileTheReadingFails(t *testing.T) {
	kernel := &memoryKernel{Client: core.NewClient(), err: errors.New("the table could not be read")}
	h := newHarness(t, kernel)
	h.open(t.TempDir())

	openMemoryDetails(h, "无法读取进程内存。")
	if h.shows("1.50 GB") || h.app.memoryStatusText() != h.app.text.Status.Memory {
		t.Fatalf("a failed reading shows figures: status %q", h.app.memoryStatusText())
	}

	kernel.answer(core.MemorySummary{
		TotalBytes: 302 * mib,
		Categories: []core.MemoryCategory{{Kind: core.MemoryHost, Bytes: 302 * mib, ProcessCount: 1}},
	}, nil)
	// The next paint reads again without waiting for the interval.
	h.app.post(func(a *App) { a.memory.sampledAt = time.Time{} })
	h.await("a reading after the failure", func() bool { return h.shows("Lithe 目前没有启动其他进程。") })
	if h.shows("无法读取进程内存。") || !h.shows("302 MB") || !h.shows("内存中") {
		t.Fatal("the details do not show the reading that followed the failure")
	}
	if h.shows("压缩/换出") || h.shows("%") {
		t.Fatal("the details show a column the reading has no figures for")
	}
}

// TestMemorySizeWritesWholeMegabytesThenGigabytes checks the units: a process that holds a little
// is not 0 MB, megabytes round, and a gigabyte or more has two decimals below ten.
func TestMemorySizeWritesWholeMegabytesThenGigabytes(t *testing.T) {
	for _, test := range []struct {
		bytes uint64
		want  string
	}{
		{0, "0 MB"},
		{1, "< 1 MB"},
		{mib - 1, "< 1 MB"},
		{mib, "1 MB"},
		{302*mib + mib/2, "303 MB"},
		{1023 * mib, "1023 MB"},
		{1024*mib - mib/2, "1.00 GB"},
		{1536 * mib, "1.50 GB"},
		{10189 * mib, "9.95 GB"},
		{10240 * mib, "10.0 GB"},
		{30 * 1024 * mib, "30.0 GB"},
	} {
		if got := memorySize(i18n.English, test.bytes); got != test.want {
			t.Errorf("memorySize(%d) = %q, want %q", test.bytes, got, test.want)
		}
	}
}

// clickMemoryGroup clicks the collapsible row of the plugin group named label.
func clickMemoryGroup(h *harness, label string) {
	h.t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Expandable && strings.HasSuffix(hit.Label, " "+label) {
			at := center(hit.Bounds)
			if err := h.driver.Click(at.X, at.Y); err != nil {
				h.t.Fatal(err)
			}
			return
		}
	}
	h.t.Fatalf("no expandable memory group row for %q", label)
}

// TestMemoryNamesNameTheProcessesStartedForPlugins checks that a language server role inside its
// plugin group omits the plugin name and falls back to the generic role when both names match.
func TestMemoryNamesNameTheProcessesStartedForPlugins(t *testing.T) {
	names := memoryNamesOf([]settingswindow.PluginFacts{
		{ID: "io.example.quill", Name: "Quill Tools", Capabilities: []settingswindow.PluginCapability{
			{Kind: settingswindow.CapabilityLanguageServer, ID: "quill", Title: "Quill"},
			{Kind: settingswindow.CapabilityBuildSystem, ID: "quill-build", Title: "Quill Build"},
		}},
		{ID: "io.example.ink", Name: "Ink", Capabilities: []settingswindow.PluginCapability{
			{Kind: settingswindow.CapabilityLanguageServer, ID: "ink", Title: "Ink"},
		}},
		{ID: "io.example.unread"},
	})
	for _, test := range []struct {
		names              *memoryNames
		plugin, language   string
		wantServer, wantID string
	}{
		{names, "io.example.quill", "quill", "Quill language server", "Quill Tools"},
		{names, "io.example.ink", "ink", "Language server", "Ink"},
		{names, "io.example.quill", "", "Language server", "Quill Tools"},
		{names, "io.example.unread", "paper", "paper language server", "io.example.unread"},
		{nil, "io.example.quill", "quill", "quill language server", "io.example.quill"},
	} {
		if got := test.names.languageServerRole(i18n.English, test.plugin, test.language); got != test.wantServer {
			t.Errorf("languageServerRole(%s, %s) = %q, want %q", test.plugin, test.language, got, test.wantServer)
		}
		if got := test.names.plugin(test.plugin); got != test.wantID {
			t.Errorf("plugin(%s) = %q, want %q", test.plugin, got, test.wantID)
		}
	}
}

// TestMemoryRolesIncludeBuildAndVcsBackendsGroupedByPlugin checks that standalone build and VCS
// provider backends are reported with their plugin's GroupID and GroupName so they never fall
// back to raw "backend" child processes.
func TestMemoryRolesIncludeBuildAndVcsBackendsGroupedByPlugin(t *testing.T) {
	a := &App{
		settings: settings{Language: "en"},
		memory: memoryState{
			names: memoryNamesOf([]settingswindow.PluginFacts{
				{ID: "io.example.make", Name: "Makefile"},
				{ID: "io.example.vcs", Name: "Subversion"},
			}),
		},
		project: &project{
			buildSessions: buildRuntime{
				providers: map[string]*buildprovider.Client{
					"io.example.make\x00make": buildprovider.Attach(nil, pluginbackend.Session{ID: "b1", PluginID: "io.example.make", ProcessID: 501}, true),
				},
			},
			vcs: vcsState{
				sessions: &vcsRuntime{
					clients: map[string]*buildprovider.Client{
						"io.example.vcs\x00svn": buildprovider.Attach(nil, pluginbackend.Session{ID: "v1", PluginID: "io.example.vcs", ProcessID: 502}, true),
					},
				},
			},
		},
	}
	roles := a.memoryRoles()
	want := []core.MemoryRole{
		{ProcessID: 501, Kind: core.MemoryRolePluginService, Name: "Build service", GroupID: "io.example.make", GroupName: "Makefile"},
		{ProcessID: 502, Kind: core.MemoryRolePluginService, Name: "Version control", GroupID: "io.example.vcs", GroupName: "Subversion"},
	}
	if !reflect.DeepEqual(roles, want) {
		t.Fatalf("memoryRoles() = %+v, want %+v", roles, want)
	}
}

// TestOpeningMemoryDetailsReadsTheProcessesOnce is the regression of the details showing tens of
// megabytes too many for seconds after they opened: the plugin names arriving read the processes
// again while the popover came in. The names must be put on the reading taken at the click, and
// shutting the details must read nothing.
func TestOpeningMemoryDetailsReadsTheProcessesOnce(t *testing.T) {
	fixture := memorySummaryFixture(i18n.Chinese)
	kernel := &memoryKernel{Client: core.NewClient(), summary: fixture}
	h := newHarness(t, kernel)
	service, err := pluginservice.Open(kernel, h.store, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	h.open(t.TempDir())
	h.await("the first reading", func() bool { return h.app.memory.read && !h.app.memory.sampling })
	_, before := kernel.last()
	settled := func() {
		t.Helper()
		h.await("the names", func() bool { return !h.app.memory.naming && !h.app.memory.sampling })
		h.app.wait()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}

	h.app.toggleMemoryDetails()
	if !h.app.memory.sampling {
		t.Fatal("the details did not start their reading at the click, before the popover paints")
	}
	settled()
	kernel.mu.Lock()
	opened := append([]core.MemoryRequest(nil), kernel.requests[before:]...)
	kernel.mu.Unlock()
	if len(opened) != 2 {
		t.Fatalf("opening sent %d requests, want the reading and its naming", len(opened))
	}
	if *opened[0].SampledAt != *opened[1].SampledAt || !reflect.DeepEqual(opened[0].Processes, opened[1].Processes) {
		t.Fatal("the names arriving read the processes again")
	}
	if h.app.memory.request != nil {
		t.Fatal("the table is kept after the names arrived")
	}

	// Opened again with the same names, there is nothing to name.
	_, before = kernel.last()
	h.app.toggleMemoryDetails()
	settled()
	if _, after := kernel.last(); after != before {
		t.Fatalf("shutting the details sent %d requests, want none", after-before)
	}
	h.app.toggleMemoryDetails()
	settled()
	if _, after := kernel.last(); after != before+1 {
		t.Fatalf("opening the details again sent %d requests, want one", after-before)
	}
}

// TestOpenMemoryDetailsReadEveryInterval checks that the open details take one reading an
// interval. Asked for a whole interval from each paint, a paint a moment early took no reading
// and left the figures standing for two.
func TestOpenMemoryDetailsReadEveryInterval(t *testing.T) {
	kernel := &memoryKernel{Client: core.NewClient(), summary: memorySummaryFixture(i18n.Chinese)}
	h := newHarness(t, kernel)
	h.open(t.TempDir())
	h.await("the first reading", func() bool { return h.app.memory.read && !h.app.memory.sampling })
	openMemoryDetails(h, "Quill Tools")
	h.await("the reading of the open details", func() bool { return !h.app.memory.sampling })
	for range 3 {
		_, before := kernel.last()
		last := h.app.memory.sampledAt
		// A paint just before the reading is due takes none, and asks for the rest of the time.
		if err := h.driver.Advance(last.Add(memoryDetailInterval - time.Millisecond).Sub(h.app.now())); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if _, after := kernel.last(); after != before {
			t.Fatal("the details read before the interval passed")
		}
		if err := h.driver.Advance(5 * memoryPaintMargin); err != nil {
			t.Fatal(err)
		}
		h.await("the next reading", func() bool { _, after := kernel.last(); return after > before && !h.app.memory.sampling })
		if gap := h.app.memory.sampledAt.Sub(last); gap > memoryDetailInterval+5*memoryPaintMargin {
			t.Fatalf("a reading came %v after the last, want about %v", gap, memoryDetailInterval)
		}
	}
}
