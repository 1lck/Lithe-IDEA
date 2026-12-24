// Package processguesttest is a plugin for tests that draws a window in a process of its own, as
// ui.toolWindows and ui.windows with a processView do: the test binary started once more. What it
// draws is made up, a palette of named colors.
package processguesttest

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackage"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// rowsVariable makes the test binary the plugin: it holds how many colors the palette has.
const rowsVariable = "LITHE_TEST_PROCESS_GUEST_ROWS"

// Run is the plugin's process. A TestMain calls it first and returns when it reports true.
func Run() bool {
	rows, err := strconv.Atoi(os.Getenv(rowsVariable))
	if err != nil {
		return false
	}
	if err := show(rows); err != nil {
		fmt.Fprintln(os.Stderr, "process guest:", err)
		os.Exit(1)
	}
	return true
}

// Start connects to the endpoint Lithe gave the plugin and starts the process that draws on the
// connection, a palette of rows colors. The process ends with the connection, with the test, or
// when end is called.
func Start(t testing.TB, endpoint string, rows int) (end func(), err error) {
	executable, err := installedpackage.Executable()
	if err != nil {
		return nil, err
	}
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: endpoint, Net: "unix"})
	if err != nil {
		return nil, err
	}
	file, err := conn.File()
	if err = errors.Join(err, conn.Close()); err != nil {
		return nil, err
	}
	command := exec.Command(executable)
	command.Env = append(os.Environ(), rowsVariable+"="+strconv.Itoa(rows))
	command.Stderr = os.Stderr
	command.ExtraFiles = []*os.File{file}
	err = command.Start()
	if err = errors.Join(err, file.Close()); err != nil {
		return nil, err
	}
	end = sync.OnceFunc(func() {
		// It may have ended with its connection already; either way it is gone after Wait.
		_ = command.Process.Kill()
		_ = command.Wait()
	})
	t.Cleanup(end)
	return end, nil
}

func show(rows int) error {
	// The connection is the first file after the standard ones.
	conn, err := net.FileConn(os.NewFile(3, "window"))
	if err != nil {
		return err
	}
	guest := remote.NewGuest()
	guest.Show(conn, func(application *app.Application, window *remote.Window) error {
		p := palette{window: window, colors: colors(rows)}
		page := ui.NewPage(ui.PageConfig{View: p.view, Theme: &p.theme, Background: &p.theme.Background})
		// i18n-exempt: example: the title of the made-up plugin
		config := desktop.Configure(page, app.Config{Title: "Palette", OnClosed: application.Quit})
		paint := config.Paint
		config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
			p.theme = ui.LightTheme()
			if app.SystemAppearance() == app.AppearanceDark {
				p.theme = ui.DarkTheme()
			}
			p.theme.Metrics = p.theme.Metrics.WithDensity(gfx.DensityCompact)
			// A test reads a menu as soon as it is there.
			p.theme.Transition.Duration = 0
			paint(canvas, size)
		}
		_, err := application.OpenWindow(config, nil)
		return err
	})
	return guest.Run(func(*app.Application) error { return nil })
}

type color struct {
	name, hex string
	value     gfx.Color
}

func colors(count int) []color {
	families := []string{"Amber", "Teal", "Indigo", "Rose", "Olive", "Slate", "Coral", "Violet"}
	list := make([]color, count)
	for i := range list {
		value := uint32(i*0x3B1F7+0x4A6FA5) & 0xFFFFFF
		list[i] = color{fmt.Sprintf("%s %d", families[i%len(families)], 100+i/len(families)*10), fmt.Sprintf("#%06X", value), gfx.RGB24(value)}
	}
	return list
}

type palette struct {
	window *remote.Window
	theme  ui.Theme
	colors []color
	query  string
	menu   bool
	sorted int
}

func (p *palette) view() {
	region, size := p.window.Region(), p.window.Size()
	ui.Column().Fill().PadSides(region.Y, size.Width-region.X-region.Width, size.Height-region.Y-region.Height, region.X).Children(func() {
		ui.Row().FillWidth().Shrink(0).Pad(10).Gap(8).Items(ui.Center).Children(func() {
			// i18n-exempt: example: a field of the made-up plugin
			ui.TextField(&p.query, "Filter", "Filter colors").Grow(1).Shrink(1).MinWidth(0)
			// i18n-exempt: example: a button of the made-up plugin
			sort := ui.Button("Sort").Outline()
			if sort.Clicked() {
				p.menu = !p.menu
			}
			ui.Menu(sort, &p.menu, func(menu *ui.MenuItems) {
				for index, name := range []string{"By name, from the first to the last", "By brightness", "As the project uses them"} {
					// i18n-exempt: example: a menu of the made-up plugin
					if menu.Item(name).Clicked() {
						p.sorted = index
					}
				}
			})
		})
		ui.Scroll().Scrollbars().Grow(1).FillWidth().MinHeight(0).Children(func() {
			ui.Column().FillWidth().PadX(10).Children(func() {
				for index := range p.colors {
					entry := &p.colors[index]
					if p.query != "" && !strings.Contains(strings.ToLower(entry.name), strings.ToLower(p.query)) {
						continue
					}
					ui.KeyInt(index)
					ui.Row().FillWidth().Height(26).Shrink(0).Gap(10).Items(ui.Center).Children(func() {
						ui.Column().Size(16, 16).Shrink(0).Radius(4).Background(entry.value)
						ui.Text(entry.name).Grow(1)
						ui.Text(entry.hex).Color(p.theme.MutedForeground)
					})
				}
			})
		})
	})
}
