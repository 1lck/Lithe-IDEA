package workbench

import (
	"context"
	"errors"
	"os"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/sysinfo"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func cpuPercent(v float64) *float64 { return &v }

type runSampleRecordingKernel struct {
	*core.Client
	mu          sync.Mutex
	requests    []core.MemoryRequest
	onSummarize func(ctx context.Context, req core.MemoryRequest) (core.MemorySummary, error, bool)
}

func (k *runSampleRecordingKernel) SummarizeProcessMemory(ctx context.Context, request core.MemoryRequest) (core.MemorySummary, error) {
	k.mu.Lock()
	k.requests = append(k.requests, request)
	hook := k.onSummarize
	k.mu.Unlock()
	if hook != nil && request.EntryLimit != nil && *request.EntryLimit == 0 {
		if summary, err, handled := hook(ctx, request); handled {
			return summary, err
		}
	}
	return k.Client.SummarizeProcessMemory(ctx, request)
}

func (k *runSampleRecordingKernel) runPerformanceRequests() []core.MemoryRequest {
	k.mu.Lock()
	defer k.mu.Unlock()
	var matched []core.MemoryRequest
	for _, req := range k.requests {
		if req.EntryLimit != nil && *req.EntryLimit == 0 {
			matched = append(matched, req)
		}
	}
	return matched
}

func overrideRunPerformanceHooks(
	t *testing.T,
	interval time.Duration,
	readProcs func() ([]sysinfo.Process, error),
	nowMicros func() uint64,
) {
	t.Helper()
	prevInterval := runSampleInterval
	prevRead := readRunPerformanceProcesses
	prevNow := runSampleNowMicros
	runSampleInterval = interval
	readRunPerformanceProcesses = readProcs
	runSampleNowMicros = nowMicros
	t.Cleanup(func() {
		runSampleInterval = prevInterval
		readRunPerformanceProcesses = prevRead
		runSampleNowMicros = prevNow
	})
}

func TestSampleRunProcessTreeUsesCoreSummaryAndBaseline(t *testing.T) {
	kernel := &runSampleRecordingKernel{Client: core.NewClient()}
	cpu := func(micros uint64) *uint64 { return &micros }

	var (
		now     uint64 = 1_000_000
		current []sysinfo.Process
	)
	readProcs := func() ([]sysinfo.Process, error) {
		return current, nil
	}
	nowMicros := func() uint64 { return now }

	// First reading establishes the baseline: root (1000) + child (200) + grandchild (30) = 1230 bytes,
	// excluding PID-reuse child (started before root), unrelated cycle, and self-cycle.
	current = []sysinfo.Process{
		{PID: 10, ParentPID: 1, StartTime: 100, MemoryBytes: 1000, CPUTime: cpu(2_000_000)},
		{PID: 11, ParentPID: 10, StartTime: 110, MemoryBytes: 200, CPUTime: cpu(500_000)},
		{PID: 12, ParentPID: 11, StartTime: 120, MemoryBytes: 30},
		{PID: 13, ParentPID: 10, StartTime: 50, MemoryBytes: 4000, CPUTime: cpu(9_000_000)},
		{PID: 20, ParentPID: 21, MemoryBytes: 7000, CPUTime: cpu(1_000_000)},
		{PID: 21, ParentPID: 20, MemoryBytes: 8000, CPUTime: cpu(1_000_000)},
		{PID: 30, ParentPID: 30, MemoryBytes: 9000, CPUTime: cpu(1_000_000)},
	}
	sample1, baseline1, ok, err := sampleRunProcessTree(context.Background(), kernel, readProcs, nowMicros, 10, nil)
	if err != nil || !ok {
		t.Fatalf("first sample = (%+v, %t, %v), want ok=true, err=nil", sample1, ok, err)
	}
	if sample1.memoryBytes != 1230 || sample1.cpuPercent != nil {
		t.Fatalf("first sample = %+v, want memory=1230 cpu=nil", sample1)
	}
	if baseline1 == nil {
		t.Fatal("first sample did not return a baseline")
	}

	reqs := kernel.runPerformanceRequests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d, want 1", len(reqs))
	}
	if reqs[0].HostProcessID != 10 || reqs[0].LogicalProcessors != nil || reqs[0].Previous != nil {
		t.Fatalf("first request = %+v, want HostProcessID=10, LogicalProcessors=nil, Previous=nil", reqs[0])
	}

	// Second reading 2s later: +1.0s on root and +0.5s on child = 75.0% of one core.
	now = 3_000_000
	current[0].CPUTime = cpu(3_000_000)
	current[1].CPUTime = cpu(1_000_000)
	sample2, baseline2, ok, err := sampleRunProcessTree(context.Background(), kernel, readProcs, nowMicros, 10, baseline1)
	if err != nil || !ok {
		t.Fatalf("second sample = (%+v, %t, %v), want ok=true, err=nil", sample2, ok, err)
	}
	if sample2.memoryBytes != 1230 || sample2.cpuPercent == nil || *sample2.cpuPercent != 75.0 {
		t.Fatalf("second sample = %+v, want memory=1230 cpu=75.0", sample2)
	}
	if baseline2 == nil || baseline2.Earlier == nil {
		t.Fatalf("second baseline = %+v, want Earlier populated", baseline2)
	}
	reqs = kernel.runPerformanceRequests()
	if len(reqs) != 2 || !reflect.DeepEqual(reqs[1].Previous, baseline1) {
		t.Fatalf("second request did not pass previous baseline unchanged: got=%+v want=%+v", reqs[1].Previous, baseline1)
	}

	// Third reading 0.5s later (<1s Core minimum window): compares against Earlier (2.5s span, +1.75s CPU = 70.0%)
	// and keeps baseline2 unchanged.
	now = 3_500_000
	current[0].CPUTime = cpu(3_250_000)
	sample3, baseline3, ok, err := sampleRunProcessTree(context.Background(), kernel, readProcs, nowMicros, 10, baseline2)
	if err != nil || !ok {
		t.Fatalf("third sample = (%+v, %t, %v), want ok=true, err=nil", sample3, ok, err)
	}
	if sample3.memoryBytes != 1230 || sample3.cpuPercent == nil || *sample3.cpuPercent != 70.0 {
		t.Fatalf("third sample = %+v, want memory=1230 cpu=70.0", sample3)
	}
	if !reflect.DeepEqual(baseline3, baseline2) {
		t.Fatalf("short-window baseline changed: got=%+v want=%+v", baseline3, baseline2)
	}

	// Fourth reading 2s after baseline2 with child exited: CPU stays non-negative from surviving root (+0.5s / 2s = 25.0%).
	now = 5_000_000
	current = []sysinfo.Process{
		{PID: 10, ParentPID: 1, StartTime: 100, MemoryBytes: 1000, CPUTime: cpu(3_500_000)},
		{PID: 12, ParentPID: 10, StartTime: 120, MemoryBytes: 30},
	}
	sample4, _, ok, err := sampleRunProcessTree(context.Background(), kernel, readProcs, nowMicros, 10, baseline3)
	if err != nil || !ok {
		t.Fatalf("fourth sample = (%+v, %t, %v), want ok=true, err=nil", sample4, ok, err)
	}
	if sample4.memoryBytes != 1030 || sample4.cpuPercent == nil || *sample4.cpuPercent != 25.0 {
		t.Fatalf("fourth sample = %+v, want memory=1030 cpu=25.0", sample4)
	}
}

func TestSampleRunProcessTreeSkipsCoreWhenRootExited(t *testing.T) {
	kernel := &runSampleRecordingKernel{Client: core.NewClient()}
	previous := &core.MemoryBaseline{SampledAt: 1_000_000}
	readProcs := func() ([]sysinfo.Process, error) {
		return []sysinfo.Process{{PID: 1, ParentPID: 0, MemoryBytes: 100}}, nil
	}
	sample, baseline, ok, err := sampleRunProcessTree(context.Background(), kernel, readProcs, func() uint64 { return 2_000_000 }, 10, previous)
	if err != nil || ok {
		t.Fatalf("sample = (%+v, %t, %v), want ok=false, err=nil", sample, ok, err)
	}
	if baseline != previous {
		t.Fatalf("baseline changed when root exited: got=%+v want=%+v", baseline, previous)
	}
	if got := kernel.runPerformanceRequests(); len(got) != 0 {
		t.Fatalf("expected no Core requests when root PID is absent, got %d", len(got))
	}
}

func TestSampleRunProcessTreeReadsCurrentProcessNatively(t *testing.T) {
	switch runtime.GOOS {
	case "darwin", "linux", "windows":
	default:
		t.Skip("the native process table is not read on " + runtime.GOOS)
	}
	kernel := &runSampleRecordingKernel{Client: core.NewClient()}
	nowMicros := func() uint64 {
		return uint64(max(0, time.Since(memoryEpoch)/time.Microsecond))
	}
	sample, baseline, ok, err := sampleRunProcessTree(context.Background(), kernel, func() ([]sysinfo.Process, error) {
		return sysinfo.Processes(sysinfo.Options{})
	}, nowMicros, os.Getpid(), nil)
	if err != nil || !ok {
		t.Fatalf("native sample = (%+v, %t, %v), want ok=true, err=nil", sample, ok, err)
	}
	if sample.memoryBytes == 0 || baseline == nil {
		t.Fatalf("native sample = %+v, baseline = %+v, want non-zero memory and baseline", sample, baseline)
	}
}

func TestStartRunSamplingDelegatesToCoreProcessMemory(t *testing.T) {
	cpu := func(micros uint64) *uint64 { return &micros }
	var tick atomic.Uint64
	overrideRunPerformanceHooks(
		t,
		10*time.Millisecond,
		func() ([]sysinfo.Process, error) {
			n := tick.Add(1)
			return []sysinfo.Process{
				{PID: 10, ParentPID: 1, StartTime: 100, MemoryBytes: 64 << 20, CPUTime: cpu(n * 1_000_000)},
				{PID: 11, ParentPID: 10, StartTime: 110, MemoryBytes: 32 << 20, CPUTime: cpu(n * 500_000)},
			}, nil
		},
		func() uint64 {
			return max(1, tick.Load()) * 2_000_000
		},
	)

	kernel := &runSampleRecordingKernel{Client: core.NewClient()}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	root := t.TempDir()
	h.open(root)
	p := h.app.project

	entry := &runEntry{
		id:             "run-perf-core",
		label:          "Service",
		running:        true,
		processRunning: true,
		output:         newOutputBuffer(runOutputMaxLines, runOutputBytes),
	}
	h.app.post(func(a *App) {
		p.build.runs = append(p.build.runs, entry)
		p.build.view = entry.id
		a.reduceChrome(core.SetChromeOpen(itemRun, true))
		a.startRunSampling(entry, 10)
	})
	h.settle()
	t.Cleanup(func() {
		h.app.post(func(*App) { stopRunSampling(entry) })
	})

	h.awaitWithin(5*time.Second, "two Core-backed run performance samples", func() bool {
		return len(entry.samples) >= 2 &&
			h.shows(h.app.text.Run.Performance.CPU("75")) &&
			h.shows(h.app.text.Run.Performance.Memory("96"))
	})

	reqs := kernel.runPerformanceRequests()
	if len(reqs) < 2 {
		t.Fatalf("Core processMemory.summarize calls = %d, want at least 2", len(reqs))
	}

	h.app.post(func(a *App) {
		a.applyRunEvent(pluginservice.RunEvent{
			Type:      pluginservice.RunExited,
			RunID:     entry.id,
			Workspace: root,
		})
	})
	h.settle()
	if entry.running || entry.stopSampling != nil {
		t.Fatalf("exited run still active: running=%t stopSampling=%t", entry.running, entry.stopSampling != nil)
	}
}

func TestStartRunSamplingLogsFailureOnceAndExemptsCancel(t *testing.T) {
	cpu := func(micros uint64) *uint64 { return &micros }
	var attempt atomic.Int32
	errTable := errors.New("process table unavailable")
	cancelEntered := make(chan struct{})
	cancelDone := make(chan struct{})
	var cancelOnce sync.Once

	overrideRunPerformanceHooks(
		t,
		10*time.Millisecond,
		func() ([]sysinfo.Process, error) {
			n := attempt.Add(1)
			switch n {
			case 1, 2, 4:
				return nil, errTable
			default:
				return []sysinfo.Process{
					{PID: 10, ParentPID: 1, StartTime: 100, MemoryBytes: 48 << 20, CPUTime: cpu(uint64(n) * 500_000)},
				}, nil
			}
		},
		func() uint64 { return uint64(max(1, attempt.Load())) * 2_000_000 },
	)

	kernel := &runSampleRecordingKernel{Client: core.NewClient()}
	kernel.onSummarize = func(ctx context.Context, req core.MemoryRequest) (core.MemorySummary, error, bool) {
		if attempt.Load() >= 5 {
			cancelOnce.Do(func() { close(cancelEntered) })
			defer func() {
				select {
				case <-cancelDone:
				default:
					close(cancelDone)
				}
			}()
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return core.MemorySummary{}, ctx.Err(), true
			case <-timer.C:
				return core.MemorySummary{}, errors.New("cancel test timed out"), true
			}
		}
		return core.MemorySummary{}, nil, false
	}

	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	root := t.TempDir()
	h.open(root)
	p := h.app.project

	countRunSampleFailures := func() int {
		count := 0
		for _, ev := range loggedEvents(logger, backgroundFailedEvent) {
			if ev.Fields["operation"] == "run_performance_sample" {
				count++
			}
		}
		return count
	}

	entry := &runEntry{
		id:             "run-perf-fail",
		label:          "Service",
		running:        true,
		processRunning: true,
		output:         newOutputBuffer(runOutputMaxLines, runOutputBytes),
	}
	h.app.post(func(a *App) {
		p.build.runs = append(p.build.runs, entry)
		p.build.view = entry.id
		a.startRunSampling(entry, 10)
	})
	h.settle()
	t.Cleanup(func() {
		h.app.post(func(*App) { stopRunSampling(entry) })
	})

	// Attempts 1 & 2 fail before attempt 3 succeeds; consecutive failures log only once.
	h.awaitWithin(5*time.Second, "recovery sample after consecutive failures", func() bool {
		return len(entry.samples) >= 1 && countRunSampleFailures() == 1
	})

	// Attempt 4 fails after recovery, producing a second failure log before attempt 5 reaches
	// SummarizeProcessMemory.
	select {
	case <-cancelEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for attempt 5 cancellation checkpoint in SummarizeProcessMemory")
	}
	if got := countRunSampleFailures(); got != 2 {
		t.Fatalf("logged run_performance_sample failures after recovery + failure = %d, want 2 (%+v)", got, loggedEvents(logger, backgroundFailedEvent))
	}

	h.app.post(func(*App) { stopRunSampling(entry) })
	h.settle()
	select {
	case <-cancelDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for cancelled SummarizeProcessMemory call to return")
	}
	h.settle()
	if got := countRunSampleFailures(); got != 2 {
		t.Fatalf("logged run_performance_sample failures after cancel = %d, want 2 (%+v)", got, loggedEvents(logger, backgroundFailedEvent))
	}
}

func TestSampleRunProcessTreeReturnsContextCanceledWithoutCallingKernel(t *testing.T) {
	kernel := &runSampleRecordingKernel{Client: core.NewClient()}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	_, _, ok, err := sampleRunProcessTree(ctx, kernel, func() ([]sysinfo.Process, error) {
		called = true
		return nil, nil
	}, func() uint64 { return 1_000_000 }, 10, nil)
	if !errors.Is(err, context.Canceled) || ok || called || len(kernel.runPerformanceRequests()) != 0 {
		t.Fatalf("cancelled sample = (ok=%t, err=%v, called=%t, reqs=%d), want context.Canceled with no read/kernel calls",
			ok, err, called, len(kernel.runPerformanceRequests()))
	}
}

func TestStartRunSamplingCapturesImmediateBaselineAndShortRunCPU(t *testing.T) {
	cpu := func(micros uint64) *uint64 { return &micros }
	var (
		sampleCount atomic.Uint64
		nowMu       sync.Mutex
		currentNow  uint64 = 1_000_000
	)
	secondSampleGate := make(chan struct{})
	overrideRunPerformanceHooks(
		t,
		10*time.Millisecond,
		func() ([]sysinfo.Process, error) {
			n := sampleCount.Add(1)
			nowMu.Lock()
			switch n {
			case 1:
				currentNow = 1_000_000
			case 2:
				nowMu.Unlock()
				select {
				case <-secondSampleGate:
				case <-time.After(5 * time.Second):
					return nil, errors.New("timed out waiting to release second sample")
				}
				nowMu.Lock()
				currentNow = 3_000_000
			default:
				currentNow = 1_000_000 + (n-1)*2_000_000
			}
			nowMu.Unlock()
			return []sysinfo.Process{
				{PID: 10, ParentPID: 1, StartTime: 100, MemoryBytes: 64 << 20, CPUTime: cpu(n * 1_000_000)},
				{PID: 11, ParentPID: 10, StartTime: 110, MemoryBytes: 32 << 20, CPUTime: cpu(n * 500_000)},
			}, nil
		},
		func() uint64 {
			nowMu.Lock()
			defer nowMu.Unlock()
			return currentNow
		},
	)

	kernel := &runSampleRecordingKernel{Client: core.NewClient()}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	root := t.TempDir()
	h.open(root)
	p := h.app.project

	entry := &runEntry{
		id:             "run-perf-short",
		label:          "ShortRun",
		running:        true,
		processRunning: true,
		output:         newOutputBuffer(runOutputMaxLines, runOutputBytes),
	}
	h.app.post(func(a *App) {
		p.build.runs = append(p.build.runs, entry)
		p.build.view = entry.id
		a.reduceChrome(core.SetChromeOpen(itemRun, true))
		a.startRunSampling(entry, 10)
	})
	h.settle()
	t.Cleanup(func() {
		select {
		case <-secondSampleGate:
		default:
			close(secondSampleGate)
		}
		h.app.post(func(*App) { stopRunSampling(entry) })
	})

	// Initial baseline sample arrives immediately without fabricating 0% CPU.
	h.awaitWithin(5*time.Second, "initial baseline sample shows memory without false 0% CPU", func() bool {
		return len(entry.samples) == 1 &&
			entry.samples[0].cpuPercent == nil &&
			h.shows(h.app.text.Run.Performance.Memory("96")) &&
			!h.shows(h.app.text.Run.Performance.CPU("0"))
	})

	// Release the first interval tick: because t=0 already established a baseline, sample 2 measures 75% CPU.
	close(secondSampleGate)
	h.awaitWithin(5*time.Second, "second sample measures real CPU from initial baseline", func() bool {
		return len(entry.samples) >= 2 &&
			entry.samples[1].cpuPercent != nil &&
			*entry.samples[1].cpuPercent == 75.0 &&
			h.shows(h.app.text.Run.Performance.CPU("75")) &&
			h.shows(h.app.text.Run.Performance.Memory("96"))
	})
}

func TestStartRunSamplingTakesBaselineBeforeFirstIntervalTick(t *testing.T) {
	cpu := func(micros uint64) *uint64 { return &micros }
	overrideRunPerformanceHooks(
		t,
		time.Hour,
		func() ([]sysinfo.Process, error) {
			return []sysinfo.Process{
				{PID: 10, ParentPID: 1, StartTime: 100, MemoryBytes: 48 << 20, CPUTime: cpu(500_000)},
			}, nil
		},
		func() uint64 { return 1_000_000 },
	)

	kernel := &runSampleRecordingKernel{Client: core.NewClient()}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	root := t.TempDir()
	h.open(root)
	p := h.app.project

	entry := &runEntry{
		id:             "run-perf-immediate",
		label:          "Immediate",
		running:        true,
		processRunning: true,
		output:         newOutputBuffer(runOutputMaxLines, runOutputBytes),
	}
	h.app.post(func(a *App) {
		p.build.runs = append(p.build.runs, entry)
		p.build.view = entry.id
		a.reduceChrome(core.SetChromeOpen(itemRun, true))
		a.startRunSampling(entry, 10)
	})
	h.settle()
	t.Cleanup(func() {
		h.app.post(func(*App) { stopRunSampling(entry) })
	})

	h.awaitWithin(5*time.Second, "immediate baseline sample before first ticker tick", func() bool {
		return len(entry.samples) == 1 &&
			entry.samples[0].cpuPercent == nil &&
			h.shows(h.app.text.Run.Performance.Memory("48")) &&
			!h.shows(h.app.text.Run.Performance.CPU("0"))
	})
}

func TestPaintRunSamplesSkipsNilCPUAndDrawsMemory(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	a := h.app
	rect := gfx.Rect{Width: 120, Height: runChartHeight}

	hasStrokeColor := func(samples []runSample, want gfx.Color) bool {
		var canvas gfx.Canvas
		canvas.SetPixelScale(1)
		a.paintRunSamples(&ui.DrawContext{Canvas: &canvas, Rect: rect}, samples)
		for _, tri := range canvas.Triangles() {
			if tri.Color == want {
				return true
			}
		}
		return false
	}

	nilOnly := []runSample{
		{cpuPercent: nil, memoryBytes: 32 << 20},
		{cpuPercent: nil, memoryBytes: 64 << 20},
	}
	if hasStrokeColor(nilOnly, a.colors.Accent) {
		t.Fatal("paintRunSamples drew CPU series when all samples had nil CPU")
	}
	if !hasStrokeColor(nilOnly, a.colors.Subtle) {
		t.Fatal("paintRunSamples did not draw memory series for nil-CPU samples")
	}

	singleCPU := []runSample{
		{cpuPercent: nil, memoryBytes: 32 << 20},
		{cpuPercent: cpuPercent(42), memoryBytes: 64 << 20},
	}
	if hasStrokeColor(singleCPU, a.colors.Accent) {
		t.Fatal("paintRunSamples drew CPU line from a single CPU sample (fabricated 0% point)")
	}
	if !hasStrokeColor(singleCPU, a.colors.Subtle) {
		t.Fatal("paintRunSamples did not draw memory series with single CPU sample")
	}

	twoCPU := []runSample{
		{cpuPercent: nil, memoryBytes: 32 << 20},
		{cpuPercent: cpuPercent(42), memoryBytes: 64 << 20},
		{cpuPercent: cpuPercent(65), memoryBytes: 80 << 20},
	}
	if !hasStrokeColor(twoCPU, a.colors.Accent) {
		t.Fatal("paintRunSamples did not draw CPU series when two real CPU samples exist")
	}
	if !hasStrokeColor(twoCPU, a.colors.Subtle) {
		t.Fatal("paintRunSamples did not draw memory series with two CPU samples")
	}
}
