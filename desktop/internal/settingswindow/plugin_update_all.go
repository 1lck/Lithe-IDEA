package settingswindow

import (
	"context"
	"strconv"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type updateAllItem struct {
	plugin         core.MarketplacePlugin
	currentVersion string
}

type updateAllPhase uint8

const (
	updateAllConfirm updateAllPhase = iota
	updateAllRunning
	updateAllDone
)

type updateAllResultKind uint8

const (
	updateAllResultUpdated updateAllResultKind = iota
	updateAllResultSkipped
	updateAllResultFailed
)

type updateAllResult struct {
	item    updateAllItem
	kind    updateAllResultKind
	failure *pluginInstallFailure
}

type updateAllStepOutcome uint32

const (
	updateAllStepPending updateAllStepOutcome = iota
	updateAllStepSucceeded
	updateAllStepFailed
	updateAllStepSkipped
)

type pluginUpdateAllStep struct {
	cancel     context.CancelFunc
	decision   chan bool
	progress   atomic.Pointer[pluginInstallProgress]
	review     atomic.Pointer[pluginInstallReview]
	failure    atomic.Pointer[pluginInstallFailure]
	committing atomic.Bool
	outcome    atomic.Uint32
	expanded   bool
	details    ui.ListState
}

type pluginUpdateAllDialog struct {
	items   []updateAllItem
	results []updateAllResult
	index   int
	phase   updateAllPhase
	open    bool
	list    ui.ListState
	step    *pluginUpdateAllStep
}

func (w *window) startMarketplaceUpdateAll(items []updateAllItem) {
	w.dismissPluginInstall()
	if len(items) == 0 {
		return
	}
	copied := append([]updateAllItem(nil), items...)
	w.updateAll = &pluginUpdateAllDialog{
		items:   copied,
		results: make([]updateAllResult, len(copied)),
		phase:   updateAllConfirm,
		open:    true,
	}
}

func (w *window) dismissUpdateAll() {
	batch := w.updateAll
	if batch == nil {
		return
	}
	if batch.step != nil && batch.step.cancel != nil {
		batch.step.cancel()
	}
	w.updateAll = nil
}

func (w *window) startNextUpdateAll() {
	batch := w.updateAll
	if batch == nil || batch.index >= len(batch.items) || w.ctrl.opts.InstallPlugin == nil {
		return
	}
	item := batch.items[batch.index]
	ctx, cancel := context.WithCancel(context.Background())
	step := &pluginUpdateAllStep{
		cancel:   cancel,
		decision: make(chan bool, 1),
	}
	batch.step = step
	feedback := PluginInstallFeedback{
		Context:                ctx,
		ReuseInstalledApproval: true,
		Batch:                  true,
		Progress: func(progress marketplace.ArchiveProgress) {
			step.progress.Store(&pluginInstallProgress{ArchiveProgress: progress})
			w.inv.Invalidate()
		},
		Preparing: func() {
			step.progress.Store(&pluginInstallProgress{preparing: true})
			w.inv.Invalidate()
		},
		RuntimeProgress: func(progress pluginruntime.Progress) {
			step.progress.Store(&pluginInstallProgress{runtime: &progress})
			w.inv.Invalidate()
		},
		Review: func(version string, review plugintrust.Review, reused bool) bool {
			if ctx.Err() != nil {
				return false
			}
			if reused {
				step.committing.Store(true)
				w.inv.Invalidate()
				return true
			}
			programs := make([]string, len(review.Programs))
			for index, program := range review.Programs {
				programs[index] = plugintrust.CompactProgram(program)
			}
			step.review.Store(&pluginInstallReview{version, review.Permissions, programs})
			w.inv.Invalidate()
			select {
			case approved := <-step.decision:
				if approved {
					step.committing.Store(true)
					w.inv.Invalidate()
					return true
				}
				step.outcome.Store(uint32(updateAllStepSkipped))
				w.inv.Invalidate()
				return false
			case <-ctx.Done():
				// Closing Settings after clicking Install must not revoke approval.
				select {
				case approved := <-step.decision:
					return approved
				default:
					return false
				}
			}
		},
		Failure: func(err error) {
			step.failure.Store(&pluginInstallFailure{err})
			w.inv.Invalidate()
		},
		Finish: func(failed bool) {
			outcome := updateAllStepSucceeded
			if failed {
				outcome = updateAllStepFailed
			}
			step.outcome.Store(uint32(outcome))
			w.inv.Invalidate()
		},
	}
	w.ctrl.opts.InstallPlugin(item.plugin, feedback)
}

func (w *window) wakeUpdateAll() {
	batch := w.updateAll
	if batch == nil || batch.phase != updateAllRunning || batch.step == nil {
		return
	}
	if updateAllStepOutcome(batch.step.outcome.Load()) != updateAllStepPending {
		w.advanceUpdateAll()
	}
}

func (w *window) advanceUpdateAll() {
	batch := w.updateAll
	if batch == nil || batch.step == nil || batch.index >= len(batch.items) {
		return
	}
	step := batch.step
	outcome := updateAllStepOutcome(step.outcome.Load())
	if outcome == updateAllStepPending {
		return
	}
	result := updateAllResult{item: batch.items[batch.index]}
	switch outcome {
	case updateAllStepSucceeded:
		result.kind = updateAllResultUpdated
	case updateAllStepSkipped:
		result.kind = updateAllResultSkipped
	case updateAllStepFailed:
		result.kind = updateAllResultFailed
		result.failure = step.failure.Load()
	}
	batch.results[batch.index] = result
	if step.cancel != nil {
		step.cancel()
	}
	batch.step = nil
	batch.index++
	if batch.index < len(batch.items) {
		w.startNextUpdateAll()
		return
	}
	batch.phase = updateAllDone
}

func (w *window) pluginUpdateAllModal() {
	batch := w.updateAll
	if batch == nil {
		return
	}
	language := w.marketLanguage()
	switch batch.phase {
	case updateAllConfirm:
		w.pluginUpdateAllConfirmModal(language, batch)
	case updateAllRunning:
		w.pluginUpdateAllRunningModal(language, batch)
	case updateAllDone:
		w.pluginUpdateAllDoneModal(language, batch)
	}
}

func (w *window) pluginUpdateAllConfirmModal(language i18n.Language, batch *pluginUpdateAllDialog) {
	title := i18n.Shared(language, "desktop.marketplace.updateAllTitle")
	cancelled, started := false, false
	ui.Part("update-all-confirm")
	closed := ui.Modal(&batch.open, title, ui.ModalSpec{Width: 620}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			prompt := i18n.SharedFormat(language, "desktop.marketplace.updateAllPrompt", map[string]string{
				"count": strconv.Itoa(len(batch.items)),
			})
			ui.Wrap(prompt)
			batch.list.Label = func(index int) string {
				item := batch.items[index]
				return item.plugin.Name + " " + item.currentVersion + " -> " + offeredVersion(item.plugin)
			}
			ui.List(&batch.list, len(batch.items), func(row ui.ListRow) {
				item := batch.items[row.Index]
				row.Element.FillWidth().PadY(5).PadRight(12).Gap(10).Items(ui.Center).Children(func() {
					ui.Text(item.plugin.Name).FontSize(13).Weight(gfx.WeightMedium).Color(w.pal.text).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
					ui.Text(item.currentVersion + " → " + offeredVersion(item.plugin)).Mono().FontSize(11).Color(w.pal.muted).Shrink(0)
				})
			}).Scrollbars().Label(title).FillWidth().MaxHeight(180)
		})
	}, func() {
		cancelled = ui.Button(i18n.Shared(language, "desktop.marketplace.cancel")).Outline().Clicked()
		started = ui.Button(i18n.Shared(language, "desktop.marketplace.updateAllStart")).Primary().AutoFocus().Clicked()
	})
	switch {
	case started:
		ui.After(func() {
			if w.updateAll == batch && batch.phase == updateAllConfirm {
				batch.phase = updateAllRunning
				batch.index = 0
				w.startNextUpdateAll()
			}
		})
	case closed || cancelled:
		ui.After(w.dismissUpdateAll)
	}
}

func (w *window) pluginUpdateAllRunningModal(language i18n.Language, batch *pluginUpdateAllDialog) {
	step := batch.step
	if step == nil || batch.index >= len(batch.items) || !batch.open {
		return
	}
	item := batch.items[batch.index]
	progress := step.progress.Load()
	review := step.review.Load()
	committing := step.committing.Load()
	preparingRuntime := progress != nil && progress.runtime != nil
	locked := committing && !preparingRuntime

	version := offeredVersion(item.plugin)
	if review != nil && review.version != "" {
		version = review.version
	}
	description := i18n.SharedFormat(language, "desktop.marketplace.updateAllProgress", map[string]string{
		"name":    item.plugin.Name,
		"version": version,
		"current": strconv.Itoa(batch.index + 1),
		"total":   strconv.Itoa(len(batch.items)),
	})

	title := i18n.Shared(language, "desktop.marketplace.downloadTitle")
	if review != nil && !committing {
		title = i18n.Shared(language, "desktop.marketplace.reviewTitle")
	} else if committing {
		title = i18n.Shared(language, "desktop.marketplace.installTitle")
	}

	confirmed, skipped, cancelledAll := false, false, false
	ui.Part("update-all-running")
	open := true
	closed := ui.Modal(&open, title,
		ui.ModalSpec{Width: 620, Description: description, NoClose: locked}, func() {
			ui.Column().FillWidth().Gap(8).Children(func() {
				if review != nil && !committing {
					renderPluginInstallReviewConsent(language, &step.expanded, &step.details, review)
				} else {
					renderPluginInstallProgress(language, progress, committing, true)
				}
			})
		}, func() {
			if locked {
				return
			}
			cancelledAll = ui.Button(i18n.Shared(language, "desktop.marketplace.updateAllCancelAll")).Outline().Clicked()
			if review != nil && !committing {
				skipped = ui.Button(i18n.Shared(language, "desktop.marketplace.updateAllSkip")).Outline().Clicked()
				confirmed = ui.Button(i18n.Shared(language, "desktop.marketplace.confirmInstall")).Primary().AutoFocus().Clicked()
			}
		})

	switch {
	case confirmed:
		ui.After(func() {
			if w.updateAll == batch && batch.step == step {
				select {
				case step.decision <- true:
				default:
				}
			}
		})
	case skipped:
		ui.After(func() {
			if w.updateAll == batch && batch.step == step {
				select {
				case step.decision <- false:
				default:
				}
			}
		})
	case (closed || cancelledAll) && !locked:
		ui.After(w.dismissUpdateAll)
	}
}

func (w *window) pluginUpdateAllDoneModal(language i18n.Language, batch *pluginUpdateAllDialog) {
	updated, skipped, failed := 0, 0, 0
	var failedItems []updateAllItem
	for _, result := range batch.results {
		switch result.kind {
		case updateAllResultUpdated:
			updated++
		case updateAllResultSkipped:
			skipped++
		case updateAllResultFailed:
			failed++
			failedItems = append(failedItems, result.item)
		}
	}

	title := i18n.Shared(language, "desktop.marketplace.updateAllComplete")
	if skipped > 0 || failed > 0 {
		title = i18n.Shared(language, "desktop.marketplace.updateAllFinished")
	}

	done, retried := false, false
	ui.Part("update-all-done")
	closed := ui.Modal(&batch.open, title, ui.ModalSpec{Width: 620}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			summary := i18n.SharedFormat(language, "desktop.marketplace.updateAllSummary", map[string]string{
				"updated": strconv.Itoa(updated),
				"skipped": strconv.Itoa(skipped),
				"failed":  strconv.Itoa(failed),
			})
			ui.Text(summary).FontSize(13).Weight(gfx.WeightMedium).Color(w.pal.text)
			batch.list.Label = func(index int) string {
				result := batch.results[index]
				return result.item.plugin.Name + " " + offeredVersion(result.item.plugin)
			}
			ui.List(&batch.list, len(batch.results), func(row ui.ListRow) {
				result := batch.results[row.Index]
				row.Element.FillWidth().PadY(5).PadRight(12).Children(func() {
					ui.Column().FillWidth().Gap(3).Children(func() {
						ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
							ui.Text(result.item.plugin.Name).FontSize(13).Weight(gfx.WeightMedium).Color(w.pal.text).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
							ui.Text(offeredVersion(result.item.plugin)).Mono().FontSize(11).Color(w.pal.muted).Shrink(0)
							status, color := updateAllStatusText(language, w.pal, result.kind)
							ui.Text(status).FontSize(12).Weight(gfx.WeightMedium).Color(color).Shrink(0)
						})
						if result.kind == updateAllResultFailed {
							ui.Wrap(pluginInstallFailureText(language, result.failure)).FontSize(11).Color(w.pal.danger)
						}
					})
				})
			}).Scrollbars().Label(title).FillWidth().MaxHeight(200)
		})
	}, func() {
		if len(failedItems) > 0 {
			done = ui.Button(i18n.Shared(language, "ui.close")).Outline().Clicked()
			retried = ui.Button(i18n.Shared(language, "desktop.marketplace.updateAllRetryFailed")).Primary().AutoFocus().Clicked()
			return
		}
		done = ui.Button(i18n.Shared(language, "ui.done")).Primary().AutoFocus().Clicked()
	})

	switch {
	case retried && len(failedItems) > 0:
		ui.After(func() {
			if w.updateAll == batch {
				w.updateAll = &pluginUpdateAllDialog{
					items:   failedItems,
					results: make([]updateAllResult, len(failedItems)),
					phase:   updateAllRunning,
					open:    true,
				}
				w.startNextUpdateAll()
			}
		})
	case closed || done:
		ui.After(w.dismissUpdateAll)
	}
}

func updateAllStatusText(language i18n.Language, pal palette, kind updateAllResultKind) (string, gfx.Color) {
	switch kind {
	case updateAllResultUpdated:
		return i18n.Shared(language, "desktop.marketplace.updateAllStatusUpdated"), pal.success
	case updateAllResultSkipped:
		return i18n.Shared(language, "desktop.marketplace.updateAllStatusSkipped"), pal.muted
	default:
		return i18n.Shared(language, "desktop.marketplace.updateAllStatusFailed"), pal.danger
	}
}
