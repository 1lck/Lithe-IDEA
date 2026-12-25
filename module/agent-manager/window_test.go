package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// The test binary is also the program of both plugins the test installs.
const (
	agentPluginID = "io.github.lithe-idea.sample-agent"
	agentArgument = "sample-agent"
	agentHome     = "LITHE_SAMPLE_AGENT_HOME"
	sessionTitle  = "Fix the sample build"
	testTimeout   = 20 * time.Second
	// titleBar is the height of the bar Lithe draws above the plugin's part of the window.
	titleBar = 28
)

func TestMain(m *testing.M) {
	switch {
	case len(os.Args) > 1 && os.Args[1] == agentArgument:
		runSampleAgent()
	case len(os.Args) > 1 && os.Args[1] == "-state":
		main()
	}
	os.Exit(m.Run())
}

// runSampleAgent is the backend of an agent plugin: on every channel it serves the functions its
// declaration names, as it serves them to Lithe.
func runSampleAgent() {
	backend := lithe.NewBackend("sample-agent")
	backend.OnChannel(func(channel *lithe.PluginChannel) error {
		served := lithe.NewBackend("sample-agent")
		if err := errors.Join(served.Function("sample.scan", scanSample), served.Function("sample.read", readSample)); err != nil {
			return err
		}
		served.Serve(&framed{channel: channel}, &unframed{channel: channel})
		return nil
	})
	os.Exit(backend.Listen())
}

// scanSample finds one session on each line of a file, whose title is the line.
func scanSample(params json.RawMessage, _ *lithe.Context) (any, error) {
	var request struct {
		Lines []struct{ Offset, Length int }
	}
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, err
	}
	sessions := []any{}
	for _, line := range request.Lines {
		sessions = append(sessions, map[string]any{
			"sessionID": fmt.Sprint("session-", line.Offset), "cwd": "/work/project", "startedAtMs": 1795824000000,
			"titleRange": map[string]int{"start": line.Offset, "end": line.Offset + line.Length},
		})
	}
	return map[string]any{"sessions": sessions, "calls": []any{}, "spans": []any{}}, nil
}

func readSample(params json.RawMessage, _ *lithe.Context) (any, error) {
	var request struct{ Items []struct{ Lines []string } }
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, err
	}
	items := []any{}
	for _, item := range request.Items {
		var title string
		if err := json.Unmarshal([]byte(item.Lines[0]), &title); err != nil {
			return nil, err
		}
		items = append(items, map[string]string{"title": title})
	}
	return map[string]any{"items": items}, nil
}

// framed is the messages of a channel as the framed bytes a backend reads.
type framed struct {
	channel *lithe.PluginChannel
	rest    bytes.Buffer
}

func (f *framed) Read(buffer []byte) (int, error) {
	if f.rest.Len() == 0 {
		text, err := f.channel.Receive()
		if err != nil {
			return 0, io.EOF
		}
		fmt.Fprintf(&f.rest, "Content-Length: %d\r\n\r\n%s", len(text), text)
	}
	return f.rest.Read(buffer)
}

// unframed sends the framed bytes a backend writes as messages.
type unframed struct {
	channel *lithe.PluginChannel
	bytes   []byte
}

func (u *unframed) Write(buffer []byte) (int, error) {
	u.bytes = append(u.bytes, buffer...)
	for {
		head, rest, complete := bytes.Cut(u.bytes, []byte("\r\n\r\n"))
		length, _ := strconv.Atoi(string(bytes.TrimPrefix(head, []byte("Content-Length: "))))
		if !complete || len(rest) < length {
			return len(buffer), nil
		}
		if err := u.channel.Send(string(rest[:length])); err != nil {
			return 0, err
		}
		u.bytes = rest[length:]
	}
}

// Lithe opens the window like that of any plugin. What the window shows comes from an agent
// plugin over a channel: its session's title is read by the plugin's own process.
func TestTheWindowShowsWhatAnAgentPluginReads(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sessions", "one.jsonl"), []byte(`"`+sessionTitle+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(agentHome, home)
	t.Setenv(loginenv.SkipVariable, "1")
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()
	service, err := pluginservice.Open(core.NewClient(), store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.DetachWorkspaces()() })
	manifest, err := os.ReadFile("plugin.json.in")
	if err != nil {
		t.Fatal(err)
	}
	var module map[string]any
	if err := json.Unmarshal(bytes.ReplaceAll(manifest, []byte("@BACKEND@"), []byte("backend.exe")), &module); err != nil {
		t.Fatal(err)
	}
	// The user allowed it to read the sessions.
	module["settings"].([]any)[0].(map[string]any)["default"] = true
	install(t, service, module)
	install(t, service, sampleAgentManifest())
	entries, err := service.Manager.Installed()
	if err != nil {
		t.Fatal(err)
	}
	if err := service.SyncFunctionRelay(ctx, entries); err != nil {
		t.Fatal(err)
	}

	window := module["ui"].(map[string]any)["windows"].([]any)[0].(map[string]any)
	var invalidator app.Invalidator
	posted := make(chan func(), 64)
	body := pluginview.NewProcess(pluginview.ProcessOptions{
		Title: "AI", Protocol: 1, Language: i18n.English, Context: ctx,
		Open: func(ctx context.Context) (io.ReadWriteCloser, error) {
			return service.OpenProcessView(ctx, pluginservice.ProcessViewRequest{
				PluginID: module["id"].(string), Function: openFunction, Language: "en",
				Surface: pluginservice.ProcessViewSurface{WindowID: window["id"].(string)},
			})
		},
		Restart: func() {}, Wake: invalidator.Invalidate, Go: func(work func()) { go work() },
		Post: func(fn func()) { posted <- fn; invalidator.Invalidate() },
		Dark: func() bool { return false }, Failed: func(err error) { t.Error(err) }, Closed: func() {},
	})
	defer body.Close()
	background := gfx.RGB24(0xFFFFFF)
	page := ui.NewPage(ui.PageConfig{Background: &background, Invalidator: &invalidator, View: func() {
		bounds := ui.PageBounds()
		ui.Column().Fill().PadSides(titleBar, 0, 0, 0).Children(func() {
			body.Draw(pluginview.Palette{Text: gfx.RGB24(0)}, gfx.Size{Width: bounds.Width, Height: bounds.Height})
		})
	}})
	config := desktop.Configure(page, app.Config{Width: 1180, Height: 760, Invalidator: &invalidator, OnWake: func() {
		for len(posted) > 0 {
			(<-posted)()
		}
	}})
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	for !shows(driver, sessionTitle) {
		select {
		case <-driver.Wakes():
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatalf("the window does not show the session; it shows %q", labels(driver))
		}
	}
	for _, label := range driver.Snapshot().Labels {
		if label.Bounds.Y < titleBar {
			t.Errorf("%q is at %v, under Lithe's title bar", label.Value, label.Bounds)
		}
	}
}

func labels(driver *app.Driver) (texts []string) {
	for _, label := range driver.Snapshot().Labels {
		texts = append(texts, label.Value)
	}
	return texts
}

func shows(driver *app.Driver, text string) bool {
	return strings.Contains(strings.Join(labels(driver), "\n"), text)
}

func sampleAgentManifest() map[string]any {
	return map[string]any{
		"schemaVersion": 0, "id": agentPluginID, "displayName": "Sample Agent", "version": "1.0.0", "pluginAPIVersion": 0,
		"requires":    map[string]any{"backend": 0, "pluginExtensions": 0},
		"vendor":      map[string]any{"id": "io.github.lithe-idea", "displayName": "Test", "signatureRequirement": "none"},
		"permissions": []string{"backend.launch"},
		"backend":     map[string]any{"launch": map[string]any{"kind": "packaged", "path": "backend.exe"}, "arguments": []string{agentArgument}},
		"pluginExtensions": map[string]any{"extensions": []any{map[string]any{
			"point": adapterPoint, "version": 1,
			"provider": map[string]any{"id": "io.github.lithe-idea.agent-manager", "name": "Lithe Agent Manager"},
			"data": map[string]any{
				"version": "1.0.0", "permissions": []string{"agents.run", "agents.sessions.read", "backend.launch"},
				"agents": []any{map[string]any{
					"id": "sample", "displayName": "Sample Agent", "tool": "sample",
					"icon":     map[string]any{"svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path fill="#123456" d="M0 0h16v16H0z"/></svg>`},
					"terminal": map[string]any{"arguments": []string{}},
					"sessionSources": []any{map[string]any{
						"id": "sessions", "roots": []string{"${env:" + agentHome + "}/sessions"}, "include": []string{"*.jsonl"},
						"format": "jsonLines", "scan": "sample.scan", "read": "sample.read",
					}},
				}},
			},
		}}},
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
