package keymapimport

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
)

const maxActions = 4096

// Action is a stable snapshot of effective shortcuts, including user ownership.
// Preserved keeps non-default preset bindings in Proposal while letting incoming
// keys displace unmodified preset keys instead of reporting a user conflict.
type Action struct {
	ID         string
	Customized bool
	Preserved  bool
	Keys       []string
}
type Binding struct {
	ID   string
	Keys []string
}
type Skipped struct{ Command, Reason string }
type Conflict struct{ ID, Owner, Key string }
type Displaced struct {
	ID   string
	Keys []string
}

// Preview is deterministic. A conflict leaves Proposal nil to prevent partial import.
type Preview struct {
	Proposal  shortcuts.Overrides
	Imported  []Binding
	Skipped   []Skipped
	Conflicts []Conflict
	Displaced []Displaced
	Inherited bool
}

type parsed struct {
	bindings  shortcuts.Overrides
	skipped   []Skipped
	inherited bool
}

func (p *parsed) skip(command, reason string) {
	p.skipped = append(p.skipped, Skipped{command, reason})
}

// BindingPlanner runs Core's keymap import and shortcut context commands.
type BindingPlanner interface {
	PlanKeymapImportBindings(ctx context.Context, request core.KeymapImportPlanRequest) (core.KeymapImportPlan, error)
	ParseKeymapContext(ctx context.Context, expression string) (core.KeymapParseContextResponse, error)
	EvaluateKeymapContext(ctx context.Context, parsed core.KeymapParsedContext, values map[string]bool) (bool, error)
}

func mapCoreImportError(ctx context.Context, err error) error {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var coreErr *core.Error
	if errors.As(err, &coreErr) && coreErr.Code == core.CodeInvalidRequest {
		return fmt.Errorf("%w: %w", ErrDocument, err)
	}
	return err
}

// Parse imports only explicitly configured keys, never guessed defaults. All
// incompatible rules remain visible in Skipped; contextual keys stay contextual.
// Keyboard conflict detection and default-key displacement delegate to Rust Core's
// keymap.planImportBindings; host-only mouse bindings are checked locally.
func Parse(ctx context.Context, format, content string, catalog []Action) (Preview, error) {
	return ParseWithPlanner(ctx, core.NewClient(), format, content, catalog)
}

// ParseWithPlanner is Parse with an injectable Core planner for testing.
func ParseWithPlanner(ctx context.Context, planner BindingPlanner, format, content string, catalog []Action) (Preview, error) {
	if err := ctx.Err(); err != nil {
		return Preview{}, err
	}
	if planner == nil {
		return Preview{}, errors.New("keymapimport: nil binding planner")
	}
	if len(content) > maxSourceBytes || !utf8.ValidString(content) || len(catalog) > maxActions {
		return Preview{}, ErrDocument
	}
	var p parsed
	var err error
	switch format {
	case "vscode":
		p, err = parseVSCode(ctx, planner, content)
	case "idea":
		p, err = parseIDEA(content)
	default:
		return Preview{}, ErrDocument
	}
	if err != nil {
		return Preview{}, err
	}
	return planBindings(ctx, planner, p, catalog)
}

// PlanDecoded plans conflicts and default-key displacements for bindings already
// validated by Core's keymap.decodeImport command.
func PlanDecoded(ctx context.Context, planner BindingPlanner, incoming core.KeymapImportIncoming, catalog []Action) (Preview, error) {
	if err := ctx.Err(); err != nil {
		return Preview{}, err
	}
	if planner == nil {
		return Preview{}, errors.New("keymapimport: nil binding planner")
	}
	if len(catalog) > maxActions || len(incoming.Bindings) > maxActions {
		return Preview{}, ErrDocument
	}
	bindings := make(shortcuts.Overrides, len(incoming.Bindings))
	for _, entry := range incoming.Bindings {
		if !validID(entry.CommandID) || len(entry.Keys) > 8 {
			return Preview{}, ErrDocument
		}
		if _, dup := bindings[entry.CommandID]; dup {
			return Preview{}, ErrDocument
		}
		keys := make([]string, 0, len(entry.Keys))
		seen := make(map[string]bool, len(entry.Keys))
		for _, wire := range entry.Keys {
			key, ok := coreToCanonical(wire)
			if !ok || seen[key] {
				return Preview{}, ErrDocument
			}
			seen[key] = true
			keys = append(keys, key)
		}
		bindings[entry.CommandID] = keys
	}
	return planBindings(ctx, planner, parsed{bindings: bindings}, catalog)
}

func planBindings(ctx context.Context, planner BindingPlanner, p parsed, catalog []Action) (Preview, error) {
	known := make(map[string]Action, len(catalog))
	mouseOwners := make(map[string][]Action)
	currentRequest := make([]core.KeymapImportCurrentBindings, 0, len(catalog))
	out := Preview{Skipped: p.skipped, Inherited: p.inherited, Proposal: make(shortcuts.Overrides)}
	for _, action := range catalog {
		if !validID(action.ID) || len(action.Keys) > 8 {
			return Preview{}, ErrDocument
		}
		if _, exists := known[action.ID]; exists {
			return Preview{}, ErrDocument
		}
		keys := make([]string, 0, len(action.Keys))
		seenKeys := make(map[string]bool, len(action.Keys))
		keyPress := make([]core.KeymapImportShortcut, 0, len(action.Keys))
		for _, key := range action.Keys {
			value, ok := canonical(key)
			if !ok || seenKeys[value] {
				return Preview{}, ErrDocument
			}
			seenKeys[value] = true
			keys = append(keys, value)
			chord, ok := shortcuts.Decode(value)
			if !ok {
				return Preview{}, ErrDocument
			}
			if chord.IsMouse() {
				mouseOwners[value] = append(mouseOwners[value], action)
				continue
			}
			wire, err := chordToCore(chord)
			if err != nil {
				return Preview{}, err
			}
			keyPress = append(keyPress, wire)
		}
		action.Keys = keys
		known[action.ID] = action
		if action.Customized || action.Preserved {
			out.Proposal[action.ID] = slices.Clone(keys)
		}
		currentRequest = append(currentRequest, core.KeymapImportCurrentBindings{
			CommandID:  action.ID,
			Customized: action.Customized,
			Keys:       keyPress,
		})
	}
	for id, keys := range p.bindings {
		if _, ok := known[id]; !ok {
			out.Skipped = append(out.Skipped, Skipped{id, "unavailable"})
			delete(p.bindings, id)
			continue
		}
		out.Imported = append(out.Imported, Binding{id, keys})
	}
	slices.SortFunc(out.Imported, func(a, b Binding) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(out.Skipped, func(a, b Skipped) int {
		if c := cmp.Compare(a.Command, b.Command); c != 0 {
			return c
		}
		return cmp.Compare(a.Reason, b.Reason)
	})
	incomingBindings := make([]core.KeymapImportCommandBindings, 0, len(out.Imported))
	type mouseBinding struct {
		id  string
		key string
	}
	var incomingMouse []mouseBinding
	for _, binding := range out.Imported {
		out.Proposal[binding.ID] = slices.Clone(binding.Keys)
		keyPress := make([]core.KeymapImportShortcut, 0, len(binding.Keys))
		for _, key := range binding.Keys {
			chord, ok := shortcuts.Decode(key)
			if !ok {
				return Preview{}, ErrDocument
			}
			if chord.IsMouse() {
				incomingMouse = append(incomingMouse, mouseBinding{id: binding.ID, key: key})
				continue
			}
			wire, err := chordToCore(chord)
			if err != nil {
				return Preview{}, err
			}
			keyPress = append(keyPress, wire)
		}
		// Always include the action even when keyPress is empty (mouse-only or
		// explicit unbind) so Core marks it as replaced and does not report a
		// false conflict when another imported action claims its old key.
		incomingBindings = append(incomingBindings, core.KeymapImportCommandBindings{
			CommandID: binding.ID,
			Keys:      keyPress,
		})
	}
	plan, err := planner.PlanKeymapImportBindings(ctx, core.KeymapImportPlanRequest{
		Current:  currentRequest,
		Incoming: core.KeymapImportIncoming{Bindings: incomingBindings},
	})
	if err != nil {
		return Preview{}, mapCoreImportError(ctx, err)
	}
	displacedByID := make(map[string]map[string]bool, len(plan.Displaced))
	for _, conflict := range plan.Conflicts {
		key, ok := coreToCanonical(conflict.Key)
		if !ok {
			return Preview{}, fmt.Errorf("%w: invalid core import plan", ErrDocument)
		}
		out.Conflicts = append(out.Conflicts, Conflict{ID: conflict.CommandID, Owner: conflict.OwnerID, Key: key})
	}
	for _, displaced := range plan.Displaced {
		action, ok := known[displaced.CommandID]
		if !ok {
			return Preview{}, fmt.Errorf("%w: invalid core import plan", ErrDocument)
		}
		for _, wire := range displaced.Keys {
			key, ok := coreToCanonical(wire)
			if !ok || !slices.Contains(action.Keys, key) {
				return Preview{}, fmt.Errorf("%w: invalid core import plan", ErrDocument)
			}
			if displacedByID[displaced.CommandID] == nil {
				displacedByID[displaced.CommandID] = make(map[string]bool)
			}
			displacedByID[displaced.CommandID][key] = true
		}
	}
	comparisons := 0
	incomingMouseOwners := make(map[string]string)
	for _, binding := range incomingMouse {
		if owner, exists := incomingMouseOwners[binding.key]; exists && owner != binding.id {
			out.Conflicts = append(out.Conflicts, Conflict{binding.id, owner, binding.key})
		} else {
			incomingMouseOwners[binding.key] = binding.id
		}
		for _, owner := range mouseOwners[binding.key] {
			comparisons++
			if comparisons > 131072 || len(out.Conflicts) >= maxActions {
				return Preview{}, ErrDocument
			}
			if _, replaced := p.bindings[owner.ID]; replaced {
				continue
			}
			if owner.Customized {
				out.Conflicts = append(out.Conflicts, Conflict{binding.id, owner.ID, binding.key})
				continue
			}
			if displacedByID[owner.ID] == nil {
				displacedByID[owner.ID] = make(map[string]bool)
			}
			displacedByID[owner.ID][binding.key] = true
		}
	}
	if len(out.Conflicts) > 0 {
		slices.SortFunc(out.Conflicts, func(a, b Conflict) int {
			if c := cmp.Compare(a.ID, b.ID); c != 0 {
				return c
			}
			if c := cmp.Compare(a.Owner, b.Owner); c != 0 {
				return c
			}
			return cmp.Compare(a.Key, b.Key)
		})
		out.Conflicts = slices.Compact(out.Conflicts)
		out.Displaced = nil
		out.Proposal = nil
		return out, nil
	}
	for id, removed := range displacedByID {
		remaining := make([]string, 0, len(known[id].Keys))
		keys := make([]string, 0, len(removed))
		for _, key := range known[id].Keys {
			if removed[key] {
				keys = append(keys, key)
			} else {
				remaining = append(remaining, key)
			}
		}
		out.Proposal[id] = remaining
		out.Displaced = append(out.Displaced, Displaced{id, keys})
	}
	slices.SortFunc(out.Displaced, func(a, b Displaced) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func chordToCore(c keymap.Chord) (core.KeymapImportShortcut, error) {
	if c.IsMouse() || !shortcuts.Bindable(c) {
		return core.KeymapImportShortcut{}, ErrDocument
	}
	mods := make([]string, 0, 4)
	if c.Modifiers&gfx.ModifierControl != 0 {
		mods = append(mods, "control")
	}
	if c.Modifiers&gfx.ModifierAlt != 0 {
		mods = append(mods, "alt")
	}
	if c.Modifiers&gfx.ModifierShift != 0 {
		mods = append(mods, "shift")
	}
	if c.Modifiers&gfx.ModifierMeta != 0 {
		mods = append(mods, "meta")
	}
	name := c.Name()
	switch name {
	case " ":
		name = "space"
	case "enter":
		name = "return"
	case "page_up":
		name = "pageup"
	case "page_down":
		name = "pagedown"
	}
	if name == "" {
		return core.KeymapImportShortcut{}, ErrDocument
	}
	return core.KeymapImportShortcut{Key: name, Modifiers: mods}, nil
}

func coreToCanonical(shortcut core.KeymapImportShortcut) (string, bool) {
	var mods gfx.Modifiers
	for _, m := range shortcut.Modifiers {
		var bit gfx.Modifiers
		switch m {
		case "control":
			bit = gfx.ModifierControl
		case "alt":
			bit = gfx.ModifierAlt
		case "shift":
			bit = gfx.ModifierShift
		case "meta":
			bit = gfx.ModifierMeta
		default:
			return "", false
		}
		if mods&bit != 0 {
			return "", false
		}
		mods |= bit
	}
	name := shortcut.Key
	switch name {
	case "space":
		name = " "
	case "return":
		name = "enter"
	case "pageup":
		name = "page_up"
	case "pagedown":
		name = "page_down"
	}
	c, ok := keymap.Parse(mods, name)
	if !ok || c.IsMouse() || !shortcuts.Bindable(c) {
		return "", false
	}
	return shortcuts.Encode(c), true
}

func validID(id string) bool {
	return len(id) > 0 && strings.TrimSpace(id) != "" && len(id) <= 128 && !strings.ContainsFunc(id, unicode.IsControl)
}

// canonical translates source modifier aliases to the exact Viva representation.
// Parsing with the existing shortcut package keeps validation and actual dispatch aligned.
func canonical(text string) (string, bool) {
	if len(text) > 128 || strings.ContainsFunc(text, unicode.IsSpace) {
		return "", false
	}
	rest := strings.ToLower(text)
	var modifiers []string
	for {
		head, tail, found := strings.Cut(rest, "+")
		if !found {
			break
		}
		var name string
		switch head {
		case "ctrl", "control":
			name = "ctrl"
		case "alt", "option":
			name = "alt"
		case "shift":
			name = "shift"
		case "cmd", "command", "meta", "win", "super":
			name = "meta"
		default:
			name = ""
		}
		if name == "" {
			break
		}
		if slices.Contains(modifiers, name) {
			return "", false
		}
		modifiers = append(modifiers, name)
		rest = tail
	}
	aliases := map[string]string{"return": "enter", "esc": "escape", "backquote": "`", "back_space": "backspace", "pageup": "page_up", "pagedown": "page_down", "equals": "=", "minus": "-", "slash": "/", "comma": ",", "period": ".", "open_bracket": "[", "close_bracket": "]", "back_slash": "\\", "semicolon": ";", "quote": "'"}
	if value, ok := aliases[rest]; ok {
		rest = value
	}
	// The host decoder accepts explicit modifier names and canonicalizes their order.
	key, ok := shortcuts.Decode(strings.Join(append(modifiers, rest), "+"))
	if !ok {
		return "", false
	}
	return shortcuts.Encode(key), true
}
