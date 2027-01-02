package settingswindow

import (
	"context"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// commandCheckTimeout bounds one check of a plugin's commands: a few Core calls and PATH
// lookups.
const commandCheckTimeout = 15 * time.Second

// commandOfferTimeout bounds preparing the install dialog: resolving the tool and running
// its directory probes.
const commandOfferTimeout = 30 * time.Second

// commandOutputHeight is the height of the dialog's output box.
const commandOutputHeight = 160

// commandCheckOperation and commandOfferOperation name, in the log, a check or an install
// dialog that could not be prepared. The installation itself is a plugin operation the
// workbench records.
const (
	commandCheckOperation = "plugin_command_check"
	commandOfferOperation = "plugin_command_offer"
)

// commandCheckKey names one check: the plugin and the generation it was asked in.
type commandCheckKey struct {
	plugin     string
	generation int
}

// commandCheck is what one check found.
type commandCheck struct {
	key     commandCheckKey
	missing []MissingCommand
}

type commandOfferRequest struct{ pluginID, installerID string }

type commandInstallRequest struct {
	pluginID, installerID, target string
	output                        *commandinstall.Output
}

// commandInstalls is the Installed tab's view of the commands plugins need: which of the shown
// plugin's commands are missing, and the dialog that installs them. Everything runs on the
// window thread but the effects' run functions and commandinstall.Output.
type commandInstalls struct {
	source CommandInstaller
	report func(operation string, err error)
	wake   func()

	check *ui.EffectState[commandCheck, commandCheckKey]
	// key is the check to run; a zero one means none. generation grows when the shown plugin
	// changes, an installation finishes or the plugin registry changes, so the next paint of
	// the plugin checks again.
	key        commandCheckKey
	generation int
	shown      string
	results    map[string]commandCheck

	offer   *ui.EffectState[CommandInstallOffer, *commandOfferRequest]
	install *ui.EffectState[string, *commandInstallRequest]
	dialog  *commandInstallDialog
}

// commandInstallDialog is one install dialog: the offer it shows, the target the user picks,
// then the installation's output and outcome.
type commandInstallDialog struct {
	pluginID, pluginName string
	missing              MissingCommand
	open                 bool

	offerRequest *commandOfferRequest
	offer        *CommandInstallOffer
	offerErr     error
	target       string

	installRequest *commandInstallRequest
	output         *commandinstall.Output
	directory      string
	installErr     error
}

func newCommandInstalls(source CommandInstaller, report func(string, error), wake func()) *commandInstalls {
	s := &commandInstalls{source: source, report: report, wake: wake, results: make(map[string]commandCheck)}
	if source == nil {
		return s
	}
	s.check = ui.NewEffectKeyed[commandCheck, commandCheckKey](func(ctx context.Context, key commandCheckKey) (commandCheck, error) {
		ctx, cancel := context.WithTimeout(ctx, commandCheckTimeout)
		defer cancel()
		missing, err := source.Missing(ctx, key.plugin)
		return commandCheck{key: key, missing: missing}, err
	})
	s.offer = ui.NewEffectKeyed[CommandInstallOffer, *commandOfferRequest](func(ctx context.Context, request *commandOfferRequest) (CommandInstallOffer, error) {
		ctx, cancel := context.WithTimeout(ctx, commandOfferTimeout)
		defer cancel()
		return source.Offer(ctx, request.pluginID, request.installerID)
	})
	// The installer bounds its own run by the plan's timeout.
	s.install = ui.NewEffectKeyed[string, *commandInstallRequest](func(ctx context.Context, request *commandInstallRequest) (string, error) {
		return source.Install(ctx, request.pluginID, request.installerID, request.target, request.output.Add, request.output.SetProgress)
	})
	return s
}

// want returns what the last check of pluginID found, and asks for a new check when the
// plugin was not the one shown before or something changed since that check.
func (s *commandInstalls) want(pluginID string) []MissingCommand {
	if s == nil || s.check == nil {
		return nil
	}
	if pluginID != s.shown {
		s.shown = pluginID
		s.generation++
	}
	result, ok := s.results[pluginID]
	if !ok || result.key.generation != s.generation {
		s.key = commandCheckKey{plugin: pluginID, generation: s.generation}
	}
	return result.missing
}

// invalidate checks the shown plugin again on its next paint.
func (s *commandInstalls) invalidate() {
	if s != nil {
		s.generation++
	}
}

// take returns every language that was missing the command just installed.
func (s *commandInstalls) take() []string {
	if s == nil || s.check == nil {
		return nil
	}
	if result, err, ok := s.check.Take(); ok {
		if err != nil {
			s.report(commandCheckOperation, err)
			result.missing = nil
		}
		s.results[result.key.plugin] = result
		if s.key == result.key {
			s.key = commandCheckKey{}
		}
	}
	dialog := s.dialog
	if offer, err, ok := s.offer.Take(); ok && dialog != nil && dialog.offerRequest != nil {
		dialog.offerRequest = nil
		if err != nil {
			dialog.offerErr = err
			s.report(commandOfferOperation, err)
		} else {
			dialog.offer = &offer
			dialog.target = offer.FirstUsableTarget()
		}
	}
	if directory, err, ok := s.install.Take(); ok && dialog != nil && dialog.installRequest != nil {
		dialog.installRequest = nil
		dialog.directory, dialog.installErr = directory, err
		// What was installed, or half installed, changes what the plugin is missing.
		s.invalidate()
		if err == nil {
			var languages []string
			for _, missing := range s.results[dialog.pluginID].missing {
				if missing.Kind == CapabilityLanguageServer && missing.Installer == dialog.missing.Installer {
					languages = append(languages, missing.ID)
				}
			}
			return languages
		}
	}
	return nil
}

// declare declares the work the tab asked for.
func (s *commandInstalls) declare() {
	if s == nil || s.check == nil {
		return
	}
	if s.key.plugin != "" {
		ui.Effect(s.check, s.key)
	}
	if dialog := s.dialog; dialog != nil {
		if dialog.offerRequest != nil {
			ui.Effect(s.offer, dialog.offerRequest)
		}
		if dialog.installRequest != nil {
			ui.Effect(s.install, dialog.installRequest)
		}
	}
}

// start opens the install dialog for one missing launch of a plugin.
func (s *commandInstalls) start(pluginID, pluginName string, missing MissingCommand) {
	if s.check == nil || missing.Installer == "" {
		return
	}
	s.dialog = &commandInstallDialog{pluginID: pluginID, pluginName: pluginName, missing: missing, open: true}
	s.loadOffer()
}

func (s *commandInstalls) loadOffer() {
	dialog := s.dialog
	if dialog == nil || dialog.offerRequest != nil {
		return
	}
	dialog.offer, dialog.offerErr = nil, nil
	dialog.offerRequest = &commandOfferRequest{pluginID: dialog.pluginID, installerID: dialog.missing.Installer}
}

func (s *commandInstalls) runInstall() {
	dialog := s.dialog
	if dialog == nil || dialog.offer == nil || dialog.installRequest != nil {
		return
	}
	dialog.directory, dialog.installErr = "", nil
	dialog.output = commandinstall.NewOutput(s.wake)
	dialog.installRequest = &commandInstallRequest{
		pluginID: dialog.pluginID, installerID: dialog.offer.Installer, target: dialog.target, output: dialog.output,
	}
}

// close drops the dialog. An installation still running stops with it: its effect is no
// longer declared, which cancels it and so stops the tool.
func (s *commandInstalls) close() {
	s.dialog = nil
}

// missingFor is the missing launch of capability, if any.
func missingFor(missing []MissingCommand, capability PluginCapability) (MissingCommand, bool) {
	for _, entry := range missing {
		if entry.Kind != "" && entry.Kind == capability.Kind && entry.ID == capability.ID {
			return entry, true
		}
	}
	return MissingCommand{}, false
}

// unmatchedMissing lists the missing launches no card shows, such as the backend's.
func unmatchedMissing(missing []MissingCommand, capabilities []PluginCapability) []MissingCommand {
	var unmatched []MissingCommand
	for _, entry := range missing {
		shown := false
		for _, capability := range capabilities {
			if _, ok := missingFor([]MissingCommand{entry}, capability); ok {
				shown = true
				break
			}
		}
		if !shown {
			unmatched = append(unmatched, entry)
		}
	}
	return unmatched
}

// commandMissingStatus is a card's status line for a launch whose commands are missing: the
// words, then an install button, or a note that the user has to install them.
func (w *window) commandMissingStatus(language i18n.Language, fact PluginFacts, missing MissingCommand) {
	ui.Text(i18n.SharedFormat(language, "desktop.plugins.commandMissing", map[string]string{"commands": commandinstall.List(missing.Commands)})).
		FontSize(11).Color(w.pal.warning).Shrink(1).MinWidth(0).Ellipsis()
	if missing.Installer == "" {
		w.infoButton(i18n.Shared(language, "desktop.plugins.commandMissingManual"))
		return
	}
	if ui.Button(i18n.Shared(language, "desktop.marketplace.install")).Primary().XSmall().Clicked() {
		pluginID, name := fact.ID, fact.Name
		ui.After(func() { w.commands.start(pluginID, name, missing) })
	}
}

// commandMissingBanner shows, above the cards, the missing launches no card shows.
func (w *window) commandMissingBanner(language i18n.Language, fact PluginFacts, missing []MissingCommand) {
	for index, entry := range missing {
		ui.Key("command-missing:" + strconv.Itoa(index))
		ui.Row().FillWidth().Gap(8).Pad(10).Radius(8).Items(ui.Center).Stroke(1, w.pal.line).Background(w.pal.card).Children(func() {
			ui.Wrap(i18n.SharedFormat(language, "desktop.plugins.commandMissingBanner", map[string]string{"commands": commandinstall.List(entry.Commands)})).
				FontSize(12).Color(w.pal.warning).Grow(1).Shrink(1).MinWidth(0)
			if entry.Installer == "" {
				w.infoButton(i18n.Shared(language, "desktop.plugins.commandMissingManual"))
				return
			}
			if ui.Button(i18n.Shared(language, "desktop.marketplace.install")).Primary().XSmall().Clicked() {
				pluginID, name, chosen := fact.ID, fact.Name, entry
				ui.After(func() { w.commands.start(pluginID, name, chosen) })
			}
		})
	}
}

// commandInstallModal is the install dialog, when one is open.
func (w *window) commandInstallModal() {
	s := w.commands
	if s == nil || s.dialog == nil {
		return
	}
	dialog := s.dialog
	language := w.marketLanguage()
	installing := dialog.installRequest != nil
	installed := dialog.output != nil && !installing && dialog.installErr == nil
	installFailed := dialog.output != nil && !installing && dialog.installErr != nil
	var cancelled, confirmed, retried bool
	title := i18n.SharedFormat(language, "desktop.plugins.commandInstallTitle", map[string]string{"commands": commandinstall.List(dialog.missing.Commands)})
	closed := ui.Modal(&dialog.open, title, ui.ModalSpec{Width: 620, Description: dialog.pluginName}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			switch {
			case installing:
				w.commandInstallProgress(language, dialog.output)
				w.commandInstallOutput(language, dialog.output)
			case installed:
				ui.Wrap(i18n.SharedFormat(language, "desktop.plugins.commandInstalled", map[string]string{"directory": dialog.directory})).Color(w.pal.success)
				w.commandInstallOutput(language, dialog.output)
			case installFailed:
				ui.Wrap(commandinstall.FailureText(language, dialog.missing.Tool, dialog.installErr)).Color(w.pal.danger)
				w.commandInstallOutput(language, dialog.output)
			case dialog.offerErr != nil:
				ui.Wrap(commandinstall.FailureText(language, dialog.missing.Tool, dialog.offerErr)).Color(w.pal.danger)
			case dialog.offer == nil:
				ui.Text(i18n.Shared(language, "native.loading"))
				ui.Progress(0).Indeterminate().FillWidth()
			default:
				w.commandInstallOffer(language, dialog)
			}
		})
	}, func() {
		switch {
		case installing:
			cancelled = ui.Button(i18n.Shared(language, "ui.cancel")).Outline().Clicked()
		case installed:
			cancelled = ui.Button(i18n.Shared(language, "ui.done")).Primary().AutoFocus().Clicked()
		case installFailed, dialog.offerErr != nil:
			cancelled = ui.Button(i18n.Shared(language, "ui.close")).Outline().Clicked()
			retried = ui.Button(i18n.Shared(language, "ui.retry")).Primary().Clicked()
		case dialog.offer == nil:
			cancelled = ui.Button(i18n.Shared(language, "ui.cancel")).Outline().Clicked()
		default:
			cancelled = ui.Button(i18n.Shared(language, "ui.cancel")).Outline().Clicked()
			confirmed = ui.Button(i18n.Shared(language, "desktop.marketplace.install")).Primary().Disabled(!dialog.targetUsable()).AutoFocus().Clicked()
		}
	})
	switch {
	case retried:
		ui.After(func() {
			if s.dialog != dialog {
				return
			}
			if dialog.offerErr != nil {
				s.loadOffer()
			} else {
				s.runInstall()
			}
		})
	case confirmed:
		ui.After(func() {
			if s.dialog == dialog && dialog.targetUsable() {
				s.runInstall()
			}
		})
	case closed || cancelled:
		ui.After(func() {
			if s.dialog == dialog {
				s.close()
			}
		})
	}
}

// targetUsable says the picked target names a directory the host can find the commands in.
func (d *commandInstallDialog) targetUsable() bool {
	return d.offer != nil && d.offer.Usable(d.target)
}

// commandInstallProgress is the running installation's status: a download's phase, with
// how much of the archive arrived when its size is known, or that a tool is installing.
func (w *window) commandInstallProgress(language i18n.Language, output *commandinstall.Output) {
	progress, ok := output.LastProgress()
	if !ok {
		ui.Text(i18n.Shared(language, "settings.general.installing"))
		ui.Progress(0).Indeterminate().FillWidth()
		return
	}
	ui.Wrap(commandinstall.ProgressText(language, progress))
	if progress.Phase == "downloading" && progress.Total > 0 {
		ui.Progress(float32(progress.Received) / float32(progress.Total)).FillWidth()
		return
	}
	ui.Progress(0).Indeterminate().FillWidth()
}

// downloadReview shows the archive identity and network disclosure before confirmation.
func (w *window) downloadReview(language i18n.Language, name string, download *CommandInstallDownload, notice string) {
	ui.Wrap(i18n.SharedFormat(language, "desktop.plugins.commandInstallDownloadPrompt", map[string]string{
		"commands": name, "version": download.Version,
	}))
	ui.Wrap(notice).FontSize(12).Color(w.pal.warning)
	ui.Text(i18n.Shared(language, "desktop.plugins.commandInstallSource")).FontSize(13).Bold().PadTop(4)
	// Labels are in the text font, so a translated label keeps its own spacing; the address
	// and the digest are monospaced.
	labelled := func(label, value string) {
		ui.Row().FillWidth().Gap(6).Children(func() {
			ui.Text(label).FontSize(11).Color(w.pal.muted).Shrink(0)
			ui.Wrap(value).Mono().FontSize(11).Color(w.pal.muted).Grow(1).Shrink(1).MinWidth(0)
		})
	}
	ui.Column().FillWidth().Gap(2).Pad(8).Radius(6).Background(w.pal.card).Stroke(1, w.pal.line).Children(func() {
		ui.Wrap(download.URL).Mono().FontSize(11).Color(w.pal.text)
		for index, mirror := range download.Mirrors {
			ui.KeyInt(index)
			labelled(i18n.Shared(language, "desktop.plugins.commandInstallMirror"), mirror)
		}
		ui.KeyInt(len(download.Mirrors))
		labelled(i18n.Shared(language, "desktop.plugins.commandInstallDigest"), download.SHA256)
	})
}

// commandInstallOffer is the confirmation: what runs, whether it downloads, and where the
// commands may go. A download names the archive's addresses and digest instead of a tool and
// its command line.
func (w *window) commandInstallOffer(language i18n.Language, dialog *commandInstallDialog) {
	offer := dialog.offer
	if download := offer.Download; download != nil {
		w.downloadReview(language, commandinstall.List(offer.Commands), download, i18n.Shared(language, "desktop.plugins.commandInstallDownloadNetwork"))
	} else {
		ui.Wrap(i18n.SharedFormat(language, "desktop.plugins.commandInstallPrompt", map[string]string{
			"tool": offer.Tool, "commands": commandinstall.List(offer.Commands),
		}))
		if offer.MayUseNetwork {
			ui.Wrap(i18n.Shared(language, "desktop.plugins.commandInstallNetwork")).FontSize(12).Color(w.pal.warning)
		}
	}
	ui.Text(i18n.Shared(language, "desktop.plugins.commandInstallLocation")).FontSize(13).Bold().PadTop(4)
	var chosen *CommandInstallTarget
	for index := range offer.Targets {
		target := &offer.Targets[index]
		ui.KeyInt(index)
		label, help := commandinstall.TargetWords(language, offer.Tool, target.Target)
		if target.Directory == "" {
			help = i18n.SharedFormat(language, "desktop.plugins.commandInstallNoDirectory", map[string]string{"tool": offer.Tool})
		}
		ui.Column().FillWidth().Gap(2).Children(func() {
			w.radio(&dialog.target, target.Target, label, target.Directory == "")
			ui.Column().FillWidth().Gap(2).PadLeft(radioSize + 8).Children(func() {
				ui.Wrap(help).FontSize(11).Color(w.pal.muted)
				if target.Directory != "" {
					ui.Wrap(target.Directory).Mono().FontSize(11).Color(w.pal.subtle)
				}
			})
		})
		if target.Target == dialog.target {
			chosen = target
		}
	}
	if chosen == nil || chosen.CommandLine == "" {
		return
	}
	ui.Text(i18n.Shared(language, "desktop.plugins.commandInstallCommand")).FontSize(13).Bold().PadTop(4)
	ui.Column().FillWidth().Gap(2).Pad(8).Radius(6).Background(w.pal.card).Stroke(1, w.pal.line).Children(func() {
		for _, variable := range chosen.Environment {
			ui.Wrap(variable).Mono().FontSize(11).Color(w.pal.muted)
		}
		ui.Wrap(chosen.CommandLine).Mono().FontSize(11).Color(w.pal.text)
	})
}

// commandInstallOutput shows what the installation printed so far.
func (w *window) commandInstallOutput(language i18n.Language, output *commandinstall.Output) {
	text := output.Text()
	if text == "" {
		return
	}
	ui.Text(i18n.Shared(language, "desktop.plugins.commandInstallOutput")).FontSize(13).Bold().PadTop(4)
	ui.Part("command-output")
	ui.Scroll().Scrollbars().FillWidth().MaxHeight(commandOutputHeight).Pad(8).Radius(6).Background(w.pal.card).Stroke(1, w.pal.line).Children(func() {
		ui.Wrap(text).Mono().FontSize(11).Color(w.pal.text).FillWidth()
	})
}
