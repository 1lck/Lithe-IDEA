package pluginservice

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

const (
	channelHubPlugin       = "dev.lithe.test.channel.hub"
	channelExtensionPlugin = "dev.lithe.test.channel.extension"
	channelFixtureManifest = `{
  "schemaVersion": 0, "id": %q, "displayName": "Channel fixture", "version": "1.0.0", "pluginAPIVersion": 0,
  "requires": {"backend": 0, "pluginExtensions": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["backend.launch"],
  "backend": {
    "launch": {"kind": "packaged", "path": "backend.exe"},
    "arguments": ["-test.run=^TestChannelFixtureProcess$", "channel-fixture"]
  },
  "pluginExtensions": %s
}`
)

// TestChannelFixtureProcess is the backend of both plugins. The hub opens a channel, sends one
// text and keeps the channel until it is told to close it; the extension answers what it receives.
func TestChannelFixtureProcess(t *testing.T) {
	if len(os.Args) < 3 || os.Args[len(os.Args)-1] != "channel-fixture" {
		t.Skip("only the plugin backend serves the fixture")
	}
	write := func(message map[string]any) {
		message["jsonrpc"] = "2.0"
		body, err := json.Marshal(message)
		if err != nil {
			os.Exit(2)
		}
		if _, err := fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			os.Exit(2)
		}
	}
	reader := bufio.NewReader(os.Stdin)
	var pending json.RawMessage
	var channel string
	answer := func(result map[string]any) {
		write(map[string]any{"id": pending, "result": result})
		pending = nil
	}
	for {
		var message struct {
			ID     json.RawMessage
			Method string
			Params struct{ FunctionID, ChannelID, Text, Code string }
			Result struct{ ChannelID string }
			Error  *struct{ Data struct{ Code string } }
		}
		if err := readToolchainFixtureFrame(reader, &message); err != nil {
			os.Exit(3)
		}
		id := string(message.ID)
		switch {
		case message.Method == "initialize":
			functions := []map[string]string{{"id": "fixture.open"}, {"id": "fixture.close"}}
			write(map[string]any{"id": message.ID, "result": map[string]any{"capabilities": map[string]any{
				"experimental": map[string]any{"litheFunctions": map[string]any{"version": 0, "functions": functions}}}}})
		case message.Method == "lithe/function/invoke" && message.Params.FunctionID == "fixture.open":
			pending = message.ID
			write(map[string]any{"id": "open", "method": "lithe/host/channels/open",
				"params": map[string]string{"pluginID": channelExtensionPlugin, "point": "fixture.echo"}})
		case message.Method == "lithe/function/invoke":
			pending = message.ID
			write(map[string]any{"id": "close", "method": "lithe/host/channels/close", "params": map[string]string{"channelID": channel}})
		case id == `"open"` && message.Error != nil:
			answer(map[string]any{"code": message.Error.Data.Code})
		case id == `"open"`:
			channel = message.Result.ChannelID
			write(map[string]any{"id": "send", "method": "lithe/host/channels/send",
				"params": map[string]string{"channelID": channel, "text": "你好"}})
		case message.Method == "lithe/host/channels/didReceive" && pending != nil:
			answer(map[string]any{"text": message.Params.Text})
		case message.Method == "lithe/host/channels/didReceive":
			write(map[string]any{"id": "echo", "method": "lithe/host/channels/send",
				"params": map[string]string{"channelID": message.Params.ChannelID, "text": "echo: " + message.Params.Text}})
		case message.Method == "lithe/host/channels/didClose" && pending != nil:
			answer(map[string]any{"code": message.Params.Code})
		case message.Method == "shutdown":
			write(map[string]any{"id": message.ID, "result": nil})
		case message.Method == "exit":
			os.Exit(0)
		}
	}
}

// Two installed plugins talk over a channel: the host starts the other backend when Core asks,
// keeps both while the channel is open however long nothing else is called, and stops them after.
func TestPluginsTalkOverAChannel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	service, err := Open(core.NewClient(), store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.DetachWorkspaces()() })
	installChannelFixture(t, service, channelHubPlugin, `{"points": [{"id": "fixture.echo", "version": 1}]}`)
	installChannelFixture(t, service, channelExtensionPlugin,
		`{"extensions": [{"point": "fixture.echo", "version": 1, "provider": {"id": "`+channelHubPlugin+`", "name": "Hub"}}]}`)
	sync := func() {
		t.Helper()
		entries, err := service.Manager.Installed()
		if err != nil {
			t.Fatal(err)
		}
		if err := service.SyncFunctionRelay(ctx, entries); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	hub, err := service.Host.EnsureBackend(ctx, channelHubPlugin)
	if err != nil {
		t.Fatal(err)
	}
	call := func(session *BackendSession, function, want string) {
		t.Helper()
		got, err := session.callNativeView(ctx, function, nil, nil)
		if err != nil || string(got) != want {
			t.Fatalf("%s = %s, %v; want %s", function, got, err, want)
		}
	}
	call(hub, "fixture.open", `{"text":"echo: 你好"}`)
	extension := service.Host.Running(channelExtensionPlugin)
	if extension == nil {
		t.Fatal("the channel opened without the extension's backend running")
	}
	for _, session := range []*BackendSession{hub, extension} {
		if err := waitForChannels(ctx, session, 1); err != nil {
			t.Fatal(err)
		}
	}

	const idle = 50 * time.Millisecond
	service.Host.SetIdlePolicy(idle, nil)
	time.Sleep(6 * idle)
	if service.Host.Running(channelHubPlugin) != hub || service.Host.Running(channelExtensionPlugin) != extension {
		t.Fatal("a backend with an open channel was stopped for being idle")
	}
	call(hub, "fixture.close", `{"code":"plugin.channel.closed"}`)
	for _, session := range []*BackendSession{hub, extension} {
		select {
		case <-session.done:
		case <-ctx.Done():
			t.Fatalf("%s stayed after its last channel closed", session.PluginID)
		}
	}

	// Core learns at once that the extension is gone.
	service.Host.SetIdlePolicy(0, nil)
	if err := service.Manager.SetEnabled(channelExtensionPlugin, false); err != nil {
		t.Fatal(err)
	}
	sync()
	hub, err = service.Host.EnsureBackend(ctx, channelHubPlugin)
	if err != nil {
		t.Fatal(err)
	}
	call(hub, "fixture.open", `{"code":"plugin.channel.peerDisabled"}`)
}

func waitForChannels(ctx context.Context, session *BackendSession, open int) error {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		session.mu.Lock()
		got := session.openChannels
		session.mu.Unlock()
		if got == open {
			return nil
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return fmt.Errorf("%s reports %d open channels, want %d", session.PluginID, got, open)
		}
	}
}

func installChannelFixture(t *testing.T, service *Service, id, extensions string) {
	t.Helper()
	directory := filepath.Join(service.Root, id, "1.0.0")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(channelFixtureManifest, id, extensions)
	if err := os.WriteFile(filepath.Join(directory, pluginpkg.ManifestFile), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(directory, "backend.exe")
	if err := os.Link(binary, program); err != nil {
		image, readErr := os.ReadFile(binary)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err := os.WriteFile(program, image, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.Manager.Enable(id); err != nil {
		t.Fatal(err)
	}
}
