package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const terminalSettingsOperation = "terminal_settings_view"

type terminalSettingsColors struct {
	Text   [4]uint8 `json:"text"`
	Muted  [4]uint8 `json:"muted"`
	Card   [4]uint8 `json:"card"`
	Line   [4]uint8 `json:"line"`
	Accent [4]uint8 `json:"accent"`
}

type terminalSettingsLabels struct {
	FontTitle            string `json:"fontTitle"`
	FontHelp             string `json:"fontHelp"`
	FontFamily           string `json:"fontFamily"`
	FontSize             string `json:"fontSize"`
	FontWeight           string `json:"fontWeight"`
	FontWeightHelp       string `json:"fontWeightHelp"`
	FontSpacing          string `json:"fontSpacing"`
	FontLigatures        string `json:"fontLigatures"`
	FontLigaturesHelp    string `json:"fontLigaturesHelp"`
	FontNext             string `json:"fontNext"`
	FontPrevious         string `json:"fontPrevious"`
	DefaultShellTitle    string `json:"defaultShellTitle"`
	DefaultShellHelp     string `json:"defaultShellHelp"`
	DefaultShellLabel    string `json:"defaultShellLabel"`
	BehaviorTitle        string `json:"behaviorTitle"`
	ShellIntegration     string `json:"shellIntegration"`
	ShellIntegrationHelp string `json:"shellIntegrationHelp"`
	ClickMove            string `json:"clickMove"`
	ClickMoveHelp        string `json:"clickMoveHelp"`
	OptionAsMeta         string `json:"optionAsMeta"`
	OptionAsMetaHelp     string `json:"optionAsMetaHelp"`
	CtrlVPaste           string `json:"ctrlVPaste"`
	CtrlVPasteHelp       string `json:"ctrlVPasteHelp"`
	WordWrap             string `json:"wordWrap"`
	WordWrapHelp         string `json:"wordWrapHelp"`
	ScrollbackTitle      string `json:"scrollbackTitle"`
	ScrollbackHelp       string `json:"scrollbackHelp"`
	ScrollbackLines      string `json:"scrollbackLines"`
	ScrollbackLess       string `json:"scrollbackLess"`
	ScrollbackMore       string `json:"scrollbackMore"`
	ScrollbackDefault    string `json:"scrollbackDefault"`
	CursorTitle          string `json:"cursorTitle"`
	CursorHelp           string `json:"cursorHelp"`
	CursorShape          string `json:"cursorShape"`
	CursorShapeBlock     string `json:"cursorShapeBlock"`
	CursorShapeBar       string `json:"cursorShapeBar"`
	CursorShapeUnderline string `json:"cursorShapeUnderline"`
	CursorThickness      string `json:"cursorThickness"`
	CursorThin           string `json:"cursorThin"`
	CursorNormal         string `json:"cursorNormal"`
	CursorThick          string `json:"cursorThick"`
}

type terminalSettingsShellChoice struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

type terminalSettingsScrollback struct {
	Value   int `json:"value"`
	Min     int `json:"min"`
	Max     int `json:"max"`
	Default int `json:"default"`
	Step    int `json:"step"`
}

type terminalSettingsCursor struct {
	Shape     string `json:"shape"`
	Thickness string `json:"thickness"`
}

type terminalSettingsConfig struct {
	terminalFontSettings
	Title               string                        `json:"title"`
	Badge               string                        `json:"badge"`
	Dark                bool                          `json:"dark"`
	Colors              terminalSettingsColors        `json:"colors"`
	Labels              terminalSettingsLabels        `json:"labels"`
	ShellsLoaded        bool                          `json:"shellsLoaded"`
	Shells              []terminalSettingsShellChoice `json:"shells"`
	ShellAutoLabel      string                        `json:"shellAutoLabel"`
	ShellMissingLabel   string                        `json:"shellMissingLabel"`
	Shell               string                        `json:"shell"`
	Behavior            TerminalBehavior              `json:"behavior"`
	OptionAsMetaOffered bool                          `json:"optionAsMetaOffered"`
	CtrlVOffered        bool                          `json:"ctrlVOffered"`
	Scrollback          terminalSettingsScrollback    `json:"scrollback"`
	Cursor              terminalSettingsCursor        `json:"cursor"`
}

type terminalSettingsPatch struct {
	Font       *terminalSettingsFont   `json:"font,omitempty"`
	FontPage   *int                    `json:"fontPage,omitempty"`
	Shell      *string                 `json:"shell,omitempty"`
	Behavior   *TerminalBehavior       `json:"behavior,omitempty"`
	Scrollback *int                    `json:"scrollback,omitempty"`
	Cursor     *terminalSettingsCursor `json:"cursor,omitempty"`
}

type terminalProviderKey struct {
	pluginID   string
	providerID string
	version    string
}

// Only the opener and native callbacks share mu with the UI thread. A retired
// host never supplies a session or edits to the next generation, even for the
// same provider and version. Each card publishes a whole value, so only its
// latest pending edit needs to be retained.
type terminalSettingsHost struct {
	key                    terminalProviderKey
	cancel                 context.CancelFunc
	session                TerminalSettingsSession
	mounted, failed, shown bool
	lastConfig             *terminalConfigKey
	fontPage               int

	mu             sync.Mutex
	retired, ready bool
	opened         TerminalSettingsSession
	err            error
	pending        terminalSettingsPatch
}

func (h *terminalSettingsHost) enqueueUpdate(raw json.RawMessage, wake func()) error {
	var patch terminalSettingsPatch
	if err := json.Unmarshal(raw, &patch); err != nil {
		return err
	}
	if patch.Font != nil && !patch.Font.valid() {
		return errors.New("invalid terminal font")
	}
	if patch == (terminalSettingsPatch{}) {
		return errors.New("empty terminal settings patch")
	}
	h.mu.Lock()
	if h.retired {
		h.mu.Unlock()
		return context.Canceled
	}
	if patch.Font != nil {
		h.pending.Font = patch.Font
	}
	if patch.FontPage != nil {
		h.pending.FontPage = patch.FontPage
	}
	if patch.Shell != nil {
		h.pending.Shell = patch.Shell
	}
	if patch.Behavior != nil {
		h.pending.Behavior = patch.Behavior
	}
	if patch.Scrollback != nil {
		h.pending.Scrollback = patch.Scrollback
	}
	if patch.Cursor != nil {
		h.pending.Cursor = patch.Cursor
	}
	h.mu.Unlock()
	wake()
	return nil
}

func closeTerminalSession(opts Options, s TerminalSettingsSession) {
	if s != nil {
		if err := s.Close(); err != nil {
			reportSettingsError(opts, terminalSettingsOperation, err)
		}
	}
}

func (h *terminalSettingsHost) retire(opts Options) {
	h.mu.Lock()
	h.retired = true
	pending := h.opened
	h.opened = nil
	h.pending = terminalSettingsPatch{}
	h.mu.Unlock()
	h.cancel()
	closeTerminalSession(opts, pending)
	closeTerminalSession(opts, h.session)
	h.session = nil
	h.mounted = false
}

func terminalProviderSelectionKey(p TerminalProviderInfo) string {
	return p.PluginID + "\x00" + p.ProviderID
}

// A restored page or a queued menu request can outlive the provider it named.
func (w *window) checkTerminalPageAvailability() {
	if w.sess.page != pageTerminal {
		return
	}
	if w.ctrl.opts.TerminalProviders == nil || w.ctrl.opts.OpenTerminalSettings == nil || (w.dynamic.loaded && len(w.dynamic.terminalProviders) == 0) {
		w.selectSettingsPage(initialPage, "")
	}
}

func (w *window) closeTerminalSettings() {
	if h := w.terminalSettings; h != nil {
		h.retire(w.ctrl.opts)
		w.terminalSettings = nil
	}
}

func (w *window) endTerminalSettings() {
	if h := w.terminalSettings; h != nil {
		if !h.shown {
			w.closeTerminalSettings()
			return
		}
		h.shown = false
	}
}

func (w *window) drainTerminalSettingsUpdates(h *terminalSettingsHost) {
	h.mu.Lock()
	patch := h.pending
	h.pending = terminalSettingsPatch{}
	h.mu.Unlock()
	if patch == (terminalSettingsPatch{}) || w.pluginRegistryChanged.Load() || w.sess.finished.Load() {
		return
	}
	if guard, ok := h.session.(interface{ Check() error }); ok && guard.Check() != nil {
		// log-exempt: 用户取消：插件事务撤销了尚未应用的修改。
		return
	}
	if patch.FontPage != nil && *patch.FontPage >= 0 && *patch.FontPage <= max(0, len(w.fonts.families)-1)/terminalFontPageSize {
		h.fontPage = *patch.FontPage
	}
	if patch.Font != nil {
		w.setTerminalFont(*patch.Font)
	}
	if patch.Shell != nil {
		stored := w.sess.values.TerminalShell
		if *patch.Shell != stored && !(stored != "" && sameShell(*patch.Shell, stored)) {
			w.setTerminalShell(*patch.Shell, false)
		}
	}
	if patch.Behavior != nil {
		w.setTerminalBehavior(*patch.Behavior, false)
	}
	if patch.Scrollback != nil {
		w.setTerminalScrollback(*patch.Scrollback, false)
	}
	if patch.Cursor != nil {
		w.setTerminalCursor(patch.Cursor.Shape, patch.Cursor.Thickness, false)
	}
}

func colorToRGBA8(c gfx.Color) [4]uint8 {
	clamp := func(v float32) uint8 {
		if v <= 0 {
			return 0
		}
		if v >= 1 {
			return 255
		}
		return uint8(v*255 + 0.5)
	}
	return [4]uint8{clamp(c.Red), clamp(c.Green), clamp(c.Blue), clamp(c.Alpha)}
}

// Shell facts are loaded once per window. Avoid localizing, resolving Core
// preferences and marshaling the whole configuration on every repaint.
type terminalConfigKey struct {
	font                    terminalSettingsFont
	fontsLoaded             bool
	fontPage                int
	text                    *i18n.Messages
	language                i18n.Language
	palette                 palette
	dark, loaded            bool
	shell, shape, thickness string
	behavior                TerminalBehavior
	lines                   int
}

func (w *window) terminalSettingsConfigJSON(provider TerminalProviderInfo) []byte {
	language := w.marketLanguage()
	settings := &w.text.Settings
	state := &w.terminal
	shellLabels := state.shellLabels(settings)
	shells := make([]terminalSettingsShellChoice, len(state.shells))
	for i, choice := range state.shells {
		shells[i] = terminalSettingsShellChoice{Path: choice.Path, Label: shellLabels[i]}
	}
	storedShell := w.sess.values.TerminalShell
	missingLabel := ""
	if storedShell != "" {
		if !state.loaded {
			missingLabel = storedShell
		} else {
			missingLabel = settings.TerminalShellMissing(storedShell)
		}
	}
	scrollback := terminalSettingsScrollback{
		Value: w.sess.values.TerminalScrollback,
		Step:  scrollbackStep,
	}
	cursor := terminalSettingsCursor{
		Shape:     w.sess.values.TerminalCursorShape,
		Thickness: w.sess.values.TerminalCursorThickness,
	}
	if prefs, ok := w.resolveWorkbenchPreferences(w.storedWorkbenchPreferences()); ok {
		scrollback = terminalSettingsScrollback{
			Value:   prefs.TerminalScrollback.Value,
			Min:     prefs.TerminalScrollback.Min,
			Max:     prefs.TerminalScrollback.Max,
			Default: prefs.TerminalScrollback.Default,
			Step:    scrollbackStep,
		}
		cursor = terminalSettingsCursor{
			Shape:     prefs.TerminalCursorShape.Value,
			Thickness: prefs.TerminalCursorThickness.Value,
		}
	}
	cfg := terminalSettingsConfig{
		terminalFontSettings: w.terminalFontSettings(),
		Title:                settings.Terminal,
		Badge:                provider.Title,
		Dark:                 w.dark,
		Colors: terminalSettingsColors{
			Text:   colorToRGBA8(w.pal.text),
			Muted:  colorToRGBA8(w.pal.muted),
			Card:   colorToRGBA8(w.pal.card),
			Line:   colorToRGBA8(w.pal.line),
			Accent: colorToRGBA8(w.pal.accent),
		},
		Labels: terminalSettingsLabels{
			FontTitle:            i18n.Shared(language, "desktop.settings.fonts"),
			FontHelp:             i18n.Shared(language, "desktop.settings.terminal.fontHelp"),
			FontFamily:           i18n.Shared(language, "settings.editor.fontFamily"),
			FontSize:             i18n.Shared(language, "settings.editor.fontSize"),
			FontWeight:           i18n.Shared(language, "desktop.settings.fontsWeight"),
			FontWeightHelp:       i18n.Shared(language, "desktop.settings.fontsWeightHelp"),
			FontSpacing:          i18n.Shared(language, "desktop.settings.fontsLineSpacing"),
			FontLigatures:        i18n.Shared(language, "settings.editor.fontLigatures"),
			FontLigaturesHelp:    i18n.Shared(language, "settings.editor.fontLigaturesDescription"),
			FontNext:             i18n.Shared(language, "desktop.settings.terminal.fontNext"),
			FontPrevious:         i18n.Shared(language, "desktop.settings.terminal.fontPrevious"),
			DefaultShellTitle:    settings.TerminalShell,
			DefaultShellHelp:     settings.TerminalShellHelp,
			DefaultShellLabel:    settings.TerminalShell,
			BehaviorTitle:        i18n.Shared(language, "desktop.settings.terminal.behavior"),
			ShellIntegration:     i18n.Shared(language, "desktop.settings.terminal.shellIntegration"),
			ShellIntegrationHelp: i18n.Shared(language, "desktop.settings.terminal.shellIntegrationHelp"),
			ClickMove:            i18n.Shared(language, "desktop.settings.terminal.clickMove"),
			ClickMoveHelp:        i18n.Shared(language, "desktop.settings.terminal.clickMoveHelp"),
			OptionAsMeta:         i18n.Shared(language, "desktop.settings.terminal.optionAsMeta"),
			OptionAsMetaHelp:     i18n.Shared(language, "desktop.settings.terminal.optionAsMetaHelp"),
			CtrlVPaste:           i18n.Shared(language, "desktop.settings.terminal.ctrlVPaste"),
			CtrlVPasteHelp:       i18n.Shared(language, "desktop.settings.terminal.ctrlVPasteHelp"),
			WordWrap:             i18n.Shared(language, "desktop.settings.terminal.wordWrap"),
			WordWrapHelp:         i18n.Shared(language, "desktop.settings.terminal.wordWrapHelp"),
			ScrollbackTitle:      i18n.Shared(language, "desktop.settings.terminal.scrollback"),
			ScrollbackHelp:       i18n.Shared(language, "desktop.settings.terminal.scrollbackHelp"),
			ScrollbackLines:      i18n.Shared(language, "desktop.settings.terminal.scrollbackLines"),
			ScrollbackLess:       i18n.Shared(language, "desktop.settings.terminal.scrollbackLess"),
			ScrollbackMore:       i18n.Shared(language, "desktop.settings.terminal.scrollbackMore"),
			ScrollbackDefault:    i18n.Shared(language, "desktop.settings.terminal.scrollbackDefault"),
			CursorTitle:          i18n.Shared(language, "desktop.settings.terminal.cursor"),
			CursorHelp:           i18n.Shared(language, "desktop.settings.terminal.cursorHelp"),
			CursorShape:          i18n.Shared(language, "desktop.settings.terminal.cursorShape"),
			CursorShapeBlock:     i18n.Shared(language, "desktop.settings.terminal.cursorShapeBlock"),
			CursorShapeBar:       i18n.Shared(language, "desktop.settings.terminal.cursorShapeBar"),
			CursorShapeUnderline: i18n.Shared(language, "desktop.settings.terminal.cursorShapeUnderline"),
			CursorThickness:      i18n.Shared(language, "desktop.settings.terminal.cursorThickness"),
			CursorThin:           i18n.Shared(language, "desktop.settings.terminal.cursorThin"),
			CursorNormal:         i18n.Shared(language, "desktop.settings.terminal.cursorNormal"),
			CursorThick:          i18n.Shared(language, "desktop.settings.terminal.cursorThick"),
		},
		ShellsLoaded:        state.loaded,
		Shells:              shells,
		ShellAutoLabel:      settings.TerminalShellAuto(state.effective(settings)),
		ShellMissingLabel:   missingLabel,
		Shell:               storedShell,
		Behavior:            w.sess.values.TerminalBehavior,
		OptionAsMetaOffered: optionAsMetaOffered,
		CtrlVOffered:        ctrlVOffered,
		Scrollback:          scrollback,
		Cursor:              cursor,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		reportSettingsError(w.ctrl.opts, terminalSettingsOperation, err)
		return nil
	}
	return data
}

func (w *window) selectTerminalProvider(providers []TerminalProviderInfo) TerminalProviderInfo {
	for _, p := range providers {
		if terminalProviderSelectionKey(p) == w.terminalProviderKey {
			return p
		}
	}
	w.terminalProviderKey = terminalProviderSelectionKey(providers[0])
	return providers[0]
}

// terminalPage hosts the selected enabled terminal provider plugin's native Viva settings
// view. When multiple providers are enabled, a compact provider chooser sits above the
// plugin's own scrollable surface.
func (w *window) terminalPage() {
	language := w.marketLanguage()
	providers := w.dynamic.terminalProviders
	if len(providers) == 0 || w.pluginRegistryChanged.Load() || w.sess.finished.Load() {
		w.terminalSettingsLoading(language)
		return
	}
	w.terminal.begin()
	w.fonts.begin()
	provider := w.selectTerminalProvider(providers)
	if len(providers) > 1 {
		keys := make([]string, len(providers))
		titleCounts := make(map[string]int, len(providers))
		for i, p := range providers {
			keys[i] = terminalProviderSelectionKey(p)
			titleCounts[p.Title]++
		}
		providerLabel := func(k string) string {
			for _, p := range providers {
				if terminalProviderSelectionKey(p) == k {
					if titleCounts[p.Title] > 1 {
						return p.Title + " (" + p.PluginID + ")"
					}
					return p.Title
				}
			}
			return k
		}
		label := i18n.Shared(language, "desktop.pluginSettings.contributor")
		ui.Row().FillWidth().Shrink(0).PadSides(12, contentPad, 0, contentPad).Gap(12).Items(ui.Center).Children(func() {
			ui.Text(label).FontSize(12).Color(w.pal.muted).Shrink(0)
			ui.Part("terminal-provider")
			ui.Select(&w.terminalProviderKey, keys, providerLabel).Width(selectWidth).Label(label)
		})
		provider = w.selectTerminalProvider(providers)
	}

	key := terminalProviderKey{
		pluginID:   provider.PluginID,
		providerID: provider.ProviderID,
		version:    provider.Version,
	}
	if w.terminalSettings != nil && w.terminalSettings.key != key {
		w.closeTerminalSettings()
	}
	if w.terminalSettings == nil {
		w.openTerminalSettingsHost(key)
	}
	h := w.terminalSettings
	h.shown = true

	if h.failed {
		w.terminalSettingsErrorState(language, func() {
			w.closeTerminalSettings()
		})
		return
	}

	if !h.mounted {
		h.mu.Lock()
		ready, err := h.ready, h.err
		h.session, h.opened = h.opened, nil
		h.mu.Unlock()
		if !ready {
			w.terminalSettingsLoading(language)
			return
		}
		if err == nil && h.session == nil {
			err = errors.New("missing terminal settings session")
		}
		if err == nil {
			err = h.session.Mount()
		}
		if err != nil {
			w.failTerminalSettings(h, err)
			return
		}
		h.mounted = true
	}

	w.drainTerminalSettingsUpdates(h)
	values := &w.sess.values
	config := terminalConfigKey{
		font: terminalFontValue(values.Fonts), fontsLoaded: w.fonts.loaded, fontPage: h.fontPage,
		text: w.text, language: w.marketLanguage(), palette: w.pal, dark: w.dark,
		loaded: w.terminal.loaded, shell: values.TerminalShell, behavior: values.TerminalBehavior,
		lines: values.TerminalScrollback, shape: values.TerminalCursorShape, thickness: values.TerminalCursorThickness,
	}
	if h.lastConfig == nil || *h.lastConfig != config {
		cfg := w.terminalSettingsConfigJSON(provider)
		if err := h.session.Configure(cfg); err != nil {
			w.failTerminalSettings(h, err)
			return
		}
		h.lastConfig = &config
	}
	ui.Key("terminal-settings:" + w.terminalProviderKey)
	var viewErr error
	ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
		viewErr = h.session.View()
	})
	if restarted, ok := errors.AsType[*nativeplugin.TerminalRestartedError](viewErr); ok {
		reportSettingsError(w.ctrl.opts, terminalSettingsOperation, restarted)
		viewErr = nil
	}
	if viewErr != nil {
		w.failTerminalSettings(h, viewErr)
		return
	}
	// Input can be delivered in this pass; apply it before a footer action.
	// The callback has requested another frame for the normalized readback.
	w.drainTerminalSettingsUpdates(h)
}

func (w *window) failTerminalSettings(h *terminalSettingsHost, err error) {
	reportSettingsError(w.ctrl.opts, terminalSettingsOperation, err)
	h.retire(w.ctrl.opts)
	h.failed = true
	w.inv.Invalidate()
}

func (w *window) terminalSettingsLoading(language i18n.Language) {
	ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).Center().Children(func() {
		ui.Text(i18n.Shared(language, "native.loading")).FontSize(13).Color(w.pal.muted)
	})
}

func (w *window) openTerminalSettingsHost(key terminalProviderKey) {
	ctx, cancel := context.WithCancel(context.Background())
	h := &terminalSettingsHost{key: key, cancel: cancel}
	w.terminalSettings = h
	opts := w.ctrl.opts
	wake := func() {
		if ctx.Err() == nil {
			w.inv.Invalidate()
		}
	}
	go func() {
		session, err := opts.OpenTerminalSettings(ctx, key.pluginID, key.providerID, func(raw json.RawMessage) error {
			if ctx.Err() != nil || w.pluginRegistryChanged.Load() || w.sess.finished.Load() {
				return context.Canceled
			}
			return h.enqueueUpdate(raw, wake)
		}, wake)
		h.mu.Lock()
		if h.retired {
			h.mu.Unlock()
			closeTerminalSession(opts, session)
			return
		}
		h.ready, h.opened, h.err = true, session, err
		h.mu.Unlock()
		wake()
	}()
}

func (w *window) terminalSettingsErrorState(language i18n.Language, retry func()) {
	ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).Center().Gap(10).Children(func() {
		ui.Wrap(i18n.Shared(language, "desktop.pluginSettings.failed")).FontSize(13).Color(w.pal.danger).TextCenter().Width(emptyWidth)
		if ui.Button(i18n.Shared(language, "desktop.pluginSettings.reload")).Outline().Clicked() {
			retry()
		}
	})
}
