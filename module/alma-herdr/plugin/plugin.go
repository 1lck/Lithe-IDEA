// Package plugin shows the views in Lithe: the conversations in a tool window on
// the left, and the chat in one on the right or in a tab of the editor. Lithe asks
// for the contents of each window and shows what this process draws; docs of the
// protocol are "Process views" in Lithe's plugin contract.
package plugin

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"sync"
	"time"

	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/remote"

	"alma-herdr/hc"
	"alma-herdr/i18n"
	"alma-herdr/runtime"
)

// The names of the manifest.
const (
	ID              = "io.github.lithe-idea.alma-herdr"
	HistoryWindow   = ID + ".history"
	ChatWindow      = ID + ".chat"
	HistoryFunction = "history.open"
	ChatFunction    = "chat.open"
)

// plugin has the workspaces that showed a window. Those fields belong to the
// windows' thread.
type plugin struct {
	state   string
	live    runtime.Config
	backend *lithe.Backend
	host    *lithe.Host
	guest   *remote.Guest

	placing sync.Mutex // one list of the open workspaces at a time

	workspaces map[string]*workspace // by Lithe's ID
	look       look
}

// Run serves Lithe on the standard streams until it ends the process. Drafts, pins
// and such are kept in the folder state, and live tunes the backend of each
// workspace. The calling goroutine becomes the windows' thread: it has to be the
// first thread, which the system's text and image services want.
func Run(state string, live runtime.Config) error {
	backend := lithe.NewBackend("alma-herdr")
	p := &plugin{
		state: state, live: live, backend: backend, host: backend.Handle().Host(), guest: remote.NewGuest(),
		workspaces: map[string]*workspace{},
	}
	backend.OnContextsChanged(p.contextsChanged)
	if err := errors.Join(
		backend.Function(HistoryFunction, p.open(false)),
		backend.Function(ChatFunction, p.open(true)),
	); err != nil {
		return err
	}
	// The process ends with the protocol, whatever its windows are doing.
	go func() {
		code := backend.Listen()
		p.close()
		os.Exit(code)
	}()
	return p.guest.Run(func(*app.Application) error { return nil })
}

// Live is how the conversations of this computer are read and held.
func Live() runtime.Config {
	cfg := runtime.Config{PollInterval: 350 * time.Millisecond, KeyGroupPause: -1, SettleDelay: -1}
	if path := hc.Find(); path != "" {
		cfg.Core = hc.Command(path, nil)
	}
	return cfg
}

// closing is how long the end of the process waits for the CLIs to end and for
// what the user typed to be written down.
const closing = 3 * time.Second

// close ends the workspaces.
func (p *plugin) close() {
	done := make(chan struct{})
	p.guest.Post(func() {
		var ends sync.WaitGroup
		for id := range p.workspaces {
			ends.Go(p.leave(id))
		}
		go func() {
			ends.Wait()
			close(done)
		}()
	})
	select {
	case <-done:
	case <-time.After(closing):
	}
}

// open is the function of a window: it connects what this process draws to the
// window Lithe made.
func (p *plugin) open(chat bool) lithe.FunctionHandler {
	return func(params json.RawMessage, call *lithe.Context) (any, error) {
		var asked struct {
			Event, Language, Endpoint string
			Surface                   struct{ EditorTab *struct{} }
		}
		if err := json.Unmarshal(params, &asked); err != nil || asked.Event != "open" {
			return nil, err
		}
		i18n.Use(i18n.Parse(asked.Language))
		closed := lithe.NewPluginError("workspace.closed", "The workspace is closed.")
		reference := call.WorkspaceContext()
		if reference == nil {
			return nil, closed
		}
		if err := p.withPlaces(func(places map[string]place) error {
			at, ok := places[reference.ID()]
			if !ok {
				return closed
			}
			if at.folder == "" {
				return lithe.NewPluginError("workspace.remote", i18n.T("lithe.notice.remote", "Alma works in folders on this computer only."))
			}
			p.guest.Post(func() { p.enter(at) })
			return nil
		}); err != nil {
			return nil, err
		}
		conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: asked.Endpoint, Net: "unix"})
		if err != nil {
			return nil, err
		}
		p.guest.Show(conn, func(application *app.Application, shown *remote.Window) error {
			w := p.workspaces[reference.ID()]
			if w == nil {
				return closed
			}
			return w.show(application, shown, chat, asked.Surface.EditorTab != nil)
		})
		return nil, nil
	}
}

// place is a workspace as Lithe describes it.
type place struct {
	reference lithe.WorkspaceContext
	folder    string // "" for one on another computer
	trusted   bool
}

// withPlaces calls use with the open workspaces, one call at a time: what it posts
// to the windows' thread then arrives in order.
func (p *plugin) withPlaces(use func(map[string]place) error) error {
	p.placing.Lock()
	defer p.placing.Unlock()
	answer, err := p.host.Workspace().ListContexts()
	if err != nil {
		return err
	}
	var listed struct {
		Contexts []struct {
			ContextID  string
			Generation uint64
			Folders    []struct{ Path string }
			Trusted    bool
			Authority  struct{ Kind string }
		}
	}
	if err := json.Unmarshal(answer, &listed); err != nil {
		return err
	}
	places := map[string]place{}
	for _, c := range listed.Contexts {
		reference, err := lithe.NewWorkspaceContext(c.ContextID, c.Generation)
		if err != nil {
			return err
		}
		at := place{reference: reference, trusted: c.Trusted}
		if c.Authority.Kind == "local" && len(c.Folders) > 0 {
			at.folder = c.Folders[0].Path
		}
		places[c.ContextID] = at
	}
	return use(places)
}

// contextsChanged follows Lithe's workspaces, and ends those that closed.
func (p *plugin) contextsChanged(json.RawMessage) error {
	return p.withPlaces(func(places map[string]place) error {
		p.guest.Post(func() {
			for id, w := range p.workspaces {
				at, open := places[id]
				if !open || at.folder != w.at.folder || w.at.trusted && !at.trusted {
					w.closeWindows()
					go p.leave(id)()
					continue
				}
				w.at = at
				w.start()
			}
		})
		return nil
	})
}

// enter makes the workspace at a place, unless there is one.
func (p *plugin) enter(at place) {
	id := at.reference.ID()
	w := p.workspaces[id]
	if w != nil && w.at.folder != at.folder {
		w.closeWindows()
		go p.leave(id)()
		w = nil
	}
	if w == nil {
		w = p.newWorkspace(at)
		p.workspaces[id] = w
	}
	w.at = at
	w.start()
}

// leave forgets a workspace. What it returns ends the CLIs, which takes a while,
// and may run on any goroutine.
func (p *plugin) leave(id string) func() {
	w := p.workspaces[id]
	delete(p.workspaces, id)
	return w.close()
}

// failed records why something did not work, in Lithe's log. It takes a code, not
// a message, since a message could tell what the user works on.
func (p *plugin) failed(what string, err error) {
	if err == nil {
		return
	}
	code := "unknown"
	var refused *lithe.SdkError
	if errors.As(err, &refused) {
		code = refused.Code()
	}
	_ = p.backend.Handle().Diagnostics().Degraded(HistoryFunction, what+":"+code)
}
