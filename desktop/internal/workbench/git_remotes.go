package workbench

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/ui"
)

// This file is the Manage Remotes dialog (IDEA's Git | Manage Remotes): the remotes of the
// project's repository, and the forms that add one, change one's name or URL, and remove one.
// Core validates every name and URL and runs Git; the dialog shows Git's refusal, such as a
// name already in use, under the form that caused it. The dialog is declared in
// git_remotes_view.go.

// gitRemotesKernel is the part of the kernel the dialog uses. *core.Client implements it.
type gitRemotesKernel interface {
	GitRemotes(ctx context.Context, root string) ([]core.GitRemote, error)
	GitAddRemote(ctx context.Context, root, name, url string) error
	GitRenameRemote(ctx context.Context, root, from, name string) error
	GitSetRemoteURL(ctx context.Context, root, name, url string) error
	GitRemoveRemote(ctx context.Context, root, name string) error
}

// gitRemoteForm is the form open over the list of remotes.
type gitRemoteForm int

const (
	gitRemoteNoForm gitRemoteForm = iota
	gitRemoteAddForm
	gitRemoteEditForm
	gitRemoteRemoveForm
)

// gitRemotesState is what the dialog holds. gen tells a read or write that finished after the
// dialog was closed or opened again from the one the dialog waits for.
type gitRemotesState struct {
	open  bool
	gen   int
	root  string
	repos []workspaceRepository
	repo  int
	// loading is set while the remotes are read and running while a form's change is made.
	loading, running bool
	remotes          []core.GitRemote
	// loadErr is why the remotes could not be read.
	loadErr  string
	selected int
	list     ui.ListState
	// form is the form open; target the remote it edits or removes, name and url its fields,
	// and formErr why Core or Git refused its change.
	form      gitRemoteForm
	target    core.GitRemote
	name, url ui.Field
	formErr   string
}

// selectedRemote is the remote picked in the list.
func (s *gitRemotesState) selectedRemote() (core.GitRemote, bool) {
	if s.selected < 0 || s.selected >= len(s.remotes) {
		return core.GitRemote{}, false
	}
	return s.remotes[s.selected], true
}

// canManageRemotes reports whether the dialog can be opened for p.
func (a *App) canManageRemotes(p *project) bool {
	_, ok := a.kernel.(gitRemotesKernel)
	return ok && p.hasRepository()
}

// openGitRemotes opens the dialog for the project's repository and reads its remotes.
func (a *App) openGitRemotes(p *project, surface actionSurface) {
	if !a.canManageRemotes(p) {
		return
	}
	a.performed("git.manageRemotes", surface)
	s := &p.remotes
	gen := s.gen + 1
	repos := p.workspaceRepositories()
	if len(repos) == 0 {
		return
	}
	selected := 0
	for i, repo := range repos {
		if repo.id == p.logRepoID() {
			selected = i
			break
		}
	}
	*s = gitRemotesState{open: true, gen: gen, root: repos[selected].root, repos: repos, repo: selected}
	a.loadGitRemotes(p, "")
}

// closeGitRemotes closes the dialog. A change already running still finishes; its answer is
// dropped.
func (a *App) closeGitRemotes(p *project) {
	s := &p.remotes
	s.open, s.form, s.running = false, gitRemoteNoForm, false
	s.gen++
}

// loadGitRemotes reads the remotes again and selects the one named pick, else keeps the row.
func (a *App) loadGitRemotes(p *project, pick string) {
	kernel, ok := a.kernel.(gitRemotesKernel)
	if !ok {
		return
	}
	s := &p.remotes
	s.loading = true
	gen, root := s.gen, s.root
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		remotes, err := kernel.GitRemotes(ctx, root)
		return func(a *App) {
			s := &p.remotes
			if s.gen != gen {
				return
			}
			s.loading = false
			if err != nil {
				s.loadErr = reviewReason(err)
				a.operationFailed("git_remotes_read", p.logError(err))
				return
			}
			s.loadErr, s.remotes = "", remotes
			for i, remote := range remotes {
				if remote.Name == pick {
					s.selected = i
				}
			}
			s.selected = min(max(s.selected, 0), max(len(remotes)-1, 0))
		}
	})
}

// openGitRemoteForm opens form over the list, for the selected remote unless it adds one.
func (a *App) openGitRemoteForm(p *project, form gitRemoteForm) {
	s := &p.remotes
	s.form, s.formErr, s.target = form, "", core.GitRemote{}
	s.name.SetText("")
	s.url.SetText("")
	if form == gitRemoteAddForm {
		if len(s.remotes) == 0 {
			s.name.SetText("origin") // Git's conventional first remote name
		}
		return
	}
	remote, ok := s.selectedRemote()
	if !ok {
		s.form = gitRemoteNoForm
		return
	}
	s.target = remote
	s.name.SetText(remote.Name)
	s.url.SetText(remote.URL)
}

// closeGitRemoteForm returns to the list.
func (a *App) closeGitRemoteForm(p *project) {
	s := &p.remotes
	if !s.running {
		s.form, s.formErr = gitRemoteNoForm, ""
	}
}

// gitRemoteFormReady reports whether the open form can be submitted: an add needs a name and a
// URL, an edit a change to either, and a removal nothing more.
func (s *gitRemotesState) gitRemoteFormReady() bool {
	if s.running {
		return false
	}
	name, url := s.name.Text(), s.url.Text()
	switch s.form {
	case gitRemoteAddForm:
		return name != "" && url != ""
	case gitRemoteEditForm:
		return name != "" && url != "" && (name != s.target.Name || url != s.target.URL)
	case gitRemoteRemoveForm:
		return true
	}
	return false
}

// submitGitRemoteForm makes the open form's change. An edit renames the remote first and then
// sets its URL, so a URL Git refuses leaves the new name in place and the form shows why.
func (a *App) submitGitRemoteForm(p *project) {
	kernel, ok := a.kernel.(gitRemotesKernel)
	s := &p.remotes
	if !ok || !s.gitRemoteFormReady() {
		return
	}
	form, target, name, url := s.form, s.target, s.name.Text(), s.url.Text()
	action, operation := "git.remote.add", "git_remote_add"
	switch form {
	case gitRemoteEditForm:
		action, operation = "git.remote.edit", "git_remote_edit"
	case gitRemoteRemoveForm:
		action, operation = "git.remote.remove", "git_remote_remove"
	}
	a.performed(action, surfaceButton)
	s.running, s.formErr = true, ""
	gen, root := s.gen, s.root
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		var err error
		renamed := false
		switch form {
		case gitRemoteAddForm:
			err = kernel.GitAddRemote(ctx, root, name, url)
		case gitRemoteEditForm:
			if name != target.Name {
				err = kernel.GitRenameRemote(ctx, root, target.Name, name)
				renamed = err == nil
			}
			if err == nil && url != target.URL {
				err = kernel.GitSetRemoteURL(ctx, root, name, url)
			}
		case gitRemoteRemoveForm:
			err = kernel.GitRemoveRemote(ctx, root, target.Name)
		}
		return func(a *App) {
			s := &p.remotes
			if s.gen != gen {
				if err != nil {
					a.operationFailed(operation, p.logError(err))
				}
				return
			}
			s.running = false
			pick := name
			if err != nil {
				s.formErr = reviewReason(err)
				a.operationFailed(operation, p.logError(err))
				pick = target.Name
				if renamed {
					// The form edits the remote under its new name from now on.
					s.target.Name, pick = name, name
				}
			} else {
				s.form = gitRemoteNoForm
			}
			// A rename that succeeded before a refused URL changed the list too.
			a.loadGitRemotes(p, pick)
			a.reloadGit(p)
			if p.log.started {
				a.loadLog(p)
			}
		}
	})
}
