package pluginview

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Host is what a surface lends the views it draws: its theme, its words, its icons and
// the settings page a region sits on.
type Host struct {
	Palette  Palette
	Language i18n.Language
	// Icon is the host icon a node names; ok is false for a name the host does not draw.
	Icon func(name string) (gfx.Icon, bool)
	// Images reads the PNGs of the plugin's package a canvas draws; nil draws none.
	Images *Images
	// Info draws the host's ⓘ for an info text. It is a callback the renderer calls with
	// the paint's own c, as Viva's PageConfig.View is; it keeps no context.
	Info func(text string)
	// Settings is the settings page of a region; nil in a tool window.
	Settings SettingsHost
	// SettingsSection draws a group of form controls in the host's settings style.
	SettingsSection func(title, info string, body func())
}

// SettingsHost is the settings page a region is drawn on. Its rows, tools, drafts and
// action flow stay the page's own: a region shows them, and never stores a value.
type SettingsHost interface {
	// Row draws the page's own row for a declared setting, exactly as the page draws it.
	// It reports false when the page has no such row.
	Row(setting string, key NodeKey) bool
	// Tool draws the toolchain pages' row for a tool the plugin defines or requires; with
	// choose the row is also the tool's picker, whose choice edits the page's toolchain
	// draft. It reports false when the host has no row for it.
	Tool(tool string, choose bool, key NodeKey) bool
	// Binding is the draft of a declared setting for a control bound to it.
	Binding(setting string) (Binding, bool)
	// Action runs a setting action through the page's confirmation flow. It runs
	// after the paint, as a native dialog must.
	Action(action string)
	// ActionEnabled reports whether the action can run now.
	ActionEnabled(action string) bool
}

// Binding is a declared setting's draft, which a control bound to it edits. Exactly
// one of Text, On and Selected is set, by the setting's kind.
type Binding struct {
	Title    string
	Text     *string
	On       *bool
	Selected *int
	// Options are the choices of an enum setting, and OptionLabel their words.
	Options     []int
	OptionLabel func(int) string
	// Editable is false while the draft cannot change: the page is saving, the setting
	// is not editable in the scope shown, or there is no file to write.
	Editable bool
	// Value is the draft value typed as the setting stores it: a number for an integer.
	Value func() any
	// Edited tells the page the control changed the draft.
	Edited func()
}

// NodeKey names a view node by ID or position without changing the current UI
// context. A host applies it only after it knows the node has a row to draw.
type NodeKey struct {
	id    string
	index int
}

// Apply names the container or control declared next. Do not call it on a path
// that can return without drawing that element.
func (k NodeKey) Apply() {
	if k.id != "" {
		ui.Key("#" + k.id)
		return
	}
	ui.KeyInt(k.index)
}

// Draw declares a view in the space its parent gives it. In a tool window the view fills
// the body (fill), and a tree among its top-level nodes takes the height the others leave;
// a tree in a row or a section takes the height of its rows, up to treeRows. In a settings
// region the view takes the width and the height of its content.
func Draw(s *Session, host *Host, fill bool) {
	if s == nil || host == nil {
		return
	}
	// The answer that arrived is drawn in this paint, and a waiting viewport or settings
	// event asks for the paint that sends it.
	if wait := s.Take(); wait > 0 {
		if canvas := ui.Canvas(); canvas != nil {
			canvas.RequestFrameIn(wait)
		}
	}
	r := &renderer{s: s, host: host}
	// The paint measures the width the nodes are laid out in: the view's, less the body's
	// padding in a tool window. It sends open, and later resize; the scroll bars of the
	// body float over it, so they take none of the width.
	if s.measure == nil {
		s.measure = s.measured
	}
	s.inset = 0
	if fill {
		s.inset = 2 * bodyPadding
	}
	root := ui.Column().FillWidth().Gap(10).Draw(s.measure)
	if fill {
		root = root.Fill()
	}
	root.Children(func() {
		r.frame()
		if !s.Drawn() {
			return
		}
		nodes := s.View()
		if fill && !hasTree(nodes) {
			ui.Scroll().FillWidth().Grow(1).Children(func() {
				ui.Column().FillWidth().Gap(10).PadX(bodyPadding).PadY(bodyPadding).Children(func() { r.nodes(nodes) })
			})
			return
		}
		body := ui.Column().FillWidth().Gap(10)
		if fill {
			body = body.Grow(1).PadX(bodyPadding).PadY(bodyPadding)
		}
		r.fillTree = fill
		body.Children(func() { r.nodes(nodes) })
	})
}

// bodyPadding is the space around the nodes of a view that fills a tool window.
const bodyPadding = 10

// measured is the paint callback that gives the session the width its nodes are laid
// out in, and asks for the frame that sends a resize once it is due.
func (s *Session) measured(d *ui.DrawContext) {
	if wait := s.Measured(d.Rect.Width - s.inset); wait > 0 && d.Canvas != nil {
		d.Canvas.RequestFrameIn(wait)
	}
}

// hasTree reports a tree among the top-level nodes: it scrolls by itself, so the body does not.
func hasTree(nodes []Node) bool {
	for i := range nodes {
		if nodes[i].Type == "tree" {
			return true
		}
	}
	return false
}

// renderer declares the nodes of one view in one paint.
type renderer struct {
	s    *Session
	host *Host
	// fillTree says a tree declared now is a top-level node of a view that fills its
	// window, so it takes the height the other nodes leave; a tree in a row or a section
	// sits in the scrolling body and takes the height of its rows.
	fillTree bool
	form     bool // direct controls of a settings group share a trailing edge
}

// treeRows is the most rows a tree in the scrolling body shows before it scrolls itself.
const treeRows = 12

// frame is the view's own frame: what is loading, and the failure of the last call with
// Retry. The rest of the window stays usable, and a drawn view stays under it.
func (r *renderer) frame() {
	p := &r.host.Palette
	err := r.s.Err()
	if err == nil {
		if r.s.Busy() && !r.s.Drawn() {
			ui.Text(i18n.Shared(r.host.Language, "native.loading")).FontSize(12).Color(p.TextMuted)
		}
		return
	}
	message, detail := r.failure(err)
	ui.Key("failure")
	ui.Row().FillWidth().Gap(8).Items(ui.Center).PadX(10).PadY(6).Radius(6).
		Background(p.Warning.WithAlpha(0.10)).Border(1, p.Warning.WithAlpha(0.35)).Children(func() {
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Wrap(message).FontSize(12).Color(p.Text)
			if detail != "" {
				ui.Wrap(detail).FontSize(11).Color(p.TextMuted)
			}
		})
		if ui.Button(i18n.Shared(r.host.Language, "desktop.everywhere.retry")).Outline().Small().Shrink(0).Clicked() {
			r.s.Retry()
		}
	})
}

// failure is the host's words for a failed call, and the diagnostic under them: Core's
// refusal with the JSON path it names, or the plugin's own error, which is not translated.
func (r *renderer) failure(err error) (message, detail string) {
	language := r.host.Language
	var rejection *core.MarketplaceRejection
	switch {
	case errors.As(err, &rejection):
		detail = rejection.Message
		if rejection.Field != "" {
			detail = rejection.Field + ": " + rejection.Message
		}
		return i18n.Shared(language, "desktop.pluginView.invalid"), detail
	case errors.Is(err, context.DeadlineExceeded):
		return i18n.Shared(language, "desktop.pluginView.timedOut"), ""
	}
	return i18n.Shared(language, "desktop.pluginView.failed"), err.Error()
}

// nodes declares nodes in order. Containers and controls are keyed by ID or place;
// labels are leaves without identity.
func (r *renderer) nodes(nodes []Node) {
	for i := range nodes {
		n := &nodes[i]
		r.node(n, NodeKey{id: n.ID, index: i})
	}
}

// node declares one node.
func (r *renderer) node(n *Node, key NodeKey) {
	p := &r.host.Palette
	switch n.Type {
	case "row", "section":
		// A tree among the children does not fill the window: rows and sections take the
		// height of their content.
		fillTree := r.fillTree
		r.fillTree = false
		defer func() { r.fillTree = fillTree }()
	}
	switch n.Type {
	case "row":
		if r.form || (r.host.SettingsSection != nil && formSections(n.Children)) {
			key.Apply()
			r.formColumns(n.Children)
			return
		}
		if r.host.Settings != nil && len(n.Children) == 2 {
			field, action := n.Children[0], n.Children[1]
			if _, fill := field.characters(); fill && field.Type == "textField" && !field.enabled() && field.Setting == "" && field.Label != "" && action.Type == "button" {
				key.Apply()
				r.readOnlySettingRow(field, action)
				return
			}
		}
		key.Apply()
		ui.Flow().FillWidth().Items(ui.Center).Gap(8).LineGap(6).Children(func() { r.nodes(n.Children) })
	case "section":
		key.Apply()
		if r.host.SettingsSection != nil && formSection(n) {
			r.host.SettingsSection(n.Title, n.Info, func() {
				group := *r
				group.form = true
				group.nodes(n.Children)
			})
			return
		}
		ui.Column().FillWidth().Gap(6).Children(func() {
			if n.Title != "" {
				ui.Row().FillWidth().MinHeight(28).Items(ui.Center).Gap(8).Children(func() {
					ui.Text(n.Title).FontSize(13).Weight(gfx.WeightSemibold).Color(p.Text).Shrink(1).MinWidth(0).Ellipsis()
					r.info(n.Info)
				})
			}
			ui.Column().FillWidth().Gap(8).Children(func() { r.nodes(n.Children) })
		})
	case "label":
		r.label(n)
	case "textField":
		r.textField(n, key)
	case "select", "segmented":
		r.choice(n, key)
	case "toggle":
		r.toggle(n, key)
	case "button":
		key.Apply()
		r.button(n, false)
	case "keyValue":
		key.Apply()
		r.keyValue(n)
	case "table":
		key.Apply()
		r.table(n)
	case "banner":
		tone := p.Tone(n.Tone, p.Accent)
		key.Apply()
		ui.Row().FillWidth().PadX(10).PadY(8).Radius(6).Background(tone.WithAlpha(0.10)).Border(1, tone.WithAlpha(0.35)).Children(func() {
			ui.Wrap(n.Text).FontSize(12).Color(p.Text).Grow(1).MinWidth(0)
		})
	case "setting":
		if r.host.Settings != nil {
			r.host.Settings.Row(n.Setting, key)
		}
	case "tool":
		if r.host.Settings != nil {
			r.host.Settings.Tool(n.Tool, n.Choose, key)
		}
	case "tree":
		key.Apply()
		r.tree(n)
	case "canvas":
		key.Apply()
		r.canvas(n)
	}
}

// info draws the host's ⓘ for text, nothing for none.
func (r *renderer) info(text string) {
	if text != "" && r.host.Info != nil {
		r.host.Info(text)
	}
}

// textStyle is the font of a label style: its size, weight and whether it is monospaced.
func textStyle(style string) (size float32, weight float32, mono bool) {
	switch style {
	case "title":
		return 15, gfx.WeightSemibold, false
	case "strong":
		return 13, gfx.WeightSemibold, false
	case "caption":
		return 11, gfx.WeightRegular, false
	case "mono":
		return 12, gfx.WeightRegular, true
	}
	return 13, gfx.WeightRegular, false
}

// characterWidth is the width a reserved character takes at size: an average glyph of
// the interface font, or the monospace advance.
func characterWidth(size float32, mono bool) float32 {
	if mono {
		return size * 0.62
	}
	return size * 0.56
}

// label declares a label: body and caption wrap, the other styles are one line.
func (r *renderer) label(n *Node) {
	p := &r.host.Palette
	size, weight, mono := textStyle(n.Style)
	fallback := p.Text
	if n.Style == "caption" {
		fallback = p.TextSecondary
	}
	color := p.Tone(n.Tone, fallback)
	var box ui.Box
	if n.Style == "" || n.Style == "body" || n.Style == "caption" {
		box = ui.Wrap(n.Text)
	} else {
		box = ui.Text(n.Text).Ellipsis()
	}
	box = box.FontSize(size).Weight(weight).Color(color).MinWidth(0)
	if mono {
		box = box.Mono()
	}
	if count, _ := n.characters(); count > 0 {
		box.Width(float32(count) * characterWidth(size, mono)).Shrink(0)
	} else {
		box.Shrink(1)
	}
}

func formSections(nodes []Node) bool {
	for i := range nodes {
		if !formSection(&nodes[i]) {
			return false
		}
	}
	return len(nodes) > 1
}

// A named group can stack its controls or pair them in a single row. Mixed
// content (including canvases and embedded host rows) keeps the full width.
func formSection(n *Node) bool {
	if n.Type != "section" || n.Title == "" {
		return false
	}
	controls := n.Children
	if len(controls) == 1 && controls[0].Type == "row" {
		controls = controls[0].Children
	}
	for i := range controls {
		child := &controls[i]
		if child.Label == "" || child.Setting != "" {
			return false
		}
		switch child.Type {
		case "toggle", "select", "segmented", "textField":
		default:
			return false
		}
	}
	return len(controls) > 0
}

// SettingsGroupWidth leaves room for a label and a choice inside a settings card.
const SettingsGroupWidth = 286

// Flow wraps at the available region width, including in the narrower plugin
// detail pane. Inline controls wrap at their intrinsic size, sections share
// the available width equally.
func (r *renderer) formColumns(nodes []Node) {
	gap := float32(14)
	if r.form {
		gap = 32
	}
	ui.Flow().FillWidth().Items(ui.Start).Gap(gap).LineGap(12).Children(func() {
		for i := range nodes {
			n := &nodes[i]
			key := NodeKey{id: n.ID, index: i}
			key.Apply()
			column := ui.Column().Grow(1).Shrink(1).MinWidth(0)
			if !r.form {
				column = column.Basis(SettingsGroupWidth)
			}
			column.Children(func() { r.node(n, key) })
		}
	})
}

func (r *renderer) controlRow() ui.Box {
	if r.form {
		return ui.Flow().FillWidth().Items(ui.Center).Gap(8).LineGap(0)
	}
	return ui.Row().Items(ui.Center).Gap(8).MinWidth(0)
}

// caption declares a control's label and ⓘ on its leading side; nothing for no label.
func (r *renderer) caption(label, info string) {
	if label == "" && info == "" {
		return
	}
	ui.Part("caption")
	caption := ui.Row().Shrink(1).MinWidth(0).Items(ui.Center).Gap(6)
	if r.form {
		caption = caption.Grow(1).MinHeight(36)
	}
	caption.Children(func() {
		if label != "" {
			text := ui.Text(label).FontSize(12).Color(r.host.Palette.Text).Shrink(1).MinWidth(0).Ellipsis()
			if !r.form {
				text.Weight(gfx.WeightSemibold)
			}
		}
		r.info(info)
	})
}

// binding is the bound draft of n, ok false for a control with its own value or a
// setting the page does not have.
func (r *renderer) binding(n *Node) (Binding, bool) {
	if n.Setting == "" || r.host.Settings == nil {
		return Binding{}, false
	}
	return r.host.Settings.Binding(n.Setting)
}

// changed sends change for n: the bound setting's typed draft, or the control's own value.
func (r *renderer) changed(n *Node, binding Binding, bound bool, value any) {
	event := Event{Name: "change", Node: n.ID, Value: value}
	if bound {
		event.Setting = n.Setting
		if binding.Value != nil {
			event.Value = binding.Value()
		}
	}
	r.s.Send(event)
}

// textField declares a text field. It commits on Enter or when it loses the focus with
// text that differs from what it last sent, never per keystroke.
func (r *renderer) textField(n *Node, key NodeKey) {
	binding, bound := r.binding(n)
	if n.Setting != "" && (!bound || binding.Text == nil) {
		return
	}
	label := n.Label
	if bound && label == "" {
		label = binding.Title
	}
	enabled := n.enabled() && (!bound || binding.Editable)
	own := n.stringValue()
	state := r.s.field(n.ID, own)
	text := &state.text
	if bound {
		text = binding.Text
	} else if state.last != own && (!state.focused || !enabled) {
		state.text, state.last, state.sent = own, own, own
	}
	if !state.started {
		state.sent, state.started = *text, true
	}
	count, fillWidth := n.characters()
	if !bound && !enabled && n.Mono && fillWidth && own != "" {
		key.Apply()
		r.copyableValue(n, state)
		return
	}
	key.Apply()
	row := r.controlRow()
	if !r.form && (fillWidth || count == 0) {
		row = row.Grow(1).Basis(0)
	}
	row.Children(func() {
		r.caption(n.Label, n.Info)
		before := *text
		field := ui.TextField(text, label, n.Placeholder).Height(30).MinWidth(0).Disabled(!enabled)
		if n.Mono {
			field = field.Mono()
		}
		if count > 0 && !fillWidth {
			field = field.Width(float32(count)*characterWidth(13, n.Mono) + 20).Shrink(0)
		} else {
			field = field.Grow(1)
		}
		if !enabled {
			if *text != before {
				*text = before
				if canvas := ui.Canvas(); canvas != nil {
					canvas.RequestFrame()
				}
			}
			state.focused = false
			return
		}
		if field.Changed() && bound && binding.Edited != nil {
			binding.Edited()
		}
		focused := field.State().Focused
		if (field.Submitted() || (state.focused && !focused)) && *text != state.sent {
			state.sent = *text
			r.changed(n, binding, bound, *text)
		}
		state.focused = focused
	})
}

// copyableValue declares a disabled code field that takes the width, such as a command to run
// elsewhere: the whole value, which a field would cut off, and a button that copies it.
func (r *renderer) copyableValue(n *Node, state *fieldState) {
	p := &r.host.Palette
	value := n.stringValue()
	ui.Column().FillWidth().Gap(6).MinWidth(0).Children(func() {
		r.caption(n.Label, n.Info)
		ui.Row().FillWidth().Items(ui.Center).Gap(8).PadX(10).PadY(6).Radius(6).Background(p.Surface).Border(1, p.Line).Children(func() {
			ui.Wrap(value).Mono().FontSize(12).Color(p.Text).Grow(1).Shrink(1).MinWidth(0)
			text, glyph := i18n.Shared(r.host.Language, "desktop.nativeView.copy"), icons.Copy
			if state.copied == value {
				text, glyph = i18n.Shared(r.host.Language, "desktop.nativeView.copied"), icons.Check
			}
			if ui.Button(text).Icon(glyph).IconOnly().Ghost().Size(26, 26).Shrink(0).Tooltip(text).Clicked() {
				if err := copyText(value); err == nil {
					state.copied = value
				} else if r.s.options.Failed != nil {
					r.s.options.Failed(errors.New("copying a plugin view's value failed"))
				}
			}
		})
	})
}

// choice declares a select or segmented control, over its own options or a bound enum's.
func (r *renderer) choice(n *Node, key NodeKey) {
	binding, bound := r.binding(n)
	if n.Setting != "" && (!bound || binding.Selected == nil) {
		return
	}
	enabled := n.enabled() && (!bound || binding.Editable)
	label := n.Label
	if bound && label == "" {
		label = binding.Title
	}
	key.Apply()
	r.controlRow().Children(func() {
		r.caption(n.Label, n.Info)
		if bound {
			if choose(n, label, binding.Selected, binding.Options, binding.OptionLabel, !enabled) {
				if binding.Edited != nil {
					binding.Edited()
				}
				r.changed(n, binding, true, nil)
			}
			return
		}
		state := r.s.selection(n.ID, n.stringValue())
		values, words := optionsOf(n.Options)
		name := func(value string) string { return words[value] }
		if choose(n, label, &state.value, values, name, !enabled) {
			r.changed(n, binding, false, state.value)
		}
	})
}

// choose declares the select or segmented control of n over value and reports a choice
// the user made in this paint. Viva's Choice and Select settle clicks before the chained
// Disabled modifier runs, and disabled ui.Select keeps an already-open popup alive in the
// pinned Viva version, so render a disabled select's display copy under its own identity to
// force any open popup closed immediately without leaving TrapFocus or DismissID active.
func choose[T comparable](n *Node, label string, value *T, values []T, name func(T) string, disabled bool) bool {
	before := *value
	if n.Type == "select" && disabled {
		// Using a separate copy drops the open SelectState owned by the enabled value pointer,
		// closing any open popup on the transition frame while keeping native RoleCombobox
		// disabled semantics and appearance.
		shown := before
		ui.Key("disabled")
		ui.Select(&shown, values, name).MinWidth(120).MaxWidth(230).Label(label).Disabled(true)
		return false
	}
	var changed bool
	if n.Type == "segmented" {
		changed = ui.Choice(value, values, name).Disabled(disabled).Changed()
	} else {
		changed = ui.Select(value, values, name).MinWidth(120).MaxWidth(230).Label(label).Disabled(disabled).Changed()
	}
	if disabled {
		*value = before
		return false
	}
	return changed
}

// optionsOf splits options into their values and the words of each.
func optionsOf(options []Option) ([]string, map[string]string) {
	values := make([]string, len(options))
	words := make(map[string]string, len(options))
	for i, option := range options {
		values[i] = option.Value
		words[option.Value] = option.Label
	}
	return values, words
}

// toggle declares a switch with its label on the leading side.
func (r *renderer) toggle(n *Node, key NodeKey) {
	binding, bound := r.binding(n)
	if n.Setting != "" && (!bound || binding.On == nil) {
		return
	}
	enabled := n.enabled() && (!bound || binding.Editable)
	label := n.Label
	if bound && label == "" {
		label = binding.Title
	}
	key.Apply()
	r.controlRow().Children(func() {
		r.caption(n.Label, n.Info)
		on := binding.On
		if !bound {
			on = &r.s.toggle(n.ID, n.boolValue()).on
		}
		if ui.Switch(on, "").Label(label).Disabled(!enabled).Changed() {
			if bound && binding.Edited != nil {
				binding.Edited()
			}
			r.changed(n, binding, bound, *on)
		}
	})
}

// readOnlySettingRow follows the settings form's two-column layout, including its
// narrow-window wrap. Use the same field, help button and small action as editable rows.
func (r *renderer) readOnlySettingRow(field, action Node) {
	width := float32(r.s.Width())
	uistyle.SettingsRow().Children(func() {
		uistyle.SettingsLine().Children(func() {
			uistyle.SettingsTitle().MinWidth(min(120, width)).Children(func() {
				ui.Text(field.Label).FontSize(12).Weight(gfx.WeightSemibold).Color(r.host.Palette.Text).Shrink(1).MinWidth(0).Ellipsis()
				r.info(field.Info)
			})
			ui.Part("value")
			ui.Flow().Basis(0).Grow(3).Shrink(1).MinWidth(min(260, width)).Items(ui.Center).Gap(8).LineGap(6).Children(func() {
				value := field.stringValue()
				ui.Key(field.ID)
				input := ui.TextField(&value, field.Label, field.Placeholder).ReadOnly(true).Grow(1).MinWidth(min(80, width)).Height(30)
				if field.Mono {
					input.Mono()
				}
				ui.Key(action.ID)
				r.button(&action, true)
			})
		})
	})
}

// button declares a button: the primary tone is filled, the others outlined. With an
// action it runs that setting action through the page's flow instead of sending click.
func (r *renderer) button(n *Node, small bool) {
	// This host does not advertise agent interactions. Never turn an
	// unsupported proposal or preview into an ordinary plugin click.
	enabled := n.enabled() && n.AgentDraft == nil && n.AgentRelay == nil && n.AgentPreview == ""
	if n.Action != "" {
		enabled = enabled && r.host.Settings != nil && r.host.Settings.ActionEnabled(n.Action)
	}
	button := ui.Button(n.Text)
	if small {
		button = button.Small()
	}
	if n.Tone == "primary" {
		button = button.Primary()
	} else {
		button = button.Outline()
	}
	if icon, ok := r.icon(n.Icon); ok {
		button = button.Icon(icon)
	}
	if !button.Shrink(0).Disabled(!enabled).Clicked() {
		return
	}
	if n.Action != "" {
		action, settings := n.Action, r.host.Settings
		ui.After(func() { settings.Action(action) })
		return
	}
	r.s.Send(Event{Name: "click", Node: n.ID})
}

// icon is the host icon name names, ok false for none or one the host does not draw.
func (r *renderer) icon(name string) (gfx.Icon, bool) {
	if name == "" || r.host.Icon == nil {
		return gfx.Icon{}, false
	}
	return r.host.Icon(name)
}

// tree declares a tree: the host opens and closes items without the plugin, a click or
// Return on an item selects it (select), and a double click or Return activates it
// (activate). Activating a branch also opens or closes it, as an IDE's tree does.
func (r *renderer) tree(n *Node) {
	p := &r.host.Palette
	state := r.s.tree(n.ID)
	state.flatten(n.Items)
	content := func(i int) {
		item := state.rows[i].item
		if icon, ok := r.icon(item.Icon); ok {
			ui.Icon(icon).Size(14, 14).Shrink(0)
		}
		ui.Text(item.Label).FontSize(12.5).Color(p.Text).Shrink(1).MinWidth(0).Ellipsis().LabelFor(state.tree.RowID(i))
		if item.Detail != "" {
			ui.Text(item.Detail).FontSize(11.5).Color(p.TextMuted).Shrink(2).MinWidth(0).Ellipsis()
		}
	}
	box := ui.Tree(&state.tree, len(state.rows), state.tree.Label, content).Scrollbars().Label(n.Label).FillWidth()
	if r.fillTree {
		box.Grow(1).MinHeight(80)
	} else {
		box.Height(state.tree.RowHeight * float32(max(1, min(len(state.rows), treeRows))))
	}
	toggled := -1
	if i, ok := state.tree.Toggled(); ok {
		toggled = i
		item := state.rows[i].item
		ui.After(func() { r.s.ChooseTreeItem(n, item, true, false, false) })
	}
	_, last := state.tree.Visible()
	r.s.PageTree(n, last)
	i, ok := state.tree.Chosen()
	if !ok {
		return
	}
	canvas := ui.Canvas()
	byKey := canvas.ClickedByKey(state.tree.RowID(i))
	info, _ := canvas.ClickInfo()
	item, session := state.rows[i].item, r.s
	activate := byKey || info.Clicks >= 2
	branch := (len(item.Children) > 0 || item.HasChildren) && toggled != i
	ui.After(func() { session.ChooseTreeItem(n, item, activate && branch, true, activate) })
}

// keyValue declares label and value pairs, the labels in one column.
func (r *renderer) keyValue(n *Node) {
	p := &r.host.Palette
	ui.Column().FillWidth().Gap(4).Children(func() {
		for i, item := range n.Items {
			ui.KeyInt(i)
			ui.Row().FillWidth().Items(ui.Start).Gap(12).Children(func() {
				ui.Text(item.Label).FontSize(12).Color(p.TextSecondary).Basis(0).Grow(1).MinWidth(80).Ellipsis()
				ui.Wrap(item.Value).FontSize(12).Color(p.Tone(item.Tone, p.Text)).Basis(0).Grow(2).MinWidth(0)
			})
		}
	})
}

// table declares a read-only table: a header row, then one single-line cell per column.
func (r *renderer) table(n *Node) {
	p := &r.host.Palette
	cell := func(text string, column int, header bool) {
		box := ui.Text(text).FontSize(12).Basis(0).Grow(1).MinWidth(0).Ellipsis()
		if header {
			box = box.Weight(gfx.WeightSemibold).Color(p.TextSecondary)
		} else {
			box = box.Color(p.Text)
		}
		if column < len(n.Columns) {
			switch n.Columns[column].Align {
			case "end":
				box.TextEnd()
			case "center":
				box.TextCenter()
			}
		}
	}
	ui.Column().FillWidth().Border(1, p.Line).Radius(6).Clip().Children(func() {
		ui.Key("header")
		ui.Row().FillWidth().Height(26).PadX(10).Gap(12).Items(ui.Center).Background(p.Sidebar).Children(func() {
			for i, column := range n.Columns {
				cell(column.Title, i, true)
			}
		})
		for i, cells := range n.Rows {
			ui.Key("line-" + strconv.Itoa(i))
			ui.Row().FillWidth().Height(1).Background(p.Line)
			ui.KeyInt(i)
			ui.Row().FillWidth().Height(26).PadX(10).Gap(12).Items(ui.Center).Children(func() {
				for column := range n.Columns {
					text := ""
					if column < len(cells) {
						text = cells[column]
					}
					cell(text, column, false)
				}
			})
		}
	})
}

// PageTree shares the same Core paging decision between a tree with its own
// scrollbar and a Project root embedded in the workspace tree.
func (s *Session) PageTree(n *Node, last int) {
	state := s.tree(n.ID)
	// Only viewport changes cross Core; a failed event pauses until explicit Retry.
	if s.options.Page != nil {
		if state.paging == nil {
			state.paging = ui.NewEffectKeyed(func(ctx context.Context, key pageKey) (bool, error) {
				bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
				var result struct {
					Load bool `json:"load"`
				}
				err := s.options.Page(bounded, map[string]any{"operation": "treePage", "cursor": key.Cursor, "lastCursor": key.LastCursor, "count": key.Count, "lastCount": key.LastCount, "rows": key.Rows, "lastVisible": key.Visible}, &result)
				return result.Load, err
			})
		}
		key := pageKey{n.Cursor, state.cursor, len(n.Items), state.count, len(state.rows), max(0, last)}
		ui.Effect(state.paging, key)
		if load, err, ok := state.paging.Take(); ok {
			if err != nil {
				if s.options.Failed != nil {
					s.options.Failed(err)
				}
			} else if load && s.Err() == nil {
				// Take runs on an effect-woken ordinary paint (outside any click/pointer pass),
				// where c.After drops callbacks. Send loadMore directly once the tree is laid out.
				state.cursor = n.Cursor
				state.count = len(n.Items)
				s.Send(Event{Name: "loadMore", Node: n.ID, Cursor: state.cursor})
			}
		}
	}

}

// TreeRows visits a checked tree's visible items after a replacement or
// disclosure change. The consumer owns the viewport and its row keys.
func (s *Session) TreeRows(n *Node, add func(*Item, int, bool)) {
	state := s.tree(n.ID)
	state.flatten(n.Items)
	for _, row := range state.rows {
		add(row.item, row.depth, state.expanded(row.item))
	}
}

// ChooseTreeItem records a Project row action. Disclosure stays local for
// static branches. Dynamic branches receive the existing expand event.
func (s *Session) ChooseTreeItem(n *Node, item *Item, toggle, choose, activate bool) {
	state := s.tree(n.ID)
	if choose && state.selected != item.ID {
		state.selected = item.ID
		s.Send(Event{Name: "select", Node: n.ID, Item: item.ID})
	}
	if toggle {
		open := !state.expanded(item)
		state.open[item.ID] = open
		if item.HasChildren {
			s.Send(Event{Name: "expand", Node: n.ID, Item: item.ID, Value: open})
		}
	}
	if activate {
		s.Send(Event{Name: "activate", Node: n.ID, Item: item.ID})
	}
}
