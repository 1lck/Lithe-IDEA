package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// Plugins add buttons beside the commit message (ui.commitActions, plan API-42). Pressing one
// calls a function of the plugin, which may answer with a message: this file runs it for the
// project's commit area and puts the answer in the message field. A plugin never writes into the
// field itself, and nothing here stages or commits. The buttons are in plugin_commit_actions_view.go.

// commitActionState is what a commit area keeps of the plugins' commit actions.
type commitActionState struct {
	// run is the action that runs, nil when none does: one runs at a time.
	run *commitActionRun
	// offer is a message waiting for the user to confirm replacing what they typed.
	offer *commitMessageOffer
	// menuOpen shows the actions that have no button of their own.
	menuOpen bool
}

// commitActionRun is one press of an action's button. Its answer applies only while it is still
// the state's run.
type commitActionRun struct {
	action pluginservice.CommitAction
	cancel context.CancelFunc
}

// commitMessageOffer is a message an action wrote.
type commitMessageOffer struct {
	// title is the action's title, which the texts about the message name it by.
	title, message string
	// token names the staged changes the message was written for, empty when it depends on none.
	token string
}

// stop ends the action that runs, whose answer is then dropped, and withdraws an offered message.
func (s *commitActionState) stop() {
	if s.run != nil {
		s.run.cancel()
	}
	s.run, s.offer = nil, nil
}

// stagedChangesKernel is the Core that reads what the next commit contains.
type stagedChangesKernel interface {
	GitStagedChanges(ctx context.Context, repositories []core.GitStagedRepository, maximumCharacters int) (json.RawMessage, error)
	GitStagedChangesCurrent(ctx context.Context, repositories []core.GitStagedRepository, token string) (bool, error)
}

// stagedSelection names what the project's commit button would commit: everything staged, or the
// staged changes of the active change list once there are several.
func (p *project) stagedSelection() []core.GitStagedRepository {
	repository := core.GitStagedRepository{Root: p.git.repositoryRoot(p.root)}
	if p.lists.inUse() {
		repository.Paths = []string{}
		for _, change := range p.activeChanges() {
			if !change.Staged {
				continue
			}
			repository.Paths = append(repository.Paths, change.Path)
			if change.OriginalPath != "" {
				repository.Paths = append(repository.Paths, change.OriginalPath)
			}
		}
	}
	return []core.GitStagedRepository{repository}
}

// noRepositoryStaged is the answer of lithe/host/git/stagedChanges outside a repository. Its token
// is well formed and never the token of a repository.
var noRepositoryStaged = json.RawMessage(`{"repositories":[],"token":"` + strings.Repeat("0", 64) + `"}`)

// StagedChanges answers lithe/host/git/stagedChanges for the project's own commit area.
func (w pluginWorkbench) StagedChanges(ctx context.Context, root string, maximumCharacters int) (json.RawMessage, error) {
	kernel, ok := w.app.kernel.(stagedChangesKernel)
	if !ok {
		return nil, hostError(pluginservice.CodeUnavailable, "This window cannot read staged changes.")
	}
	selection, err := onWindow(w.app, ctx, func(a *App) ([]core.GitStagedRepository, error) {
		p, err := a.localProjectAt(root)
		if err != nil {
			return nil, err
		}
		switch {
		case p.git.err != nil:
			return nil, hostError(pluginservice.CodeFailed, "Git cannot read the workspace's repository.")
		case p.git.loaded && !p.git.isRepository():
			return nil, nil
		case !p.git.loaded || !p.listsReady():
			return nil, hostError(pluginservice.CodeUnavailable, "The staged changes are still being read.")
		}
		return p.stagedSelection(), nil
	})
	if err != nil {
		return nil, err
	}
	if selection == nil {
		return noRepositoryStaged, nil
	}
	return kernel.GitStagedChanges(ctx, selection, maximumCharacters)
}

// commitActionsOf are the plugins' commit actions p's commit area offers. A project plugins cannot
// work in, such as a remote one or one in safe mode, has none.
func (a *App) commitActionsOf(p *project) []pluginservice.CommitAction {
	if len(a.pluginCommitActions) == 0 || a.plugins == nil {
		return nil
	}
	if _, ok := a.plugins.Contexts.ByPath(p.root); !ok {
		return nil
	}
	return a.pluginCommitActions
}

// lacksStagedChanges reports that action needs staged changes and p has none.
func (p *project) lacksStagedChanges(action *pluginservice.CommitAction) bool {
	return action.NeedsStagedChanges && p.activeStagedCount() == 0
}

// canRunCommitAction reports that the button of action may start it.
func (a *App) canRunCommitAction(p *project, action *pluginservice.CommitAction) bool {
	c := &p.commit
	return c.action.run == nil && !c.ai.running && !c.busy && c.review == nil && p.git.isRepository() &&
		p.listsReady() && !p.lacksStagedChanges(action)
}

// runCommitAction calls the function of action and offers the message it answers with.
func (a *App) runCommitAction(p *project, action pluginservice.CommitAction) {
	c := &p.commit
	if !a.canRunCommitAction(p, &action) {
		return
	}
	a.performed("plugin.commitAction", surfaceButton)
	ctx, cancel := context.WithCancel(a.operationContext(p.ctx))
	run := &commitActionRun{action: action, cancel: cancel}
	c.action.run = run
	plugins, root, message, language := a.plugins, p.root, c.editor.CommittedString(), a.language().Code()
	a.background(p, 0, func(context.Context) func(*App) {
		defer cancel()
		result, err := plugins.RunCommitAction(ctx, action, root, message, language)
		return func(a *App) {
			if c.action.run != run {
				return
			}
			if err != nil {
				c.action.run = nil
				a.commitActionFailed(action.Title, err)
				return
			}
			offer := commitMessageOffer{title: action.Title, message: result.Message, token: result.Token}
			a.whileStaged(p, offer, func(a *App) {
				if c.action.run != run {
					return
				}
				c.action.run = nil
				a.offerCommitMessage(p, offer)
			}, func(a *App) {
				if c.action.run == run {
					c.action.run = nil
				}
			})
		}
	})
}

// commitActionFailed shows why an action wrote no message. The words of a function that failed are
// the plugin's own, for the user.
func (a *App) commitActionFailed(title string, err error) {
	// log-exempt: 用户取消：取消的动作不是失败。
	if errors.Is(err, context.Canceled) {
		return
	}
	a.operationFailed("plugin_commit_action", err)
	reason := err.Error()
	var function *pluginservice.FunctionError
	if errors.As(err, &function) && strings.TrimSpace(function.Message) != "" {
		reason = strings.TrimSpace(function.Message)
	}
	a.notifyError(i18n.SharedFormat(a.language(), "desktop.commitAction.failed", map[string]string{"title": title, "reason": reason}))
}

// whileStaged calls apply when the staged changes offer was written for are still what the commit
// would take, and otherwise tells the user and calls dropped, which may be nil. An offer without a
// token depends on none and applies at once.
func (a *App) whileStaged(p *project, offer commitMessageOffer, apply, dropped func(*App)) {
	if offer.token == "" {
		apply(a)
		return
	}
	selection := p.stagedSelection()
	kernel, ok := a.kernel.(stagedChangesKernel)
	a.background(p, gitTimeout, func(ctx context.Context) func(*App) {
		current, err := false, errors.New("this window cannot read staged changes")
		if ok {
			current, err = kernel.GitStagedChangesCurrent(ctx, selection, offer.token)
		}
		return func(a *App) {
			if err == nil && current {
				apply(a)
				return
			}
			if err != nil {
				a.commitActionFailed(offer.title, err)
			} else {
				a.operationRejected("plugin_commit_action", "stale")
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.commitAction.stale", map[string]string{"title": offer.title}))
			}
			if dropped != nil {
				dropped(a)
			}
		}
	})
}

// offerCommitMessage puts the message in an empty field, and asks before it replaces what the user
// typed. An action that wrote none, or the text that is already there, changes nothing.
func (a *App) offerCommitMessage(p *project, offer commitMessageOffer) {
	c := &p.commit
	switch c.message() {
	case strings.TrimSpace(offer.message):
	case "":
		c.setMessage(offer.message)
	default:
		if offer.message != "" {
			c.action.offer = &offer
		}
	}
}

// settleCommitOffer takes the user's answer to the replacement they were asked about. The staged
// changes are checked once more, and text typed while they were stays.
func (a *App) settleCommitOffer(p *project, replace bool) {
	c := &p.commit
	offer := c.action.offer
	c.action.offer = nil
	if offer == nil || !replace {
		return
	}
	typed := c.message()
	a.whileStaged(p, *offer, func(a *App) {
		if c.message() == typed {
			c.setMessage(offer.message)
		}
	}, nil)
}
