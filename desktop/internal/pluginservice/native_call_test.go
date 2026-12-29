package pluginservice

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// Registrations are synchronization points sent by the subprocess, not by the
// host. A local cancelled completion alone cannot prove cancellation on the wire.
func TestViewCallFixtureProcess(t *testing.T) {
	if os.Getenv("LITHE_TEST_NATIVE_CALL") != "1" {
		t.Skip("subprocess only")
	}
	reader := bufio.NewReader(os.Stdin)
	send := func(body string) {
		if _, err := fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			os.Exit(2)
		}
	}
	var pending json.RawMessage
	for {
		var msg struct {
			ID     json.RawMessage
			Method string
			Params struct{ ID json.RawMessage }
		}
		if err := readToolchainFixtureFrame(reader, &msg); err != nil {
			os.Exit(3)
		}
		switch msg.Method {
		case "initialize":
			send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"capabilities":{"experimental":{"litheFunctions":{"version":0,"functions":[{"id":"view.load"}]}}}}}`, msg.ID))
		case "lithe/function/invoke":
			if pending == nil {
				pending = msg.ID
				send(`{"jsonrpc":"2.0","id":"started","method":"lithe/function/register","params":{"functions":[{"id":"view.started"}]}}`)
			} else {
				send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":"fresh"}`, msg.ID))
			}
		case "$/cancelRequest":
			if pending == nil || string(msg.Params.ID) != string(pending) {
				os.Exit(4)
			}
			send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":"late"}`, pending))
			send(`{"jsonrpc":"2.0","id":"cancelled","method":"lithe/function/register","params":{"functions":[{"id":"view.cancelled"}]}}`)
		case "shutdown":
			send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":null}`, msg.ID))
		case "exit":
			os.Exit(0)
		}
	}
}

func TestNativeCallCancellationReachesBackend(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	client := core.NewClient()
	s, err := Open(client, store.At(t.TempDir()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.DetachWorkspaces()() }()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	const plugin = "dev.lithe.test.native"
	started, err := client.StartPluginBackend(ctx, core.PluginBackendStart{
		PluginID: plugin, ProviderID: plugin, ExecutablePath: exe,
		Arguments:        []string{"-test.run=^TestViewCallFixtureProcess$"},
		WorkingDirectory: root, RootURI: core.NativeDocumentPath{Path: root, Platform: "auto"},
		Environment:                   map[string]string{"LITHE_TEST_NATIVE_CALL": "1"},
		InitializeTimeoutMilliseconds: 5000, ShutdownTimeoutMilliseconds: 2000,
	})
	if err != nil {
		t.Fatal(err)
	}
	serve, cancelServe := context.WithCancel(ctx)
	b := &BackendSession{
		host: s.Host, PluginID: plugin, Session: pluginbackend.Session{ID: started.SessionID, PluginID: plugin, ProviderID: plugin},
		cancel: cancelServe, done: make(chan struct{}), changed: make(chan struct{}),
		functions: make(map[string]bool), waiters: make(map[string]chan core.BackendEvent),
	}
	go b.serve(serve)
	defer b.stop()
	call, cancel := context.WithCancel(ctx)
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := b.callNativeView(call, "view.load", nil, nil)
		finished <- err
	}()
	if err := b.waitFor(ctx, func() bool { return b.functions["view.started"] }); err != nil {
		t.Fatalf("backend never received native request: %v", err)
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("native cancellation: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("native caller did not return")
	}
	if err := b.waitFor(ctx, func() bool { return b.functions["view.cancelled"] }); err != nil {
		t.Fatalf("backend never acknowledged $/cancelRequest: %v", err)
	}
	got, err := b.callNativeView(ctx, "view.load", nil, nil)
	if err != nil || string(got) != `"fresh"` {
		t.Fatalf("next invocation returned %s, %v", got, err)
	}
}
