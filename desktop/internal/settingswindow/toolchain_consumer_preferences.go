package settingswindow

import (
	"context"
	"errors"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type consumerPrefKey struct {
	consumerID string
	toolID     string
}

type consumerPrefChoice struct {
	kind  string
	value string
}

func (c consumerPrefChoice) optionKey() string {
	switch c.kind {
	case "home":
		return "home:" + c.value
	case "executable":
		return "executable:" + c.value
	case "inherit:workspace":
		return "inherit:workspace"
	case "inherit:tool":
		return "inherit:tool"
	default:
		return ""
	}
}

func parseConsumerPrefOptionKey(key string) consumerPrefChoice {
	switch {
	case key == "inherit:workspace":
		return consumerPrefChoice{kind: "inherit:workspace"}
	case key == "inherit:tool":
		return consumerPrefChoice{kind: "inherit:tool"}
	case strings.HasPrefix(key, "home:"):
		return consumerPrefChoice{kind: "home", value: strings.TrimPrefix(key, "home:")}
	case strings.HasPrefix(key, "executable:"):
		return consumerPrefChoice{kind: "executable", value: strings.TrimPrefix(key, "executable:")}
	default:
		return consumerPrefChoice{}
	}
}

func (c consumerPrefChoice) toCoreValue() *core.ToolchainConsumerPreferenceValue {
	switch c.kind {
	case "home":
		return &core.ToolchainConsumerPreferenceValue{Fixed: &core.ToolchainFixed{Home: c.value}}
	case "executable":
		return &core.ToolchainConsumerPreferenceValue{Fixed: &core.ToolchainFixed{Executable: c.value}}
	case "inherit:workspace":
		return &core.ToolchainConsumerPreferenceValue{Inherit: "workspace"}
	case "inherit:tool":
		return &core.ToolchainConsumerPreferenceValue{Inherit: "tool"}
	default:
		return nil
	}
}

// consumerPrefsState holds the open project's build-system toolchain overrides
// read from .lithe/run/local.yaml (or legacy local.json), any unapplied drafts,
// and the async load/save Effects. Only the window thread touches its fields.
type consumerPrefsState struct {
	loader ToolchainConsumerPreferencesLoader

	loadEffect *ui.EffectState[toolchain.ConsumerPreferencesSnapshot, int]
	loadKey    int
	loading    bool
	loaded     bool
	stale      bool
	readFailed error
	source     toolchain.ConsumerPreferencesSnapshot

	draft map[consumerPrefKey]consumerPrefChoice

	saveEffect *ui.EffectState[toolchain.ConsumerPreferencesSnapshot, int]
	saveKey    int
	saveSource toolchain.ConsumerPreferencesSnapshot
	saveEdits  []toolchain.ConsumerPreferenceEdit
	saving     bool
	failed     error
}

func newConsumerPrefsState(loader ToolchainLoader) *consumerPrefsState {
	s := &consumerPrefsState{draft: make(map[consumerPrefKey]consumerPrefChoice)}
	prefs, ok := loader.(ToolchainConsumerPreferencesLoader)
	if !ok {
		return s
	}
	s.loader = prefs
	s.loadEffect = ui.NewEffect[toolchain.ConsumerPreferencesSnapshot, int](func(ctx context.Context) (toolchain.ConsumerPreferencesSnapshot, error) {
		return prefs.LoadConsumerPreferences(ctx)
	})
	s.saveEffect = ui.NewEffect[toolchain.ConsumerPreferencesSnapshot, int](func(ctx context.Context) (toolchain.ConsumerPreferencesSnapshot, error) {
		return prefs.SaveConsumerPreferences(ctx, s.saveSource, s.saveEdits)
	})
	return s
}

func (s *consumerPrefsState) available() bool { return s != nil && s.loader != nil }

func (s *consumerPrefsState) busy() bool { return s.available() && (s.loading || s.saving) }

func (s *consumerPrefsState) ensureLoaded() {
	if !s.available() || s.busy() || s.readFailed != nil {
		return
	}
	if !s.loaded || s.stale {
		s.beginLoad()
	}
}

func (s *consumerPrefsState) beginLoad() {
	if !s.available() || s.saving {
		return
	}
	s.loadKey++
	s.loading, s.readFailed = true, nil
}

func (s *consumerPrefsState) markStale() {
	if !s.available() {
		return
	}
	s.stale = true
}

func (s *consumerPrefsState) savedChoice(consumerID, toolID string) consumerPrefChoice {
	for _, entry := range s.source.Entries {
		if entry.ConsumerID == consumerID && entry.ToolID == toolID {
			return consumerPrefChoice{kind: entry.StoredKind, value: entry.StoredValue}
		}
	}
	return consumerPrefChoice{}
}

func (s *consumerPrefsState) shownChoice(consumerID, toolID string) consumerPrefChoice {
	if choice, ok := s.draft[consumerPrefKey{consumerID: consumerID, toolID: toolID}]; ok {
		return choice
	}
	return s.savedChoice(consumerID, toolID)
}

func (s *consumerPrefsState) changed(consumerID, toolID string) bool {
	_, ok := s.draft[consumerPrefKey{consumerID: consumerID, toolID: toolID}]
	return ok
}

func (s *consumerPrefsState) choose(consumerID, toolID string, choice consumerPrefChoice) {
	if !s.available() || !s.loaded || s.busy() {
		return
	}
	key := consumerPrefKey{consumerID: consumerID, toolID: toolID}
	if choice == s.savedChoice(consumerID, toolID) {
		delete(s.draft, key)
		return
	}
	s.draft[key] = choice
}

func (s *consumerPrefsState) drafts() int {
	if !s.available() {
		return 0
	}
	return len(s.draft)
}

func (s *consumerPrefsState) entriesForTool(toolID string) []toolchain.ConsumerPreference {
	if !s.available() || !s.loaded {
		return nil
	}
	var out []toolchain.ConsumerPreference
	for _, entry := range s.source.Entries {
		if entry.ToolID == toolID {
			out = append(out, entry)
		}
	}
	return out
}

func (s *consumerPrefsState) edits() []toolchain.ConsumerPreferenceEdit {
	edits := make([]toolchain.ConsumerPreferenceEdit, 0, len(s.draft))
	for _, entry := range s.source.Entries {
		key := consumerPrefKey{consumerID: entry.ConsumerID, toolID: entry.ToolID}
		choice, ok := s.draft[key]
		if !ok {
			continue
		}
		edits = append(edits, toolchain.ConsumerPreferenceEdit{
			ConsumerID: entry.ConsumerID,
			ToolID:     entry.ToolID,
			Value:      choice.toCoreValue(),
		})
	}
	return edits
}

func (s *consumerPrefsState) beginSave() bool {
	if !s.available() || !s.loaded || s.stale || s.busy() || len(s.draft) == 0 {
		return false
	}
	edits := s.edits()
	if len(edits) == 0 {
		return false
	}
	s.saveSource, s.saveEdits = s.source, edits
	s.saveKey++
	s.saving, s.failed = true, nil
	return true
}

func (s *consumerPrefsState) keepChanged() {
	for key, choice := range s.draft {
		found := false
		for _, entry := range s.source.Entries {
			if entry.ConsumerID == key.consumerID && entry.ToolID == key.toolID {
				found = true
				break
			}
		}
		if !found || choice == s.savedChoice(key.consumerID, key.toolID) {
			delete(s.draft, key)
		}
	}
}

func (s *consumerPrefsState) take() (saveFailed error) {
	if !s.available() {
		return nil
	}
	if source, err, ok := s.loadEffect.Take(); ok {
		s.loading = false
		if err != nil {
			s.readFailed = err
		} else {
			s.source, s.loaded, s.stale, s.readFailed = source, true, false, nil
			if errors.Is(s.failed, toolchain.ErrPinCommitted) {
				s.failed = nil
			}
			s.keepChanged()
		}
	}
	if source, err, ok := s.saveEffect.Take(); ok {
		s.saving = false
		switch {
		case err != nil && errors.Is(err, toolchain.ErrPinCommitted):
			// Write landed on disk, but re-read failed: require a fresh load before retrying.
			s.failed, s.loaded, s.stale = err, false, true
			s.draft = make(map[consumerPrefKey]consumerPrefChoice)
			saveFailed = err
		case err != nil:
			// Conflict or validation failure: preserve drafts for the user to inspect or reload.
			s.failed, saveFailed = err, err
		default:
			s.source, s.loaded, s.stale, s.failed = source, true, false, nil
			s.draft = make(map[consumerPrefKey]consumerPrefChoice)
		}
	}
	return saveFailed
}

func (s *consumerPrefsState) declare() {
	if !s.available() {
		return
	}
	if s.loadKey != 0 {
		ui.Effect(s.loadEffect, s.loadKey)
	}
	if s.saveKey != 0 {
		ui.Effect(s.saveEffect, s.saveKey)
	}
}

// toolchainConsumerOverrides declares the per-build-system override section in
// the project Toolchains detail pane.
func (w *window) toolchainConsumerOverrides(language i18n.Language, scope *toolchainScope, tool *toolchain.Tool, current toolchainResult) {
	t := w.toolchains
	entries := t.consumerPrefs.entriesForTool(tool.ID)
	if len(entries) == 0 {
		return
	}
	projectValue := toolchainEffectiveSummary(language, current)
	options := t.options(language, scope, tool)
	busy := t.busy()
	title := i18n.Shared(language, "desktop.toolchains.consumerOverridesTitle")
	help := i18n.Shared(language, "desktop.toolchains.consumerOverridesHelp")
	ui.Row().Height(12).Shrink(0)
	ui.Part("consumer-overrides")
	w.section(title, help, nil, func() {
		ui.Column().FillWidth().MinWidth(0).PadSides(2, 12, 6, 12).Gap(6).Children(func() {
			var keys rowkey.Keys
			for _, entry := range entries {
				ui.Key(keys.Next(entry.ConsumerID))
				w.toolchainConsumerOverrideRow(language, entry, tool.ID, projectValue, options, busy)
			}
		})
	})
}

func toolchainEffectiveSummary(language i18n.Language, current toolchainResult) string {
	if !current.ok {
		return toolchainReasonLabel(language, current.reason)
	}
	short := midTrim(current.home, 28)
	if current.version != "" {
		return current.version + " · " + short
	}
	return short
}

func (w *window) toolchainConsumerOverrideRow(language i18n.Language, entry toolchain.ConsumerPreference, toolID, projectValue string, options []toolchainOption, busy bool) {
	t := w.toolchains
	b := &w.bp
	choice := t.consumerPrefs.shownChoice(entry.ConsumerID, toolID)
	selectedKey := choice.optionKey()
	changed := t.consumerPrefs.changed(entry.ConsumerID, toolID)

	workspaceValue := projectValue
	if ws, ok := t.consumerPrefs.source.WorkspaceTools[toolID]; ok && ws.Source.Kind == "workspace" && ws.Fixed != nil {
		if ws.Fixed.Home != "" {
			workspaceValue = midTrim(ws.Fixed.Home, 28)
		} else if ws.Fixed.Executable != "" {
			workspaceValue = midTrim(ws.Fixed.Executable, 28)
		}
	}

	keys := []string{"", "inherit:workspace"}
	labels := map[string]string{
		"":                  i18n.SharedFormat(language, "desktop.toolchains.consumerInheritProject", map[string]string{"value": workspaceValue}),
		"inherit:workspace": i18n.SharedFormat(language, "desktop.toolchains.consumerFollowWorkspace", map[string]string{"value": workspaceValue}),
	}
	for _, option := range options {
		if option.auto || option.why != "" || option.home == "" {
			continue
		}
		key := "home:" + option.home
		if _, exists := labels[key]; exists {
			continue
		}
		keys = append(keys, key)
		short := midTrim(option.home, 32)
		if option.version != "" {
			labels[key] = option.version + " · " + short
		} else {
			labels[key] = short
		}
	}
	// Preserve any previously saved or drafted custom home/executable/symbolic value.
	if selectedKey != "" {
		if _, exists := labels[selectedKey]; !exists {
			keys = append(keys, selectedKey)
			switch {
			case selectedKey == "inherit:tool":
				labels[selectedKey] = i18n.SharedFormat(language, "desktop.toolchains.consumerFollowTool", map[string]string{"value": workspaceValue})
			case choice.value != "":
				labels[selectedKey] = midTrim(choice.value, 36)
			default:
				labels[selectedKey] = selectedKey
			}
		}
	}

	ui.Row().FillWidth().MinWidth(0).Items(ui.Center).Gap(8).PadY(2).Children(func() {
		ui.Row().Shrink(1).MinWidth(0).Items(ui.Center).
			HitWith(ui.ID(), entry.ConsumerName, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true}).
			Tooltip(entry.ConsumerID).Children(func() {
			ui.Text(entry.ConsumerName).FontSize(buildFont).Color(b.text).Ellipsis().Shrink(1).MinWidth(0)
		})
		if changed {
			w.tag(tagBlue, i18n.Shared(language, "desktop.toolchains.consumerChanged"))
		} else if choice.kind == "inherit:workspace" || choice.kind == "inherit:tool" {
			w.tag(tagPlain, i18n.Shared(language, "desktop.toolchains.consumerSymbolic"))
		} else if choice.kind != "" {
			w.tag(tagGreen, i18n.Shared(language, "desktop.toolchains.consumerOverridden"))
		}
		ui.Spacer()
		value := selectedKey
		accessLabel := i18n.SharedFormat(language, "desktop.toolchains.consumerChoiceLabel", map[string]string{"consumer": entry.ConsumerName})
		ui.Part("choice")
		sel := ui.Select(&value, keys, func(option string) string {
			return labels[option]
		}).Label(accessLabel).Disabled(busy).Shrink(0)
		if sel.Changed() {
			t.consumerPrefs.choose(entry.ConsumerID, toolID, parseConsumerPrefOptionKey(value))
		}
		if choice.kind != "" {
			ui.Part("reset")
			if w.buttonTip(buttonLinkSmall, i18n.Shared(language, "desktop.toolchains.consumerReset"), i18n.Shared(language, "desktop.toolchains.consumerResetTip"), busy) {
				ui.After(func() {
					t.consumerPrefs.choose(entry.ConsumerID, toolID, consumerPrefChoice{})
				})
			}
		}
	})
}

func consumerPrefsFailureMessage(language i18n.Language, err error) string {
	var coreErr *core.Error
	if errors.Is(err, configfile.ErrTarget) || errors.Is(err, configfile.ErrEncoding) || errors.Is(err, configfile.ErrTooLarge) ||
		(errors.As(err, &coreErr) && coreErr.Code == core.CodeParseFailed) {
		return i18n.Shared(language, "desktop.toolchains.consumerSourceInvalid")
	}
	return toolchainFailureMessage(language, err)
}
