package main

import (
	"context"
	"encoding/json"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

// workspace is a workspace Lithe has open, and the conversations in it. They stay while it is
// open, whether or not its tool window shows, so the window finds them again when it returns.
// Its fields belong to the windows' thread unless they say otherwise.
type workspace struct {
	m       *module
	project *agentchat.Project
	close   context.CancelFunc
	chat    *agentchat.Chat
	// place is the workspace as Lithe last described it. Any goroutine may read it.
	place atomic.Pointer[place]
	// window is the tool window that shows the conversations, nil while none does. tabs are the
	// editor tabs with one conversation each, by the conversation's tab number, and acting is the
	// window the user acted in last, nil before that and once it closed.
	window   *chatWindow
	tabs     map[int]*chatTab
	acting   *chatWindow
	language i18n.Language
	op       agentchat.Operation
	editor   editor
	// repository is what the workspace is checked out from, the zero value for none.
	repository lithe.GitRepository
	// The window thread coalesces changes while one batch is on the wire.
	stripeBadge, sendingBadges bool
	// Managed CLI status per agent key, owned by the windows' thread.
	cliStates      map[string]agentchat.AgentCLIStatus
	cliAutoChecked bool
}

// place is how Lithe describes an open workspace.
type place struct {
	reference lithe.WorkspaceContext
	// root is the folder and rootID Lithe's name for it. A workspace on another computer has
	// no folder here.
	root, rootID string
	trusted      bool
	remote       bool
}

// places are the workspaces Lithe has open, by their ID.
func (m *module) places() (map[string]*place, error) {
	var listed struct {
		Contexts []struct {
			ContextID  string
			Generation uint64
			Folders    []struct{ RootID, Path string }
			Trusted    bool
			Authority  struct{ Kind string }
		}
	}
	if err := decode(&listed)(m.backend.Handle().Host().Workspace().ListContexts()); err != nil {
		return nil, err
	}
	places := map[string]*place{}
	for _, open := range listed.Contexts {
		reference, err := lithe.NewWorkspaceContext(open.ContextID, open.Generation)
		if err != nil {
			return nil, err
		}
		found := &place{reference: reference, trusted: open.Trusted, remote: open.Authority.Kind != "local"}
		if len(open.Folders) > 0 {
			found.root, found.rootID = open.Folders[0].Path, open.Folders[0].RootID
		}
		places[open.ContextID] = found
	}
	return places, nil
}

// withPlaces calls queue with the open workspaces, to queue what follows from them for the windows'
// thread. One call at a time, so that the thread never acts on an older list after a newer one.
func (m *module) withPlaces(queue func(map[string]*place) error) error {
	m.placing.Lock()
	defer m.placing.Unlock()
	places, err := m.places()
	if err != nil {
		return err
	}
	return queue(places)
}

// decode reads an answer of Lithe into value.
func decode(value any) func(json.RawMessage, error) error {
	return func(answer json.RawMessage, err error) error {
		if err != nil {
			return err
		}
		return json.Unmarshal(answer, value)
	}
}

// contextsChanged takes over what changed about the open workspaces, and ends the conversations
// of those that closed.
func (m *module) contextsChanged(json.RawMessage) error {
	return m.withPlaces(func(places map[string]*place) error {
		m.guest.Post(func() {
			for id, w := range m.workspaces {
				if place, open := places[id]; open {
					previous := w.place.Swap(place)
					if previous.trusted && (!place.trusted || previous.reference != place.reference || previous.root != place.root || previous.remote != place.remote) {
						w.chat.CloseProject()
					}
					if previous.trusted != place.trusted || previous.reference != place.reference || previous.root != place.root || previous.remote != place.remote {
						w.resetCLIStates()
					}
					w.Invalidate()
				} else {
					delete(m.workspaces, id)
					w.chat.CloseProject()
					w.close()
				}
			}
			m.settle()
		})
		return nil
	})
}

// keep adds the workspace at place to those with conversations, on the windows' thread.
func (m *module) keep(place *place) {
	id := place.reference.ID()
	if w, ok := m.workspaces[id]; ok {
		w.place.Store(place)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &workspace{m: m, close: cancel, tabs: map[int]*chatTab{}}
	w.place.Store(place)
	w.project = &agentchat.Project{Root: place.root, Context: ctx, Remote: place.remote, Workspace: w}
	w.chat = agentchat.New(agentchat.Options{Host: w, Kernel: m.kernel, AIWindow: management{m, w}, CLI: w})
	m.workspaces[id] = w
	w.chat.SetCatalog(m.plugins.Load().catalog, true)
}

// catalogChanged tells the conversations which agents there are now.
func (m *module) catalogChanged() {
	m.guest.Post(func() {
		for _, w := range m.workspaces {
			w.resetCLIStates()
			w.chat.SetCatalog(m.plugins.Load().catalog, true)
			w.Invalidate()
		}
	})
}

// settle closes the channels to the agent plugins when nothing needs them, so Lithe may stop
// their backends and this one. It runs on the windows' thread after whatever may end their use.
func (m *module) settle() {
	// Background replies can change attention while every surface is hidden and no
	// repaint will run. Publish those transitions before checking channel idleness.
	for _, w := range m.workspaces {
		w.syncBadges()
	}
	if m.working > 0 || m.showing() {
		return
	}
	for _, w := range m.workspaces {
		if w.window != nil || len(w.tabs) > 0 || w.chat.InUse() {
			return
		}
	}
	m.channels.Release()
}

// management is the AI management window as the conversations of a workspace see it.
type management struct {
	m  *module
	of *workspace
}

var _ agentchat.AIWindow = management{}

func (a management) IsOpen() bool { return a.m.showing() }

// RecordsSynced also shows the change in the other workspaces, which list the same sessions.
func (a management) RecordsSynced(requested, changed bool, failure error) {
	if window := a.m.window.Load(); window != nil {
		window.RecordsSynced(requested, changed, failure)
	}
	if changed {
		for _, w := range a.m.workspaces {
			if w != a.of {
				w.chat.RecordsChanged()
			}
		}
	}
}

// Lithe Agent Manager installs no CLI yet, so it has no way to get one to run again.
func (management) ReportCLIRecovery(agents.CLIRecovery) {}

func (management) CLIRecovery(string) (agents.CLIRecovery, bool) { return agents.CLIRecovery{}, false }

// The workspace as its conversations see it.

func (w *workspace) SafeMode() bool { return !w.place.Load().trusted }

func (w *workspace) Repository() string { return w.repository.Root }

func (w *workspace) Branch() string { return w.repository.Branch }

// readRepository asks Lithe which repository the workspace is in, the zero value for none. It
// waits for the answer, so it does not run on the windows' thread.
func (w *workspace) readRepository() (lithe.GitRepository, error) {
	found, err := w.host().Git().Repositories(w.place.Load().reference)
	if err != nil || len(found) == 0 {
		return lithe.GitRepository{}, err
	}
	return found[0], nil
}

// readGit shows the repository the workspace is in now.
func (w *workspace) readGit() {
	if w.project.Remote || w.SafeMode() {
		return
	}
	w.Background(w.project.Context, hostTimeout, func(ctx context.Context) func() {
		repository, err := w.readRepository()
		if err != nil {
			w.BackgroundFailedIn(ctx, "chat_repository", err)
			return nil
		}
		return func() { w.repository = repository }
	})
}
