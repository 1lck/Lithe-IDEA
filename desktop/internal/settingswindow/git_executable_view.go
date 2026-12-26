package settingswindow

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var openGitExecutableFiles = app.OpenFiles

type gitExecutableWork struct {
	probe         func(ctx context.Context, candidate string) (core.GitExecutableInfo, error)
	candidate     string
	testOnly      bool
	saveOnSuccess bool
}

type gitExecutableProbeResult struct {
	candidate     string
	testOnly      bool
	saveOnSuccess bool
	info          core.GitExecutableInfo
}

type gitExecutableDraft struct {
	ready, busy bool
	input       ui.Field
	baseline    string
	probed      core.GitExecutableInfo
	testNote    string
	testIsError bool
	failure     string
	work        *gitExecutableWork
	effect      *ui.EffectState[gitExecutableProbeResult, *gitExecutableWork]
}

func (w *window) startGitExecutableProbe(candidate string, testOnly bool) {
	w.startGitExecutableProbeWith(candidate, testOnly, false)
}

func (w *window) startGitExecutableProbeWith(candidate string, testOnly, saveOnSuccess bool) {
	d := &w.gitExecutable
	if d.busy || w.sess.finished.Load() || w.ctrl.opts.ProbeGitExecutable == nil {
		return
	}
	if d.effect == nil {
		d.effect = ui.NewEffectKeyed[gitExecutableProbeResult, *gitExecutableWork](func(ctx context.Context, work *gitExecutableWork) (gitExecutableProbeResult, error) {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if work.probe == nil {
				return gitExecutableProbeResult{}, errors.New("git executable probe unavailable")
			}
			info, err := work.probe(ctx, work.candidate)
			if err != nil {
				return gitExecutableProbeResult{}, err
			}
			return gitExecutableProbeResult{
				candidate:     work.candidate,
				testOnly:      work.testOnly,
				saveOnSuccess: work.saveOnSuccess,
				info:          info,
			}, nil
		}).Sequential()
	}
	d.work = &gitExecutableWork{
		probe:         w.ctrl.opts.ProbeGitExecutable,
		candidate:     strings.TrimSpace(candidate),
		testOnly:      testOnly,
		saveOnSuccess: saveOnSuccess,
	}
	d.busy = true
	if testOnly || saveOnSuccess {
		d.testNote = ""
		d.testIsError = false
	} else {
		d.failure = ""
	}
	w.inv.Invalidate()
}

func (w *window) takeGitExecutable() {
	d := &w.gitExecutable
	if d.effect == nil {
		return
	}
	result, err, ok := d.effect.Take()
	if !ok {
		return
	}
	d.busy = false
	language := w.marketLanguage()
	configured := strings.TrimSpace(w.sess.values.GitExecutable)
	// A background inspect probe (neither Test nor Save) started before ValuesChanged updated GitExecutable
	// must be discarded and restarted against the newly published executable path.
	if d.work != nil && !d.work.testOnly && !d.work.saveOnSuccess && strings.TrimSpace(d.work.candidate) != configured {
		d.work = nil
		d.ready = false
		d.probed = core.GitExecutableInfo{}
		if strings.TrimSpace(d.input.Text()) == strings.TrimSpace(d.baseline) {
			d.baseline = configured
			d.input.SetText(d.baseline)
		}
		if w.ctrl.opts.ProbeGitExecutable != nil {
			w.startGitExecutableProbe(w.sess.values.GitExecutable, false)
		}
		return
	}
	if err != nil {
		if d.work != nil && (d.work.testOnly || d.work.saveOnSuccess) {
			d.testNote = i18n.SharedFormat(language, "desktop.git.settings.executableTestFailed", map[string]string{
				"reason": err.Error(),
			})
			d.testIsError = true
		} else {
			d.ready = true
			d.failure = err.Error()
		}
		w.reportEssentialsFailure("git_executable", err)
		return
	}
	if result.testOnly {
		if result.info.Executable == nil || *result.info.Executable == "" {
			path := result.candidate
			if path == "" {
				path = "git"
			}
			d.testNote = i18n.SharedFormat(language, "desktop.git.settings.executableTestNotFound", map[string]string{
				"path": path,
			})
			d.testIsError = true
			return
		}
		if result.info.Version != nil && *result.info.Version != "" {
			d.testNote = i18n.SharedFormat(language, "desktop.git.settings.executableTestOK", map[string]string{
				"version": *result.info.Version,
				"path":    *result.info.Executable,
			})
		} else {
			d.testNote = i18n.SharedFormat(language, "desktop.git.settings.executableTestOKNoVersion", map[string]string{
				"path": *result.info.Executable,
			})
		}
		d.testIsError = false
		return
	}
	if result.saveOnSuccess {
		if result.info.Executable == nil || *result.info.Executable == "" {
			d.testNote = i18n.SharedFormat(language, "desktop.git.settings.executableTestNotFound", map[string]string{
				"path": result.candidate,
			})
			d.testIsError = true
			return
		}
		w.persistGitExecutable(result.candidate)
		d.testNote = ""
		d.testIsError = false
		if w.ctrl.opts.GitIdentity != nil && !w.gitIdentity.busy {
			w.startGitIdentityInspect(w.gitIdentity.scope)
		}
	}
	preserveDraft := !result.saveOnSuccess && strings.TrimSpace(d.input.Text()) != strings.TrimSpace(d.baseline)
	d.ready = true
	d.failure = ""
	d.probed = result.info
	configured = strings.TrimSpace(w.sess.values.GitExecutable)
	if configured != "" {
		d.baseline = configured
	} else if result.info.Executable != nil {
		d.baseline = *result.info.Executable
	} else {
		d.baseline = ""
	}
	if !preserveDraft {
		d.input.SetText(d.baseline)
	}
}

func (w *window) persistGitExecutable(trimmed string) {
	w.sess.values.GitExecutable = trimmed
	if w.ctrl.opts.SetGitExecutable != nil {
		w.ctrl.opts.SetGitExecutable(trimmed)
	}
}

func (w *window) saveGitExecutable(path string) {
	trimmed := strings.TrimSpace(path)
	if w.gitExecutable.busy || w.sess.finished.Load() {
		return
	}
	w.gitExecutable.testNote = ""
	w.gitExecutable.testIsError = false
	if trimmed == "" || w.ctrl.opts.ProbeGitExecutable == nil {
		w.persistGitExecutable(trimmed)
		// An explicit reset discards the draft before auto-detection inspects the new baseline.
		w.gitExecutable.baseline = trimmed
		w.gitExecutable.input.SetText(trimmed)
		w.gitExecutable.ready = w.ctrl.opts.ProbeGitExecutable == nil
		if w.ctrl.opts.ProbeGitExecutable != nil {
			w.startGitExecutableProbeWith(trimmed, false, false)
		}
		if w.ctrl.opts.GitIdentity != nil && !w.gitIdentity.busy {
			w.startGitIdentityInspect(w.gitIdentity.scope)
		}
		return
	}
	// Validate custom executables via Core before persisting so an invalid path never breaks Git settings.
	w.startGitExecutableProbeWith(trimmed, false, true)
}

func (w *window) gitExecutableStatusText(language i18n.Language) string {
	d := &w.gitExecutable
	configured := strings.TrimSpace(w.sess.values.GitExecutable)
	if !d.ready && d.busy {
		return i18n.Shared(language, "desktop.git.settings.executableAutoDetecting")
	}
	if configured != "" {
		if d.probed.Version != nil && *d.probed.Version != "" {
			return i18n.SharedFormat(language, "desktop.git.settings.executableCustom", map[string]string{
				"value": *d.probed.Version,
			})
		}
		return i18n.Shared(language, "desktop.git.settings.executableCustomNoVersion")
	}
	if d.failure != "" {
		return i18n.Shared(language, "desktop.git.settings.executableAutoFailed")
	}
	if d.probed.Executable == nil || *d.probed.Executable == "" {
		return i18n.Shared(language, "desktop.git.settings.executableAutoNotFound")
	}
	summary := *d.probed.Executable
	if d.probed.Version != nil && *d.probed.Version != "" {
		summary += " · " + *d.probed.Version
	}
	return i18n.SharedFormat(language, "desktop.git.settings.executableAutoFound", map[string]string{
		"value": summary,
	})
}

func (w *window) pickGitExecutable(work *gitExecutableWork) {
	d := &w.gitExecutable
	if d.busy || w.sess.finished.Load() || d.work != work {
		return
	}
	paths, err := openGitExecutableFiles(app.OpenFileOptions{
		Title: i18n.Shared(w.marketLanguage(), "desktop.git.settings.executableBrowseTitle"),
	})
	if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
		return
	}
	if d.busy || w.sess.finished.Load() || d.work != work {
		return
	}
	d.input.SetText(strings.TrimSpace(paths[0]))
	d.testNote = ""
	d.testIsError = false
	w.inv.Invalidate()
}

// gitExecutableCard declares the IntelliJ IDEA-style Path to Git executable card at the top of
// the Git settings page: shows the effective auto-detected or custom path & version, lets the
// user browse and test a candidate without persisting, and explicitly save or reset to auto-detect.
func (w *window) gitExecutableCard(language i18n.Language) {
	if w.ctrl.opts.ProbeGitExecutable == nil && w.ctrl.opts.SetGitExecutable == nil {
		return
	}
	d := &w.gitExecutable
	if d.work == nil && w.ctrl.opts.ProbeGitExecutable != nil {
		w.startGitExecutableProbe(w.sess.values.GitExecutable, false)
	}
	title := i18n.Shared(language, "desktop.git.settings.executable")
	help := i18n.Shared(language, "desktop.git.settings.executableHelp")
	configured := strings.TrimSpace(w.sess.values.GitExecutable)
	trimmed := strings.TrimSpace(d.input.Text())
	dirty := trimmed != strings.TrimSpace(d.baseline)
	canSave := !d.busy && dirty && trimmed != ""
	canTest := !d.busy && w.ctrl.opts.ProbeGitExecutable != nil

	w.card(title, help, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Part("head")
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.Text(title).Weight(gfx.WeightMedium)
				ui.Spacer()
				ui.Text(w.gitExecutableStatusText(language)).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.muted).Ellipsis()
			})
			ui.Part("edit")
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.Part("input")
				ui.TextField(&d.input, title, title).FillWidth().Grow(1).Disabled(d.busy)
				ui.Part("browse")
				if ui.Button(i18n.Shared(language, "desktop.git.settings.executableBrowse")).Outline().Disabled(d.busy).Clicked() && !d.busy {
					work := d.work
					ui.After(func() { w.pickGitExecutable(work) })
				}
				testLabel := i18n.Shared(language, "desktop.git.settings.executableTest")
				if d.busy && d.work != nil && d.work.testOnly {
					testLabel = i18n.Shared(language, "desktop.git.settings.executableTesting")
				}
				ui.Part("test")
				if ui.Button(testLabel).Outline().Disabled(!canTest).Clicked() && canTest {
					candidate := trimmed
					ui.After(func() { w.startGitExecutableProbe(candidate, true) })
				}
				ui.Part("save")
				if ui.Button(i18n.Shared(language, "desktop.git.settings.identitySave")).Primary().Disabled(!canSave).Clicked() && canSave {
					candidate := trimmed
					ui.After(func() { w.saveGitExecutable(candidate) })
				}
				if configured != "" {
					ui.Part("auto")
					if ui.Button(i18n.Shared(language, "desktop.git.settings.executableAutoReset")).Outline().Disabled(d.busy).Clicked() && !d.busy {
						ui.After(func() { w.saveGitExecutable("") })
					}
				}
			})
			if d.testNote != "" {
				color := w.pal.muted
				if d.testIsError {
					color = w.pal.danger
				}
				ui.Paragraph(d.testNote, 2).FontSize(w.theme.Metrics.FontSizeS).Color(color)
			}
			if d.failure != "" {
				ui.Paragraph(d.failure, 2).FontSize(w.theme.Metrics.FontSizeS).Color(w.pal.danger)
			}
		})
	})
}
