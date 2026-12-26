// Command alma-herdr launches the Alma Herdr-style Viva desktop UI for coding
// CLI agents (claude, codex, agy, pi, omp).
package main

import (
	"context"
	"flag"
	"log"
	"os"
	goruntime "runtime"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"alma-herdr/catalog"
	"alma-herdr/core"
	"alma-herdr/hc"
	"alma-herdr/i18n"
	"alma-herdr/runtime"
	"alma-herdr/theme"
	"alma-herdr/transcript"
	"alma-herdr/ui"
)

// AppKit takes its window and events on the process's first thread only.
func init() { goruntime.LockOSThread() }

type launchOptions struct {
	Demo         bool
	DataDir      string
	Core         hc.Dialer
	Mode         theme.Mode
	Cwd          string
	HomeDir      string
	PollInterval time.Duration
	Width        int
	Height       int
}

// buildApp constructs the backend, live unless a demo is asked for, and wires it
// into alma-herdr/ui. The returned cleanup closure detaches UI subscriptions and
// stops any live poll loops and PTY sessions.
func buildApp(ctx context.Context, opts launchOptions) (*ui.App, func() error, error) {
	var (
		backend core.Backend
		cleanup func() error
	)
	if !opts.Demo {
		live := runtime.New(runtime.Config{
			Core:     opts.Core,
			Registry: transcript.DefaultRegistry(),
			DiscoverOptions: transcript.DiscoverOptions{
				HomeDir: opts.HomeDir,
				Cwd:     opts.Cwd,
			},
			PollInterval:  opts.PollInterval,
			KeyGroupPause: -1,
			SettleDelay:   -1,
		})
		if err := live.Start(ctx); err != nil {
			_ = live.Close()
			return nil, nil, err
		}
		backend = live
		cleanup = live.Close
	} else {
		backend = ui.NewDemoStore()
		cleanup = func() error { return nil }
	}

	herdrApp := ui.New(ui.Options{
		Backend: backend,
		DataDir: opts.DataDir,
		Mode:    opts.Mode,
		Width:   opts.Width,
		Height:  opts.Height,
		Title:   "alma-herdr",
	})
	closeAll := func() error {
		herdrApp.Close()
		return cleanup()
	}
	return herdrApp, closeAll, nil
}

func main() {
	local := flag.Bool("local", false, "use a local PTY; closing the window ends the CLI")
	demo := flag.Bool("demo", false, "show made-up sessions instead of the ones on this computer")
	themeFlag := flag.String("theme", "light", "initial theme mode: light, dark, or soft-dark")
	cwdFlag := flag.String("cwd", "", "only list sessions of this folder (default: all)")
	width := flag.Int("width", 1240, "initial window width")
	height := flag.Int("height", 780, "initial window height")
	lang := flag.String("lang", os.Getenv("LANG"), "language of the views: en or zh")
	flag.Parse()
	i18n.Use(i18n.Parse(*lang))
	dataDir := catalog.DefaultDataDir()
	if *demo {
		dataDir = "" // made-up sessions leave nothing behind
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var dial hc.Dialer
	if !*demo && !*local {
		if path := hc.Find(); path != "" {
			dial = hc.Command(path, nil)
		} else {
			log.Print("herdr-core not installed; using local PTYs (closing the window ends the CLI)")
		}
	}
	herdrApp, closeAll, err := buildApp(ctx, launchOptions{
		Demo:         *demo,
		DataDir:      dataDir,
		Core:         dial,
		Mode:         theme.ParseMode(*themeFlag),
		Cwd:          *cwdFlag,
		PollInterval: 350 * time.Millisecond,
		Width:        *width,
		Height:       *height,
	})
	if err != nil {
		log.Fatalf("alma-herdr: initialize backend: %v", err)
	}
	defer func() {
		_ = closeAll()
	}()

	var canvas gfx.Canvas
	if err := app.RunCanvas(herdrApp.Config(), &canvas); err != nil {
		log.Fatal(err)
	}
}
