package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/commandinstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/ui"
)

// The release list and the plugin marketplace load independently. A failed request
// for one must not prevent using the other.
type serverReleases struct {
	releaseCatalog
	fetch    *ui.EffectState[releaseCatalog, int]
	status   marketStatus
	request  int
	selected map[string]string
	dialog   *serverDownloadDialog
}

type releaseCatalog struct {
	offers    marketplace.ServerCatalog
	summaries map[string]string
}

func (r *serverReleases) bind(fetch func(context.Context) (marketplace.ServerCatalog, error)) {
	r.fetch = ui.NewEffect[releaseCatalog, int](func(ctx context.Context) (releaseCatalog, error) {
		offers, err := fetch(ctx)
		if err != nil {
			return releaseCatalog{}, err
		}
		summaries := make(map[string]string, len(offers))
		for id, servers := range offers {
			var names []string
			for _, offer := range servers {
				if len(offer.Releases) > 0 {
					names = append(names, offer.Name)
				}
			}
			summaries[id] = strings.Join(names, " · ")
		}
		return releaseCatalog{offers: offers, summaries: summaries}, nil
	})
}

type serverDownloadDialog struct {
	open    bool
	file    serverFile
	target  *serverText
	offer   marketplace.ServerOffer
	release marketplace.ServerRelease
	effect  *ui.EffectState[string, *commandinstall.Output]
	attempt *commandinstall.Output
	running bool
	failed  error
}

func (l *languageServersState) takeRelease(report func(error)) {
	r := &l.downloads.upstream
	if r.status == marketLoading {
		if catalog, err, ok := r.fetch.Take(); ok {
			if err != nil {
				r.status = marketFailed
				if report != nil {
					report(err)
				}
			} else {
				r.status, r.releaseCatalog = marketReady, catalog
				l.filtered = nil
				r.selected = make(map[string]string)
			}
		}
	}
	dialog := r.dialog
	if dialog == nil || !dialog.running {
		return
	}
	path, err, ok := dialog.effect.Take()
	if !ok {
		return
	}
	dialog.running = false
	if err != nil {
		dialog.failed = err
		return
	}
	r.dialog = nil
	l.downloads.open = false
	l.useRelease(dialog, path)
}

// A machine path belongs in the local layer, even if the shared project scope
// was selected. Changing a version keeps the previous entry and its tuning.
func (l *languageServersState) useRelease(dialog *serverDownloadDialog, path string) {
	file := dialog.file
	if l.language != file.language || l.texts[file] != dialog.target || l.locked() || l.busy() {
		l.failed = errors.New("language server settings changed during download")
		return
	}
	l.showLayer(file.layer)
	draft, ok := l.draft(file.language)
	if !ok {
		l.tab = serverTabFile
		return
	}
	release, offer := dialog.release, dialog.offer
	base := offer.ID + "-" + release.Version
	displayName := offer.Name
	if release.Method != "toolchain" {
		displayName += " " + release.Version
	}
	command := path
	if release.Runtime != "" {
		command = release.Runtime
	}
	// The install root is derived from the reviewed executable path, including nested package bins.
	root := strings.TrimSuffix(path, filepath.FromSlash(release.Executable))
	replace := strings.NewReplacer("{executable}", path, "{root}", filepath.Clean(root), "{directory}", filepath.Dir(path), "{state}", release.State)
	args := append([]string{}, offer.Arguments...)
	for i, arg := range args {
		args[i] = replace.Replace(arg)
	}
	key := base
	for i := 2; ; i++ {
		entry := draft.Servers[key]
		previousArgs := member[[]string](entry, "arguments")
		if member[string](entry, "command") == command && (release.Runtime == "" || slices.Contains(previousArgs, path) || slices.Equal(previousArgs, args)) {
			l.choose(file.language, key)
			return
		}
		_, exists := draft.Servers[key]
		if !exists && !slices.ContainsFunc(l.rows[file.language].Servers, func(s core.ListedServer) bool { return s.Key == key }) {
			break
		}
		key = base + "-" + strconv.Itoa(i)
	}
	config := map[string]any{"displayName": displayName, "command": command, "arguments": args}
	if len(offer.InitializationOptions) > 0 {
		config["initializationOptions"] = offer.InitializationOptions
	}
	if len(offer.WorkspaceConfiguration) > 0 {
		config["workspaceConfiguration"] = offer.WorkspaceConfiguration
	}
	if len(offer.Environment) > 0 {
		env := make(map[string]string)
		for k, v := range offer.Environment {
			env[k] = replace.Replace(v)
		}
		config["environment"] = env
	}
	value, err := json.Marshal(config)
	if err != nil {
		l.failed = err
		return
	}
	l.edit(file.language, core.ServerConfigurationEdit{Kind: "setServer", Server: key, Value: value}, core.ServerConfigurationEdit{Kind: "select", Server: key})
}

func (w *window) showServerDownload(offer marketplace.ServerOffer, release marketplace.ServerRelease) {
	l := w.languageServers
	file := serverFile{layer: l.layer, language: l.language}
	if file.layer == core.ServerLayerProject {
		file.layer = core.ServerLayerLocal
	}
	target := l.texts[file]
	if target == nil {
		return
	}
	if _, ok := target.draft(); !ok || slices.ContainsFunc(l.rows[l.language].Problems, func(p core.ServerConfigurationProblem) bool { return p.Layer == file.layer }) {
		l.showLayer(file.layer)
		l.tab = serverTabFile
		return
	}
	download := w.ctrl.opts.DownloadServer
	l.downloads.upstream.dialog = &serverDownloadDialog{
		open: true, file: file, target: target, offer: offer, release: release,
		effect: ui.NewEffectKeyed(func(ctx context.Context, output *commandinstall.Output) (string, error) {
			return download(ctx, release, output.SetProgress)
		}),
	}
}

func (w *window) serverDownloadModal() {
	r := &w.languageServers.downloads.upstream
	dialog := r.dialog
	if dialog == nil {
		return
	}
	language := w.marketLanguage()
	var cancel, confirm bool
	release := dialog.release
	local := release.Method == "toolchain"
	title := i18n.SharedFormat(language, "desktop.plugins.commandInstallTitle", map[string]string{"commands": dialog.offer.Name})
	description := dialog.offer.Name + " " + release.Version
	if local {
		title = i18n.Shared(language, "desktop.languageServers.useLocal")
		description = dialog.offer.Name
	}
	closed := ui.Modal(&dialog.open, title, ui.ModalSpec{Width: 620, Description: description}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			if dialog.running {
				w.commandInstallProgress(language, dialog.attempt)
				return
			}
			if dialog.failed != nil {
				ui.Wrap(i18n.Shared(language, "desktop.languageServers.downloadFailed")).Color(w.pal.danger)
			}
			if local {
				ui.Wrap(i18n.SharedFormat(language, "desktop.languageServers.useLocalHelp", map[string]string{"program": release.Executable}))
				ui.Wrap(release.URL).Mono().FontSize(11).Color(w.pal.muted)
				return
			}
			notice := i18n.Shared(language, "desktop.languageServers.localInstall")
			if dialog.file.layer == core.ServerLayerGlobal {
				notice = i18n.Shared(language, "desktop.languageServers.globalInstall")
			}
			w.downloadReview(language, dialog.offer.Name, &CommandInstallDownload{URL: release.URL, SHA256: release.SHA256, Version: release.Version}, notice)
			if release.Installer != nil {
				ui.Wrap(i18n.Shared(language, "desktop.languageServers.manager")).FontSize(12).Color(w.pal.warning)
			}
			if focus := serverFocus(language, dialog.offer.Focus); focus != "" {
				ui.Wrap(i18n.SharedFormat(language, "desktop.languageServers.specialized", map[string]string{"focus": focus})).Color(w.pal.warning)
			}
			if dialog.offer.Requires != "" {
				ui.Text(dialog.offer.Requires).Color(w.pal.muted)
			}
		})
	}, func() {
		cancel = ui.Button(i18n.Shared(language, "ui.cancel")).Outline().Clicked()
		if !dialog.running {
			label := i18n.Shared(language, "desktop.marketplace.install")
			if local {
				label = i18n.Shared(language, "desktop.languageServers.useLocal")
			}
			if dialog.failed != nil {
				label = i18n.Shared(language, "ui.retry")
			}
			confirm = ui.Button(label).Primary().AutoFocus().Clicked()
		}
	})
	if cancel || closed {
		r.dialog = nil // Omitting the effect cancels its context and discards late results.
	} else if confirm {
		dialog.attempt = commandinstall.NewOutput(func() { w.inv.Invalidate() })
		dialog.running = true
	}
}

func (w *window) serverLogo(address string, row LanguageServerLanguage) {
	icon, ok := w.marketIcons.lookup(address, nil)
	if !ok {
		icon = fileicons.ForLanguage(row.FileName, w.dark)
	}
	ui.Icon(icon).Size(20, 20).Shrink(0)
}

// Request the pinned names for configured providers too, even when the list of
// available downloads is closed.
func (r *serverReleases) ensureLoaded() {
	if r.fetch != nil && r.status == marketIdle {
		r.status = marketLoading
		r.request++
	}
}

func (r *serverReleases) pluginOffer(language, pluginID, version string) (marketplace.ServerOffer, bool) {
	for _, offer := range r.offers[language] {
		if offer.Plugin.ID == pluginID && offer.Plugin.Version == version {
			return offer, true
		}
	}
	return marketplace.ServerOffer{}, false
}

func (w *window) serverIdentity(language string, server core.ListedServer) (label, icon string) {
	label = server.DisplayName
	r := &w.languageServers.downloads.upstream
	if server.PluginID != "" {
		if offer, ok := r.pluginOffer(language, server.PluginID, w.pluginState(server.PluginID).Version); ok {
			label, icon = offer.Name, offer.Icon
			if offer.Plugin.ServerVersion != "" {
				label += " " + offer.Plugin.ServerVersion
			}
		}
	} else {
		for _, offer := range r.offers[language] {
			for _, release := range offer.Releases {
				if server.Key == offer.ID+"-"+release.Version && (server.DisplayName == offer.Name+" "+release.Version || release.Method == "toolchain") {
					return label, offer.Icon
				}
			}
		}
	}
	return label, icon
}

func serverFocus(language i18n.Language, focus string) string {
	switch focus {
	case "diagnostics":
		return i18n.Shared(language, "desktop.languageServers.diagnostics")
	case "lint-format":
		return i18n.Shared(language, "desktop.languageServers.lintFormat")
	case "framework":
		return i18n.Shared(language, "desktop.languageServers.framework")
	}
	return ""
}

func (w *window) serverReleaseRows(language i18n.Language, row LanguageServerLanguage) bool {
	l := w.languageServers
	r := &l.downloads.upstream
	if r.fetch == nil {
		return false
	}
	switch r.status {
	case marketLoading:
		ui.Text(i18n.Shared(language, "native.loading")).Color(w.bp.sub).FontSize(buildSmall)
		return true
	case marketFailed:
		ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
			ui.Text(i18n.Shared(language, "desktop.languageServers.releasesFailed")).Shrink(1).Ellipsis().Color(w.bp.sub).FontSize(buildSmall)
			if ui.Button(i18n.Shared(language, "ui.retry")).Outline().Small().Clicked() {
				r.status = marketLoading
				r.request++
			}
		})
		return true
	}
	shown := false
	for _, offer := range r.offers[row.ID] {
		if len(offer.Releases) == 0 {
			continue
		}
		if !shown && len(l.rows[row.ID].Form.Servers) == 0 {
			ui.Text(i18n.Shared(language, "desktop.languageServers.official")).FontSize(buildSmall).Color(w.bp.sub).PadLeft(8)
		}
		shown = true
		ui.Key("release:" + offer.ID)
		ui.Row().FillWidth().MinWidth(0).PadX(8).Height(36).Gap(8).Items(ui.Center).Children(func() {
			w.serverLogo(offer.Icon, row)
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(offer.Name).FontSize(buildFont).Color(w.bp.text).Ellipsis().EllipsisTooltip(true)
				detail := offer.Requires
				if offer.ToolVersion != "" {
					detail += " " + offer.ToolVersion
				}
				if focus := serverFocus(language, offer.Focus); focus != "" {
					if detail != "" {
						focus += " · " + detail
					}
					detail = focus
				}
				if detail != "" {
					ui.Text(detail).FontSize(buildTiny).Color(w.bp.sub).Ellipsis().EllipsisTooltip(true)
				}
			})
			if offer.Method == "toolchain" {
				ui.Text(i18n.Shared(language, "desktop.languageServers.toolchain")).FontSize(buildSmall).Color(w.bp.sub)
				if ui.Button(i18n.Shared(language, "desktop.languageServers.useLocal")).Outline().Small().Disabled(l.busy() || l.locked() || r.dialog != nil).Clicked() {
					w.showServerDownload(offer, offer.Releases[0])
				}
				return
			}
			choice, choices, selected := serverVersion(offer, r.selected[offer.ID])
			label := func(key string) string {
				if key == "latest" || key == "compatible" {
					_, _, release := serverVersion(offer, key)
					title := i18n.Shared(language, "desktop.languageServers.latest")
					if key == "compatible" {
						title = i18n.Shared(language, "desktop.languageServers.compatible")
					}
					if release.Version != "" {
						title += " · " + release.Version
					}
					return title
				}
				return key
			}
			if len(choices) > 1 {
				if ui.Select(&choice, choices, label).Width(184).Label(i18n.Shared(language, "desktop.languageServers.version")).Changed() {
					r.selected[offer.ID] = choice
				}
			} else {
				ui.Text(label(choice)).FontSize(buildSmall).Color(w.bp.sub)
			}
			labelDownload := i18n.Shared(language, "native.download")
			disabled := selected.Version == "" || l.busy() || l.locked() || r.dialog != nil
			var download bool
			if w.extent-serverListWidth < 620 {
				download = w.iconButton(icons.Download, labelDownload, disabled)
			} else {
				download = ui.Button(labelDownload).Icon(icons.Download).Outline().Small().Shrink(0).Disabled(disabled).Clicked()
			}
			if download {
				w.showServerDownload(offer, selected)
			}
		})
		if len(offer.Probe) > 0 {
			if _, _, selected := serverVersion(offer, r.selected[offer.ID]); selected.Version == "" {
				ui.Wrap(i18n.Shared(language, "desktop.languageServers.unmatched")).FontSize(buildSmall).Color(w.bp.sub).PadLeft(8)
			}
		}
	}
	return shown
}

// Releases are ordered newest first by the store. A failed probe must leave
// auto-match unresolved, even when a newer stable build is available.
func serverVersion(offer marketplace.ServerOffer, choice string) (string, []string, marketplace.ServerRelease) {
	var choices []string
	if len(offer.Probe) > 0 {
		choices = append(choices, "compatible")
	}
	if slices.ContainsFunc(offer.Releases, func(r marketplace.ServerRelease) bool { return !r.Prerelease }) {
		choices = append(choices, "latest")
	}
	for _, r := range offer.Releases {
		choices = append(choices, r.Version)
	}
	if len(choices) > 0 && !slices.Contains(choices, choice) {
		choice = choices[0]
	}
	for _, r := range offer.Releases {
		if choice == r.Version || (choice == "latest" && !r.Prerelease) {
			return choice, choices, r
		}
		if choice == "compatible" && !r.Prerelease && r.Compatible != "" && strings.HasPrefix(offer.ToolVersion+".", r.Compatible+".") {
			return choice, choices, r
		}
	}
	return choice, choices, marketplace.ServerRelease{}
}
