package settingswindow

import (
	"context"
	"errors"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/fileassociations"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

type associationRequest struct {
	action   string
	baseline fileassociations.State
	selected []string
	label    string
	ctx      context.Context
}

type associationResult struct {
	state fileassociations.State
	err   error
}

type associationRegistration struct {
	effect          *ui.EffectState[associationResult, *associationRequest]
	request         *associationRequest
	state           fileassociations.State
	list            ui.ListState
	picked          map[string]bool
	err             error
	loaded          bool
	applied         bool
	refreshWhenIdle bool
	// folderFailed marks err as the File Explorer menu's, which its own card reports.
	folderFailed bool
}

func (w *window) declareAssociations() {
	s := &w.associations
	if s.effect != nil && s.request != nil {
		ui.Effect(s.effect, s.request)
	}
}

func (w *window) requestAssociations(action string, selected []string) {
	ctx := context.Background()
	if w.ctrl.opts.AssociationAction != nil {
		ctx = w.ctrl.opts.AssociationAction(ctx, action)
	}
	s := &w.associations
	s.request = &associationRequest{
		action: action, baseline: s.state, selected: selected, ctx: ctx,
		label: i18n.Shared(w.marketLanguage(), "desktop.associations.openWith"),
	}
	if action == "enableFolderMenu" {
		s.request.label = i18n.Shared(w.marketLanguage(), "desktop.associations.folderMenuVerb")
	}
	s.applied = false
	s.err, s.folderFailed = nil, false
}

// Returning from Default Apps or Finder rereads actual defaults without polling
// or losing the draft. Activation can never start a registration.
func (w *window) refreshAssociations() {
	s := &w.associations
	if !s.loaded {
		return
	}
	if s.request != nil {
		s.refreshWhenIdle = true
		return
	}
	s.request = &associationRequest{action: "activate", ctx: context.Background()}
	w.inv.Invalidate()
}

// A cancelled window can still leave a real native or readback failure in the
// joined result. Suppress a log only when every cause is cancellation.
func associationCanceled(err error) bool {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, cause := range joined.Unwrap() {
			if !associationCanceled(cause) {
				return false
			}
		}
		return true
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		return associationCanceled(wrapped.Unwrap())
	}
	return errors.Is(err, context.Canceled)
}

func (w *window) associationsCard() {
	manager := w.ctrl.opts.FileAssociations
	if manager == nil {
		return
	}
	s := &w.associations
	language := w.marketLanguage()
	if s.effect == nil {
		s.picked = make(map[string]bool)
		s.effect = ui.NewEffectKeyed[associationResult, *associationRequest](func(parent context.Context, request *associationRequest) (associationResult, error) {
			// Effect cancellation owns the job lifetime; the operation context carries logs.
			timeout := 30 * time.Second
			if request.action == "apply" {
				// Native consent is interactive; the read timeout was too short
				// for a batch while a person was answering the system dialog.
				timeout = 5 * time.Minute
			}
			ctx, cancel := context.WithTimeout(request.ctx, timeout)
			stop := context.AfterFunc(parent, cancel)
			defer stop()
			defer cancel()
			var result associationResult
			if request.action == "apply" {
				result.state, result.err = manager.Apply(ctx, request.baseline, request.selected, request.label)
			} else if request.action == "enableFolderMenu" || request.action == "disableFolderMenu" {
				result.state, result.err = manager.SetFolderMenu(ctx, request.baseline, request.action == "enableFolderMenu", request.label)
			} else {
				result.state, result.err = manager.Read(ctx)
			}
			if result.err != nil && !associationCanceled(result.err) && w.ctrl.opts.AssociationError != nil {
				w.ctrl.opts.AssociationError(ctx, result.err)
			}
			// log-exempt: 用户取消：设置窗口关闭时 Effect 撤销尚未结束的工作。
			return result, nil
		})
		s.request = &associationRequest{action: "read", ctx: context.Background()}
	}
	if result, effectErr, ok := s.effect.Take(); ok {
		// An activation read updates OS facts but retains the last explicit
		// operation's feedback, including formats rejected by native consent.
		if s.request.action != "activate" || result.err != nil || effectErr != nil {
			s.err = errors.Join(result.err, effectErr)
			s.applied = s.request.action == "apply" && s.err == nil
			s.folderFailed = s.err != nil && (s.request.action == "enableFolderMenu" || s.request.action == "disableFolderMenu")
		}
		s.request = nil
		if result.state.Formats != nil {
			s.state, s.loaded = result.state, true
		}
		if s.refreshWhenIdle {
			s.refreshWhenIdle = false
			w.refreshAssociations()
		}
	}
	busy := s.request != nil
	help := i18n.Shared(language, "desktop.associations.helpMac")
	apply := i18n.Shared(language, "desktop.associations.applyMac")
	if runtime.GOOS == "windows" {
		help, apply = i18n.Shared(language, "desktop.associations.helpWindows"), i18n.Shared(language, "desktop.associations.applyWindows")
	}
	if s.state.FolderMenuSupported {
		w.card(i18n.Shared(language, "desktop.associations.folderMenuTitle"), i18n.Shared(language, "desktop.associations.folderMenuHelp"), func() {
			enabled := s.state.FolderMenuEnabled
			ui.Part("folder-menu")
			if ui.Checkbox(&enabled, i18n.Shared(language, "desktop.associations.folderMenuVerb")).Disabled(busy || !s.state.Available).Changed() {
				action := "disableFolderMenu"
				if enabled {
					action = "enableFolderMenu"
				}
				ui.After(func() { w.requestAssociations(action, nil) })
			}
			if s.err != nil && s.folderFailed {
				ui.Wrap(i18n.Shared(language, "desktop.associations.folderMenuFailed")).FontSize(12).Color(w.pal.danger)
			}
		})
	}
	w.card(i18n.Shared(language, "desktop.associations.title"), help, func() {
		ui.Row().FillWidth().Height(30).Items(ui.Center).Gap(8).Children(func() {
			ui.Part("association-all")
			if ui.Button(i18n.Shared(language, "desktop.associations.selectAll")).Ghost().Disabled(busy || !s.loaded).Clicked() {
				ui.After(func() {
					for _, format := range s.state.Formats {
						s.picked[format.Extension] = true
					}
				})
			}
			ui.Part("association-none")
			if ui.Button(i18n.Shared(language, "desktop.associations.clearSelection")).Ghost().Disabled(busy || !s.loaded).Clicked() {
				ui.After(func() { clear(s.picked) })
			}
			ui.Spacer()
			if busy {
				message := i18n.Shared(language, "native.loading")
				if s.request.action == "apply" {
					message = i18n.Shared(language, "desktop.associations.applying")
				}
				ui.Text(message).FontSize(12).Color(w.pal.muted)
			}
			ui.Part("association-refresh")
			if ui.Button(i18n.Shared(language, "desktop.associations.refresh")).Ghost().Disabled(busy).Clicked() {
				ui.After(func() { w.requestAssociations("refresh", nil) })
			}
		})
		ui.Row().FillWidth().Height(24).Items(ui.Center).Gap(8).Children(func() {
			ui.Text(i18n.Shared(language, "desktop.associations.format")).WidthPercent(24).Ellipsis().Color(w.pal.muted).FontSize(11)
			ui.Text(i18n.Shared(language, "desktop.associations.language")).WidthPercent(19).Ellipsis().Color(w.pal.muted).FontSize(11)
			ui.Text(i18n.Shared(language, "desktop.associations.currentDefault")).Grow(1).Ellipsis().Color(w.pal.muted).FontSize(11)
			ui.Text(i18n.Shared(language, "desktop.associations.status")).WidthPercent(22).Ellipsis().Color(w.pal.muted).FontSize(11)
		})
		ui.Part("association-formats")
		ui.List(&s.list, len(s.state.Formats), func(row ui.ListRow) {
			format := s.state.Formats[row.Index]
			handler := s.state.Handlers[row.Index]
			row.Element.FillWidth().Children(func() {
				ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(8).Children(func() {
					ui.Row().WidthPercent(24).Shrink(0).Children(func() {
						picked := s.picked[format.Extension]
						ui.Key(format.Extension)
						if ui.Checkbox(&picked, format.Extension).Disabled(busy).Changed() {
							s.picked[format.Extension] = picked
						}
					})
					ui.Text(format.Language).WidthPercent(19).Ellipsis().FontSize(12).Color(w.pal.muted)
					name := handler.DefaultName
					if name == "" {
						name = handler.DefaultID
					}
					if name == "" {
						name = i18n.Shared(language, "desktop.associations.noDefault")
					}
					if handler.IsDefault {
						name = i18n.Shared(language, "desktop.associations.litheDefault")
					}
					ui.Part("default-application")
					ui.Row().Hit(ui.ID(), name).Grow(1).MinWidth(0).Tooltip(name).Children(func() {
						ui.Text(name).Ellipsis().FontSize(12).Color(w.pal.text)
					})
					status := i18n.Shared(language, "desktop.associations.unregistered")
					if !s.state.Available {
						status = i18n.Shared(language, "desktop.associations.packageRequired")
					} else if handler.IsDefault {
						status = i18n.Shared(language, "desktop.associations.defaultConfirmed")
					} else if handler.Registered {
						status = i18n.Shared(language, "desktop.associations.candidateRegistered")
					}
					ui.Text(status).WidthPercent(22).Ellipsis().FontSize(11).Color(w.pal.muted)
				})
			})
		}).Scrollbars().FillWidth().Height(224).Label(i18n.Shared(language, "desktop.associations.formats"))
		var selected []string
		for _, format := range s.state.Formats {
			if s.picked[format.Extension] {
				selected = append(selected, format.Extension)
			}
		}
		ui.Row().FillWidth().Height(34).Items(ui.Center).Gap(8).Children(func() {
			ui.Text(i18n.SharedFormat(language, "desktop.associations.selected", map[string]string{"count": strconv.Itoa(len(selected))})).FontSize(12).Color(w.pal.muted).Grow(1)
			ui.Part("association-apply")
			if ui.Button(apply).Outline().Disabled(busy || !s.loaded || !s.state.Available || len(selected) == 0).Clicked() {
				ui.After(func() { w.requestAssociations("apply", selected) })
			}
		})
		if s.loaded && !s.state.Available {
			ui.Wrap(i18n.Shared(language, "desktop.associations.requiresInstalled")).FontSize(12).Color(w.pal.muted)
		}
		if s.applied {
			message := i18n.Shared(language, "desktop.associations.appliedMac")
			if runtime.GOOS == "windows" {
				message = i18n.Shared(language, "desktop.associations.appliedWindows")
			}
			ui.Wrap(message).FontSize(12).Color(w.pal.muted)
		}
		if s.err != nil && !s.folderFailed {
			message := i18n.Shared(language, "desktop.associations.failed")
			if errors.Is(s.err, fileassociations.ErrConflict) {
				message = i18n.Shared(language, "desktop.associations.conflict")
			} else if errors.Is(s.err, fileassociations.ErrConfirmationPending) {
				message = i18n.Shared(language, "desktop.associations.confirmationPending")
			} else if errors.Is(s.err, context.DeadlineExceeded) {
				message = i18n.Shared(language, "desktop.associations.timedOut")
			}
			ui.Wrap(message).FontSize(12).Color(w.pal.danger)
			var formats *fileassociations.FormatError
			if errors.As(s.err, &formats) {
				ui.Wrap(i18n.SharedFormat(language, "desktop.associations.failedFormats", map[string]string{"formats": strings.Join(formats.Extensions, ", ")})).FontSize(12).Color(w.pal.danger)
			}
		}
	})
}
