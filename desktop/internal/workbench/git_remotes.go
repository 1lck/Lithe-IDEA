package workbench

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/ui"
)

// This file is the Manage Remotes dialog (IDEA's Git | Manage Remotes): the remotes of the
// project's repository, and the forms that add one, change one's name, fetch URLs and push URLs,
// test a URL's connection, and remove one.
// Core validates every name and URL and runs Git; the dialog shows Git's refusal, such as a
// name already in use, under the form that caused it. The dialog is declared in
// git_remotes_view.go.

// gitRemotesKernel is the part of the kernel the dialog uses. *core.Client implements it.
type gitRemotesKernel interface {
	GitRemotes(ctx context.Context, root string) ([]core.GitRemote, error)
	GitAddRemote(ctx context.Context, root, name, url string) error
	GitRenameRemote(ctx context.Context, root, from, name string) error
	GitSetRemoteURLs(ctx context.Context, root, name string, urls, pushURLs []string) error
	GitTestRemote(ctx context.Context, root, url string) (core.GitRemoteTest, error)
	GitRemoveRemote(ctx context.Context, root, name string) error
}

// gitRemoteTestTimeout bounds one connection test, which waits on the network.
const gitRemoteTestTimeout = 2 * time.Minute

// gitRemoteURL is one row of a URL list of the remote form: its field and the last connection
// test of what it held. id keeps the row's field and focus as rows are added, removed and moved.
type gitRemoteURL struct {
	id    int
	field ui.Field
	// testing is set while a test runs; tested is the text the result is for, and a result
	// stops showing once the field no longer holds it.
	testing    bool
	testCancel context.CancelFunc
	tested     string
	result     core.GitRemoteTest
	testErr    string
}

// testShown reports whether the row's last test result is for what the field holds.
func (u *gitRemoteURL) testShown() bool {
	return !u.testing && u.tested != "" && u.tested == strings.TrimSpace(u.field.Text())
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
	// form is the form open; target the remote it edits or removes, name its name field, urls
	// and pushURLs its fetch and push URL rows (an add has one fetch row and no push rows), and
	// formErr why Core or Git refused its change.
	form           gitRemoteForm
	target         core.GitRemote
	name           ui.Field
	urls, pushURLs []*gitRemoteURL
	rows           int
	formErr        string
}

// newURL returns a row holding text.
func (s *gitRemotesState) newURL(text string) *gitRemoteURL {
	s.rows++
	row := &gitRemoteURL{id: s.rows}
	row.field.SetText(text)
	return row
}

// urlRows returns a row for each of texts.
func (s *gitRemotesState) urlRows(texts []string) []*gitRemoteURL {
	rows := make([]*gitRemoteURL, 0, len(texts))
	for _, text := range texts {
		rows = append(rows, s.newURL(text))
	}
	return rows
}

// urlTexts is what rows hold, trimmed, without the empty ones: a row left empty is dropped
// rather than sent, as IDEA drops an empty row of its URL table.
func urlTexts(rows []*gitRemoteURL) []string {
	texts := make([]string, 0, len(rows))
	for _, row := range rows {
		if text := strings.TrimSpace(row.field.Text()); text != "" {
			texts = append(texts, text)
		}
	}
	return texts
}

// urlsEditable reports whether the open form can change URLs: an add always can, an edit when
// Core reports every URL of the remote in the repository's own configuration file.
func (s *gitRemotesState) urlsEditable() bool {
	return s.form == gitRemoteAddForm || (s.form == gitRemoteEditForm && s.target.Editable)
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
	s.cancelTests()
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

// cancelTests cancels every in-flight URL connection test in the dialog.
func (s *gitRemotesState) cancelTests() {
	for _, list := range [][]*gitRemoteURL{s.urls, s.pushURLs} {
		for _, row := range list {
			if row.testCancel != nil {
				row.testCancel()
				row.testCancel = nil
			}
			row.testing = false
		}
	}
}

// closeGitRemotes closes the dialog. A change already running still finishes; its answer is
// dropped.
func (a *App) closeGitRemotes(p *project) {
	s := &p.remotes
	s.cancelTests()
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

// selectGitRemotesRepository switches the Manage Remotes dialog to the workspace repository at index.
func (a *App) selectGitRemotesRepository(p *project, index int) {
	s := &p.remotes
	if s.loading || s.running || index < 0 || index >= len(s.repos) || index == s.repo {
		return
	}
	s.cancelTests()
	s.gen++
	s.repo, s.root = index, s.repos[index].root
	s.remotes, s.selected, s.loadErr, s.list = nil, 0, "", ui.ListState{}
	a.loadGitRemotes(p, "")
}

// openGitRemoteForm opens form over the list, for the selected remote unless it adds one.
func (a *App) openGitRemoteForm(p *project, form gitRemoteForm) {
	s := &p.remotes
	if s.loading || s.running {
		return
	}
	s.cancelTests()
	s.form, s.formErr, s.target = form, "", core.GitRemote{}
	s.name.SetText("")
	s.urls, s.pushURLs = nil, nil
	if form == gitRemoteAddForm {
		if len(s.remotes) == 0 {
			s.name.SetText("origin") // Git's conventional first remote name
		}
		s.urls = []*gitRemoteURL{s.newURL("")}
		return
	}
	remote, ok := s.selectedRemote()
	if !ok {
		s.form = gitRemoteNoForm
		return
	}
	s.target = remote
	s.name.SetText(remote.Name)
	urls := remote.URLs
	if len(urls) == 0 {
		// A remote Core reads no raw URL for still shows where it fetches from.
		urls = []string{remote.URL}
	}
	s.urls, s.pushURLs = s.urlRows(urls), s.urlRows(remote.PushURLs)
}

// addGitRemoteURL adds an empty row to the fetch URLs, or to the push URLs when push is set.
func (s *gitRemotesState) addGitRemoteURL(push bool) {
	if s.running || !s.urlsEditable() {
		return
	}
	rows := &s.urls
	if push {
		rows = &s.pushURLs
	}
	if len(*rows) >= gitRemoteMaxURLs {
		return
	}
	*rows = append(*rows, s.newURL(""))
}

// moveGitRemoteURL moves the row at index of the fetch or push URLs by step, -1 up or 1 down,
// and removes it when step is 0.
func (s *gitRemotesState) moveGitRemoteURL(push bool, index, step int) {
	if s.running || !s.urlsEditable() {
		return
	}
	rows := &s.urls
	if push {
		rows = &s.pushURLs
	}
	if index < 0 || index >= len(*rows) {
		return
	}
	if step == 0 {
		if !push && len(*rows) <= 1 {
			return
		}
		row := (*rows)[index]
		if row.testCancel != nil {
			row.testCancel()
			row.testCancel = nil
		}
		row.testing = false
		*rows = slices.Delete(*rows, index, index+1)
		return
	}
	if to := index + step; to >= 0 && to < len(*rows) {
		(*rows)[index], (*rows)[to] = (*rows)[to], (*rows)[index]
	}
}

// testGitRemoteURL tests the connection to what row holds, with this window answering the
// credentials Git asks for, as a fetch the user started would.
func (a *App) testGitRemoteURL(p *project, row *gitRemoteURL) {
	kernel, ok := a.kernel.(gitRemotesKernel)
	url := strings.TrimSpace(row.field.Text())
	if !ok || p.remotes.running || url == "" || row.testing {
		return
	}
	a.performed("git.remote.test", surfaceButton)
	if row.testCancel != nil {
		row.testCancel()
	}
	row.testing, row.tested, row.testErr = true, url, ""
	gen, root := p.remotes.gen, p.remotes.root
	row.testCancel = a.background(p, gitRemoteTestTimeout, func(ctx context.Context) func(*App) {
		result, err := kernel.GitTestRemote(a.gitAuthentication(ctx), root, url)
		return func(a *App) {
			if p.remotes.gen != gen {
				return
			}
			row.testing = false
			row.testCancel = nil
			if errors.Is(err, context.Canceled) {
				// log-exempt: 用户取消：关闭表单、关闭弹窗、删除条目或切换仓库。
				return
			}
			row.result = result
			if err != nil {
				row.testErr = reviewReason(err)
				a.operationFailed("git_remote_test", p.logError(err))
			}
		}
	})
}

// closeGitRemoteForm returns to the list.
func (a *App) closeGitRemoteForm(p *project) {
	s := &p.remotes
	if !s.running {
		s.cancelTests()
		s.form, s.formErr = gitRemoteNoForm, ""
	}
}

// gitRemoteFormReady reports whether the open form can be submitted: an add needs a name and a
// URL, an edit a change to either, and a removal nothing more.
func (s *gitRemotesState) gitRemoteFormReady() bool {
	if s.running {
		return false
	}
	name, urls := s.name.Text(), urlTexts(s.urls)
	switch s.form {
	case gitRemoteAddForm:
		return name != "" && len(urls) > 0
	case gitRemoteEditForm:
		return name != "" && len(urls) > 0 && (name != s.target.Name || s.urlsChanged())
	case gitRemoteRemoveForm:
		return true
	}
	return false
}

// urlsChanged reports whether the edit form's URLs differ from the remote's, which only an
// editable remote's can.
func (s *gitRemotesState) urlsChanged() bool {
	return s.target.Editable && (!slices.Equal(urlTexts(s.urls), s.target.URLs) ||
		!slices.Equal(urlTexts(s.pushURLs), s.target.PushURLs))
}

// submitGitRemoteForm makes the open form's change. An edit renames the remote first and then
// sets its URLs, so URLs Git refuses leave the new name in place and the form shows why.
func (a *App) submitGitRemoteForm(p *project) {
	kernel, ok := a.kernel.(gitRemotesKernel)
	s := &p.remotes
	if !ok || !s.gitRemoteFormReady() {
		return
	}
	form, target, name := s.form, s.target, s.name.Text()
	urls, pushURLs, changed := urlTexts(s.urls), urlTexts(s.pushURLs), s.urlsChanged()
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
			err = kernel.GitAddRemote(ctx, root, name, urls[0])
		case gitRemoteEditForm:
			if name != target.Name {
				err = kernel.GitRenameRemote(ctx, root, target.Name, name)
				renamed = err == nil
			}
			if err == nil && changed {
				err = kernel.GitSetRemoteURLs(ctx, root, name, urls, pushURLs)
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
				s.cancelTests()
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
