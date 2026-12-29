//go:build cgo

package nativeplugin

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestTerminalResolutionToMount(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	o := terminalFixture(t, "terminal")
	o.GrantedFeatures = TerminalInteractive
	client := core.NewClient()
	row := core.TerminalProviderCandidate{PluginID: o.PluginID, ProviderID: "test", VariantID: "prefix", Session: "managed", Surface: "canvas", Authority: []string{"local"}, Features: []string{"interactive"}}
	other := row
	other.VariantID = "second"
	req := core.ResolveTerminalProviderRequest{Authority: "local", Candidates: []core.TerminalProviderCandidate{other, row}, RequiredFeatures: []string{"interactive"}}
	calls := 0
	denied := errors.New("consent declined")
	var approvalErr error
	approved := o
	admit := func(_ context.Context, got core.TerminalProviderCandidate, authority string) (TerminalOptions, error) {
		calls++
		if authority != "local" || got.VariantID != "prefix" || got.PluginID != o.PluginID {
			t.Fatal("unexpected admission request")
		}
		return approved, approvalErr
	}
	before := Stats()
	resolve := func(status string, failure bool, count int) {
		t.Helper()
		r, s, err := ResolveAndOpenTerminal(ctx, client, req, admit)
		if (err != nil) != failure || r.Status != status || s != nil || calls != count || Stats() != before {
			t.Fatalf("resolution %s, error %v, admissions %d, unexpected load or decision", r.Status, err, calls)
		}
	}
	resolve("needsSelection", false, 0)
	for _, surface := range []string{"bitmap", "texture", "child"} {
		unsupported := row
		unsupported.Surface = surface
		req.Surface, req.Candidates = surface, []core.TerminalProviderCandidate{unsupported}
		resolve("", true, 0)
	}
	req.Surface, req.Candidates = "", []core.TerminalProviderCandidate{other, row}
	req.Explicit = &core.TerminalProviderPreference{PluginID: o.PluginID, ProviderID: "test", VariantID: "prefix"}
	req.Authority = "remote"
	resolve("unavailable", false, 0)
	req.Authority = "local"
	approvalErr = denied
	resolve("selected", true, 1)
	approvalErr = nil
	approved.Selection.Variant = "second"
	resolve("selected", true, 2)
	approved = o
	r, term, err := ResolveAndOpenTerminal(ctx, client, req, admit)
	if err != nil || term == nil || calls != 3 || r.Status != "selected" {
		t.Fatalf("cannot open selected terminal: %v", err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func() { checkTerminal(t, term.Close()) }()
	checkTerminal(t, term.Mount())
	checkTerminal(t, term.Viewport(testViewport(false)))
	checkTerminal(t, term.Start([]byte(`{"argv":["a b"]}`)))
	checkTerminal(t, term.BeginClose(0))
}

func TestTerminalResolutionFeatures(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	client := core.NewClient()
	base := terminalFixture(t, "terminal")
	for _, tc := range []struct {
		name, variant      string
		declared, required []string
		grant, want        TerminalFeatures
		deny, rejectMount  bool
	}{
		{"unknown-required", "ops", []string{"future"}, []string{"future"}, terminalOps, 0, true, false},
		{"grant-missing", "ops", []string{"copy"}, []string{"copy"}, TerminalFind, 0, true, false},
		{"required-missing-at-bind", "prefix", []string{"retainedText"}, []string{"retainedText"}, terminalOps, 0, false, true},
		{"optional-missing-at-bind", "prefix", []string{"copy", "hiddenStart"}, []string{"hiddenStart"}, TerminalCopy | TerminalHiddenStart, TerminalHiddenStart, false, false},
		{"no-escalation", "ops", []string{"future", "find", "copy"}, []string{"find"}, TerminalFind | TerminalClear, TerminalFind, false, false},
		{"all", "ops", []string{"future", "find", "copy", "clear", "retainedText"}, []string{"find", "copy", "clear", "retainedText"}, terminalOps, terminalOps, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := base
			o.Selection.Variant = tc.variant
			row := core.TerminalProviderCandidate{PluginID: o.PluginID, ProviderID: "test", VariantID: tc.variant, Session: "managed", Surface: "canvas", Authority: []string{"local"}, Features: tc.declared}
			req := core.ResolveTerminalProviderRequest{Authority: "local", Candidates: []core.TerminalProviderCandidate{row}, RequiredFeatures: tc.required}
			before := Stats()
			result, term, err := ResolveAndOpenTerminal(ctx, client, req, func(_ context.Context, selected core.TerminalProviderCandidate, _ string) (TerminalOptions, error) {
				// Neither a broader grant nor mutating the callback's slices can
				// introduce a capability or drop the client's requirement.
				selected.Features[0] = "clear"
				o.SelectedFeatures, o.RequiredFeatures, o.GrantedFeatures = terminalOps, 0, tc.grant
				return o, nil
			})
			if result.Status != "selected" || result.Selected.Features[0] != tc.declared[0] || (err != nil) != tc.deny || (term == nil) != tc.deny {
				t.Fatalf("decision changed or unexpected admission: %s, %v", result.Status, err)
			}
			if tc.deny {
				if Stats() != before {
					t.Fatal("denied features reached loader")
				}
				return
			}
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			defer func() { checkTerminal(t, term.Close()) }()
			if err := term.Mount(); (err != nil) != tc.rejectMount || term.Features() != tc.want {
				t.Fatalf("mount: %v, features: %v", err, term.Features())
			}
			if err := term.Start([]byte(`{"argv":["a b"]}`)); (err != nil) != tc.rejectMount {
				t.Fatalf("unexpected start: %v", err)
			}
			if tc.name == "no-escalation" {
				checkTerminal(t, term.Find())
				if _, err := term.Copy(8); !errors.Is(err, ErrTerminalFeature) || !errors.Is(term.Clear(), ErrTerminalFeature) {
					t.Fatal("used ungranted or undeclared features")
				}
			}
		})
	}
}
