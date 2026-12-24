package keymapimport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func importCatalog() []Action {
	return []Action{
		{ID: "editor.find", Keys: []string{"meta+f"}},
		{ID: "navigate.gotoLine", Keys: []string{"meta+l"}},
		{ID: "search.findAction", Keys: []string{"meta+shift+a"}},
		{ID: "debug.toggleBreakpoint", Keys: []string{"f9"}},
	}
}
func TestImportVSCodeJSONCAndExplicitAliases(t *testing.T) {
	content := "\ufeff[ // user override\n" + `{"command":"workbench.action.gotoLine","key":"SHIFT+CMD+G",},` + `{"command":"actions.find","key":"ctrl++"},]`
	p, err := Parse(t.Context(), "vscode", content, importCatalog())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Proposal["navigate.gotoLine"], []string{"shift+meta+g"}) || !reflect.DeepEqual(p.Proposal["editor.find"], []string{"ctrl++"}) {
		t.Fatalf("proposal: %+v", p)
	}
	if len(p.Skipped) != 0 || len(p.Conflicts) != 0 {
		t.Fatalf("unexpected diagnostics %+v", p)
	}
}
func TestImportSkipsContextSequencesAndArgumentsWithoutFlatteningAction(t *testing.T) {
	for _, extra := range []string{`"key":"ctrl+k ctrl+g"`, `"key":"ctrl+g","when":"editorTextFocus"`, `"key":"ctrl+g","args":{"line":1}`} {
		t.Run(extra, func(t *testing.T) {
			p, err := Parse(t.Context(), "vscode", `[{"command":"workbench.action.gotoLine","key":"alt+g"},{"command":"workbench.action.gotoLine",`+extra+`}]`, importCatalog())
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Imported) != 0 || len(p.Skipped) != 1 || len(p.Proposal) != 0 {
				t.Fatalf("unsafe partial action: %+v", p)
			}
		})
	}
}
func TestImportRemovalDoesNotDeleteUserKeysOrOtherCommands(t *testing.T) {
	catalog := importCatalog()
	catalog[1].Customized = true
	catalog[1].Keys = []string{"alt+l"}
	p, err := Parse(t.Context(), "vscode", `[{"command":"-workbench.action.gotoLine","key":"alt+l"},{"command":"actions.find","key":"ctrl+f"}]`, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Proposal["navigate.gotoLine"], []string{"alt+l"}) || len(p.Skipped) != 1 {
		t.Fatalf("removal changed host: %+v", p)
	}
}
func TestImportDefaultDisplacementCustomizedConflictAndSwaps(t *testing.T) {
	content := `[{"command":"workbench.action.gotoLine","key":"cmd+f"}]`
	p, err := Parse(t.Context(), "vscode", content, importCatalog())
	if err != nil {
		t.Fatal(err)
	}
	if keys, ok := p.Proposal["editor.find"]; !ok || len(keys) != 0 || len(p.Displaced) != 1 {
		t.Fatalf("default not explicitly unbound: %+v", p)
	}
	catalog := importCatalog()
	catalog[0].Customized = true
	p, err = Parse(t.Context(), "vscode", content, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if p.Proposal != nil || len(p.Conflicts) != 1 {
		t.Fatalf("customization overwritten: %+v", p)
	}
	p, err = Parse(t.Context(), "vscode", `[{"command":"workbench.action.gotoLine","key":"cmd+f"},{"command":"actions.find","key":"cmd+l"}]`, catalog)
	if err != nil || len(p.Conflicts) != 0 || len(p.Imported) != 2 {
		t.Fatalf("swap rejected: %+v %v", p, err)
	}
}
func TestImportIncomingCollisionReturnsNoPartialProposal(t *testing.T) {
	p, err := Parse(t.Context(), "vscode", `[{"command":"actions.find","key":"ctrl+g"},{"command":"workbench.action.gotoLine","key":"ctrl+g"}]`, importCatalog())
	if err != nil || p.Proposal != nil || len(p.Conflicts) != 1 {
		t.Fatalf("partial collision: %+v %v", p, err)
	}
}
func TestImportIDEAXMLUnbindingInheritanceAndSequences(t *testing.T) {
	p, err := Parse(t.Context(), "idea", `<?xml version="1.0"?><keymap name="Custom" parent="Mac OS X 10.5+"><action id="Find"/><action id="GotoLine"><keyboard-shortcut first-keystroke="shift meta G"/></action><action id="ToggleLineBreakpoint"><keyboard-shortcut first-keystroke="ctrl K" second-keystroke="ctrl B"/></action></keymap>`, importCatalog())
	if err != nil {
		t.Fatal(err)
	}
	if !p.Inherited || len(p.Imported) != 2 || len(p.Skipped) != 1 {
		t.Fatalf("preview %+v", p)
	}
	if keys, ok := p.Proposal["editor.find"]; !ok || len(keys) != 0 {
		t.Fatalf("explicit clearing lost %+v", p)
	}
	if !reflect.DeepEqual(p.Proposal["navigate.gotoLine"], []string{"shift+meta+g"}) {
		t.Fatalf("keys %+v", p)
	}
}
func TestImportRejectsMalformedUnsafeOrOversizedDocuments(t *testing.T) {
	cases := []struct{ format, content string }{
		{"vscode", `null`}, {"vscode", `{}`}, {"vscode", `[null]`}, {"vscode", `[{"command":"actions.find","key":true}]`},
		{"vscode", `[{"command":"actions.find","key":"ctrl+f","when":false}]`},
		{"vscode", strings.Repeat("[", 100) + strings.Repeat("]", 100)},
		{"vscode", strings.Repeat(" ", maxSourceBytes+1)},
		{"vscode", string([]byte{'[', 0xff, ']'})},
		{"idea", `<!DOCTYPE keymap [<!ENTITY x SYSTEM "file:///secret">]><keymap/>`},
		{"idea", `<keymap><action id="Find"></keymap>`},
		{"idea", `<keymap/><keymap/>`}, {"idea", `<application/>`},
		{"idea", `<keymap><action id="Find"/><action id="Find"/></keymap>`},
		{"idea", `<keymap><action id="Find" id="GotoLine"/></keymap>`},
		{"idea", `<keymap><action id="Find"><keyboard-shortcut first-keystroke="ctrl F">oops</keyboard-shortcut></action></keymap>`},
		{"vscode", `[{"command":"actions.find","key":"ctrl+f","when":null}]`},
		{"vscode", `[{"command":"actions.find","key":null}]`},
		{"vscode", `[{"command":null,"key":"ctrl+f"}]`},
	}
	for i, tc := range cases {
		t.Run(tc.format+string(rune('A'+i)), func(t *testing.T) {
			if _, err := Parse(t.Context(), tc.format, tc.content, importCatalog()); !errors.Is(err, ErrDocument) {
				t.Fatalf("accepted %q: %v", tc.content[:min(100, len(tc.content))], err)
			}
		})
	}
}
func TestImportPreservesUnknownRulesAndIsDeterministic(t *testing.T) {
	content := `[{"command":"extension.custom","key":"ctrl+y"},{"command":"workbench.action.debug.start","key":"f5"},{"command":"actions.find","key":"ctrl+f"}]`
	first, err := Parse(t.Context(), "vscode", content, importCatalog())
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		next, err := Parse(t.Context(), "vscode", content, importCatalog())
		if err != nil || !reflect.DeepEqual(first, next) {
			t.Fatalf("nondeterministic: %+v %v", next, err)
		}
	}
	if len(first.Skipped) != 2 || len(first.Imported) != 1 {
		t.Fatalf("missing skip diagnostics %+v", first)
	}
}
func TestImportSourceVerificationNeverWritesAndRejectsChangedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keybindings.json")
	before := []byte(`[{"command":"actions.find","key":"ctrl+f"}]`)
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	snapshot, err := Read(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = snapshot.Revalidate(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("read wrote source %v", err)
	}
	if err = os.WriteFile(path, []byte(`[]`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = snapshot.Revalidate(ctx); !errors.Is(err, ErrChanged) {
		t.Fatalf("stale preview allowed: %v", err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = snapshot.Revalidate(ctx); !errors.Is(err, ErrChanged) {
		t.Fatalf("deleted source allowed: %v", err)
	}
}
func TestImportSourceRejectsInvalidEncodingSizeMissingAndCanceledRead(t *testing.T) {
	for _, bytes := range [][]byte{{0xff}, []byte(strings.Repeat("x", maxSourceBytes+1))} {
		path := filepath.Join(t.TempDir(), "source")
		if err := os.WriteFile(path, bytes, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(t.Context(), path); !errors.Is(err, ErrSource) {
			t.Fatalf("bad source accepted: %v", err)
		}
	}
	path := filepath.Join(t.TempDir(), "missing")
	if _, err := Read(t.Context(), path); !errors.Is(err, ErrSource) {
		t.Fatalf("missing accepted: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Read(ctx, path); err == nil {
		t.Fatal("canceled read succeeded")
	}
}
func TestImportNativeKeyValidationMatchesDispatcher(t *testing.T) {
	for _, key := range []string{"", "a", "shift+a", "shift+space", "ctrl+ctrl+f", "ctrl+k ctrl+f", "[KeyA]"} {
		p, err := Parse(t.Context(), "vscode", `[{"command":"actions.find","key":"`+key+`"}]`, importCatalog())
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Imported) != 0 || len(p.Skipped) != 1 {
			t.Fatalf("unsupported %q accepted %+v", key, p)
		}
	}
}

func TestImportSourceRejectsReplacedIdentityEvenWithIdenticalBytes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "selected.json")
	if err := os.WriteFile(path, []byte(`[]`), 0600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := Read(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(root, "replacement.json")
	if err = os.WriteFile(replacement, []byte(`[]`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	if err = snapshot.Revalidate(t.Context()); !errors.Is(err, ErrChanged) {
		t.Fatalf("replaced identity accepted: %v", err)
	}
}

func TestImportPreservedPresetKeysDisplaceWithoutConflict(t *testing.T) {
	catalog := []Action{
		{ID: "debug.startOrContinue", Preserved: true, Keys: []string{"f5"}},
		{ID: "editor.rename", Preserved: true, Keys: []string{"f2"}},
		{ID: "navigate.gotoLine", Keys: []string{"meta+l"}},
	}
	p, err := Parse(t.Context(), "vscode", `[{"command":"workbench.action.gotoLine","key":"f5"}]`, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Conflicts) != 0 {
		t.Fatalf("unmodified preset key reported conflict: %+v", p.Conflicts)
	}
	if len(p.Displaced) != 1 || p.Displaced[0].ID != "debug.startOrContinue" {
		t.Fatalf("displaced = %+v, want debug.startOrContinue", p.Displaced)
	}
	if keys, ok := p.Proposal["debug.startOrContinue"]; !ok || len(keys) != 0 {
		t.Fatalf("displaced preset key not explicitly unbound: %+v", p.Proposal)
	}
	if !reflect.DeepEqual(p.Proposal["editor.rename"], []string{"f2"}) {
		t.Fatalf("untouched preset key lost: %+v", p.Proposal)
	}
	if !reflect.DeepEqual(p.Proposal["navigate.gotoLine"], []string{"f5"}) {
		t.Fatalf("imported binding missing: %+v", p.Proposal)
	}
	catalog[0].Customized = true
	p, err = Parse(t.Context(), "vscode", `[{"command":"workbench.action.gotoLine","key":"f5"}]`, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if p.Proposal != nil || len(p.Conflicts) != 1 || p.Conflicts[0].Owner != "debug.startOrContinue" {
		t.Fatalf("customized preset key did not conflict: %+v", p)
	}
}

func TestImportCanonicalKeyAliasesAndSpace(t *testing.T) {
	catalog := []Action{
		{ID: "editor.find", Keys: []string{"ctrl+enter"}},
		{ID: "navigate.gotoLine", Keys: []string{"ctrl+page_up"}},
		{ID: "search.findAction", Keys: []string{"ctrl+page_down"}},
		{ID: "debug.toggleBreakpoint", Keys: []string{"ctrl+space"}},
	}
	for _, tc := range []struct {
		name, format, input, want string
	}{
		{"vscode_enter", "vscode", `[{"command":"actions.find","key":"ctrl+enter"}]`, "ctrl+enter"},
		{"vscode_return", "vscode", `[{"command":"actions.find","key":"ctrl+return"}]`, "ctrl+enter"},
		{"vscode_pageup", "vscode", `[{"command":"actions.find","key":"ctrl+pageup"}]`, "ctrl+page_up"},
		{"vscode_page_up", "vscode", `[{"command":"actions.find","key":"ctrl+page_up"}]`, "ctrl+page_up"},
		{"vscode_pagedown", "vscode", `[{"command":"actions.find","key":"ctrl+pagedown"}]`, "ctrl+page_down"},
		{"vscode_page_down", "vscode", `[{"command":"actions.find","key":"ctrl+page_down"}]`, "ctrl+page_down"},
		{"vscode_space", "vscode", `[{"command":"actions.find","key":"ctrl+space"}]`, "ctrl+space"},
		{"idea_enter", "idea", `<keymap><action id="Find"><keyboard-shortcut first-keystroke="ctrl ENTER"/></action></keymap>`, "ctrl+enter"},
		{"idea_return", "idea", `<keymap><action id="Find"><keyboard-shortcut first-keystroke="ctrl RETURN"/></action></keymap>`, "ctrl+enter"},
		{"idea_page_up", "idea", `<keymap><action id="Find"><keyboard-shortcut first-keystroke="ctrl PAGE_UP"/></action></keymap>`, "ctrl+page_up"},
		{"idea_pageup", "idea", `<keymap><action id="Find"><keyboard-shortcut first-keystroke="ctrl PAGEUP"/></action></keymap>`, "ctrl+page_up"},
		{"idea_page_down", "idea", `<keymap><action id="Find"><keyboard-shortcut first-keystroke="ctrl PAGE_DOWN"/></action></keymap>`, "ctrl+page_down"},
		{"idea_pagedown", "idea", `<keymap><action id="Find"><keyboard-shortcut first-keystroke="ctrl PAGEDOWN"/></action></keymap>`, "ctrl+page_down"},
		{"idea_space", "idea", `<keymap><action id="Find"><keyboard-shortcut first-keystroke="ctrl SPACE"/></action></keymap>`, "ctrl+space"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Parse(t.Context(), tc.format, tc.input, catalog)
			if err != nil {
				t.Fatalf("Parse failed: %v", err)
			}
			if len(p.Skipped) != 0 {
				t.Fatalf("unexpected skipped rules: %+v", p.Skipped)
			}
			if got := p.Proposal["editor.find"]; !reflect.DeepEqual(got, []string{tc.want}) {
				t.Fatalf("editor.find = %v, want [%s]", got, tc.want)
			}
		})
	}
}

type spyBindingPlanner struct {
	calls      []core.KeymapImportPlanRequest
	parseCalls []string
	evalCalls  []core.KeymapParsedContext
	delegate   BindingPlanner
	fn         func(context.Context, core.KeymapImportPlanRequest) (core.KeymapImportPlan, error)
	parseFn    func(context.Context, string) (core.KeymapParseContextResponse, error)
	evalFn     func(context.Context, core.KeymapParsedContext, map[string]bool) (bool, error)
}

func (s *spyBindingPlanner) fallback() BindingPlanner {
	if s.delegate != nil {
		return s.delegate
	}
	return core.NewClient()
}

func (s *spyBindingPlanner) PlanKeymapImportBindings(ctx context.Context, req core.KeymapImportPlanRequest) (core.KeymapImportPlan, error) {
	s.calls = append(s.calls, req)
	if s.fn != nil {
		return s.fn(ctx, req)
	}
	return s.fallback().PlanKeymapImportBindings(ctx, req)
}

func (s *spyBindingPlanner) ParseKeymapContext(ctx context.Context, expression string) (core.KeymapParseContextResponse, error) {
	s.parseCalls = append(s.parseCalls, expression)
	if s.parseFn != nil {
		return s.parseFn(ctx, expression)
	}
	return s.fallback().ParseKeymapContext(ctx, expression)
}

func (s *spyBindingPlanner) EvaluateKeymapContext(ctx context.Context, parsed core.KeymapParsedContext, values map[string]bool) (bool, error) {
	s.evalCalls = append(s.evalCalls, parsed)
	if s.evalFn != nil {
		return s.evalFn(ctx, parsed, values)
	}
	return s.fallback().EvaluateKeymapContext(ctx, parsed, values)
}

func TestParseDelegatesKeyboardConflictAndDisplacementToCore(t *testing.T) {
	spy := &spyBindingPlanner{delegate: core.NewClient()}
	catalog := []Action{
		{ID: "editor.find", Keys: []string{"ctrl+enter", "ctrl+space"}},
		{ID: "navigate.gotoLine", Keys: []string{"ctrl+page_up", "ctrl+page_down"}},
		{ID: "search.findAction", Keys: []string{"ctrl++", "alt+meta+mouse_middle"}},
	}
	content := `<keymap>
		<action id="Find"><mouse-shortcut keystroke="shift button4"/></action>
		<action id="GotoLine"><keyboard-shortcut first-keystroke="ctrl EQUALS"/></action>
	</keymap>`
	preview, err := ParseWithPlanner(t.Context(), spy, "idea", content, catalog)
	if err != nil {
		t.Fatalf("ParseWithPlanner error = %v", err)
	}
	if len(spy.calls) != 1 {
		t.Fatalf("Core planner calls = %d, want 1", len(spy.calls))
	}
	req := spy.calls[0]
	wantCurrent := []core.KeymapImportCurrentBindings{
		{CommandID: "editor.find", Keys: []core.KeymapImportShortcut{
			{Key: "return", Modifiers: []string{"control"}},
			{Key: "space", Modifiers: []string{"control"}},
		}},
		{CommandID: "navigate.gotoLine", Keys: []core.KeymapImportShortcut{
			{Key: "pageup", Modifiers: []string{"control"}},
			{Key: "pagedown", Modifiers: []string{"control"}},
		}},
		{CommandID: "search.findAction", Keys: []core.KeymapImportShortcut{
			{Key: "+", Modifiers: []string{"control"}},
		}},
	}
	if !reflect.DeepEqual(req.Current, wantCurrent) {
		t.Fatalf("current = %#v, want %#v", req.Current, wantCurrent)
	}
	wantIncoming := []core.KeymapImportCommandBindings{
		{CommandID: "editor.find", Keys: []core.KeymapImportShortcut{}},
		{CommandID: "navigate.gotoLine", Keys: []core.KeymapImportShortcut{
			{Key: "=", Modifiers: []string{"control"}},
		}},
	}
	if !reflect.DeepEqual(req.Incoming.Bindings, wantIncoming) {
		t.Fatalf("incoming = %#v, want %#v", req.Incoming.Bindings, wantIncoming)
	}
	if len(preview.Conflicts) != 0 || len(preview.Displaced) != 0 {
		t.Fatalf("unexpected conflicts/displaced: %+v", preview)
	}
	if !reflect.DeepEqual(preview.Proposal["editor.find"], []string{"shift+mouse_back"}) {
		t.Fatalf("editor.find proposal = %v", preview.Proposal["editor.find"])
	}
}

func TestParsePropagatesCorePlannerErrorsAndCancellation(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	spy := &spyBindingPlanner{delegate: core.NewClient()}
	if _, err := ParseWithPlanner(canceled, spy, "vscode", `[]`, importCatalog()); !errors.Is(err, context.Canceled) || errors.Is(err, ErrDocument) {
		t.Fatalf("canceled err = %v, want context.Canceled", err)
	}
	if len(spy.calls) != 0 {
		t.Fatalf("canceled context still called planner %d times", len(spy.calls))
	}

	if _, err := ParseWithPlanner(t.Context(), nil, "vscode", `[]`, importCatalog()); err == nil {
		t.Fatal("nil planner accepted")
	}

	invalidSpy := &spyBindingPlanner{fn: func(context.Context, core.KeymapImportPlanRequest) (core.KeymapImportPlan, error) {
		return core.KeymapImportPlan{}, &core.Error{Code: core.CodeInvalidRequest, Message: "bad plan"}
	}}
	if _, err := ParseWithPlanner(t.Context(), invalidSpy, "vscode", `[]`, importCatalog()); !errors.Is(err, ErrDocument) {
		t.Fatalf("invalid_request err = %v, want ErrDocument", err)
	}

	sentinel := errors.New("planner failed")
	failSpy := &spyBindingPlanner{fn: func(context.Context, core.KeymapImportPlanRequest) (core.KeymapImportPlan, error) {
		return core.KeymapImportPlan{}, sentinel
	}}
	if _, err := ParseWithPlanner(t.Context(), failSpy, "vscode", `[]`, importCatalog()); !errors.Is(err, sentinel) {
		t.Fatalf("arbitrary err = %v, want %v", err, sentinel)
	}
}

func TestParseMouseAndKeyboardInteractionWithCorePlan(t *testing.T) {
	t.Run("keyboard displacement keeps sibling mouse chord", func(t *testing.T) {
		catalog := []Action{
			{ID: "editor.find", Keys: []string{"ctrl+f", "alt+meta+mouse_middle"}},
			{ID: "navigate.gotoLine", Keys: []string{"meta+l"}},
		}
		p, err := Parse(t.Context(), "vscode", `[{"command":"workbench.action.gotoLine","key":"ctrl+f"}]`, catalog)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Conflicts) != 0 {
			t.Fatalf("unexpected conflicts: %+v", p.Conflicts)
		}
		if !reflect.DeepEqual(p.Displaced, []Displaced{{ID: "editor.find", Keys: []string{"ctrl+f"}}}) {
			t.Fatalf("displaced = %+v", p.Displaced)
		}
		if !reflect.DeepEqual(p.Proposal["editor.find"], []string{"alt+meta+mouse_middle"}) {
			t.Fatalf("editor.find proposal = %v, want [alt+meta+mouse_middle]", p.Proposal["editor.find"])
		}
	})

	t.Run("mouse-only replacement releases old customized keyboard key", func(t *testing.T) {
		catalog := []Action{
			{ID: "editor.find", Customized: true, Keys: []string{"ctrl+f"}},
			{ID: "navigate.gotoLine", Keys: []string{"meta+l"}},
		}
		content := `<keymap>
			<action id="Find"><mouse-shortcut keystroke="alt meta button2"/></action>
			<action id="GotoLine"><keyboard-shortcut first-keystroke="ctrl F"/></action>
		</keymap>`
		p, err := Parse(t.Context(), "idea", content, catalog)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Conflicts) != 0 {
			t.Fatalf("false conflict: %+v", p.Conflicts)
		}
		if !reflect.DeepEqual(p.Proposal["editor.find"], []string{"alt+meta+mouse_middle"}) || !reflect.DeepEqual(p.Proposal["navigate.gotoLine"], []string{"ctrl+f"}) {
			t.Fatalf("proposal = %+v", p.Proposal)
		}
	})

	t.Run("mouse conflict clears keyboard displacement and proposal", func(t *testing.T) {
		catalog := []Action{
			{ID: "editor.find", Keys: []string{"meta+f"}},
			{ID: "search.findAction", Customized: true, Keys: []string{"alt+meta+mouse_middle"}},
			{ID: "navigate.gotoLine", Keys: []string{"meta+l"}},
		}
		content := `<keymap>
			<action id="GotoLine"><keyboard-shortcut first-keystroke="meta F"/><mouse-shortcut keystroke="alt meta button2"/></action>
		</keymap>`
		p, err := Parse(t.Context(), "idea", content, catalog)
		if err != nil {
			t.Fatal(err)
		}
		if p.Proposal != nil || len(p.Displaced) != 0 {
			t.Fatalf("partial proposal leaked on mouse conflict: %+v", p)
		}
		want := []Conflict{{ID: "navigate.gotoLine", Owner: "search.findAction", Key: "alt+meta+mouse_middle"}}
		if !reflect.DeepEqual(p.Conflicts, want) {
			t.Fatalf("conflicts = %+v, want %+v", p.Conflicts, want)
		}
	})

	t.Run("mouse displacement unbinds unmodified mouse owner", func(t *testing.T) {
		catalog := []Action{
			{ID: "search.findAction", Keys: []string{"alt+meta+mouse_middle"}},
			{ID: "navigate.gotoLine", Keys: []string{"meta+l"}},
		}
		content := `<keymap><action id="GotoLine"><mouse-shortcut keystroke="alt meta button2"/></action></keymap>`
		p, err := Parse(t.Context(), "idea", content, catalog)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Conflicts) != 0 {
			t.Fatalf("unexpected conflicts: %+v", p.Conflicts)
		}
		if !reflect.DeepEqual(p.Displaced, []Displaced{{ID: "search.findAction", Keys: []string{"alt+meta+mouse_middle"}}}) {
			t.Fatalf("displaced = %+v", p.Displaced)
		}
		if keys, ok := p.Proposal["search.findAction"]; !ok || len(keys) != 0 {
			t.Fatalf("displaced mouse owner not explicitly unbound: %+v", p.Proposal)
		}
	})

	t.Run("ctrl++ round-trips through Core displacement", func(t *testing.T) {
		catalog := []Action{
			{ID: "editor.find", Keys: []string{"ctrl++"}},
			{ID: "navigate.gotoLine", Keys: []string{"meta+l"}},
		}
		p, err := Parse(t.Context(), "vscode", `[{"command":"workbench.action.gotoLine","key":"ctrl++"}]`, catalog)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Conflicts) != 0 {
			t.Fatalf("unexpected conflicts: %+v", p.Conflicts)
		}
		if !reflect.DeepEqual(p.Displaced, []Displaced{{ID: "editor.find", Keys: []string{"ctrl++"}}}) {
			t.Fatalf("displaced = %+v", p.Displaced)
		}
		if !reflect.DeepEqual(p.Proposal["navigate.gotoLine"], []string{"ctrl++"}) {
			t.Fatalf("navigate.gotoLine proposal = %+v", p.Proposal)
		}
	})
}

func TestImportVSCodeWhenUsesCoreContext(t *testing.T) {
	for _, when := range []string{"", "   ", "true", "(true)", "!false", "false == false", `'a' == 'a'`} {
		t.Run("unconditional/"+when, func(t *testing.T) {
			spy := &spyBindingPlanner{delegate: core.NewClient()}
			content := `[{"command":"workbench.action.gotoLine","key":"alt+g","when":"` + when + `"},{"command":"actions.find","key":"ctrl+j","when":"` + when + `"}]`
			p, err := ParseWithPlanner(t.Context(), spy, "vscode", content, importCatalog())
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", when, err)
			}
			if len(p.Skipped) != 0 || !reflect.DeepEqual(p.Proposal["navigate.gotoLine"], []string{"alt+g"}) || !reflect.DeepEqual(p.Proposal["editor.find"], []string{"ctrl+j"}) {
				t.Fatalf("when=%q skipped or missing proposal: %+v", when, p)
			}
			if len(spy.parseCalls) != 1 || len(spy.evalCalls) != 1 {
				t.Fatalf("when=%q parseCalls=%d evalCalls=%d, want 1 and 1 (cached)", when, len(spy.parseCalls), len(spy.evalCalls))
			}
		})
	}
	for _, tc := range []struct {
		when     string
		wantEval int
	}{
		{"false", 1},
		{"!true", 1},
		{`'a' == 'b'`, 1},
		{"editorTextFocus", 0},
		{"editorFocus && !terminalFocus", 0},
		{"true || editorFocus", 0},
		{"editorLangId != 'markdown'", 0},
		{"view != 'terminal'", 0},
		{"activeViewlet != ''", 0},
		{"!(editorLangId == 'go')", 0},
		{"foo == true || foo == false", 0},
		{"editorFocus && @", 0},
		{`resourceExtname =~ /\\.go$/`, 0},
	} {
		t.Run("conditional/"+tc.when, func(t *testing.T) {
			spy := &spyBindingPlanner{delegate: core.NewClient()}
			content := `[{"command":"workbench.action.gotoLine","key":"alt+g"},{"command":"workbench.action.gotoLine","key":"ctrl+g","when":"` + tc.when + `"},{"command":"actions.find","key":"ctrl+j"}]`
			p, err := ParseWithPlanner(t.Context(), spy, "vscode", content, importCatalog())
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", tc.when, err)
			}
			if _, ok := p.Proposal["navigate.gotoLine"]; ok {
				t.Fatalf("when=%q flattened conditional command: %+v", tc.when, p)
			}
			if !reflect.DeepEqual(p.Proposal["editor.find"], []string{"ctrl+j"}) {
				t.Fatalf("when=%q blocked unrelated valid command: %+v", tc.when, p)
			}
			if len(p.Skipped) != 1 || p.Skipped[0].Reason != "conditional" {
				t.Fatalf("when=%q skipped = %+v, want single conditional skip", tc.when, p.Skipped)
			}
			if len(spy.parseCalls) != 1 || len(spy.evalCalls) != tc.wantEval {
				t.Fatalf("when=%q parseCalls=%d evalCalls=%d, want 1 and %d", tc.when, len(spy.parseCalls), len(spy.evalCalls), tc.wantEval)
			}
		})
	}

	t.Run("planner errors propagate without partial proposal", func(t *testing.T) {
		content := `[{"command":"actions.find","key":"ctrl+j","when":"true"}]`
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		spy := &spyBindingPlanner{delegate: core.NewClient()}
		if _, err := ParseWithPlanner(canceled, spy, "vscode", content, importCatalog()); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled err = %v, want context.Canceled", err)
		}
		sentinel := errors.New("context boom")
		parseErrSpy := &spyBindingPlanner{parseFn: func(context.Context, string) (core.KeymapParseContextResponse, error) {
			return core.KeymapParseContextResponse{}, sentinel
		}}
		if _, err := ParseWithPlanner(t.Context(), parseErrSpy, "vscode", content, importCatalog()); !errors.Is(err, sentinel) {
			t.Fatalf("parse error = %v, want %v", err, sentinel)
		}
		evalInvalidSpy := &spyBindingPlanner{
			delegate: core.NewClient(),
			evalFn: func(context.Context, core.KeymapParsedContext, map[string]bool) (bool, error) {
				return false, &core.Error{Code: core.CodeInvalidRequest, Message: "bad table"}
			},
		}
		if _, err := ParseWithPlanner(t.Context(), evalInvalidSpy, "vscode", content, importCatalog()); !errors.Is(err, ErrDocument) {
			t.Fatalf("eval invalid_request err = %v, want ErrDocument", err)
		}
		evalErrSpy := &spyBindingPlanner{
			delegate: core.NewClient(),
			evalFn: func(context.Context, core.KeymapParsedContext, map[string]bool) (bool, error) {
				return false, sentinel
			},
		}
		if _, err := ParseWithPlanner(t.Context(), evalErrSpy, "vscode", content, importCatalog()); !errors.Is(err, sentinel) {
			t.Fatalf("eval error = %v, want %v", err, sentinel)
		}
	})
}

func TestPlanDecodedImportsDisplacesConflictsAndRejectsInvalid(t *testing.T) {
	ctx := t.Context()
	planner := core.NewClient()

	t.Run("imports and displaces default key", func(t *testing.T) {
		incoming := core.KeymapImportIncoming{
			Bindings: []core.KeymapImportCommandBindings{
				{
					CommandID: "navigate.gotoLine",
					Keys:      []core.KeymapImportShortcut{{Key: "f", Modifiers: []string{"meta"}}},
				},
			},
		}
		p, err := PlanDecoded(ctx, planner, incoming, importCatalog())
		if err != nil {
			t.Fatalf("PlanDecoded error = %v", err)
		}
		if len(p.Conflicts) != 0 || len(p.Imported) != 1 || len(p.Displaced) != 1 {
			t.Fatalf("unexpected preview: %+v", p)
		}
		if p.Displaced[0].ID != "editor.find" || !reflect.DeepEqual(p.Proposal["editor.find"], []string{}) {
			t.Fatalf("default owner not displaced: %+v", p)
		}
		if !reflect.DeepEqual(p.Proposal["navigate.gotoLine"], []string{"meta+f"}) {
			t.Fatalf("imported binding missing: %+v", p.Proposal)
		}
	})

	t.Run("customized owner conflict clears proposal and displaced", func(t *testing.T) {
		catalog := importCatalog()
		catalog[0].Customized = true
		incoming := core.KeymapImportIncoming{
			Bindings: []core.KeymapImportCommandBindings{
				{
					CommandID: "navigate.gotoLine",
					Keys:      []core.KeymapImportShortcut{{Key: "f", Modifiers: []string{"meta"}}},
				},
			},
		}
		p, err := PlanDecoded(ctx, planner, incoming, catalog)
		if err != nil {
			t.Fatalf("PlanDecoded error = %v", err)
		}
		if p.Proposal != nil || len(p.Displaced) != 0 || len(p.Conflicts) != 1 || p.Conflicts[0].Owner != "editor.find" {
			t.Fatalf("expected conflict clearing proposal: %+v", p)
		}
	})

	t.Run("explicit empty unbind and unknown command skipped", func(t *testing.T) {
		catalog := importCatalog()
		catalog[0].Customized = true
		incoming := core.KeymapImportIncoming{
			Bindings: []core.KeymapImportCommandBindings{
				{CommandID: "editor.find", Keys: []core.KeymapImportShortcut{}},
				{CommandID: "unknown.action", Keys: []core.KeymapImportShortcut{{Key: "f5", Modifiers: []string{}}}},
			},
		}
		p, err := PlanDecoded(ctx, planner, incoming, catalog)
		if err != nil {
			t.Fatalf("PlanDecoded error = %v", err)
		}
		if keys, ok := p.Proposal["editor.find"]; !ok || len(keys) != 0 {
			t.Fatalf("explicit unbind lost: %+v", p.Proposal)
		}
		if len(p.Skipped) != 1 || p.Skipped[0].Command != "unknown.action" || p.Skipped[0].Reason != "unavailable" {
			t.Fatalf("unexpected skipped: %+v", p.Skipped)
		}
	})

	t.Run("preserves host mouse binding on untouched action", func(t *testing.T) {
		catalog := append(importCatalog(), Action{ID: "tabs.close", Keys: []string{"meta+mouse_middle"}, Customized: true})
		incoming := core.KeymapImportIncoming{
			Bindings: []core.KeymapImportCommandBindings{
				{CommandID: "navigate.gotoLine", Keys: []core.KeymapImportShortcut{{Key: "return", Modifiers: []string{"meta"}}}},
			},
		}
		p, err := PlanDecoded(ctx, planner, incoming, catalog)
		if err != nil {
			t.Fatalf("PlanDecoded error = %v", err)
		}
		if !reflect.DeepEqual(p.Proposal["tabs.close"], []string{"meta+mouse_middle"}) {
			t.Fatalf("mouse binding lost: %+v", p.Proposal)
		}
		if !reflect.DeepEqual(p.Proposal["navigate.gotoLine"], []string{"meta+enter"}) {
			t.Fatalf("return alias not normalized: %+v", p.Proposal)
		}
	})

	t.Run("rejects duplicate command ID and unbindable key", func(t *testing.T) {
		for _, tc := range []core.KeymapImportIncoming{
			{Bindings: []core.KeymapImportCommandBindings{{CommandID: "editor.find"}, {CommandID: "editor.find"}}},
			{Bindings: []core.KeymapImportCommandBindings{{CommandID: "editor.find", Keys: []core.KeymapImportShortcut{{Key: "a"}}}}},
			{Bindings: []core.KeymapImportCommandBindings{{CommandID: "", Keys: []core.KeymapImportShortcut{}}}},
		} {
			if _, err := PlanDecoded(ctx, planner, tc, importCatalog()); !errors.Is(err, ErrDocument) {
				t.Fatalf("PlanDecoded(%+v) err = %v, want ErrDocument", tc, err)
			}
		}
	})
}
