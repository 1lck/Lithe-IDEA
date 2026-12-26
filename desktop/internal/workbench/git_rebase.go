package workbench

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file runs the interactive rebase "Rebase from Here" (matrix id git-rebase-stash): the
// commit menu of the log opens a dialog that previews the commits after the chosen one, each
// with its action (pick, reword, edit, squash, fixup or drop), validates the draft and derives
// displayed messages through Core git.rebasePlanPreview, and starts the reviewed plan through
// Core. A rebase that stops at a conflict or is still running is kept as the project's session
// and shown with Continue, Skip and Abort on the Commit tool window (git_rebase_view.go).

// rebaseActions are the actions the dialog offers, in the order a click on an action cycles them.
var rebaseActions = []string{"pick", "reword", "edit", "squash", "fixup", "drop"}

// Modes of the message editor the dialog shows in place of its commits.
const (
	rebaseEditNone = iota
	// rebaseEditPlan edits the message of a commit the plan rewords or squashes.
	rebaseEditPlan
	// rebaseEditAmend edits the message of the commit a session paused at an edit.
	rebaseEditAmend
)

// rebaseState is the rebase dialog of a project and the session of its last rebase.
type rebaseState struct {
	open bool
	// gen counts the previews started; an answer of an older preview is dropped.
	gen int
	// previewBusy is true while the preview dialog is reading commits from Core.
	previewBusy bool
	// busy is true only while an actual rebase write (start or control) is in flight.
	busy    bool
	base    string
	preview core.RebasePreview
	// actions holds the chosen action of each commit of the preview, by hash.
	actions map[string]string
	// order is the replay order of the preview's commits, by hash, oldest first as Core lists them
	// until the user moves one.
	order []string
	// messages holds explicit message overrides for reword or squash steps, by hash.
	messages map[string]string
	// plan holds Core's latest validation and derived messages for the current draft.
	plan      core.RebasePlanPreview
	planReady bool
	planErr   string
	// editMode says the message editor is open; editHash and editAction are the commit and the
	// action it is for, editDefault holds Core's derived squash message when opened without an
	// override, editErr holds the inline validation error, and message is its text.
	editMode    int
	editHash    string
	editAction  string
	editDefault string
	editErr     string
	message     ui.Field
	err         string
	list        ui.ListState
	// session is the last rebase session the repository holds, nil when there is none.
	session *core.RebaseSession
	// sessionGen counts session loads and writes; an older load answer is dropped.
	sessionGen int
	// root is the repository the dialog and the session act in: the one the log walked when the
	// rebase began, empty for the project's own repository.
	root string
}

// rebaseRoot is the repository the rebase dialog and session act in.
func (p *project) rebaseRoot() string {
	if p.rebase.root != "" {
		return p.rebase.root
	}
	return p.git.repositoryRoot(p.root)
}

// rebaseKernel is the part of the kernel a rebase uses. *core.Client implements it.
type rebaseKernel interface {
	GitRebasePreview(ctx context.Context, root, base string) (core.RebasePreview, error)
	GitRebasePlanPreview(ctx context.Context, commits []core.RebaseCommit, steps []core.RebaseStep) (core.RebasePlanPreview, error)
	GitRebaseStart(ctx context.Context, root string, preview core.RebasePreview, steps []core.RebaseStep) (*core.RebaseSession, error)
	GitRebaseSession(ctx context.Context, root string) (*core.RebaseSession, error)
	GitRebaseControl(ctx context.Context, root string, session core.RebaseSession, action, amendMessage, expectedHead string) (*core.RebaseSession, error)
}

// rebaseDone reports that a session has nothing left to continue.
func rebaseDone(status string) bool {
	return status == "completed" || status == "aborted"
}

// beginRebaseFromHere opens the rebase dialog on the commits after base in the repository at root
// and reads their preview.
func (a *App) beginRebaseFromHere(p *project, root, base string) {
	if _, ok := a.kernel.(rebaseKernel); !ok || p.rebase.busy {
		return
	}
	// The project keeps one rebase session, in one slot. A new rebase would overwrite the session
	// of an unfinished one, in any repository, so it waits until that session is finished.
	if s := p.rebase.session; s != nil && !rebaseDone(s.Status) {
		a.notifyInfo(i18n.Shared(a.language(), "desktop.rebase.slotBusy"))
		return
	}
	r := &p.rebase
	r.gen++
	gen := r.gen
	*r = rebaseState{open: true, gen: gen, previewBusy: true, base: base, session: r.session, sessionGen: r.sessionGen, root: root}
	kernel := a.kernel.(rebaseKernel)
	a.performed("git.rebase.fromHere", surfaceContextMenu)
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		preview, err := kernel.GitRebasePreview(ctx, root, base)
		return func(a *App) {
			r := &p.rebase
			if !r.open || r.gen != gen {
				return
			}
			r.previewBusy = false
			if err != nil {
				r.err = reviewReason(err)
				a.operationFailed("git_rebase_preview", err)
				return
			}
			r.preview = preview
			r.actions = map[string]string{}
			r.messages = map[string]string{}
			r.order = r.order[:0]
			for _, commit := range preview.Commits {
				r.actions[commit.Hash] = "pick"
				r.order = append(r.order, commit.Hash)
			}
			a.refreshRebasePlan(p)
		}
	})
}

// closeRebase closes the dialog and drops the preview it waits for.
func (a *App) closeRebase(p *project) {
	r := &p.rebase
	r.open = false
	r.previewBusy = false
	r.editMode = rebaseEditNone
	r.editDefault = ""
	r.editErr = ""
	r.gen++
}

// startRebase validates the draft through Core git.rebasePlanPreview and runs the returned
// startSteps for the open dialog.
func (a *App) startRebase(p *project) {
	kernel, ok := a.kernel.(rebaseKernel)
	r := &p.rebase
	if !ok || !r.open || r.editMode != rebaseEditNone || r.busy || r.previewBusy || !r.preview.Allowed || len(r.preview.Commits) == 0 || len(r.order) == 0 {
		return
	}
	a.performed("git.rebase.start", surfaceButton)
	plan, err := a.previewRebasePlan(r.preview.Commits, r.draftSteps())
	if err != nil {
		r.plan = core.RebasePlanPreview{}
		r.planReady = false
		r.planErr = reviewReason(err)
		a.operationFailed("git_rebase_plan_preview", err)
		return
	}
	r.plan = plan
	r.planReady = true
	r.planErr = ""
	if plan.Issue != nil {
		a.operationRejected("git_rebase_start", "invalid_rebase_plan")
		return
	}
	steps := slices.Clone(plan.StartSteps)
	preview := r.preview
	r.busy = true
	r.open = false
	r.sessionGen++
	root := p.rebaseRoot()
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		session, err := kernel.GitRebaseStart(ctx, root, preview, steps)
		return func(a *App) {
			r := &p.rebase
			r.busy = false
			if err != nil {
				reason := reviewReason(err)
				r.err = reason
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.rebase.startFailed", map[string]string{"reason": reason}))
				a.operationFailed("git_rebase_start", err)
				return
			}
			r.sessionGen++
			r.session = session
			a.afterRebaseWrite(p)
		}
	})
}

// controlRebase continues, skips or aborts the session the repository holds.
func (a *App) controlRebase(p *project, action string) {
	a.controlRebaseWith(p, action, "")
}

// controlRebaseWith is controlRebase with the message an amended continue at an edit pause
// carries; the amendment is checked against the HEAD the session showed.
func (a *App) controlRebaseWith(p *project, action, message string) {
	kernel, ok := a.kernel.(rebaseKernel)
	r := &p.rebase
	if !ok || r.busy || r.session == nil {
		return
	}
	session := *r.session
	expectedHead := ""
	if message != "" && session.Head != nil {
		expectedHead = *session.Head
	}
	r.busy = true
	r.sessionGen++
	a.performed("git.rebase."+action, surfaceButton)
	root := p.rebaseRoot()
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		next, err := kernel.GitRebaseControl(ctx, root, session, action, message, expectedHead)
		return func(a *App) {
			r := &p.rebase
			r.busy = false
			if err != nil {
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.rebase.controlFailed", map[string]string{"reason": reviewReason(err)}))
				a.operationFailed("git_rebase_control", err)
				a.loadRebaseSession(p)
				return
			}
			r.sessionGen++
			r.session = next
			a.afterRebaseWrite(p)
		}
	})
}

// loadRebaseSession reads the repository's latest rebase session in the background, so a
// rebase that stopped at a conflict is still shown after a restart.
func (a *App) loadRebaseSession(p *project) {
	kernel, ok := a.kernel.(rebaseKernel)
	if !ok || !p.git.isRepository() {
		return
	}
	p.rebase.sessionGen++
	gen := p.rebase.sessionGen
	root := p.rebaseRoot()
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		session, err := kernel.GitRebaseSession(ctx, root)
		return func(a *App) {
			if p.rebase.sessionGen != gen {
				return
			}
			if err != nil {
				a.operationFailed("git_rebase_session", err)
				return
			}
			p.rebase.session = session
		}
	})
}

// afterRebaseWrite reads the status, the log and the session again after a rebase moved HEAD.
func (a *App) afterRebaseWrite(p *project) {
	a.reloadGit(p)
	if p.log.started {
		a.loadLog(p)
	}
	if p.rebase.session != nil {
		msg := i18n.SharedFormat(a.language(), "desktop.rebase.status", map[string]string{"status": p.rebase.session.Status})
		if rebaseDone(p.rebase.session.Status) {
			a.notifySuccess(msg)
		} else {
			a.notifyInfo(msg)
		}
	}
}

// commitByHash is the commit of the preview with hash.
func (r *rebaseState) commitByHash(hash string) (core.RebaseCommit, bool) {
	for _, commit := range r.preview.Commits {
		if commit.Hash == hash {
			return commit, true
		}
	}
	return core.RebaseCommit{}, false
}

// draftSteps returns the current draft in replay order for git.rebasePlanPreview.
func (r *rebaseState) draftSteps() []core.RebaseStep {
	return r.draftStepsWith("", "", nil)
}

// draftStepsWith builds the draft with an optional tentative override for one commit.
// Only reword and squash steps carry a Message, and nil omits the explicit override.
func (r *rebaseState) draftStepsWith(overrideHash, overrideAction string, overrideMessage *string) []core.RebaseStep {
	steps := make([]core.RebaseStep, 0, len(r.order))
	for _, hash := range r.order {
		if _, ok := r.commitByHash(hash); !ok {
			continue
		}
		action := r.actions[hash]
		if action == "" {
			action = "pick"
		}
		var message *string
		if hash == overrideHash {
			action = overrideAction
			if action == "reword" || action == "squash" {
				message = overrideMessage
			}
		} else if action == "reword" || action == "squash" {
			if msg, ok := r.messages[hash]; ok {
				message = new(msg)
			}
		}
		steps = append(steps, core.RebaseStep{Hash: hash, Action: action, Message: message})
	}
	return steps
}

// previewRebasePlan asks Core git.rebasePlanPreview to validate a draft and derive its messages.
func (a *App) previewRebasePlan(commits []core.RebaseCommit, steps []core.RebaseStep) (core.RebasePlanPreview, error) {
	kernel, ok := a.kernel.(rebaseKernel)
	if !ok {
		return core.RebasePlanPreview{}, errors.New("rebase kernel unavailable")
	}
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	return kernel.GitRebasePlanPreview(ctx, commits, steps)
}

// refreshRebasePlan updates the cached Core plan preview for the current draft, failing closed
// when Core rejects or cannot evaluate the request.
func (a *App) refreshRebasePlan(p *project) {
	r := &p.rebase
	if !r.preview.Allowed || len(r.preview.Commits) == 0 || len(r.order) == 0 {
		r.plan = core.RebasePlanPreview{}
		r.planReady = false
		r.planErr = ""
		return
	}
	plan, err := a.previewRebasePlan(r.preview.Commits, r.draftSteps())
	if err != nil {
		r.plan = core.RebasePlanPreview{}
		r.planReady = false
		r.planErr = reviewReason(err)
		a.backgroundFailed("git_rebase_plan_preview", err)
		return
	}
	r.plan = plan
	r.planReady = true
	r.planErr = ""
}

// moveRebaseCommit moves hash one place up (by -1) or down (by 1) and refreshes the Core plan preview.
func (a *App) moveRebaseCommit(p *project, hash string, by int) {
	r := &p.rebase
	if r.busy || r.previewBusy || !r.open {
		return
	}
	if r.moveRebaseCommit(hash, by) {
		a.refreshRebasePlan(p)
	}
}

// moveRebaseCommit moves the commit with hash one place up (by -1) or down (by 1) in the replay order.
func (r *rebaseState) moveRebaseCommit(hash string, by int) bool {
	for i, h := range r.order {
		if h != hash {
			continue
		}
		j := i + by
		if j >= 0 && j < len(r.order) {
			r.order[i], r.order[j] = r.order[j], r.order[i]
			return true
		}
		return false
	}
	return false
}

// setRebaseAction updates a commit's action, drops obsolete message overrides, and refreshes the plan preview.
func (a *App) setRebaseAction(p *project, hash, action string) {
	r := &p.rebase
	if r.busy || r.previewBusy || !r.open {
		return
	}
	if _, ok := r.commitByHash(hash); !ok {
		return
	}
	r.actions[hash] = action
	if action != "reword" && action != "squash" {
		delete(r.messages, hash)
	}
	a.refreshRebasePlan(p)
}

// stepMessage returns Core's derived message for the row at index when available, falling back
// to the commit's stored override or original message.
func (r *rebaseState) stepMessage(index int, commit core.RebaseCommit) string {
	if r.planReady && index >= 0 && index < len(r.plan.Steps) && r.plan.Steps[index].Hash == commit.Hash {
		return r.plan.Steps[index].Message
	}
	return r.messageOf(commit)
}

// messageOf is the message a commit of the plan takes: the one the user typed, or the commit's own.
func (r *rebaseState) messageOf(commit core.RebaseCommit) string {
	if msg, ok := r.messages[commit.Hash]; ok {
		return msg
	}
	return commit.Message
}

// nextRebaseAction is the action after action in the cycle a click on a commit's action walks.
func nextRebaseAction(action string) string {
	return rebaseActions[(indexOfAction(action)+1)%len(rebaseActions)]
}

// isRebaseMessageIssueFor reports whether issue is a message validation error owned by the
// open message editor for hash. Ordering issues such as missingPrecedingCommit stay on the
// main commit list so the user can reorder rows.
func isRebaseMessageIssueFor(issue *core.RebasePlanIssue, hash string) bool {
	if issue == nil {
		return false
	}
	switch issue.Code {
	case "emptyRewordMessage", "emptySquashMessage", "invalidMessage":
		return issue.Hash == nil || *issue.Hash == hash
	default:
		return false
	}
}

// openRebaseMessage opens the message editor of the commit of a reword or squash the user picked.
// For squash, Core derives the default combined message so leaving it unchanged keeps a dynamic
// override-free step; the action is applied when the editor is confirmed.
func (a *App) openRebaseMessage(p *project, commit core.RebaseCommit, action string) {
	r := &p.rebase
	if r.busy || r.previewBusy || !r.open {
		return
	}
	r.editMode, r.editHash, r.editAction = rebaseEditPlan, commit.Hash, action
	r.editDefault, r.editErr = "", ""
	start := commit.Message
	switch action {
	case "squash":
		hasExisting := false
		if r.actions[commit.Hash] == "squash" {
			if existing, ok := r.messages[commit.Hash]; ok {
				start = existing
				hasExisting = true
			}
		}
		plan, err := a.previewRebasePlan(r.preview.Commits, r.draftStepsWith(commit.Hash, "squash", nil))
		if err != nil {
			a.backgroundFailed("git_rebase_plan_preview", err)
			if !hasExisting {
				r.editErr = reviewReason(err)
			}
		} else {
			for _, step := range plan.Steps {
				if step.Hash == commit.Hash {
					r.editDefault = step.Message
					break
				}
			}
		}
		if !hasExisting {
			start = r.editDefault
		}
	case "reword":
		if r.actions[commit.Hash] == "reword" {
			if existing, ok := r.messages[commit.Hash]; ok {
				start = existing
			}
		}
	}
	r.message.SetText(start)
}

// confirmRebaseMessage validates and applies the message of the open plan editor via Core
// git.rebasePlanPreview, or confirms the amended message of an edit pause.
func (a *App) confirmRebaseMessage(p *project) {
	r := &p.rebase
	if r.busy {
		return
	}
	switch r.editMode {
	case rebaseEditPlan:
		raw := r.message.Text()
		var override *string
		switch r.editAction {
		case "reword":
			override = new(raw)
		case "squash":
			if strings.TrimSpace(raw) != "" && (r.editDefault == "" || raw != r.editDefault) {
				override = new(raw)
			}
		}
		plan, err := a.previewRebasePlan(r.preview.Commits, r.draftStepsWith(r.editHash, r.editAction, override))
		if err != nil {
			r.editErr = reviewReason(err)
			a.backgroundFailed("git_rebase_plan_preview", err)
			return
		}
		if isRebaseMessageIssueFor(plan.Issue, r.editHash) {
			r.editErr = rebasePlanIssueText(a.language(), *plan.Issue)
			return
		}
		if override != nil {
			r.messages[r.editHash] = *override
		} else {
			delete(r.messages, r.editHash)
		}
		r.actions[r.editHash] = r.editAction
		r.plan = plan
		r.planReady = true
		r.planErr = ""
		r.editMode = rebaseEditNone
		r.editDefault = ""
		r.editErr = ""
	case rebaseEditAmend:
		msg := strings.TrimSpace(r.message.Text())
		if msg == "" {
			return
		}
		r.editMode = rebaseEditNone
		r.editDefault = ""
		r.editErr = ""
		r.open = false
		a.controlRebaseWith(p, "continue", msg)
	}
}

// cancelRebaseMessage closes the message editor without changing the plan or the session.
func (a *App) cancelRebaseMessage(p *project) {
	if p.rebase.busy {
		return
	}
	if p.rebase.editMode == rebaseEditAmend {
		p.rebase.open = false
	}
	p.rebase.editMode = rebaseEditNone
	p.rebase.editDefault = ""
	p.rebase.editErr = ""
}

// openRebaseAmend opens the editor for the message of the commit a session paused at an edit
// holds, to be amended and continued.
func (a *App) openRebaseAmend(p *project) {
	r := &p.rebase
	if r.busy || r.session == nil || r.session.CurrentMessage == nil {
		return
	}
	r.open = true
	r.editMode = rebaseEditAmend
	r.editDefault = ""
	r.editErr = ""
	r.message.SetText(*r.session.CurrentMessage)
}
