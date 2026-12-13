package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/ui"
)

// drawGenerateCommitButton declares the commit area's "generate message" button, which turns
// into "cancel" while a generation runs.
func (a *App) drawGenerateCommitButton(p *project) {
	t := a.text.AI.Commit
	if p.commit.ai.running {
		// The spinner shows the generation is still working, as the macOS client's progress
		// indicator does in place of its icon; Cancel stops it.
		ui.Part("aiRunning")
		ui.Row().Items(ui.Center).Gap(4).Children(func() {
			ui.Spinner()
			ui.Part("ai")
			if ui.Button(t.Cancel).Ghost().Clicked() {
				ui.After(func() { a.cancelCommitGeneration(p) })
			}
		})
		return
	}
	ui.Part("ai")
	if _, clicked := a.gitToolButton(t.Generate, icons.Sparkles, false, !a.canGenerateCommit(p)); clicked {
		ui.After(func() { a.generateCommitMessage(p) })
	}
}

// drawGeneratedMessageConfirm declares the question asked before a generated message replaces
// the text already typed.
func (a *App) drawGeneratedMessageConfirm(p *project) {
	if !p.commit.ai.hasPending {
		return
	}
	t := a.text.AI.Commit
	open := true
	closed := ui.Modal(&open, t.ReplaceTitle, ui.ModalSpec{Description: t.ReplaceBody, Width: 420}, func() {
		ui.Paragraph(firstLine(p.commit.ai.pending), 2)
	}, func() {
		if ui.Button(t.Keep).Outline().Clicked() {
			ui.After(func() { a.confirmGeneratedMessage(p, false) })
		}
		if ui.Button(t.Replace).Primary().Clicked() {
			ui.After(func() { a.confirmGeneratedMessage(p, true) })
		}
	})
	if closed {
		ui.After(func() { a.confirmGeneratedMessage(p, false) })
	}
}
