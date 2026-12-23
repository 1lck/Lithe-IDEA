package pluginservice

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
)

// TestReadyFixtureProcess asks the host before receiving any workspace notification.
func TestReadyFixtureProcess(t *testing.T) {
	mode := os.Getenv("LITHE_TEST_READY_FRAMES")
	if mode == "" {
		t.Skip("only the fixture subprocess exchanges protocol messages")
	}
	reader := bufio.NewReader(os.Stdin)
	var initialize struct {
		ID     json.RawMessage
		Method string
	}
	if err := readToolchainFixtureFrame(reader, &initialize); err != nil || initialize.Method != "initialize" {
		os.Exit(2)
	}
	frame := func(body string) string {
		return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
	}
	answer := frame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"capabilities":{"experimental":{"litheLogging":{"version":0},"litheFunctions":{"version":0,"functions":[]}}}}}`, initialize.ID))
	request := frame(`{"jsonrpc":"2.0","id":"first","method":"lithe/host/workspace/listContexts","params":{}}`)
	if mode == "combined" {
		fmt.Fprint(os.Stdout, answer+request)
	} else {
		fmt.Fprint(os.Stdout, answer)
		fmt.Fprint(os.Stdout, request)
	}
	for {
		var message struct {
			ID     json.RawMessage
			Method string
			Result json.RawMessage
		}
		if err := readToolchainFixtureFrame(reader, &message); err != nil {
			os.Exit(3)
		}
		if string(message.ID) == `"first"` {
			if err := os.WriteFile("first-result.json", message.Result, 0600); err != nil {
				os.Exit(4)
			}
			fmt.Fprint(os.Stdout, frame(`{"jsonrpc":"2.0","id":"complete","method":"lithe/function/register","params":{"functions":[{"id":"fixture.complete"}]}}`))
		}
		switch message.Method {
		case "shutdown":
			fmt.Fprint(os.Stdout, frame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":null}`, message.ID)))
		case "exit":
			os.Exit(0)
		}
	}
}

func TestFirstHostRequestAfterInitialize(t *testing.T) {
	for _, mode := range []string{"combined", "separate"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			service := openHostService(t)
			service.Contexts.SetObserver(nil)
			workspace := service.Contexts.Open(t.TempDir())
			client := core.NewClient()
			runner := pluginbackend.New(client, service.HostServices)
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			const plugin = "dev.lithe.test.ready"
			started, err := client.StartPluginBackend(ctx, core.PluginBackendStart{
				PluginID: plugin, ProviderID: plugin, ExecutablePath: exe,
				Arguments:        []string{"-test.run=^TestReadyFixtureProcess$"},
				WorkingDirectory: root, RootURI: core.NativeDocumentPath{Path: root, Platform: "auto"},
				HostServices: []string{"workspace"}, Environment: map[string]string{"LITHE_TEST_READY_FRAMES": mode},
				InitializeTimeoutMilliseconds: 4000, ShutdownTimeoutMilliseconds: 1000,
			})
			if err != nil {
				t.Fatal(err)
			}
			session := pluginbackend.Session{ID: started.SessionID, PluginID: plugin, ProviderID: plugin, Granted: []string{"workspace"}}
			t.Cleanup(func() {
				cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
				defer stop()
				if disposed, err := runner.StopAndDispose(cleanup, session); !disposed {
					t.Errorf("dispose: %v", err)
				}
			})
			err = runner.Serve(ctx, session, func(event core.BackendEvent) {
				if event.Type == "functionsChanged" && bytes.Contains(event.Result, []byte(`"fixture.complete"`)) {
					cancel()
				}
			})
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("waiting for first host reply: %v", err)
			}
			data, err := os.ReadFile(filepath.Join(root, "first-result.json"))
			if err != nil {
				t.Fatal(err)
			}
			var result struct{ Contexts []struct{ ContextID string } }
			if err := json.Unmarshal(data, &result); err != nil || len(result.Contexts) != 1 || result.Contexts[0].ContextID != workspace.ContextID {
				t.Fatalf("first request returned %s (%v), want context %s", data, err, workspace.ContextID)
			}
		})
	}
}
