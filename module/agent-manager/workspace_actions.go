package main

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/aiwindow"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

// A method absent from this backend's grants is not an invitation to try another route.
func requireAction(host *lithe.Host, method string) error {
	ok, err := host.Supports("lithe/host/" + method)
	if err != nil {
		return err
	}
	if !ok {
		return lithe.NewPluginError("host.unsupported", "The host action is unavailable.")
	}
	return nil
}

func (w *workspace) openSettings(target, id string) {
	w.ask("chat_open_settings", func(host *lithe.Host, ref lithe.WorkspaceContext) error {
		if err := requireAction(host, "window/openSettings"); err != nil {
			return err
		}
		params := map[string]string{"target": target}
		if id != "" {
			params["pluginID"] = id
		}
		_, err := host.Window().OpenSettings(ref, params)
		return err
	})
}

// A user choice has no machine deadline. Closing the source workspace cancels
// the SDK request as well; the host also owns a context lease on its prompt.
func (w *workspace) choice(ctx context.Context, method string, ask func(*lithe.Host) error) error {
	cancel := lithe.NewCancellation()
	stop := context.AfterFunc(ctx, cancel.Cancel)
	defer stop()
	host := w.host().WithCancellation(cancel)
	if err := requireAction(host, method); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return ask(host)
}

func (w *workspace) requestTrust(proceed func()) {
	ref := w.place.Load().reference
	w.Background(w.project.Context, 0, func(ctx context.Context) func() {
		var answer struct{ Trusted bool }
		err := w.choice(ctx, "workspace/requestTrust", func(host *lithe.Host) error {
			return decode(&answer)(host.Workspace().RequestTrust(ref))
		})
		if err != nil {
			w.BackgroundFailedIn(ctx, "chat_request_trust", err)
			return nil
		}
		if !answer.Trusted {
			return nil
		}
		// The notification can arrive on either side of the answer. Serialize the
		// authoritative re-read and its UI update with contextsChanged.
		err = w.m.withPlaces(func(places map[string]*place) error {
			current := places[ref.ID()]
			w.m.guest.Post(func() {
				if !w.confirmedTrust(ref, current) {
					return
				}
				w.place.Store(current)
				w.readGit()
				proceed()
				w.Invalidate()
			})
			return nil
		})
		if err != nil {
			w.BackgroundFailedIn(ctx, "chat_request_trust", err)
		}
		return nil
	})
}

func (w *workspace) confirmedTrust(ref lithe.WorkspaceContext, current *place) bool {
	return current != nil && current.trusted && current.reference == ref && current.matchesFolder(w.project.Root) &&
		w.project.Context.Err() == nil && w.place.Load().reference == ref && w.m.workspaces[ref.ID()] == w
}

func (p *place) matchesFolder(path string) bool {
	return p != nil && !p.remote && filepath.IsAbs(path) && filepath.Clean(p.root) == filepath.Clean(path)
}

// The management window is application-scoped and can open before any chat.
// Use an exact folder match or the sole local context, never a random map entry.
func actionPlace(places map[string]*place, path string) *place {
	var local *place
	count := 0
	for _, p := range places {
		if p.matchesFolder(path) {
			return p
		}
		if !p.remote {
			local = p
			count++
		}
	}
	if count == 1 {
		return local
	}
	return nil
}

func (m *module) managementAction(language i18n.Language, operation, path string, act func(*workspace)) {
	m.working++
	go func() {
		err := m.withPlaces(func(places map[string]*place) error {
			p := actionPlace(places, path)
			if p == nil {
				return errors.New("no unambiguous local workspace")
			}
			m.guest.Post(func() {
				m.keep(p)
				w := m.workspaces[p.reference.ID()]
				w.language = language
				act(w)
			})
			return nil
		})
		m.failed(operation, err)
		m.guest.Post(func() {
			m.working--
			m.settle()
		})
	}()
}

// The chat project keeps the root it was created for. A refreshed place with
// the same ID is not sufficient if that root or the authority has changed.
func (w *workspace) resumeInPlace(resume aiwindow.Resume, dest *place) bool {
	if !dest.matchesFolder(w.project.Root) || w.project.Remote || w.project.Context.Err() != nil ||
		w.place.Load().reference != dest.reference || w.m.workspaces[dest.reference.ID()] != w ||
		(resume.Cwd != "" && !dest.matchesFolder(resume.Cwd)) {
		return false
	}
	w.chat.Resume(w.project, resume)
	return true
}

func (w *workspace) openForResume(resume aiwindow.Resume) {
	ref := w.place.Load().reference
	w.Background(w.project.Context, 0, func(ctx context.Context) func() {
		release := func() {
			if w.project.Context.Err() == nil {
				w.chat.ReleaseViewer(resume.PluginID, resume.AgentID, resume.SessionID)
			}
		}
		var answer struct{ Opened bool }
		err := w.choice(ctx, "workspace/openFolder", func(host *lithe.Host) error {
			return decode(&answer)(host.Workspace().OpenFolder(ref, map[string]string{"path": resume.Cwd}))
		})
		if err != nil || !answer.Opened {
			w.m.failed("chat_open_folder", err)
			return release
		}
		// opened does not convey authority over the destination. Only resume if
		// this backend sees the actual destination context, never a fabricated one.
		err = w.m.withPlaces(func(places map[string]*place) error {
			for _, p := range places {
				if !p.matchesFolder(resume.Cwd) {
					continue
				}
				w.m.guest.Post(func() {
					if w.project.Context.Err() != nil || w.place.Load().reference != ref {
						release()
						return
					}
					w.m.keep(p)
					dest := w.m.workspaces[p.reference.ID()]
					dest.language = w.language
					if !dest.resumeInPlace(resume, p) {
						release()
					}
				})
				return nil
			}
			return lithe.NewPluginError("workspace.unavailable", "The folder opened outside this backend's workspaces.")
		})
		if err != nil {
			w.m.failed("chat_resume", err)
			return release
		}
		return nil
	})
}
