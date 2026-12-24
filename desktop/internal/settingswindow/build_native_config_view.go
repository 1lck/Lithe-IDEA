package settingswindow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildconfig"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const buildNativeConfigTimeout = 120 * time.Second

// WorkspaceBuildNativeConfig describes one detected build instance whose build system
// exposes provider-owned native configuration.
type WorkspaceBuildNativeConfig struct {
	InstanceID         string
	PluginID           string
	BuildSystemID      string
	Name               string
	Root               string
	ProjectKey         string
	OptionsRevision    uint64
	ModelInputRevision uint64
	Trusted            bool
}

// BuildNativeConfigSession pairs a target metadata snapshot with its host-captured
// native configuration baseline.
type BuildNativeConfigSession struct {
	Target   WorkspaceBuildNativeConfig
	Captured buildconfig.CapturedSnapshot
}

// BuildNativeConfigHost is implemented by the workbench to read and conditionally save
// build-provider native configuration off the settings window thread.
type BuildNativeConfigHost interface {
	ReadBuildNativeConfiguration(ctx context.Context, instanceID string, allowProjectTool, userInitiated bool) (BuildNativeConfigSession, error)
	SaveBuildNativeConfiguration(ctx context.Context, session BuildNativeConfigSession, edits core.BuildConfigurationEdits) (BuildNativeConfigSession, error)
	IsBuildNativeConfigurationStale(session BuildNativeConfigSession) bool
}

type nativeFieldControl struct {
	kind     string
	base     json.RawMessage
	override bool
	text     string
	flag     bool
	items    []string
	itemKeys []uint64
	nextKey  uint64
}

func newNativeFieldControl(field core.BuildConfigurationField) *nativeFieldControl {
	base := cloneJSON(field.Value)
	c := &nativeFieldControl{kind: field.Kind, base: base}
	if !isJSONNull(base) {
		c.override = true
		c.loadJSON(base)
	}
	return c
}

func (c *nativeFieldControl) loadJSON(raw json.RawMessage) {
	switch c.kind {
	case core.BuildConfigurationFieldBoolean:
		var v bool
		if err := json.Unmarshal(raw, &v); err == nil {
			c.flag = v
		}
	case core.BuildConfigurationFieldStringList:
		var v []string
		if err := json.Unmarshal(raw, &v); err == nil {
			c.items = append([]string(nil), v...)
			c.itemKeys = make([]uint64, len(c.items))
			for i := range c.itemKeys {
				c.nextKey++
				c.itemKeys[i] = c.nextKey
			}
		} else {
			c.items = nil
			c.itemKeys = nil
		}
	default:
		var v string
		if err := json.Unmarshal(raw, &v); err == nil {
			c.text = v
		} else {
			c.text = ""
		}
	}
}

func (c *nativeFieldControl) seedFrom(effective json.RawMessage) {
	if !isJSONNull(effective) {
		c.loadJSON(effective)
		return
	}
	c.text = ""
	c.flag = false
	c.items = nil
	c.itemKeys = nil
}

func (c *nativeFieldControl) raw() json.RawMessage {
	if !c.override {
		return json.RawMessage("null")
	}
	switch c.kind {
	case core.BuildConfigurationFieldBoolean:
		if c.flag {
			return json.RawMessage("true")
		}
		return json.RawMessage("false")
	case core.BuildConfigurationFieldStringList:
		items := c.items
		if items == nil {
			items = []string{}
		}
		data, err := json.Marshal(items)
		if err != nil {
			return json.RawMessage("[]")
		}
		return data
	default:
		data, err := json.Marshal(c.text)
		if err != nil {
			return json.RawMessage(`""`)
		}
		return data
	}
}

func (c *nativeFieldControl) dirty() bool {
	return !buildconfig.ValuesEqual(c.base, c.raw())
}

func cloneJSON(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage("null")
	}
	return append(json.RawMessage(nil), trimmed...)
}

func isJSONNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

type buildNativeConfigJob struct {
	projectKey       string
	instanceID       string
	allowProjectTool bool
	userInitiated    bool
	saving           bool
	session          BuildNativeConfigSession
	edits            core.BuildConfigurationEdits
}

type buildNativeConfigState struct {
	host             BuildNativeConfigHost
	selectedID       string
	projectKey       string
	loaded           bool
	loading          bool
	saving           bool
	stale            bool
	saved            bool
	needsRead        bool
	allowProjectTool bool
	failedOnSave     bool
	failed           error
	session          BuildNativeConfigSession
	controls         map[string]map[string]*nativeFieldControl
	generation       uint64

	effect    *ui.EffectState[BuildNativeConfigSession, *buildNativeConfigJob]
	activeJob *buildNativeConfigJob
}

func newBuildNativeConfigState(host BuildNativeConfigHost) *buildNativeConfigState {
	s := &buildNativeConfigState{
		host:     host,
		controls: make(map[string]map[string]*nativeFieldControl),
	}
	if host != nil {
		s.effect = ui.NewEffectKeyed[BuildNativeConfigSession, *buildNativeConfigJob](func(parent context.Context, job *buildNativeConfigJob) (BuildNativeConfigSession, error) {
			ctx, cancel := context.WithTimeout(parent, buildNativeConfigTimeout)
			defer cancel()
			if job.saving {
				return host.SaveBuildNativeConfiguration(ctx, job.session, job.edits)
			}
			return host.ReadBuildNativeConfiguration(ctx, job.instanceID, job.allowProjectTool, job.userInitiated)
		})
	}
	return s
}

func (s *buildNativeConfigState) busy() bool {
	return s != nil && (s.loading || s.saving)
}

func (s *buildNativeConfigState) anyDirty() bool {
	if s == nil {
		return false
	}
	for _, fields := range s.controls {
		for _, ctrl := range fields {
			if ctrl.dirty() {
				return true
			}
		}
	}
	return false
}

func (s *buildNativeConfigState) sourceDirty(sourceID string) bool {
	for _, ctrl := range s.controls[sourceID] {
		if ctrl.dirty() {
			return true
		}
	}
	return false
}

func (s *buildNativeConfigState) sourceEditable(sourceID string) bool {
	for _, src := range s.session.Captured.Sources {
		if src.Source.ID == sourceID {
			return src.Editable && src.Source.Writable && src.Source.Scope != core.BuildConfigurationScopeInstallation
		}
	}
	return false
}

func (s *buildNativeConfigState) clearViewState(instanceID, projectKey string) {
	s.selectedID = instanceID
	s.projectKey = projectKey
	s.loaded = false
	s.loading = false
	s.saving = false
	s.stale = false
	s.saved = false
	s.needsRead = false
	s.allowProjectTool = false
	s.failed = nil
	s.failedOnSave = false
	s.session = BuildNativeConfigSession{}
	s.controls = make(map[string]map[string]*nativeFieldControl)
	s.activeJob = nil
	s.generation++
}

func (s *buildNativeConfigState) applySession(session BuildNativeConfigSession) {
	s.session = session
	s.loaded = true
	s.stale = false
	s.needsRead = false
	s.generation++
	s.controls = make(map[string]map[string]*nativeFieldControl, len(session.Captured.Sources))
	for _, src := range session.Captured.Sources {
		fields := make(map[string]*nativeFieldControl, len(src.Source.Fields))
		for _, field := range src.Source.Fields {
			fields[field.ID] = newNativeFieldControl(field)
		}
		s.controls[src.Source.ID] = fields
	}
}

func (s *buildNativeConfigState) resetSource(sourceID string) {
	for _, src := range s.session.Captured.Sources {
		if src.Source.ID != sourceID {
			continue
		}
		fields := make(map[string]*nativeFieldControl, len(src.Source.Fields))
		for _, field := range src.Source.Fields {
			fields[field.ID] = newNativeFieldControl(field)
		}
		s.controls[sourceID] = fields
		s.saved = false
		return
	}
}

func (s *buildNativeConfigState) startRead(instanceID, projectKey string, allowProjectTool, userInitiated bool) {
	if s == nil || s.host == nil || s.busy() {
		return
	}
	if s.selectedID != instanceID || s.projectKey != projectKey {
		s.clearViewState(instanceID, projectKey)
	}
	if allowProjectTool {
		s.allowProjectTool = true
	}
	s.loading = true
	s.saving = false
	s.saved = false
	s.failed = nil
	s.failedOnSave = false
	s.needsRead = false
	s.stale = false
	s.generation++
	s.activeJob = &buildNativeConfigJob{
		projectKey:       projectKey,
		instanceID:       instanceID,
		allowProjectTool: allowProjectTool,
		userInitiated:    userInitiated,
	}
}

func (s *buildNativeConfigState) startSave(source core.BuildConfigurationSource) {
	if s == nil || s.host == nil || s.busy() || s.stale || !s.loaded {
		return
	}
	values := make(map[string]json.RawMessage)
	fields := s.controls[source.ID]
	for _, field := range source.Fields {
		ctrl := fields[field.ID]
		if ctrl == nil || !ctrl.dirty() {
			continue
		}
		values[field.ID] = ctrl.raw()
	}
	if len(values) == 0 {
		return
	}
	s.saving = true
	s.loading = false
	s.saved = false
	s.failed = nil
	s.failedOnSave = false
	s.activeJob = &buildNativeConfigJob{
		projectKey: s.projectKey,
		instanceID: s.selectedID,
		saving:     true,
		session:    s.session,
		edits: core.BuildConfigurationEdits{
			SourceID: source.ID,
			Revision: source.Revision,
			Values:   values,
		},
	}
}

func (s *buildNativeConfigState) take() {
	if s == nil || s.effect == nil {
		return
	}
	session, err, ok := s.effect.Take()
	if !ok {
		return
	}
	job := s.activeJob
	s.loading = false
	s.saving = false
	if job == nil || job.instanceID != s.selectedID || job.projectKey != s.projectKey {
		return
	}
	if job.saving {
		if err != nil {
			s.failed = err
			s.failedOnSave = true
			if errors.Is(err, buildconfig.ErrCommitted) {
				s.stale = true
				s.loaded = false
			}
			return
		}
		s.applySession(session)
		s.failed = nil
		s.failedOnSave = false
		s.saved = true
		return
	}
	if err != nil {
		if errors.Is(err, buildconfig.ErrExplicitReadRequired) {
			s.needsRead = true
			s.failed = nil
			s.failedOnSave = false
			s.loaded = false
			return
		}
		s.failed = err
		s.failedOnSave = false
		s.needsRead = false
		return
	}
	s.applySession(session)
	s.failed = nil
	s.failedOnSave = false
	s.saved = false
}

func (s *buildNativeConfigState) declare() {
	if s == nil || s.effect == nil || s.activeJob == nil {
		return
	}
	ui.Effect(s.effect, s.activeJob)
}

func (w *window) ensureBuildNativeConfig() *buildNativeConfigState {
	if w.buildNativeConfig == nil {
		w.buildNativeConfig = newBuildNativeConfigState(w.ctrl.opts.BuildNativeConfig)
	}
	return w.buildNativeConfig
}

func (w *window) buildNativeConfigSection(language i18n.Language, targets []WorkspaceBuildNativeConfig) {
	if w.ctrl.opts.BuildNativeConfig == nil || len(targets) == 0 {
		return
	}
	s := w.ensureBuildNativeConfig()
	s.take()

	selectedIdx := 0
	found := false
	for i, target := range targets {
		if target.InstanceID == s.selectedID {
			selectedIdx = i
			found = true
			break
		}
	}
	target := targets[selectedIdx]
	if !found || s.projectKey != target.ProjectKey {
		s.clearViewState(target.InstanceID, target.ProjectKey)
		s.startRead(target.InstanceID, target.ProjectKey, false, false)
	} else if !s.loaded && !s.busy() && !s.needsRead && s.failed == nil && !s.stale {
		s.startRead(target.InstanceID, target.ProjectKey, false, false)
	}
	if s.loaded && !s.busy() && s.host.IsBuildNativeConfigurationStale(s.session) {
		s.stale = true
	}

	b := &w.bp
	busy := s.busy()
	title := i18n.Shared(language, "desktop.buildNativeConfig.title")
	help := i18n.Shared(language, "desktop.buildNativeConfig.help")
	ui.Row().Height(12).Shrink(0)
	ui.Part("build-native-config")
	w.section(title, help, func() {
		if len(targets) == 1 {
			w.tag(tagPlain, targets[0].Name)
		} else {
			ids := make([]string, len(targets))
			names := make(map[string]string, len(targets))
			targetByID := make(map[string]WorkspaceBuildNativeConfig, len(targets))
			for i, t := range targets {
				ids[i] = t.InstanceID
				targetByID[t.InstanceID] = t
				names[t.InstanceID] = t.Name
				if t.Root != "" {
					names[t.InstanceID] = t.Name + " (" + t.Root + ")"
				}
			}
			chosen := s.selectedID
			ui.Part("instance")
			if ui.Select(&chosen, ids, func(id string) string { return names[id] }).
				Label(i18n.Shared(language, "desktop.buildNativeConfig.instanceLabel")).
				Disabled(busy).Shrink(0).Changed() && chosen != s.selectedID {
				next := targetByID[chosen]
				s.startRead(next.InstanceID, next.ProjectKey, false, true)
			}
		}
		if s.needsRead {
			ui.Part("read-explicit")
			if w.button(buttonPrimary, i18n.Shared(language, "desktop.buildNativeConfig.readWithProjectTool"), busy) {
				s.startRead(s.selectedID, s.projectKey, true, true)
			}
		} else {
			reloadLabel := i18n.Shared(language, "desktop.buildNativeConfig.reload")
			if s.anyDirty() {
				reloadLabel = i18n.Shared(language, "desktop.buildNativeConfig.discardReload")
			}
			ui.Part("reload")
			if w.button(buttonSmall, reloadLabel, busy) {
				s.startRead(s.selectedID, s.projectKey, s.allowProjectTool, true)
			}
		}
	}, func() {
		ui.Column().FillWidth().MinWidth(0).PadSides(4, 12, 12, 12).Gap(10).Children(func() {
			if busy {
				statusText := i18n.Shared(language, "desktop.buildNativeConfig.loading")
				if s.saving {
					statusText = i18n.Shared(language, "desktop.buildNativeConfig.saving")
				}
				ui.Text(statusText).FontSize(buildSmall).Color(b.sub)
			}
			if s.needsRead {
				w.box(boxInfo, func(words gfx.Color) {
					boxIcon(icons.Info, words)
					boxText(i18n.Shared(language, "desktop.buildNativeConfig.explicitReadNotice"), words)
				})
				return
			}
			if s.stale {
				w.box(boxWarn, func(words gfx.Color) {
					boxIcon(icons.CircleAlert, words)
					boxText(i18n.Shared(language, "desktop.buildNativeConfig.stale"), words)
				})
			}
			if s.failed != nil {
				kind, message := buildNativeConfigFailure(language, s.failed, s.failedOnSave)
				icon := icons.CircleAlert
				if kind == boxErr {
					icon = icons.CircleX
				}
				w.box(kind, func(words gfx.Color) {
					boxIcon(icon, words)
					boxText(message, words)
				})
			}
			if s.saved {
				ui.Text(i18n.Shared(language, "desktop.buildNativeConfig.saved")).FontSize(buildSmall).Color(b.ok)
			}
			if !s.loaded {
				return
			}
			if len(s.session.Captured.Sources) == 0 {
				ui.Wrap(i18n.Shared(language, "desktop.buildNativeConfig.emptySources")).FontSize(buildSmall).Color(b.sub)
				return
			}
			ui.Part("sources")
			ui.Column().FillWidth().MinWidth(0).Gap(10).Children(func() {
				var sourceKeys rowkey.Keys
				for _, captured := range s.session.Captured.Sources {
					ui.Key(sourceKeys.Next(captured.Source.ID))
					w.buildNativeConfigSourceCard(language, s, captured, busy)
				}
			})
		})
	})
}

func (w *window) buildNativeConfigSourceCard(language i18n.Language, s *buildNativeConfigState, captured buildconfig.CapturedSource, busy bool) {
	b := &w.bp
	source := captured.Source
	editable := captured.Editable && source.Writable && source.Scope != core.BuildConfigurationScopeInstallation
	disabled := busy || s.stale || !editable
	ui.Column().FillWidth().MinWidth(0).Radius(8).Border(1, b.line).Pad(10).Gap(8).Children(func() {
		ui.Row().FillWidth().MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
			w.tag(tagBlue, buildNativeConfigScopeLabel(language, source.Scope))
			if !editable {
				w.tag(tagPlain, i18n.Shared(language, "desktop.buildNativeConfig.readOnly"))
			}
			ui.Text(source.ID).FontSize(buildSmall).Weight(gfx.WeightSemibold).Color(b.text).Ellipsis().Shrink(1).MinWidth(0)
		})
		pathLabel := i18n.Shared(language, "desktop.buildNativeConfig.sourceFile")
		if editable {
			pathLabel = i18n.Shared(language, "desktop.buildNativeConfig.changesWrittenTo")
		}
		ui.Column().FillWidth().MinWidth(0).Gap(2).Children(func() {
			ui.Text(pathLabel).FontSize(buildTiny).Color(b.sub)
			ui.Wrap(captured.DisplayPath).FontSize(buildMono).Color(b.text).MinWidth(0)
		})
		if len(source.Fields) == 0 {
			ui.Wrap(i18n.Shared(language, "desktop.buildNativeConfig.emptyFields")).FontSize(buildSmall).Color(b.sub)
		} else {
			ui.Part("fields")
			ui.Column().FillWidth().MinWidth(0).Gap(8).Children(func() {
				var fieldKeys rowkey.Keys
				for _, field := range source.Fields {
					ui.Key(fieldKeys.Next(field.ID))
					w.buildNativeConfigFieldRow(language, s, source.ID, field, busy, !editable || s.stale, disabled)
				}
			})
		}
		if editable {
			sourceDirty := s.sourceDirty(source.ID)
			ui.Row().FillWidth().Items(ui.Center).Justify(ui.End).Gap(8).PadTop(2).Children(func() {
				ui.Part("cancel")
				if w.button(buttonSmall, i18n.Shared(language, "desktop.buildNativeConfig.cancel"), busy || !sourceDirty) {
					s.resetSource(source.ID)
				}
				ui.Part("save")
				if w.button(buttonPrimary, i18n.Shared(language, "desktop.buildNativeConfig.save"), busy || s.stale || !sourceDirty) {
					s.startSave(source)
				}
			})
		}
	})
}

func (w *window) buildNativeConfigFieldRow(language i18n.Language, s *buildNativeConfigState, sourceID string, field core.BuildConfigurationField, busy, readOnly, disabled bool) {
	b := &w.bp
	fields := s.controls[sourceID]
	ctrl := fields[field.ID]
	if ctrl == nil {
		return
	}
	effectiveText := formatNativeConfigValue(language, field.EffectiveValue)
	ui.Column().FillWidth().MinWidth(0).Gap(4).PadY(2).Children(func() {
		ui.Row().FillWidth().MinWidth(0).Items(ui.Center).Gap(8).Children(func() {
			ui.Text(field.ID).FontSize(buildFont).Weight(gfx.WeightSemibold).Color(b.text).Ellipsis().Shrink(1).MinWidth(0)
			ui.Spacer()
			ui.Part("override")
			if ui.Checkbox(&ctrl.override, i18n.Shared(language, "desktop.buildNativeConfig.override")).Disabled(disabled).Changed() {
				if ctrl.override {
					ctrl.seedFrom(field.EffectiveValue)
				}
			}
		})
		if !ctrl.override {
			ui.Text(i18n.SharedFormat(language, "desktop.buildNativeConfig.inheritedValue", map[string]string{"value": effectiveText})).
				FontSize(buildSmall).Color(b.sub).Ellipsis()
		} else {
			w.buildNativeConfigFieldInput(language, s, sourceID, field, ctrl, busy, readOnly, disabled)
		}
		ui.Row().FillWidth().MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
			ui.Text(i18n.SharedFormat(language, "desktop.buildNativeConfig.effectiveValue", map[string]string{"value": effectiveText})).
				FontSize(buildTiny).Color(b.sub).Ellipsis().Shrink(1).MinWidth(0)
			w.tag(tagSource, field.EffectiveSource)
		})
	})
}

func (w *window) buildNativeConfigFieldInput(language i18n.Language, s *buildNativeConfigState, sourceID string, field core.BuildConfigurationField, ctrl *nativeFieldControl, busy, readOnly, disabled bool) {
	switch field.Kind {
	case core.BuildConfigurationFieldBoolean:
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			if ui.Switch(&ctrl.flag, "").Label(field.ID).Disabled(disabled).Changed() {
				w.inv.Invalidate()
			}
			stateLabel := i18n.Shared(language, "desktop.buildNativeConfig.boolFalse")
			if ctrl.flag {
				stateLabel = i18n.Shared(language, "desktop.buildNativeConfig.boolTrue")
			}
			ui.Text(stateLabel).FontSize(buildSmall).Color(w.bp.text)
		})
	case core.BuildConfigurationFieldStringList:
		ui.Part("items")
		ui.Column().FillWidth().MinWidth(0).Gap(4).Children(func() {
			removeIdx := -1
			var keys rowkey.Keys
			for idx := range ctrl.items {
				key := fmt.Sprintf("item-%d", idx)
				if idx < len(ctrl.itemKeys) {
					key = fmt.Sprintf("k-%d", ctrl.itemKeys[idx])
				}
				ui.Key(keys.Next(key))
				ui.Row().FillWidth().MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
					before := ctrl.items[idx]
					ui.TextField(&ctrl.items[idx], field.ID, "").ReadOnly(readOnly).Disabled(busy).Grow(1).MinWidth(0).Height(28)
					if ctrl.items[idx] != before {
						w.inv.Invalidate()
					}
					if w.button(buttonSmall, i18n.Shared(language, "desktop.buildNativeConfig.removeItem"), disabled) {
						removeIdx = idx
					}
				})
			}
			if removeIdx >= 0 && !disabled {
				ctrl.items = append(ctrl.items[:removeIdx], ctrl.items[removeIdx+1:]...)
				if removeIdx < len(ctrl.itemKeys) {
					ctrl.itemKeys = append(ctrl.itemKeys[:removeIdx], ctrl.itemKeys[removeIdx+1:]...)
				}
				w.inv.Invalidate()
			}
			ui.Row().FillWidth().Items(ui.Center).Children(func() {
				if w.button(buttonSmall, i18n.Shared(language, "desktop.buildNativeConfig.addItem"), disabled || len(ctrl.items) >= 64) {
					ctrl.items = append(ctrl.items, "")
					ctrl.nextKey++
					ctrl.itemKeys = append(ctrl.itemKeys, ctrl.nextKey)
					w.inv.Invalidate()
				}
			})
		})
	default:
		ui.Row().FillWidth().MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
			before := ctrl.text
			ui.TextField(&ctrl.text, field.ID, "").ReadOnly(readOnly).Disabled(busy).Grow(1).MinWidth(0).Height(30)
			if ctrl.text != before {
				w.inv.Invalidate()
			}
			if field.Kind == core.BuildConfigurationFieldFile || field.Kind == core.BuildConfigurationFieldDirectory {
				gen := s.generation
				kind := field.Kind
				title := field.ID
				if w.button(buttonSmall, i18n.Shared(language, "desktop.buildNativeConfig.browse"), disabled) && !disabled {
					ui.After(func() { w.pickBuildNativeConfigPath(s, gen, sourceID, field.ID, kind, title) })
				}
			}
		})
	}
}

func (w *window) pickBuildNativeConfigPath(s *buildNativeConfigState, generation uint64, sourceID, fieldID, kind, title string) {
	if s == nil || s.generation != generation || s.busy() || s.stale || !s.sourceEditable(sourceID) {
		return
	}
	var path string
	var err error
	if kind == core.BuildConfigurationFieldDirectory {
		path, err = openPluginSettingDirectory(app.OpenDirectoryOptions{Title: title})
	} else {
		var paths []string
		paths, err = openPluginSettingFiles(app.OpenFileOptions{Title: title})
		if len(paths) > 0 {
			path = paths[0]
		}
	}
	// log-exempt: 用户取消：关闭原生文件选择器不修改草稿。
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if w.buildNativeConfig != s || s.generation != generation || s.busy() || s.stale || !s.sourceEditable(sourceID) {
		return
	}
	if err != nil {
		s.failed = err
		s.failedOnSave = false
		if w.ctrl.opts.MarketplaceError != nil {
			w.ctrl.opts.MarketplaceError(err)
		}
		w.inv.Invalidate()
		return
	}
	if path == "" {
		return
	}
	if ctrl := s.controls[sourceID][fieldID]; ctrl != nil {
		ctrl.text = path
		ctrl.override = true
		w.inv.Invalidate()
	}
}

func buildNativeConfigScopeLabel(language i18n.Language, scope string) string {
	switch scope {
	case core.BuildConfigurationScopeInstallation:
		return i18n.Shared(language, "desktop.buildNativeConfig.scopeInstallation")
	case core.BuildConfigurationScopeWorkspace:
		return i18n.Shared(language, "desktop.buildNativeConfig.scopeWorkspace")
	default:
		return i18n.Shared(language, "desktop.buildNativeConfig.scopeUser")
	}
}

func formatNativeConfigValue(language i18n.Language, raw json.RawMessage) string {
	if isJSONNull(raw) {
		return i18n.Shared(language, "desktop.buildNativeConfig.notSet")
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err == nil {
		if b {
			return i18n.Shared(language, "desktop.buildNativeConfig.boolTrue")
		}
		return i18n.Shared(language, "desktop.buildNativeConfig.boolFalse")
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if s == "" {
			return i18n.Shared(language, "desktop.buildNativeConfig.notSet")
		}
		return s
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		if len(list) == 0 {
			return i18n.Shared(language, "desktop.buildNativeConfig.notSet")
		}
		return strings.Join(list, i18n.Shared(language, "desktop.buildNativeConfig.listSeparator"))
	}
	return string(bytes.TrimSpace(raw))
}

func buildNativeConfigFailure(language i18n.Language, err error, saving bool) (int, string) {
	var rejection *core.MarketplaceRejection
	if errors.As(err, &rejection) && rejection.Code == core.BuildUntrustedWorkspace {
		return boxWarn, i18n.Shared(language, "desktop.buildNativeConfig.untrusted")
	}
	if errors.Is(err, buildconfig.ErrCommitted) {
		return boxWarn, i18n.Shared(language, "desktop.buildNativeConfig.committedRefreshFailed")
	}
	if errors.Is(err, buildconfig.ErrConflict) {
		return boxWarn, i18n.Shared(language, "desktop.buildNativeConfig.conflict")
	}
	if errors.Is(err, buildconfig.ErrStale) {
		return boxWarn, i18n.Shared(language, "desktop.buildNativeConfig.stale")
	}
	if saving {
		return boxErr, i18n.Shared(language, "desktop.buildNativeConfig.saveFailed")
	}
	return boxErr, i18n.Shared(language, "desktop.buildNativeConfig.readFailed")
}
