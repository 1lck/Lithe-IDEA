package workbench

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/sysinfo"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// A running run's CPU and memory, sampled in the background every runSampleInterval while the run lives
// and drawn as two lines above its output. Each tick reads the native process table through sysinfo
// and asks Core's processMemory.summarize to sum the run's process tree and compute CPU usage from
// the previous baseline, matching the status bar memory monitor's in-memory definition. A run that ends
// stops its sampler, and its samples stay until the entry is dropped.
const (
	runSampleLimit   = 150
	runChartHeight   = 48
	runSampleTimeout = 5 * time.Second
)

var (
	runSampleInterval           = 2 * time.Second
	readRunPerformanceProcesses = func() ([]sysinfo.Process, error) {
		return sysinfo.Processes(sysinfo.Options{})
	}
	runSampleNowMicros = func() uint64 {
		return uint64(max(0, time.Since(memoryEpoch)/time.Microsecond))
	}
)

// runSample is one point on a run's CPU and in-memory usage chart. cpuPercent is nil when Core
// did not report a CPU percentage (such as the initial baseline reading).
type runSample struct {
	cpuPercent  *float64
	memoryBytes uint64
}

// startRunSampling samples the process tree of a run on a timer until the run ends.
func (a *App) startRunSampling(entry *runEntry, pid int) {
	if a == nil || entry == nil || pid <= 0 || a.kernel == nil {
		return
	}
	stopRunSampling(entry)

	ctx, cancel := context.WithCancel(context.Background())
	entry.stopSampling = cancel

	kernel := a.kernel
	interval := runSampleInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	readProcs := readRunPerformanceProcesses
	nowMicros := runSampleNowMicros

	go func() {
		var baseline *core.MemoryBaseline
		loggedFailure := false
		sampleOnce := func() bool {
			sampleCtx, sampleCancel := context.WithTimeout(ctx, runSampleTimeout)
			sample, nextBaseline, ok, err := sampleRunProcessTree(sampleCtx, kernel, readProcs, nowMicros, pid, baseline)
			sampleCancel()
			if err != nil {
				if errors.Is(err, context.Canceled) && ctx.Err() != nil {
					// log-exempt: 用户取消：运行已结束或项目已关闭，停止采样。
					return false
				}
				if !loggedFailure {
					a.backgroundFailedIn(ctx, "run_performance_sample", err)
					loggedFailure = true
				}
				return true
			}
			loggedFailure = false
			baseline = nextBaseline
			if !ok || ctx.Err() != nil {
				return true
			}
			a.post(func(a *App) {
				if !entry.running || ctx.Err() != nil {
					return
				}
				entry.addSample(sample)
			})
			return true
		}

		// Capture the initial baseline immediately so the first interval tick already has a
		// prior snapshot >= 1s earlier and Core can measure CPU on short-lived (2-4s) runs.
		if ctx.Err() != nil || !sampleOnce() {
			return
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !sampleOnce() {
					return
				}
			}
		}
	}()
}

// stopRunSampling cancels active CPU and memory sampling for entry.
func stopRunSampling(entry *runEntry) {
	if entry == nil || entry.stopSampling == nil {
		return
	}
	entry.stopSampling()
	entry.stopSampling = nil
}

// sampleRunProcessTree reads the native process table and asks Core to sum pid's process tree
// and measure CPU usage relative to previous. When pid is no longer in table, ok is false without
// calling Core and previous is preserved.
func sampleRunProcessTree(
	ctx context.Context,
	kernel processMemoryKernel,
	readProcs func() ([]sysinfo.Process, error),
	nowMicros func() uint64,
	pid int,
	previous *core.MemoryBaseline,
) (runSample, *core.MemoryBaseline, bool, error) {
	if pid <= 0 || kernel == nil || readProcs == nil || nowMicros == nil {
		return runSample{}, previous, false, nil
	}
	if err := ctx.Err(); err != nil {
		return runSample{}, previous, false, err
	}
	before := nowMicros()
	table, err := readProcs()
	if err != nil {
		return runSample{}, previous, false, err
	}
	if !hasProcess(table, pid) {
		return runSample{}, previous, false, nil
	}
	after := nowMicros()
	sampledAt := before
	if after > before {
		sampledAt = before + (after-before)/2
	}
	entryLimit := 0
	summary, err := kernel.SummarizeProcessMemory(ctx, core.MemoryRequest{
		HostProcessID: int64(pid),
		Processes:     memoryProcesses(table),
		EntryLimit:    &entryLimit,
		SampledAt:     &sampledAt,
		Previous:      previous,
	})
	if err != nil {
		return runSample{}, previous, false, err
	}
	var cpu *float64
	if summary.CPUPercent != nil {
		value := *summary.CPUPercent
		cpu = &value
	}
	return runSample{
		cpuPercent:  cpu,
		memoryBytes: summary.TotalBytes,
	}, summary.Baseline, true, nil
}

func hasProcess(table []sysinfo.Process, pid int) bool {
	for _, row := range table {
		if row.PID == pid {
			return true
		}
	}
	return false
}

// addSample appends a sample, dropping the oldest once the chart holds its limit.
func (r *runEntry) addSample(sample runSample) {
	r.samples = append(r.samples, sample)
	if len(r.samples) > runSampleLimit {
		r.samples = append(r.samples[:0], r.samples[len(r.samples)-runSampleLimit:]...)
	}
}

// runPerformanceChart declares the chart of a run's samples and the latest reading beside it. Nothing
// shows until the first sample arrives.
func (a *App) runPerformanceChart(p *project, run *runEntry) {
	if len(run.samples) == 0 {
		return
	}
	samples := run.samples
	latest := samples[len(samples)-1]
	t := a.text.Run.Performance
	collapsed := a.settings.RunPerformanceCollapsed
	ui.Part("performance")
	ui.Column().FillWidth().Gap(2).PadSides(3, 8, 3, 8).Children(func() {
		// All executions share this view preference, but keep separate samples.
		if !collapsed {
			ui.Part("chart")
			ui.Row().FillWidth().Height(runChartHeight).Shrink(0).Draw(func(d *ui.DrawContext) {
				a.paintRunSamples(d, samples)
			})
		}
		ui.Part("summary")
		ui.Row().FillWidth().Height(24).Shrink(0).Items(ui.Center).Gap(8).Children(func() {
			label, icon := i18n.Shared(a.language(), "native.collapseSection"), icons.ChevronUp
			if collapsed {
				label, icon = i18n.Shared(a.language(), "native.expandSection"), icons.ChevronDown
			}
			expanded := !collapsed
			ui.Part("performanceToggle")
			toggle := ui.DisclosureBase(&expanded, label).
				Size(shellHideSize, shellHideSize).Shrink(0).
				Radius(a.theme.Metrics.RadiusItem()).
				Tooltip(label).
				Hover(ui.Look{}.Background(a.colors.Hover)).
				Pressed(ui.Look{}.Background(a.colors.Active)).
				Focus(ui.Look{}.Ring(2, a.theme.Ring))
			toggle.Children(func() {
				ui.Icon(icon).Size(runToolIcon, runToolIcon).Color(a.colors.Subtle)
			})
			if toggle.Changed() {
				wantCollapsed := !expanded
				ui.After(func() {
					if a.project == p {
						a.setRunPerformanceCollapsed(wantCollapsed)
					}
				})
			}
			if latest.cpuPercent != nil {
				ui.Text(t.CPU(strconv.FormatFloat(*latest.cpuPercent, 'f', 0, 64))).FontSize(11).Color(a.colors.Accent).Shrink(0)
			}
			ui.Text(t.Memory(strconv.FormatUint(latest.memoryBytes/(1<<20), 10))).FontSize(11).Color(a.colors.Subtle).Shrink(0)
		})
	})
	ui.Divider()
}

// setRunPerformanceCollapsed stores the Run performance graph collapse preference across
// every open workbench tab and persists it to settings.
func (a *App) setRunPerformanceCollapsed(collapsed bool) {
	if a.settings.RunPerformanceCollapsed == collapsed {
		return
	}
	a.performed("run.performance.toggle", surfaceButton)
	for _, tab := range a.sessions.everyOne() {
		tab.settings.RunPerformanceCollapsed = collapsed
	}
	a.settings.RunPerformanceCollapsed = collapsed
	a.saveSettings()
}

// paintRunSamples draws the CPU line against 100% or the highest reading, and the memory line against the
// highest memory seen, so both fit the chart. Samples without a CPU measurement are omitted from the CPU
// series rather than plotted as 0%.
func (a *App) paintRunSamples(d *ui.DrawContext, samples []runSample) {
	if len(samples) < 2 {
		return
	}
	width, height := d.Rect.Width, d.Rect.Height
	maxCPU, maxMemory := 100.0, uint64(1)
	for _, sample := range samples {
		if sample.cpuPercent != nil {
			maxCPU = max(maxCPU, *sample.cpuPercent)
		}
		maxMemory = max(maxMemory, sample.memoryBytes)
	}
	step := width / float32(len(samples)-1)
	// Canvas.PathBuilder reuses a single builder, so each line must finish before the next starts.
	drawSeries := func(yOf func(runSample) (float32, bool), style gfx.PathStyle) {
		segments := 0
		hasPrev := false
		for _, sample := range samples {
			if _, ok := yOf(sample); !ok {
				hasPrev = false
				continue
			}
			if hasPrev {
				segments++
				break
			}
			hasPrev = true
		}
		if segments == 0 {
			return
		}
		builder := d.Canvas.PathBuilder()
		hasPrev = false
		for index, sample := range samples {
			y, ok := yOf(sample)
			if !ok {
				hasPrev = false
				continue
			}
			x := float32(index) * step
			if !hasPrev {
				builder.MoveTo(x, y)
				hasPrev = true
				continue
			}
			builder.LineTo(x, y)
		}
		d.Canvas.DrawPath(builder.Path(width, height), d.Rect, style)
	}
	drawSeries(func(sample runSample) (float32, bool) {
		if sample.cpuPercent == nil {
			return 0, false
		}
		return height * (1 - float32(*sample.cpuPercent/maxCPU)), true
	}, gfx.PathStyle{Stroke: a.colors.Accent, StrokeWidth: 1.5, Cap: gfx.CapRound, Join: gfx.JoinRound})
	drawSeries(func(sample runSample) (float32, bool) {
		return height * (1 - float32(float64(sample.memoryBytes)/float64(maxMemory))), true
	}, gfx.PathStyle{Stroke: a.colors.Subtle, StrokeWidth: 1, Cap: gfx.CapRound, Join: gfx.JoinRound})
}
