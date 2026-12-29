package workbench

import (
	"context"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// This file creates and deletes tags from the branch popup (matrix id git-branches-remotes):
// a New Tag action that tags HEAD, optionally with an annotation, and a Delete item on a tag's
// menu. Both run through the branch writes, so the popup's references and the log are read
// again afterwards. The dialogs are declared in branch_view.go's dialog switch.

// beginCreateTag opens the dialog that creates a tag on HEAD; beginTagAt puts it on another
// commit.
func (a *App) beginCreateTag(p *project) {
	a.leaveBranches()
	b := &a.branch
	b.dialog, b.target, b.annotated = branchDialogTag, headReference, false
	b.name.SetText("")
	b.tagMessage.SetText("")
}

// beginDeleteTag opens the dialog that confirms deleting the tag r.
func (a *App) beginDeleteTag(r core.GitReference) {
	a.leaveBranches()
	b := &a.branch
	b.dialog, b.target = branchDialogTagDelete, r
}

// drawTagDialog declares the dialog that creates a tag: its name, an annotation when the
// annotated choice is on, and the commit it is put on.
func (a *App) drawTagDialog(p *project) {
	b := &a.branch
	lang := a.language()
	name := strings.TrimSpace(b.name.Text())
	ready := !b.busy && name != ""
	submitted := false
	description := i18n.Shared(lang, "desktop.tags.createFrom")
	if b.target.FullName != headReference.FullName {
		description = i18n.SharedFormat(lang, "desktop.tags.createAt", map[string]string{"hash": b.target.ShortName})
	}
	a.branchDialogOf(i18n.Shared(lang, "desktop.tags.createTitle"), description, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			submitted = ui.TextField(&b.name, i18n.Shared(lang, "desktop.tags.name"), i18n.Shared(lang, "desktop.tags.name")).FillWidth().Disabled(b.busy).Submitted()
			ui.Checkbox(&b.annotated, i18n.Shared(lang, "desktop.tags.annotated")).Disabled(b.busy)
			if b.annotated {
				ui.TextField(&b.tagMessage, i18n.Shared(lang, "desktop.tags.message"), i18n.Shared(lang, "desktop.tags.message")).FillWidth().Disabled(b.busy)
			}
		})
	}, func() {
		if ui.Button(a.text.Branch.Cancel).Outline().Disabled(b.busy).Clicked() {
			ui.After(a.cancelBranchDialog)
		}
		if ui.Button(i18n.Shared(lang, "desktop.tags.create")).Primary().Disabled(!ready).Clicked() {
			ui.After(func() { a.submitTag(p) })
		}
	})
	if submitted && ready {
		ui.After(func() { a.submitTag(p) })
	}
}

// drawTagDeleteDialog declares the dialog that confirms deleting the tag of the popup.
func (a *App) drawTagDeleteDialog(p *project) {
	b := &a.branch
	lang := a.language()
	var body func()
	if tag, ok := b.tags[b.target.ShortName]; ok {
		lines := a.tagDetailLines(tag)
		body = func() {
			ui.Part("tag-details")
			ui.Column().FillWidth().Gap(4).Pad(8).Radius(a.theme.Metrics.RadiusItem()).Background(a.colors.Hover).Children(func() {
				for i, line := range lines {
					color := a.colors.Subtle
					if i == 0 {
						color = a.colors.Text
					}
					ui.Paragraph(line, 3).FontSize(a.theme.Metrics.FontSizeS).Color(color)
				}
			})
		}
	}
	a.branchDialogOf(i18n.Shared(lang, "desktop.tags.deleteTitle"), i18n.SharedFormat(lang, "desktop.tags.deletePrompt", map[string]string{"name": b.target.ShortName}), body, func() {
		if ui.Button(a.text.Branch.Cancel).Outline().Disabled(b.busy).Clicked() {
			ui.After(a.cancelBranchDialog)
		}
		if ui.Button(i18n.Shared(lang, "desktop.tags.delete")).Danger().Disabled(b.busy).Clicked() {
			ui.After(func() { a.confirmDeleteTag(p) })
		}
	})
}

// submitTag creates the tag the open dialog names on the commit it was opened on: HEAD, or
// the commit of the log's menu.
func (a *App) submitTag(p *project) {
	b := &a.branch
	name := strings.TrimSpace(b.name.Text())
	if b.busy || name == "" {
		return
	}
	revision := b.target.FullName
	if revision == "" {
		revision = headReference.FullName
	}
	message := ""
	if b.annotated {
		message = strings.TrimSpace(b.tagMessage.Text())
	}
	a.performed("git.tag.create", surfaceButton)
	a.runBranchWrite(p, "git_tag_create", func(reason string) string {
		return i18n.SharedFormat(a.language(), "desktop.tags.failed", map[string]string{"reason": reason})
	},
		func(ctx context.Context, kernel Kernel, root string) error {
			return kernel.GitCreateTag(ctx, root, name, revision, message)
		},
		func(a *App, status core.GitStatus) {
			a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.tags.created", map[string]string{"name": name}))
		})
}

// confirmDeleteTag deletes the tag the delete dialog names.
func (a *App) confirmDeleteTag(p *project) {
	b := &a.branch
	if b.busy {
		return
	}
	tag := b.target
	name := tag.ShortName
	root := a.branchRoot(p)
	prefs, now := a.store, a.now()
	orgKey := branchOrgRepoKey(p, root)
	orgSeq := nextBranchOrgSeq()
	var orgLoadErr, orgSaveErr error
	a.performed("git.tag.delete", surfaceButton)
	a.runBranchWriteWithFinally(p, branchOperationTimeout, "git_tag_delete", func(reason string) string {
		return i18n.SharedFormat(a.language(), "desktop.tags.deleteFailed", map[string]string{"reason": reason})
	},
		func(ctx context.Context, kernel Kernel, root string) error {
			if err := kernel.GitDeleteTag(ctx, root, name); err != nil {
				return err
			}
			if prefs != nil && orgKey != "" && tag.FullName != "" {
				orgLoadErr, orgSaveErr = pruneBranchOrganizationFavorites(ctx, prefs, orgKey, []string{tag.FullName}, now, orgSeq)
			}
			return nil
		},
		func(a *App, status core.GitStatus) {
			delete(a.branch.tags, name)
			if p != nil && root == p.logRepositoryRoot() {
				delete(p.log.tags, name)
			}
			a.applyBranchFavoritesPruned(p, root, []string{tag.FullName})
			a.dropLogReference(p, root, tag.FullName)
			a.notifySuccess(i18n.SharedFormat(a.language(), "desktop.tags.deleted", map[string]string{"name": name}))
		},
		func(a *App) {
			a.logBranchOrgErrors(orgLoadErr, orgSaveErr)
		})
}
