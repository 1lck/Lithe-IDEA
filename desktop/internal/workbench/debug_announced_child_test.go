package workbench

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// Each pending target belongs to this listener. Only the third connection
// gets a stopped event, after both preceding sessions have requested a child.
func serveAnnouncedTree(listener net.Listener, watch net.Conn, mode string) {
	defer listener.Close()
	for depth := range 3 {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(announcedFixtureLifetime)); err != nil {
			return
		}
		reader := bufio.NewReader(conn)
		for seq := 1; ; seq++ {
			var size int
			if _, err := fmt.Fscanf(reader, "Content-Length: %d\r\n\r\n", &size); err != nil || size < 0 || size > 1<<20 {
				return
			}
			body := make([]byte, size)
			var request struct {
				Seq       int
				Command   string
				Arguments struct {
					Target int `json:"__fixtureTarget"`
				}
			}
			if _, err := io.ReadFull(reader, body); err != nil || json.Unmarshal(body, &request) != nil {
				return
			}
			if depth == 1 && mode == "stall" && request.Command == "initialize" {
				fmt.Fprintln(watch, "initializing")
				_, _ = io.Copy(io.Discard, conn)
				fmt.Fprintln(watch, "closed")
				_, _ = io.Copy(io.Discard, watch)
				return
			}
			send := func(frame string) { fmt.Fprintf(conn, "Content-Length: %d\r\n\r\n%s", len(frame), frame) }
			send(fmt.Sprintf(`{"seq":%d,"type":"response","request_seq":%d,"success":true,"command":%q,"body":{}}`, seq, request.Seq, request.Command))
			if request.Command != "launch" {
				continue
			}
			if request.Arguments.Target != depth {
				return
			}
			if depth == 2 {
				send(`{"seq":60,"type":"event","event":"stopped","body":{"reason":"entry","threadId":7}}`)
				_, _ = io.Copy(io.Discard, conn)
				fmt.Fprintln(watch, "closed")
				_, _ = io.Copy(io.Discard, watch)
				return
			}
			send(fmt.Sprintf(`{"seq":61,"type":"request","command":"startDebugging","arguments":{"request":"launch","configuration":{"__fixtureTarget":%d,"host":"192.0.2.1","port":1}}}`, depth+1))
			break
		}
	}
}

func TestDebugAnnouncedChildren(t *testing.T) {
	for _, mode := range []string{"tree", "stall"} {
		t.Run(mode, func(t *testing.T) {
			h := debugPluginHarness(t, "dev.lithe.test.debug-announced", debugAnnouncedManifest, true)
			root, _, watch := announcedWorkspace(t, mode)
			p := openHostedPanel(t, h, root)
			h.clickNamed(h.app.text.Debug.Start)
			awaitStateWithin(t, h, 20*time.Second, "child session", func() bool {
				if p.debug.failure != "" {
					t.Fatal(p.debug.failure)
				}
				if mode == "stall" {
					return len(p.debug.sessions) == 2 && p.debug.activeSession().reached.Load()
				}
				return len(p.debug.sessions) == 3 && p.debug.state == "paused"
			})
			// Startup is asynchronous and a child may already be active after the click.
			parent := p.debug.sessions[0]
			if parent.parent != nil || parent.process.Load() == nil {
				t.Fatal("missing root adapter process")
			}
			for i, session := range p.debug.sessions[1:] {
				if session.parent != p.debug.sessions[i] || session.process.Load() != nil {
					t.Fatal("child did not reuse the adapter process")
				}
			}
			watch.awaitConnected(t, 10*time.Second)
			if err := watch.conn.SetReadDeadline(time.Now().Add(20 * time.Second)); err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(watch.conn)
			expect := func(want string) {
				t.Helper()
				if line, err := reader.ReadString('\n'); err != nil || strings.TrimSpace(line) != want {
					t.Fatalf("watch = %q, %v, want %s", line, err, want)
				}
			}
			child := p.debug.activeSession()
			if mode == "stall" {
				expect("initializing")
				// Only the child has stalled. A shared trigger also expires the parent.
				h.app.watchDebugInitialize(p, child, 0)
				awaitStateWithin(t, h, 20*time.Second, "child timeout", func() bool { return !p.debug.hasSession(child) })
			} else {
				h.app.stopDebug(p)
			}
			expect("closed")
			if !p.debug.hasSession(parent) || parent.ctx.Err() != nil {
				t.Fatal("child stop ended the parent")
			}
			h.app.endDebugSession(p, parent)
			if len(p.debug.sessions) != 0 {
				t.Fatal("root stop left child sessions")
			}
			watch.ended(t, 20*time.Second)
			awaitDebugSessionDone(t, parent)
		})
	}
}

func TestDebugManagedCommandPath(t *testing.T) {
	const id = "dev.lithe.test.debug-announced"
	h := debugPluginHarness(t, id, debugAnnouncedManifest, false)
	t.Setenv("PATH", t.TempDir())
	store := h.app.plugins.Commands
	dir, err := store.InstallDirectory(id, "runtime")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := "fixture-managed-" + debugFixtureProgramName()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, nil, 0755); err != nil {
		t.Fatal(err)
	}
	var plan core.PluginBackendPlan
	plan.Launch.Kind = pluginhost.LaunchSystemCommand
	plan.Launch.Commands = []string{name}
	for _, target := range []string{core.CommandInstallToolDefault, core.CommandInstallManaged} {
		if err := store.Record(id, pluginhost.CommandInstallation{Installer: "runtime", Directory: dir, Target: target}); err != nil {
			t.Fatal(err)
		}
		executable, _, env, err := h.app.resolveAdapterProcess(t.Context(), debugAdapter{PluginID: id, Directory: dir}, plan, dir, dir)
		if err != nil || executable != path {
			t.Fatalf("lookup = %q, %v", executable, err)
		}
		entries := filepath.SplitList(env["PATH"])
		if (len(entries) > 0 && entries[0] == dir) != (target == core.CommandInstallManaged) {
			t.Fatalf("unexpected PATH for %s: %v", target, entries)
		}
	}
}
