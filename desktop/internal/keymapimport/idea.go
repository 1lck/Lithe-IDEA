package keymapimport

import (
	"encoding/xml"
	"io"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
)

func xmlAttributes(tag xml.StartElement) (map[string]string, error) {
	values := make(map[string]string, len(tag.Attr))
	for _, attr := range tag.Attr {
		if attr.Name.Space != "" {
			return nil, ErrDocument
		}
		if _, duplicate := values[attr.Name.Local]; duplicate {
			return nil, ErrDocument
		}
		values[attr.Name.Local] = attr.Value
	}
	return values, nil
}

func parseIDEA(content string) (parsed, error) {
	p := parsed{bindings: make(shortcuts.Overrides)}
	reader := xml.NewDecoder(strings.NewReader(strings.TrimPrefix(content, "\ufeff")))
	var stack []string
	seenRoot := false
	seenActions := make(map[string]bool)
	var source, id string
	var keys []string
	var actionSkips []Skipped
	blocked := false
	for {
		if len(p.skipped)+len(actionSkips) > maxActions {
			return p, ErrDocument
		}
		token, err := reader.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return p, ErrDocument
		}
		switch tag := token.(type) {
		case xml.StartElement:
			if tag.Name.Space != "" || len(stack) >= 16 {
				return p, ErrDocument
			}
			attrs, err := xmlAttributes(tag)
			if err != nil {
				return p, err
			}
			name := tag.Name.Local
			switch len(stack) {
			case 0:
				if seenRoot || name != "keymap" {
					return p, ErrDocument
				}
				seenRoot = true
				p.inherited = attrs["parent"] != ""
			case 1:
				if name != "action" {
					return p, ErrDocument
				}
				source = attrs["id"]
				if !validID(source) || seenActions[source] || len(seenActions) >= maxActions {
					return p, ErrDocument
				}
				seenActions[source] = true
				id = ideaCommand(source)
				keys = make([]string, 0)
				actionSkips = nil
				blocked = false
			case 2:
				var value string
				ok, rule := false, true
				switch name {
				case "keyboard-shortcut":
					if attrs["second-keystroke"] != "" {
						actionSkips = append(actionSkips, Skipped{source, "sequence"})
						blocked, rule = true, false
						break
					}
					value, ok = canonical(strings.Join(strings.Fields(attrs["first-keystroke"]), "+"))
				case "mouse-shortcut":
					value, ok = ideaMouse(attrs["keystroke"])
				default:
					actionSkips = append(actionSkips, Skipped{source, "unsupported_rule"})
					blocked, rule = true, false
				}
				if !rule {
					break
				}
				if !ok {
					actionSkips = append(actionSkips, Skipped{source, "unsupported_key"})
					blocked = true
					break
				}
				if !contains(keys, value) {
					keys = append(keys, value)
				}
				if len(keys) > 8 {
					return p, ErrDocument
				}
			default:
				return p, ErrDocument
			}
			stack = append(stack, name)
		case xml.EndElement:
			if len(stack) == 0 || stack[len(stack)-1] != tag.Name.Local {
				return p, ErrDocument
			}
			if len(stack) == 2 {
				if id == "" {
					p.skipped = append(p.skipped, actionSkips...)
					p.skip(source, "unmapped")
				} else {
					if len(keys) > 0 {
						for _, skip := range actionSkips {
							reason := skip.Reason
							switch reason {
							case "sequence":
								reason = "binding_sequence"
							case "unsupported_key", "unsupported_rule":
								reason = "binding_unsupported_key"
							}
							p.skip(skip.Command, reason)
						}
					} else {
						p.skipped = append(p.skipped, actionSkips...)
					}
					if !blocked || len(keys) > 0 {
						// IDEA aliases can target one host action (GotoFile and SearchEverywhere).
						// Preserve source order and never turn an unsupported-only action into an unbind.
						merged := p.bindings[id]
						if merged == nil {
							merged = keys
						} else {
							for _, key := range keys {
								if !contains(merged, key) {
									merged = append(merged, key)
								}
							}
						}
						if len(merged) > 8 {
							return p, ErrDocument
						}
						p.bindings[id] = merged
					}
				}
			}
			stack = stack[:len(stack)-1]
		case xml.Directive:
			return p, ErrDocument // No DTD or external/internal entity declarations.
		case xml.ProcInst:
			if tag.Target != "xml" || seenRoot {
				return p, ErrDocument
			}
		case xml.CharData:
			if strings.TrimSpace(string(tag)) != "" {
				return p, ErrDocument
			}
		}
	}
	if !seenRoot || len(stack) != 0 {
		return p, ErrDocument
	}
	return p, nil
}

// ideaMouse reads an IntelliJ IDEA mouse shortcut, such as "meta alt button2". The
// middle button is button2 and the side buttons button4 and button5, which bind with
// a modifier as the keymap allows. The primary and secondary buttons, a double click,
// and a button alone, which stays with the built-in gestures, are not taken.
func ideaMouse(keystroke string) (string, bool) {
	fields := strings.Fields(keystroke)
	if len(fields) == 0 {
		return "", false
	}
	button, ok := map[string]string{"button2": "mouse_middle", "button4": "mouse_back", "button5": "mouse_forward"}[strings.ToLower(fields[len(fields)-1])]
	if !ok {
		return "", false
	}
	fields[len(fields)-1] = button
	return canonical(strings.Join(fields, "+"))
}

func ideaCommand(command string) string {
	return shortcuts.IDEAAction(command)
}
