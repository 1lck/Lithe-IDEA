package workbench

import (
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

const (
	logScrollTick         = time.Second / 120
	logTestViewportHeight = 200
)

type logScrollFixture struct {
	a      *App
	driver *app.Driver
	now    time.Time
	reads  chan core.Origin
}

func newLogScrollFixture(t *testing.T, count int) *logScrollFixture {
	t.Helper()
	f := &logScrollFixture{now: time.Unix(0, 0), reads: make(chan core.Origin, 2)}
	p := &project{ctx: t.Context(), git: gitState{loaded: true, status: core.GitStatus{RepositoryRoot: "repo"}}}
	l := &p.log
	l.started, l.hasMore, l.cursor = true, true, "next"
	l.commits = logAppendHistory(count)
	l.byHash = indexCommits(l.commits)
	rows := make([]core.GraphRow, count)
	for i := range rows {
		rows[i].CommitHash = l.commits[i].Hash
	}
	l.setGraph(core.Graph{Rows: rows})
	theme, colors := lightLook()
	a := &App{kernel: logFooterPagingKernel{reads: f.reads}, project: p, text: i18n.For(i18n.English), theme: theme, colors: colors}
	a.now = func() time.Time { return f.now }
	f.a = a
	t.Cleanup(func() { waitForLogCursorLifecycle(t, a) })
	page := ui.NewPage(ui.PageConfig{Theme: &a.theme, View: func() {
		ui.Column().Fill().Children(func() { a.drawLogList(p) })
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 640, Height: logTestViewportHeight}), nil)
	if err != nil {
		t.Fatal(err)
	}
	f.driver = driver
	t.Cleanup(driver.Close)
	f.step(t, 0, 0)
	return f
}

// Measure the displacement from the painted rows, not the requested wheel delta.
func (f *logScrollFixture) step(t *testing.T, elapsed time.Duration, delta float32) float32 {
	t.Helper()
	f.now = f.now.Add(elapsed)
	if delta != 0 {
		if err := f.driver.Scroll(gfx.ScrollEvent{X: 100, Y: 100, DeltaY: delta, Precise: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	waitForLogCursorLifecycle(t, f.a)
	v := &f.a.logView
	if len(v.graphHover.rows) == 0 {
		t.Fatal("no visible commit in the viewport")
	}
	row := v.graphHover.rows[0]
	offset := v.commits.RowOffset(row.index) - row.rect.Y
	return v.commits.RowOffset(len(f.a.project.log.graph.Rows)+1) - offset - logTestViewportHeight
}

func TestLogViewportPrefetchesAheadOfFastScroll(t *testing.T) {
	f := newLogScrollFixture(t, 100)
	// At 7200 px/s the first request should leave 150–200 ms of scrolling.
	for range 40 {
		remaining := f.step(t, logScrollTick, 60)
		if len(f.reads) != 0 {
			if remaining < 1080 || remaining > 1440 {
				t.Fatalf("first continuation with %.0f px left, want 1080–1440", remaining)
			}
			// Leave the response queued while the list moves and repaints.
			f.step(t, logScrollTick, 60)
			f.step(t, logScrollTick, 0)
			if got := len(f.reads); got != 1 {
				t.Fatalf("got %d continuation requests, want one", got)
			}
			return
		}
		if remaining < 1080 {
			t.Fatalf("still no continuation with %.0f px left at 7200 px/s", remaining)
		}
	}
	t.Fatal("fast scrolling did not reach the prefetch window")
}

func TestLogViewportBoundsFastScrollPrefetch(t *testing.T) {
	f := newLogScrollFixture(t, 100)
	f.step(t, logScrollTick, 300)
	remaining := f.step(t, logScrollTick, 300)
	if remaining <= 1440 || len(f.reads) != 0 {
		t.Fatalf("got %d reads with %.0f px left, want none beyond 1440", len(f.reads), remaining)
	}
}

func TestLogViewportSlowScrollKeepsNormalMargin(t *testing.T) {
	f := newLogScrollFixture(t, 40)
	for range 40 {
		remaining := f.step(t, 40*time.Millisecond, 30)
		if len(f.reads) != 0 {
			if remaining > 240 || remaining < 210 {
				t.Fatalf("slow scroll first requested a page with %.0f px left, want the tick crossing 240", remaining)
			}
			return
		}
	}
	t.Fatal("slow scrolling never requested a page")
}

func TestLogViewportNeedsSustainedForwardScroll(t *testing.T) {
	for _, tc := range []struct {
		name    string
		elapsed time.Duration
		delta   float32
	}{
		{"slow", logScrollTick, 3},
		{"stationary", logScrollTick, 0},
		{"reverse", logScrollTick, -60},
		{"pause", time.Second, 60},
		{"new projection", logScrollTick, 60},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Already inside the fast window on first paint, but outside the normal margin.
			f := newLogScrollFixture(t, 40)
			f.step(t, logScrollTick, 60)
			if tc.name == "new projection" {
				l := &f.a.project.log
				l.setGraph(core.Graph{Rows: slices.Clone(l.graph.Rows)})
			}
			remaining := f.step(t, tc.elapsed, tc.delta)
			if remaining <= 240 || remaining >= 1080 || len(f.reads) != 0 {
				t.Fatalf("got %d reads with %.0f px left, want none inside only the fast window", len(f.reads), remaining)
			}
			f.step(t, time.Second, 3)
			if got := len(f.reads); got != 0 {
				t.Fatalf("small scroll after a pause requested %d pages", got)
			}
		})
	}
}
