package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
)

// Terminal permissions describe what the host implements. They never come
// from a provider's advertised feature list. No provider owns the process.
const terminalGrants = nativeplugin.TerminalInteractive | nativeplugin.TerminalHiddenStart |
	nativeplugin.TerminalRetainedText | nativeplugin.TerminalCopy | nativeplugin.TerminalFind | nativeplugin.TerminalClear

// Retired tabs can still own a Viva lease while callbacks drain. Keep their
// completion fences across project changes, not just while a tab is visible.
type terminalDrain struct {
	owner string
	done  <-chan struct{}
}

func (a *App) retireTerminal(t *terminal) {
	done := t.view.Close()
	a.awaitShellEnd(done)
	a.terminalDrains = slices.DeleteFunc(a.terminalDrains, func(d terminalDrain) bool {
		select {
		case <-d.done:
			return true
		default:
			return false
		}
	})
	a.terminalDrains = append(a.terminalDrains, terminalDrain{t.provider, done})
}

func (a *App) detachTerminalProvider(id string) func(context.Context) error {
	if p := a.project; p != nil {
		for _, t := range slices.Clone(p.terms.list) {
			if t.provider != id {
				continue
			}
			a.closeTerminal(p, t.id)
			// A layout rejection must not leave native code running.
			if p.terms.find(t.id) == t {
				t.endHost()
				a.retireTerminal(t)
				a.finishPluginTerminal(t, "closed", nil)
			}
		}
	}
	pending := slices.Clone(a.terminalDrains)
	return func(ctx context.Context) error {
		for _, d := range pending {
			if d.owner != "" && d.owner != id {
				continue
			}
			select {
			case <-d.done:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
}

// terminalOwnProcess is a trial and off by default: each terminal, and the settings page
// of the plugin, runs the library in a process of its own, so that a crash there cannot
// end Lithe.
var terminalOwnProcess = os.Getenv("LITHE_TERMINAL_PROCESS") == "1"

func (a *App) configureTerminal(p *project, t *terminal, cfg *termview.Config) {
	cfg.Context = p.ctx
	cfg.Post = func(run func()) { a.post(func(*App) { run() }) }
	cfg.RequiredFeatures = nativeplugin.TerminalInteractive
	if plugin := t.plugin; plugin != nil {
		cfg.RetainBytes = func() int {
			plugin.mu.Lock()
			defer plugin.mu.Unlock()
			if plugin.finished {
				return 0
			}
			return plugin.budget
		}
		if cfg.RetainBytes() > 0 {
			cfg.RequiredFeatures |= nativeplugin.TerminalRetainedText
		}
	}
	if a.openTerminal != nil {
		cfg.OpenTerminal = a.openTerminal
		return
	}
	authority := "local"
	if p.remote != nil {
		authority = "remote"
	}
	cfg.OpenTerminal = func(ctx context.Context, open termview.OpenOptions) (termview.Load, error) {
		// The first tab is created before the project is published. Snapshot
		// the current preferences and workspace lease at each actual start.
		type generation struct {
			service  *pluginservice.Service
			language i18n.Language
			options  pluginservice.TerminalProviderOptions
		}
		g, err := onWindow(a, ctx, func(a *App) (generation, error) {
			if a.project != p || p.terms.find(t.id) != t {
				return generation{}, termview.ErrClosed
			}
			t.provider = ""
			return generation{a.plugins, a.language(), pluginservice.TerminalProviderOptions{
				Authority: authority, Context: p.pluginContext, Explicit: t.explicit, Workspace: t.using, User: a.settings.TerminalProvider,
				Stream: open.Stream, Wake: open.Wake, Emit: open.Emit, RequiredFeatures: open.RequiredFeatures,
				GrantedFeatures: terminalGrants, OwnProcess: terminalOwnProcess, Go: func(work func()) {
					a.tasks.running.Add(1)
					go func() { defer a.tasks.running.Done(); work() }()
				},
			}}, nil
		})
		if err != nil {
			return nil, err
		}
		choose, unavailable := i18n.TerminalProvider(g.language)
		if g.service == nil {
			return nil, errors.Join(termview.ErrNoProvider, errors.New(unavailable))
		}
		o := g.options
		o.Consent = func(source pluginservice.NativeSource) pluginservice.NativeConsent {
			return a.terminalConsent(ctx, g.language, source)
		}
		result, load, err := g.service.OpenTerminalProvider(ctx, o)
		// Discovery excludes unconsented installations. Only a deliberate
		// choice can enter the explicit admission path; never retry a denial.
		if load == nil && ctx.Err() == nil && (errors.Is(err, pluginservice.ErrNativeConsent) && result.Selected == nil || err == nil && result.Status == "needsSelection") {
			rows := result.Choices
			if len(rows) == 0 {
				rows = terminalChoices(ctx, g.service, o)
			}
			if len(rows) == 0 {
				return nil, errors.Join(termview.ErrNoProvider, err)
			}
			// The names only label the rows; without them the IDs do.
			// log-exempt: 列表只用于显示名称，读取失败已由上面的解析结果报告。
			named, _ := g.service.EnabledTerminalProviders(ctx)
			o.Explicit, err = a.chooseTerminalProvider(ctx, choose, terminalChoiceLabels(rows, named), rows)
			if err != nil {
				return nil, err
			}
			result, load, err = g.service.OpenTerminalProvider(ctx, o)
		}
		if load == nil {
			if err != nil {
				return nil, err
			}
			return nil, errors.New(unavailable)
		}
		if err != nil || result.Selected == nil {
			return closedLoad{load: load}, errors.Join(err, termview.ErrNoProvider)
		}
		return &terminalLoad{TerminalProviderLoad: load, app: a, project: p, tab: t, ctx: ctx, selected: *result.Selected, explicit: o.Explicit}, nil
	}
}

// closedLoad hands back a load that was not selected so its owner closes it
// without ever mounting it.
type closedLoad struct {
	load *pluginservice.TerminalProviderLoad
}

func (c closedLoad) Mount() (termview.Terminal, error) { return nil, termview.ErrNoProvider }
func (c closedLoad) Close() error                      { return c.load.Close() }

// The service rechecks the exact approved source and workspace inside Mount.
// Publish ownership on that same UI turn, never from a late worker callback.
type terminalLoad struct {
	*pluginservice.TerminalProviderLoad
	app      *App
	project  *project
	tab      *terminal
	ctx      context.Context
	selected core.TerminalProviderCandidate
	explicit *core.TerminalProviderPreference
}

func (l *terminalLoad) Mount() (termview.Terminal, error) {
	if l.ctx.Err() != nil || l.app.project != l.project || l.project.terms.find(l.tab.id) != l.tab {
		return nil, termview.ErrClosed
	}
	l.app.pluginServerMu.Lock()
	blocked := l.app.pluginServerSuppressed[l.selected.PluginID]
	l.app.pluginServerMu.Unlock()
	if blocked {
		return nil, pluginservice.ErrBackendSuperseded
	}
	l.tab.provider = l.selected.PluginID
	native, err := l.TerminalProviderLoad.Mount()
	if err != nil {
		return nil, err
	}
	l.tab.using = &core.TerminalProviderPreference{PluginID: l.selected.PluginID, ProviderID: l.selected.ProviderID, VariantID: l.selected.VariantID}
	l.tab.explicit = nil
	if l.explicit != nil {
		l.app.setDefaultTerminalProvider(*l.explicit)
	}
	return native, nil
}

// This list is presentation only. It neither grants consent nor authorizes
// a library. Even a sole untrusted installation must be explicitly chosen.
func terminalChoices(ctx context.Context, service *pluginservice.Service, o pluginservice.TerminalProviderOptions) []core.TerminalProviderCandidate {
	entries, _ := service.CurrentInstalled(ctx)
	var choices []core.TerminalProviderCandidate
	for _, entry := range entries {
		if !entry.Enabled {
			continue
		}
		decl, err := entry.Contributions()
		if err != nil || decl.PluginID != entry.Installed.ID {
			continue
		}
		for _, provider := range decl.TerminalProviders {
			for _, row := range provider.Candidates {
				if row.PluginID != decl.PluginID || row.ProviderID != provider.ID || row.Surface != "canvas" || row.Session != "stream" || !slices.Contains(row.Authority, o.Authority) {
					continue
				}
				if !slices.ContainsFunc(o.RequiredFeatures, func(feature string) bool { return !slices.Contains(row.Features, feature) }) {
					choices = append(choices, row)
				}
			}
		}
	}
	return choices
}

func (a *App) chooseTerminalProvider(ctx context.Context, title string, labels []string, rows []core.TerminalProviderCandidate) (*core.TerminalProviderPreference, error) {
	prompt := &pluginPrompt{title: title, choices: labels}
	choice, err := a.askUser(ctx, prompt)
	if err != nil {
		return nil, err
	}
	if choice == nil || *choice < 0 || *choice >= len(rows) {
		return nil, context.Canceled
	}
	row := rows[*choice]
	return &core.TerminalProviderPreference{PluginID: row.PluginID, ProviderID: row.ProviderID, VariantID: row.VariantID}, nil
}

func (a *App) terminalConsent(ctx context.Context, language i18n.Language, source pluginservice.NativeSource) pluginservice.NativeConsent {
	prompt := &pluginPrompt{
		title: i18n.Shared(language, "desktop.nativeView.title"),
		text: strings.Join([]string{
			i18n.Shared(language, "desktop.nativeView.riskTitle"),
			i18n.Shared(language, "desktop.nativeView.risk"),
			source.PluginID + " @ " + source.Version, source.Surface,
			filepath.Join(source.Package, filepath.FromSlash(source.View.Library)), "SHA-256: " + source.View.SHA256,
			i18n.Shared(language, "desktop.nativeView.sessionNote"),
			i18n.Shared(language, "desktop.nativeView.alwaysNote"),
		}, "\n"),
		actions: []string{
			i18n.Shared(language, "ui.cancel"),
			i18n.Shared(language, "desktop.nativeView.always"),
			i18n.Shared(language, "desktop.nativeView.session"),
			i18n.Shared(language, "desktop.nativeView.allow"),
		},
	}
	choice, err := a.askUser(ctx, prompt)
	if err == nil && choice != nil && ctx.Err() == nil {
		switch *choice {
		case 1:
			return pluginservice.NativeAlways
		case 2:
			return pluginservice.NativeSession
		case 3:
			return pluginservice.NativeOnce
		}
	}
	return pluginservice.NativeCheck
}
