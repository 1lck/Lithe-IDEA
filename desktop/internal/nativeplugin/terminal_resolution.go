package nativeplugin

import (
	"context"
	"errors"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TerminalAdmission must recheck installation, package identity, workspace,
// capabilities and load consent for this exact row. It must not launch a
// process. OpenTerminal checks the selected image's Viva ABI after admission.
type TerminalAdmission func(context.Context, core.TerminalProviderCandidate, string) (TerminalOptions, error)

// ResolveAndOpenTerminal runs off the UI thread with a trusted inventory.
// A non-selected resolution is not an error: the caller may present choices.
// Never retry a denied or stale selection with another provider implicitly.
// The caller owns the returned terminal and must Mount on the UI thread.
func ResolveAndOpenTerminal(ctx context.Context, client *core.Client, req core.ResolveTerminalProviderRequest, admit TerminalAdmission) (core.TerminalProviderResolution, OpenedTerminal, error) {
	var empty core.TerminalProviderResolution
	if client == nil || admit == nil {
		return empty, nil, errors.New("nativeplugin: missing terminal resolver or admission")
	}
	if err := ctx.Err(); err != nil {
		return empty, nil, err
	}
	// Only canvas has a host implementation. Do not let an unsupported
	// surface compete with an available one or rewrite an explicit request.
	if req.Surface == "" {
		req.Surface = "canvas"
	}
	result, err := client.ResolveTerminalProvider(ctx, req)
	if err != nil || result.Status != "selected" {
		return result, nil, err
	}
	if result.Selected == nil || result.Selected.Surface != "canvas" {
		return empty, nil, errors.New("nativeplugin: unsupported terminal selection")
	}
	if err := ctx.Err(); err != nil {
		return result, nil, err
	}
	row := *result.Selected
	selected, _ := terminalFeatureMask(row.Features)
	required, known := terminalFeatureMask(req.RequiredFeatures)
	if !known || required&^selected != 0 {
		return result, nil, errors.New("nativeplugin: unsupported required terminal feature")
	}
	// Admission may narrow grants, not rewrite the decision or the request.
	row.Features = slices.Clone(row.Features)
	row.Authority = slices.Clone(row.Authority)
	o, err := admit(ctx, row, req.Authority)
	if err != nil {
		return result, nil, err
	}
	if err := ctx.Err(); err != nil {
		return result, nil, err
	}
	want := TerminalSelection{Provider: row.ProviderID, Variant: row.VariantID, Session: row.Session, Surface: row.Surface}
	if o.PluginID != row.PluginID || o.Selection != want {
		return result, nil, errors.New("nativeplugin: terminal approval does not match selected variant")
	}
	o.SelectedFeatures, o.RequiredFeatures = selected, required
	t, err := openTerminal(ctx, o)
	return result, t, err
}

// openTerminal opens the terminal the decision names or none.
func openTerminal(ctx context.Context, o TerminalOptions) (OpenedTerminal, error) {
	if o.Execution.Mode == Isolated && o.Stream != nil {
		t, err := openTerminalProcess(ctx, o)
		if err != nil {
			return nil, err // not a nil *terminalProcess, which is a non-nil OpenedTerminal
		}
		return t, nil
	}
	// A managed terminal has no process of its own yet: its Isolated library is refused here.
	t, err := OpenTerminal(ctx, o)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// Unknown optional names remain in Core's result but confer no access.
func terminalFeatureMask(names []string) (TerminalFeatures, bool) {
	var mask TerminalFeatures
	known := true
	for _, name := range names {
		switch name {
		case "find":
			mask |= TerminalFind
		case "copy":
			mask |= TerminalCopy
		case "clear":
			mask |= TerminalClear
		case "retainedText":
			mask |= TerminalRetainedText
		case "interactive":
			mask |= TerminalInteractive
		case "hiddenStart":
			mask |= TerminalHiddenStart
		default:
			known = false
		}
	}
	return mask, known
}

// IsolableSurfaces lists the kinds of surfaces whose library this build can run in a process
// of its own. A terminal provider's settings page goes with its terminals.
func IsolableSurfaces() []string {
	if terminalProcessSupported {
		return []string{"terminalProvider"}
	}
	return nil
}
