package settingswindow

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/vivaui/viva/ui"
)

// PluginInstallFeedback is tied to the settings window that started the request.
type PluginInstallFeedback struct {
	// Context bounds the active install or review flow.
	Context context.Context
	// ReuseInstalledApproval allows a marketplace update from the same index URL
	// whose permissions and program declarations match the currently installed
	// version's approval to reuse that approval without prompting again.
	ReuseInstalledApproval bool
	// Batch identifies the Update All action independently of the approval policy.
	Batch bool
	// Progress and Preparing publish transport progress and the local I/O stage.
	Progress  func(marketplace.ArchiveProgress)
	Preparing func()
	// RuntimeProgress keeps dependency preparation inside the installation's cancellable flow.
	RuntimeProgress func(pluginruntime.Progress)
	// Review accepts a verified reusable approval, or publishes the complete
	// review and waits for the user's decision.
	Review func(version string, review plugintrust.Review, reused bool) bool
	// Finish publishes the outcome after preparation or installation.
	Finish func(failed bool)
	// Failure supplies a native I/O error for localized recovery guidance.
	Failure func(error)
}

type pluginInstallReview struct {
	version     string
	permissions []string
	programs    []string
	native      bool
}

func newPluginInstallReview(version string, review plugintrust.Review) *pluginInstallReview {
	result := &pluginInstallReview{version: version, permissions: review.Permissions}
	for _, program := range review.Programs {
		if library, digest, native := plugintrust.NativeProgram(program); native {
			result.native = true
			result.programs = append(result.programs, library+" · SHA-256: "+digest)
		} else {
			result.programs = append(result.programs, plugintrust.CompactProgram(program))
		}
	}
	return result
}

type pluginInstallProgress struct {
	marketplace.ArchiveProgress
	preparing bool
	runtime   *pluginruntime.Progress
}

type pluginInstallFailure struct{ err error }

type pluginInstallOutcome uint32

const (
	pluginInstallPending pluginInstallOutcome = iota
	pluginInstallSucceeded
	pluginInstallFailed
)

const pluginReviewMaxDetailsHeight = 210

type pluginInstallDialog struct {
	bundled     bool
	name        string
	version     string
	marketplace bool
	// unreviewed says the plugin was listed automatically, so every step that asks warns.
	unreviewed bool
	// background updates run without a modal unless the new package needs authorization.
	background bool
	download   func()
	retry      func()
	failure    atomic.Pointer[pluginInstallFailure]
	expanded   bool
	open       bool
	cancel     context.CancelFunc
	approved   chan struct{}
	review     atomic.Pointer[pluginInstallReview]
	progress   atomic.Pointer[pluginInstallProgress]
	outcome    atomic.Uint32
	details    ui.ListState
}

func (w *window) startMarketplaceInstall(plugin core.MarketplacePlugin) {
	feedback := w.startPluginInstall(plugin.Name, !plugin.Bundled)
	w.install.version = plugin.Availability.Version
	w.install.unreviewed = plugin.Unreviewed
	if plugin.Bundled {
		w.install.bundled = true
		w.install.retry = func() { w.startMarketplaceInstall(plugin) }
		w.ctrl.opts.InstallPlugin(plugin, feedback)
		return
	}
	w.install.download = func() { w.ctrl.opts.InstallPlugin(plugin, feedback) }
	w.install.retry = func() {
		w.startMarketplaceInstall(plugin)
		start := w.install.download
		w.install.download = nil
		start()
	}
}

// startMarketplaceUpdate starts a marketplace update in the background. An update whose
// permissions and program declarations match the installed approval installs silently;
// one that needs authorization presents the review modal when verification completes.
func (w *window) startMarketplaceUpdate(plugin core.MarketplacePlugin) {
	feedback := w.startPluginInstallWithMode(plugin.Name, true, true)
	w.install.version = plugin.Availability.Version
	w.install.unreviewed = plugin.Unreviewed
	w.install.retry = func() { w.startMarketplaceUpdate(plugin) }
	w.ctrl.opts.InstallPlugin(plugin, feedback)
}

func (w *window) startPluginInstall(name string, fromMarketplace bool) PluginInstallFeedback {
	return w.startPluginInstallWithMode(name, fromMarketplace, false)
}

func (w *window) startPluginInstallWithMode(name string, fromMarketplace, background bool) PluginInstallFeedback {
	w.dismissPluginInstall()
	ctx, cancel := context.WithCancel(context.Background())
	dialog := &pluginInstallDialog{
		name: name, marketplace: fromMarketplace, background: background,
		open: !background, cancel: cancel, approved: make(chan struct{}),
	}
	w.install = dialog
	return PluginInstallFeedback{
		Context:                ctx,
		ReuseInstalledApproval: background,
		Progress: func(progress marketplace.ArchiveProgress) {
			dialog.progress.Store(&pluginInstallProgress{ArchiveProgress: progress})
			if !dialog.background {
				w.inv.Invalidate()
			}
		},
		Preparing: func() {
			dialog.progress.Store(&pluginInstallProgress{preparing: true})
			if !dialog.background {
				w.inv.Invalidate()
			}
		},
		RuntimeProgress: func(progress pluginruntime.Progress) {
			dialog.progress.Store(&pluginInstallProgress{runtime: &progress})
			if !dialog.background {
				w.inv.Invalidate()
			}
		},
		Review: func(version string, review plugintrust.Review, reused bool) bool {
			if ctx.Err() != nil {
				return false
			}
			if fromMarketplace && reused {
				if !dialog.background {
					close(dialog.approved)
					w.inv.Invalidate()
				}
				return true
			}
			dialog.review.Store(newPluginInstallReview(version, review))
			w.inv.Invalidate()
			select {
			case <-dialog.approved:
				return true
			case <-ctx.Done():
				// Closing Settings after clicking Install must not revoke approval.
				select {
				case <-dialog.approved:
					return true
				default:
					return false
				}
			}
		},
		Failure: func(err error) { dialog.failure.Store(&pluginInstallFailure{err}); w.inv.Invalidate() },
		Finish: func(failed bool) {
			outcome := pluginInstallSucceeded
			if failed {
				outcome = pluginInstallFailed
			}
			dialog.outcome.Store(uint32(outcome))
			w.inv.Invalidate()
		},
	}
}

func (w *window) dismissPluginInstall() {
	if dialog := w.install; dialog != nil {
		dialog.cancel()
		w.install = nil
	}
	w.dismissUpdateAll()
}

func (w *window) pluginInstallModal() {
	dialog := w.install
	if dialog == nil {
		return
	}
	language := w.marketLanguage()
	var committing bool
	select {
	case <-dialog.approved:
		committing = true
	default:
	}
	outcome := pluginInstallOutcome(dialog.outcome.Load())
	if dialog.background {
		switch outcome {
		case pluginInstallSucceeded:
			dialog.cancel()
			w.install = nil
			w.inv.Invalidate()
			return
		case pluginInstallFailed:
			dialog.open = true
		default:
			review := dialog.review.Load()
			if review == nil || committing {
				return
			}
			dialog.open = true
		}
	}
	progress := dialog.progress.Load()
	preparingRuntime := progress != nil && progress.runtime != nil
	if !dialog.open {
		return
	}
	locked := outcome == pluginInstallPending && committing && !preparingRuntime

	review := dialog.review.Load()
	description := dialog.name
	version := dialog.version
	if review != nil {
		version = review.version
	}
	if version != "" {
		description += " · " + version
	}
	confirmed, cancelled, downloadConfirmed, retried := false, false, false, false
	title := i18n.Shared(language, "desktop.marketplace.reviewTitle")
	if dialog.marketplace && review == nil && !committing && outcome != pluginInstallFailed {
		title = i18n.Shared(language, "desktop.marketplace.downloadTitle")
	}
	if committing {
		title = i18n.Shared(language, "desktop.marketplace.installTitle")
	}
	if outcome == pluginInstallSucceeded {
		title = i18n.Shared(language, "desktop.marketplace.installComplete")
	}
	if outcome == pluginInstallFailed {
		title = i18n.Shared(language, "desktop.marketplace.installFailed")
	}
	open := true
	closed := ui.Modal(&open, title,
		ui.ModalSpec{Width: 620, Description: description, NoClose: locked}, func() {
			ui.Column().FillWidth().Gap(8).Children(func() {
				switch {
				case outcome == pluginInstallSucceeded:
					ui.Wrap(i18n.Shared(language, "desktop.marketplace.installCompleteHelp"))
				case dialog.download != nil:
					unreviewedInstallNotice(language, w.regionPalette(), dialog.unreviewed)
					ui.Wrap(i18n.Shared(language, "desktop.marketplace.downloadPrompt"))
				case outcome == pluginInstallFailed && dialog.bundled:
					ui.Wrap(i18n.Shared(language, "desktop.marketplace.localInstallFailure")).Color(w.pal.danger)
				case outcome == pluginInstallFailed:
					ui.Wrap(pluginInstallFailureText(language, dialog.failure.Load())).Color(w.pal.danger)
					if preparingRuntime {
						ui.Wrap(i18n.Shared(language, "desktop.marketplace.runtimeFailureHelp"))
					}
				case review != nil && !committing:
					unreviewedInstallNotice(language, w.regionPalette(), dialog.unreviewed)
					renderPluginInstallReviewConsent(language, w.regionPalette(), &dialog.expanded, &dialog.details, review)
				default:
					renderPluginInstallProgress(language, progress, committing, dialog.marketplace)
				}
			})
		}, func() {
			if outcome == pluginInstallSucceeded {
				cancelled = ui.Button(i18n.Shared(language, "ui.done")).Primary().Clicked()
				return
			}
			if outcome == pluginInstallFailed {
				cancelled = ui.Button(i18n.Shared(language, "ui.close")).Outline().Clicked()
				retried = ui.Button(i18n.Shared(language, "ui.retry")).Primary().Disabled(dialog.retry == nil).Clicked()
				return
			}
			if locked {
				return
			}
			cancelled = ui.Button(i18n.Shared(language, "desktop.marketplace.cancel")).Outline().Clicked()
			if dialog.download != nil {
				downloadConfirmed = ui.Button(i18n.Shared(language, "native.download")).Primary().AutoFocus().Clicked()
			} else if review != nil && !committing {
				// A review arriving while typing on another page must not focus approval.
				button := ui.Button(i18n.Shared(language, "desktop.marketplace.confirmInstall")).Primary()
				if !dialog.background {
					button = button.AutoFocus()
				}
				confirmed = button.Clicked()
			}
		})
	switch {
	case retried:
		ui.After(func() {
			if w.install == dialog && dialog.retry != nil {
				dialog.retry()
			}
		})
	case downloadConfirmed && !locked:
		ui.After(func() {
			if w.install == dialog && dialog.download != nil {
				start := dialog.download
				dialog.download = nil
				start()
			}
		})
	case confirmed && !locked:
		ui.After(func() {
			if w.install == dialog {
				close(dialog.approved)
				if dialog.background {
					dialog.open = false
				}
			}
		})
	case (closed || cancelled) && !locked:
		ui.After(w.dismissPluginInstall)
	}
}

func renderPluginInstallProgress(language i18n.Language, progress *pluginInstallProgress, committing, fromMarketplace bool) {
	label := i18n.Shared(language, "native.loading")
	determinate := false
	var fraction float32
	switch {
	case progress != nil && progress.runtime != nil:
		label = RuntimeProgressText(language, *progress.runtime)
		if progress.runtime.Phase == "downloading" && progress.runtime.Total > 0 {
			determinate = true
			fraction = float32(progress.runtime.Received) / float32(progress.runtime.Total)
		}
	case committing:
		label = i18n.Shared(language, "settings.general.installing")
	case progress != nil && progress.preparing:
		label = i18n.Shared(language, "desktop.marketplace.verifying")
	case progress != nil && progress.Total > 0:
		label = i18n.SharedFormat(language, "desktop.marketplace.downloadProgress", map[string]string{
			"received": fmt.Sprintf("%.1f", float64(progress.Received)/(1<<20)),
			"total":    fmt.Sprintf("%.1f", float64(progress.Total)/(1<<20)),
		})
		determinate = true
		fraction = float32(progress.Received) / float32(progress.Total)
	case progress != nil:
		label = i18n.SharedFormat(language, "desktop.marketplace.downloadReceived", map[string]string{
			"received": fmt.Sprintf("%.1f", float64(progress.Received)/(1<<20)),
		})
	case fromMarketplace:
		label = i18n.Shared(language, "desktop.marketplace.connecting")
	}
	ui.Column().FillWidth().Gap(8).Children(func() {
		ui.Text(label)
		if determinate {
			ui.Progress(fraction).FillWidth()
		} else {
			ui.Progress(0).Indeterminate().FillWidth()
		}
	})
}

// unreviewedInstallNotice warns, above whatever a step asks, that nobody reviewed the plugin.
func unreviewedInstallNotice(language i18n.Language, pal pluginview.Palette, unreviewed bool) {
	if unreviewed {
		pluginview.WarningNotice(pal, "", i18n.Shared(language, "desktop.marketplace.unreviewedInstall"))
	}
}

func renderPluginInstallReviewConsent(language i18n.Language, pal pluginview.Palette, expanded *bool, details *ui.ListState, review *pluginInstallReview) {
	ui.Wrap(i18n.Shared(language, "desktop.marketplace.reviewConsent"))
	shown := *review
	if review.native {
		pluginview.WarningNotice(pal, "", i18n.Shared(language, "desktop.nativeView.install"))
	} else if len(review.programs) > 0 {
		label := i18n.SharedFormat(language, "desktop.marketplace.programDetails", map[string]string{"count": strconv.Itoa(len(review.programs))})
		if ui.Button(label).Outline().Clicked() {
			*expanded = !*expanded
		}
		if !*expanded {
			shown.programs = nil
		}
	}
	pluginInstallReviewBody(language, details, &shown)
}

// RuntimeProgressText formats preparation progress for installation and startup UI.
func RuntimeProgressText(language i18n.Language, progress pluginruntime.Progress) string {
	return commandinstall.ProgressText(language, progress)
}

func pluginInstallReviewBody(language i18n.Language, details *ui.ListState, review *pluginInstallReview) {
	ui.Column().FillWidth().Gap(8).Children(func() {
		permissions := i18n.Shared(language, "desktop.marketplace.reviewPermissions")
		if len(review.permissions) == 0 && len(review.programs) == 0 {
			ui.Text(permissions).FontSize(13).Bold()
			ui.Wrap(i18n.Shared(language, "desktop.marketplace.reviewEmpty")).FontSize(12).Muted()
			return
		}
		programs := i18n.Shared(language, "desktop.marketplace.reviewPrograms")
		programHeading := 1 + len(review.permissions)
		rows := programHeading
		if len(review.programs) > 0 {
			rows += 1 + len(review.programs)
		}
		details.Label = func(index int) string {
			switch {
			case index == 0:
				return permissions
			case index < programHeading:
				return review.permissions[index-1]
			case index == programHeading:
				return programs
			default:
				return review.programs[index-programHeading-1]
			}
		}
		ui.List(details, rows, func(row ui.ListRow) {
			row.Element.PadY(3).PadRight(12).Children(func() {
				label := details.Label(row.Index)
				switch {
				case row.Index == 0 || row.Index == programHeading:
					ui.Text(label).FontSize(13).Bold()
				case row.Index < programHeading:
					description := permissionDescription(language, label)
					if description != "" {
						ui.Wrap(description).FontSize(12).FillWidth()
					}
					ui.Wrap(label).FontSize(11).Mono().Muted().FillWidth()
				default:
					ui.Wrap(label).FontSize(11).Mono().Muted().FillWidth()
				}
			})
		}).Scrollbars().Label(i18n.Shared(language, "desktop.marketplace.reviewTitle")).FillWidth().MaxHeight(pluginReviewMaxDetailsHeight)
	})
}

// pluginInstallFailureText presents native failures without exposing URLs or paths.
func pluginInstallFailureText(language i18n.Language, failure *pluginInstallFailure) string {
	if failure == nil {
		return i18n.Shared(language, "desktop.marketplace.failureHelp")
	}
	var network net.Error
	switch {
	case errors.Is(failure.err, context.DeadlineExceeded):
		return i18n.Shared(language, "desktop.marketplace.failureTimeout")
	case errors.Is(failure.err, marketplace.ErrArchiveChecksum):
		return i18n.Shared(language, "desktop.marketplace.failureChecksum")
	case errors.As(failure.err, &network):
		return i18n.Shared(language, "desktop.marketplace.failureNetwork")
	case errors.Is(failure.err, os.ErrPermission):
		return i18n.Shared(language, "desktop.marketplace.failurePermission")
	default:
		return i18n.Shared(language, "desktop.marketplace.failureHelp")
	}
}

func (w *window) startLocalPluginInstall(path string) {
	feedback := w.startPluginInstall(filepath.Base(path), false)
	w.install.retry = func() { w.startLocalPluginInstall(path) }
	w.ctrl.opts.InstallPluginFromFile(path, feedback)
}
