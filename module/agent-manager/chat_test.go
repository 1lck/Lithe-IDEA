package main

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func text(key string) string { return i18n.Shared(i18n.English, key) }

// conversations opens the module's tool window in the workspace root.
func (r *running) conversations(root string) *view {
	r.t.Helper()
	return r.open(conversationsFunction, pluginservice.ProcessViewSurface{ToolWindowID: conversationsWindow}, root, 420, 760)
}

// prompt types value into the prompt and sends it.
func (v *view) prompt(value string) {
	v.t.Helper()
	v.click(text("desktop.agents.promptLabel"))
	// The prompt has the keyboard once the module's next frame says so.
	var err error
	v.until("the prompt to take text", func() bool {
		err = v.driver.Type(value)
		return !errors.Is(err, app.ErrNoTextInput)
	})
	if err != nil {
		v.t.Fatal(err)
	}
	// A new session can show the draft before its first update enables Send.
	v.until("the typed prompt and Send to be ready", func() bool {
		_, ready := v.control(text("desktop.agents.send"))
		return ready && v.shows(value)
	})
	if err := v.driver.Key(gfx.KeyEnter, ui.Primary); err != nil {
		v.t.Fatal(err)
	}
}

// A conversation runs from the first prompt to the end of the workspace: Lithe finds the CLI, the
// module starts it, and the agent's plugin translates it, each in a process of its own.
func startChat(t *testing.T) (*running, string, net.Listener) {
	t.Helper()
	lithe, root, listener := startAgentChat(t, sampleAgentManifest())
	lithe.opensIn(placeSidebar)
	return lithe, root, listener
}

// opensIn sets where new conversations open, before the module starts.
func (r *running) opensIn(place string) {
	r.t.Helper()
	if err := os.MkdirAll(r.stateDir(), 0o700); err != nil {
		r.t.Fatal(err)
	}
	writeImportFixture(r.t, r.stateDir(), managerSettings, `{"agentConversationPlace":"`+place+`"}`)
}

func startAgentChat(t *testing.T, manifest map[string]any) (*running, string, net.Listener) {
	lithe, root := startWithAgent(t, manifest), t.TempDir()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	lithe.service.Tools = func(_ context.Context, plugin, workspace, tool string) (pluginservice.ToolInstallation, error) {
		program, err := os.Executable()
		if plugin != agentPluginID || workspace != root || tool != agentTool {
			err = errors.New("asked for another tool")
		}
		return pluginservice.ToolInstallation{Executable: program, Environment: map[string]string{cliHeld: listener.Addr().String()}}, err
	}
	lithe.service.Contexts.OpenWithTrust(root, true)

	return lithe, root, listener
}

func TestManagedCLIConversation(t *testing.T) {
	lithe, root, listener := startAgentChat(t, managedManifest())
	lithe.opensIn(placeSidebar)
	testConversation(t, lithe, root, listener)
}

func TestAConversationInTheToolWindow(t *testing.T) {
	lithe, root, listener := startChat(t)
	testConversation(t, lithe, root, listener)
}

func testConversation(t *testing.T, lithe *running, root string, listener net.Listener) {
	window := lithe.conversations(root)
	window.click("New Sample Agent conversation")
	window.prompt("does it work")
	window.click("✓ Allow")
	window.until("the whole answer", func() bool { return window.shows("You asked: does it work. The tests pass.") })
	window.prompt("wait")
	window.until("the second answer", func() bool { return window.shows("You asked: wait") })
	window.click(text("desktop.agents.stop"))
	window.until("the turn to stop", func() bool { _, running := window.control(text("desktop.agents.stop")); return !running })

	// The tool window goes and comes back; the conversation is where it was.
	window.body.Close()
	window = lithe.conversations(root)
	window.until("the conversation", func() bool { return window.shows("The tests pass.") })

	deadline, _ := lithe.ctx.Deadline()
	if err := listener.(*net.TCPListener).SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	held, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	lithe.service.Contexts.Close(root)
	if err := held.SetReadDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	// Terminating the CLI can reset its loopback connection. Winsock uses 10054.
	const wsaConnectionReset = syscall.Errno(10054)
	if _, err := held.Read(make([]byte, 1)); err != io.EOF && !errors.Is(err, syscall.ECONNRESET) && !errors.Is(err, wsaConnectionReset) {
		t.Fatalf("the CLI did not end with its workspace: %v", err)
	}
}

// The prompt offers the files of the workspace whose names match what follows an @.
func TestThePromptOffersFilesOfTheWorkspace(t *testing.T) {
	lithe, root, _ := startChat(t)
	for _, name := range []string{"shopping-cart.go", "checkout.go"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	window := lithe.conversations(root)
	window.click("New Sample Agent conversation")
	window.click(text("desktop.agents.promptLabel"))
	window.until("the prompt to take text", func() bool { return !errors.Is(window.driver.Type("@cart"), app.ErrNoTextInput) })
	window.until("the file of the workspace", func() bool { return window.shows("shopping-cart.go") })
	if window.shows("checkout.go") {
		t.Fatal("the prompt offers a file that does not match")
	}
}

// A conversation in an editor tab names the branch of the repository Lithe finds the workspace in.
func TestAConversationNamesTheBranch(t *testing.T) {
	lithe, root, _ := startChat(t)
	lithe.window.repositories.Store(root, pluginservice.GitRepository{
		Root: root, Branch: "feature/cart", Worktrees: []pluginservice.GitCheckout{{Root: root, Branch: "feature/cart"}},
	})
	window := lithe.conversations(root)
	window.click("New Sample Agent conversation")
	window.click(text("desktop.agents.openInEditor"))
	select {
	case request := <-lithe.window.tabs:
		tab := lithe.open(conversationsFunction, pluginservice.ProcessViewSurface{ToolWindowID: request.ViewID, EditorTab: &pluginservice.ProcessViewTab{Key: request.Key}}, root, 720, 760)
		where := filepath.Base(root) + " · feature/cart"
		tab.until("the branch", func() bool { return tab.shows(where) })
	case <-lithe.ctx.Done():
		t.Fatal("timed out waiting for the editor tab")
	}
}

// An agent's CLI may not be installed, or be a copy the user chose that is gone. Only the first is
// answered with how to install it.
func TestAConversationWithoutItsCLI(t *testing.T) {
	for _, test := range []struct {
		name   string
		reason error
		shown  string
	}{
		{"not installed", &toolchain.UnavailableError{Tool: agentTool}, i18n.SharedFormat(i18n.English, "desktop.agents.cliMissing", map[string]string{"agent": "Sample Agent"})},
		{"the chosen one is gone", &toolchain.UnavailableError{Tool: agentTool, Terminal: true, Code: "the chosen copy is gone"}, "the chosen copy is gone"},
	} {
		t.Run(test.name, func(t *testing.T) {
			lithe, root := startLithe(t), t.TempDir()
			lithe.service.Tools = func(context.Context, string, string, string) (pluginservice.ToolInstallation, error) {
				return pluginservice.ToolInstallation{}, test.reason
			}
			lithe.service.Contexts.OpenWithTrust(root, true)
			lithe.conversations(root).click("New Sample Agent conversation")
			select {
			case shown := <-lithe.window.messages:
				if !strings.Contains(shown, test.shown) {
					t.Errorf("Lithe shows %q, want %q in it", shown, test.shown)
				}
			case <-lithe.ctx.Done():
				t.Fatal("timed out waiting for Lithe to show why the conversation did not start")
			}
		})
	}
}
