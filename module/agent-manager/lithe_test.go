package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

const (
	testTimeout = 20 * time.Second
	// titleBar is the height of the bar Lithe draws above the plugin's part of the window.
	titleBar = 28
)

// running is a Lithe with the module and the sample agent installed.
type running struct {
	t          *testing.T
	ctx        context.Context
	pluginRoot string
	service    *pluginservice.Service
	module     map[string]any
	window     workbench
}

func (r *running) stateDir() string {
	return pluginpkg.DataRoot(r.pluginRoot, r.module["id"].(string))
}

// workbench is Lithe's window with nothing open in its editor.
type workbench struct {
	pluginservice.Workbench
	pluginservice.WorkflowHost
	// messages takes what plugins show the user.
	choices  chan int
	messages chan string
	tabs     chan pluginservice.PluginViewRequest
	badges   chan *pluginservice.ViewBadge
	// shown takes the tool windows plugins show.
	shown chan string
	// repositories are the repositories Lithe finds workspaces in, by the workspace's folder.
	repositories *sync.Map
}

func (w workbench) GitRepositories(_ context.Context, root string) ([]pluginservice.GitRepository, error) {
	if found, ok := w.repositories.Load(root); ok {
		return []pluginservice.GitRepository{found.(pluginservice.GitRepository)}, nil
	}
	return nil, nil
}

func (w workbench) OpenPluginView(ctx context.Context, _ string, request pluginservice.PluginViewRequest) error {
	select {
	case w.tabs <- request:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w workbench) ShowPluginToolWindow(ctx context.Context, _, _, window string) error {
	select {
	case w.shown <- window:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (workbench) Documents(context.Context, string) ([]pluginservice.DocumentSummary, error) {
	return nil, nil
}

func (workbench) Active(context.Context, string) (*pluginservice.DocumentSummary, error) {
	return nil, nil
}

func (w workbench) Prompt(_ context.Context, request pluginservice.PromptRequest) (*int, error) {
	var choice *int
	if len(request.Actions) != 0 {
		select {
		case i := <-w.choices:
			choice = &i
		default:
		}
	}
	w.messages <- request.Text
	return choice, nil
}

// startLithe installs the module and the sample agent.
func startLithe(t *testing.T) *running {
	return startWithAgent(t, sampleAgentManifest())
}

func startWithAgent(t *testing.T, agent map[string]any) *running {
	t.Helper()
	t.Setenv(loginenv.SkipVariable, "1")
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	t.Cleanup(cancel)
	pluginRoot := t.TempDir()
	service, err := pluginservice.Open(core.NewClient(), store.At(t.TempDir()), pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.DetachWorkspaces()() })
	window := workbench{choices: make(chan int, 1), messages: make(chan string, 8), tabs: make(chan pluginservice.PluginViewRequest, 4), badges: make(chan *pluginservice.ViewBadge, 32), shown: make(chan string, 4), repositories: &sync.Map{}}
	if err := service.AttachWorkbench(window); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile("plugin.json.in")
	if err != nil {
		t.Fatal(err)
	}
	var module map[string]any
	if err := json.Unmarshal(bytes.ReplaceAll(manifest, []byte("@BACKEND@"), []byte("backend.exe")), &module); err != nil {
		t.Fatal(err)
	}
	install(t, service, module)
	install(t, service, agent)
	entries, err := service.Manager.Installed()
	if err != nil {
		t.Fatal(err)
	}
	if err := service.SyncFunctionRelay(ctx, entries); err != nil {
		t.Fatal(err)
	}
	return &running{t: t, ctx: ctx, pluginRoot: pluginRoot, service: service, module: module, window: window}
}

// view is a window of Lithe that shows one the module draws.
type view struct {
	*running
	session *headless.Session
	driver  *app.Driver
	body    *pluginview.Process
}

// open shows what function draws for surface, a window's in the workspace root unless that is
// empty.
func (r *running) open(function string, surface pluginservice.ProcessViewSurface, root string, width, height int) *view {
	r.t.Helper()
	var invalidator app.Invalidator
	posted := make(chan func(), 64)
	body := pluginview.NewProcess(pluginview.ProcessOptions{
		Title: "AI", Protocol: 1, Language: i18n.English, Context: r.ctx,
		Open: func(ctx context.Context) (io.ReadWriteCloser, error) {
			return r.service.OpenProcessView(ctx, pluginservice.ProcessViewRequest{
				PluginID: r.module["id"].(string), Function: function, Language: "en", Surface: surface, Workspace: root,
			})
		},
		Restart: func() {}, Wake: invalidator.Invalidate, Go: func(work func()) { go work() },
		Post: func(fn func()) { posted <- fn; invalidator.Invalidate() },
		Dark: func() bool { return false }, Failed: func(err error) { r.t.Error(err) }, Closed: func() {},
	})
	r.t.Cleanup(body.Close)
	background := gfx.RGB24(0xFFFFFF)
	page := ui.NewPage(ui.PageConfig{Background: &background, Invalidator: &invalidator, View: func() {
		bounds := ui.PageBounds()
		ui.Column().Fill().PadSides(titleBar, 0, 0, 0).Children(func() {
			body.Draw(pluginview.Palette{Text: gfx.RGB24(0)}, gfx.Size{Width: bounds.Width, Height: bounds.Height})
		})
	}})
	config := desktop.Configure(page, app.Config{Width: width, Height: height, Invalidator: &invalidator, OnShortcut: func(event gfx.KeyEvent) gfx.EventResult {
		if body.Shortcut(event) {
			return gfx.EventResult{Handled: true}
		}
		return gfx.EventResult{}
	}, OnWake: func() {
		for len(posted) > 0 {
			(<-posted)()
		}
	}})
	session, err := headless.Open(config, nil, headless.Options{})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(session.Close)
	return &view{running: r, session: session, driver: session.Driver(), body: body}
}

func (v *view) capture(name string) {
	v.t.Helper()
	if dir := os.Getenv("LITHE_AGENT_MANAGER_CAPTURE"); dir != "" {
		if err := v.session.Screenshot(filepath.Join(dir, name+".png")); err != nil {
			v.t.Fatal(err)
		}
	}
}

// until paints at each wake until condition holds.
func (v *view) until(what string, condition func() bool) {
	v.t.Helper()
	for !condition() {
		select {
		case <-v.driver.Wakes():
			if err := v.driver.Pump(); err != nil {
				v.t.Fatal(err)
			}
		case <-v.ctx.Done():
			v.t.Fatalf("timed out waiting for %s; the window shows %q", what, v.labels())
		}
	}
}

func (v *view) labels() (texts []string) {
	for _, label := range v.driver.Snapshot().Labels {
		texts = append(texts, label.Value)
	}
	return texts
}

func (v *view) shows(text string) bool {
	return strings.Contains(strings.Join(v.labels(), "\n"), text)
}

// control is the topmost control named name that can be used.
func (v *view) control(name string) (gfx.Rect, bool) {
	hits := v.driver.Snapshot().Hits
	for i := len(hits) - 1; i >= 0; i-- {
		if hit := hits[i]; hit.Label == name && !hit.IsLabel && !hit.Disabled && !hit.Offscreen {
			return hit.Bounds, true
		}
	}
	return gfx.Rect{}, false
}

// click waits for the control named name and clicks it.
func (v *view) click(name string) {
	v.t.Helper()
	v.until(name, func() bool { _, ok := v.control(name); return ok })
	at, _ := v.control(name)
	if err := v.driver.Click(at.X+at.Width/2, at.Y+at.Height/2); err != nil {
		v.t.Fatal(err)
	}
}

// install puts a plugin with manifest, whose program is this test's, into service's plugin root.
func install(t *testing.T, service *pluginservice.Service, manifest map[string]any) {
	t.Helper()
	id := manifest["id"].(string)
	directory := filepath.Join(service.Root, id, manifest["version"].(string))
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "plugin.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if os.Link(program, filepath.Join(directory, "backend.exe")) != nil {
		image, err := os.ReadFile(program)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, "backend.exe"), image, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.Manager.Enable(id); err != nil {
		t.Fatal(err)
	}
}
