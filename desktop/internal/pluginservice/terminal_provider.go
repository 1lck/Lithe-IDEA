package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"runtime"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackage"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
)

// TerminalProviderOptions belongs to one workspace/session generation. Supplying
// a stream requests stream + canvas; nil requests managed + canvas. Neither starts
// a process. Wake and Emit must only enqueue work for this generation.
type TerminalProviderOptions struct {
	Authority string
	Stream    *nativeplugin.TerminalStream
	Wake      func()
	Emit      func(json.RawMessage) nativeplugin.TerminalStatus
	// OwnProcess runs the library in a process of its own where the platform can.
	OwnProcess bool

	// GrantedFeatures is host policy, never a copy of row.Features.
	GrantedFeatures  nativeplugin.TerminalFeatures
	RequiredFeatures []string
	Explicit         *core.TerminalProviderPreference
	Workspace        *core.TerminalProviderPreference
	User             *core.TerminalProviderPreference
	Distribution     *core.TerminalProviderPreference
	Context          ContextRef

	// Consent is only consulted for an explicitly selected provider lacking
	// reusable consent. Decide against the exact source shown to the user.
	Consent func(NativeSource) NativeConsent
	// Go schedules the post-bind record and optional trust persistence off UI.
	Go func(func())
}

type terminalProvider struct {
	source    NativeSource
	rows      []core.TerminalProviderCandidate
	prompt    bool
	admission NativeAdmission
}

// TerminalProviderInfo identifies an enabled terminal provider plugin whose
// native library targets the current operating system.
type TerminalProviderInfo struct {
	PluginID   string
	ProviderID string
	Title      string
	Version    string
}

func terminalLibraryExt() string {
	return map[string]string{"darwin": ".dylib", "linux": ".so", "windows": ".dll"}[runtime.GOOS]
}

// EnabledTerminalProviders returns every enabled installed terminal provider
// whose native library matches the current OS and declares a canvas surface.
func (s *Service) EnabledTerminalProviders(ctx context.Context) ([]TerminalProviderInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.Manager == nil {
		return nil, nil
	}
	entries, err := s.Manager.Installed()
	if err != nil {
		return nil, err
	}
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	providers := snapshot.TerminalProviders()
	if len(providers) == 0 {
		return nil, errors.Join(readErr, snapshot.catalogErr, ctx.Err())
	}
	return providers, nil
}

// TerminalProviders lists the providers EnabledTerminalProviders does from an installation
// already read.
func (snapshot InstalledSnapshot) TerminalProviders() []TerminalProviderInfo {
	ext := terminalLibraryExt()
	var providers []TerminalProviderInfo
	for i, installed := range snapshot.manifests {
		owner, declared := installed.entry.Installed, snapshot.contributions(i)
		if !installed.entry.Enabled || declared.PluginID != owner.ID || declared.Identity.ID != owner.ID || declared.Identity.Version != owner.Version {
			continue
		}
		for _, provider := range declared.TerminalProviders {
			if path.Ext(provider.NativeView.Library) != ext {
				continue
			}
			hasCanvas := false
			for _, row := range provider.Candidates {
				if row.PluginID == owner.ID && row.ProviderID == provider.ID && row.Surface == "canvas" {
					hasCanvas = true
					break
				}
			}
			if !hasCanvas {
				continue
			}
			title := provider.Title
			if title == "" {
				title = declared.Identity.DisplayName
			}
			if title == "" {
				title = owner.ID
			}
			providers = append(providers, TerminalProviderInfo{
				PluginID:   owner.ID,
				ProviderID: provider.ID,
				Title:      title,
				Version:    owner.Version,
			})
		}
	}
	return providers
}

// OpenTerminalSettings verifies admission for an enabled terminal provider
// plugin and maps its native library for the Settings window off the UI thread,
// with ownProcess in a process of its own where the platform can.
func (s *Service) OpenTerminalSettings(ctx context.Context, pluginID, providerID string, ownProcess bool, onUpdate func(json.RawMessage) nativeplugin.TerminalStatus, wake func()) (nativeplugin.OpenedTerminalSettings, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s == nil || s.Manager == nil || onUpdate == nil || pluginID == "" || providerID == "" {
		return nil, ErrAssembly
	}
	entries, err := s.Manager.Installed()
	if err != nil {
		return nil, err
	}
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	ext := terminalLibraryExt()
	for i, installed := range snapshot.manifests {
		owner, declared := installed.entry.Installed, snapshot.contributions(i)
		if !installed.entry.Enabled || owner.ID != pluginID || declared.PluginID != owner.ID || declared.Identity.ID != owner.ID || declared.Identity.Version != owner.Version {
			continue
		}
		for _, provider := range declared.TerminalProviders {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if provider.ID != providerID || path.Ext(provider.NativeView.Library) != ext {
				continue
			}
			source := NativeSource{
				PluginID: owner.ID, Version: owner.Version, Package: owner.Path,
				Surface: "terminalProvider:" + provider.ID, View: provider.NativeView, manifest: installed.manifest,
			}
			admission, err := s.ResolveNative(ctx, source, NativeCheck)
			if err != nil {
				return nil, err
			}
			executable := ""
			if ownProcess {
				if executable, err = installedpackage.Executable(); err != nil {
					return nil, err
				}
			}
			key := s.preparationKey(pluginID)
			generation := admission.generation
			return nativeplugin.OpenTerminalSettings(ctx, nativeplugin.TerminalSettingsOptions{
				Package:  source.Package,
				Library:  source.View.Library,
				SHA256:   source.View.SHA256,
				PluginID: source.PluginID,
				Check:    func() error { return checkTerminalGeneration(key, generation) },
				Update:   onUpdate,
				Wake:     wake,

				Executable: executable,
			})
		}
	}
	return nil, errors.Join(readErr, snapshot.catalogErr, ErrBackendSuperseded)
}

// terminalProviders builds a short-lived inventory. A second, unapproved
// install must not force a chooser or displace a trusted default.
func (s *Service) terminalProviders(ctx context.Context, o TerminalProviderOptions) ([]terminalProvider, error) {
	entries, err := s.Manager.Installed()
	if err != nil {
		return nil, err
	}
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	issues := []error{readErr, snapshot.catalogErr}
	var providers []terminalProvider
	ext := terminalLibraryExt()
	for i, installed := range snapshot.manifests {
		owner, declared := installed.entry.Installed, snapshot.contributions(i)
		if !installed.entry.Enabled || declared.PluginID != owner.ID || declared.Identity.ID != owner.ID || declared.Identity.Version != owner.Version {
			continue
		}
		for _, provider := range declared.TerminalProviders {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if o.Explicit != nil && (o.Explicit.PluginID != owner.ID || o.Explicit.ProviderID != provider.ID) {
				continue
			}
			if path.Ext(provider.NativeView.Library) != ext {
				continue
			}
			source := NativeSource{PluginID: owner.ID, Version: owner.Version, Package: owner.Path,
				Surface: "terminalProvider:" + provider.ID, View: provider.NativeView, manifest: installed.manifest}
			var rows []core.TerminalProviderCandidate
			for _, row := range provider.Candidates {
				if row.PluginID == owner.ID && row.ProviderID == provider.ID && row.Surface == "canvas" {
					rows = append(rows, row)
				}
			}
			if len(rows) == 0 {
				continue
			}
			admission, err := s.ResolveNative(ctx, source, NativeCheck)
			prompt := errors.Is(err, ErrNativeConsent) && o.Explicit != nil && o.Consent != nil
			if err != nil && !prompt {
				issues = append(issues, err)
				continue
			}
			providers = append(providers, terminalProvider{source, rows, prompt, admission})
		}
	}
	if len(providers) == 0 {
		return nil, errors.Join(issues...)
	}
	return providers, nil
}

// OpenTerminalProvider runs on a worker with a context that lives until the
// session retires. A non-selected result has no load; never retry another row
// after a denial. Transfer the load to the UI for Mount, or Close if retired.
func (s *Service) OpenTerminalProvider(ctx context.Context, o TerminalProviderOptions) (core.TerminalProviderResolution, *TerminalProviderLoad, error) {
	var empty core.TerminalProviderResolution
	if err := ctx.Err(); err != nil {
		return empty, nil, err
	}
	if s == nil || s.Manager == nil || o.Wake == nil || o.Emit == nil {
		return empty, nil, ErrAssembly
	}
	client, ok := s.kernel.(*core.Client)
	if !ok || client == nil {
		return empty, nil, ErrAssembly
	}
	req := core.ResolveTerminalProviderRequest{Authority: o.Authority, Surface: "canvas", Session: "managed",
		RequiredFeatures: o.RequiredFeatures, Explicit: o.Explicit, Workspace: o.Workspace, User: o.User, Distribution: o.Distribution}
	if o.Stream != nil {
		req.Session = "stream"
		if o.Stream.Read == nil || o.Stream.Write == nil || o.Stream.Resize == nil {
			return empty, nil, ErrAssembly
		}
	}
	providers, err := s.terminalProviders(ctx, o)
	if err != nil {
		return empty, nil, err
	}
	for _, provider := range providers {
		req.Candidates = append(req.Candidates, provider.rows...)
	}
	load := &TerminalProviderLoad{service: s, ctx: ctx, workspace: o.Context, run: o.Go}
	admit := func(ctx context.Context, row core.TerminalProviderCandidate, authority string) (nativeplugin.TerminalOptions, error) {
		var denied nativeplugin.TerminalOptions
		index := slices.IndexFunc(providers, func(p terminalProvider) bool { return slices.ContainsFunc(p.rows, row.Equal) })
		if index < 0 || authority != o.Authority || row.Session != req.Session {
			return denied, ErrBackendSuperseded
		}
		p := providers[index]
		source := p.source
		load.key, load.admission = s.preparationKey(source.PluginID), p.admission
		if err := load.check(); err != nil {
			return denied, err
		}
		mode := NativeCheck
		if p.prompt {
			mode = o.Consent(source)
			if mode == NativeCheck || mode > NativeAlways {
				return denied, ErrNativeConsent
			}
		}
		load.attempt = core.StartPluginAttempt(source.PluginID, core.OperationTerminalProviderOpen, "")
		current, err := s.ResolveNative(ctx, source, mode)
		if err != nil {
			return denied, err
		}
		if current.generation != p.admission.generation || !current.grant.matches(p.admission.grant) {
			return denied, ErrBackendSuperseded
		}
		load.admission = current
		// ResolveNative just re-read the enabled owner and the identical manifest,
		// verified the tree, installation receipt, program and load consent.
		plan, err := client.AuthorizeTerminalProvider(ctx, core.AuthorizeTerminalProviderRequest{
			Manifest: source.manifest, HostCapabilities: s.Capabilities().Clone(), PluginID: source.PluginID,
			Version: source.Version, Enabled: true, GrantedPermissions: current.permissions,
			Authority: authority, Selected: row, NativeView: source.View, LoadConsent: current.consented,
		})
		if err != nil {
			return denied, err
		}
		if err := load.check(); err != nil {
			return denied, err
		}
		executable := ""
		if o.OwnProcess {
			if executable, err = installedpackage.Executable(); err != nil {
				return denied, err
			}
		}
		return nativeplugin.TerminalOptions{PluginID: source.PluginID, Package: source.Package,
			Library: plan.NativeView.Library, SHA256: plan.NativeView.SHA256,
			Selection:       nativeplugin.TerminalSelection{Provider: row.ProviderID, Variant: row.VariantID, Session: row.Session, Surface: row.Surface},
			GrantedFeatures: o.GrantedFeatures, Stream: o.Stream, Wake: o.Wake, Emit: o.Emit, Executable: executable}, nil
	}
	result, terminal, err := nativeplugin.ResolveAndOpenTerminal(ctx, client, req, admit)
	if err != nil {
		stage := core.StageResolve
		switch {
		case errors.Is(err, nativeplugin.ErrLaunch):
			stage = core.StageLaunch
		case errors.Is(err, nativeplugin.ErrEntry), errors.Is(err, nativeplugin.ErrTerminalEntry), errors.Is(err, nativeplugin.ErrTerminalViva):
			stage = core.StageInitialize
		}
		if ctx.Err() == nil && !errors.Is(err, ErrNativeConsent) {
			s.EndAttempt(ctx, load.attempt, stage, err)
		}
		return result, nil, err
	}
	if terminal == nil {
		return result, nil, nil
	}
	load.terminal = terminal
	return result, load, nil
}

// TerminalProviderLoad owns a mapped but unbound library. Single owner only;
// successful Mount transfers ownership to the caller, who must Close it.
type TerminalProviderLoad struct {
	service   *Service
	ctx       context.Context
	workspace ContextRef
	key       runtimePreparationKey
	admission NativeAdmission
	attempt   *core.PluginAttempt
	terminal  nativeplugin.OpenedTerminal
	run       func(func())
}

func (l *TerminalProviderLoad) check() error {
	if err := l.ctx.Err(); err != nil {
		return err
	}
	if l.workspace != (ContextRef{}) {
		if _, err := l.service.Contexts.Lookup(l.workspace); err != nil {
			return err
		}
	}
	return checkTerminalGeneration(l.key, l.admission.generation)
}

func checkTerminalGeneration(key runtimePreparationKey, generation uint64) error {
	lifecycleCoordinator.mu.Lock()
	defer lifecycleCoordinator.mu.Unlock()
	if lifecycleCoordinator.latest[key] != generation || lifecycleCoordinator.lanes[key] != nil {
		return ErrBackendSuperseded
	}
	return nil
}

// Close discards an unmounted load without recording a cancellation.
func (l *TerminalProviderLoad) Close() error {
	if l == nil || l.terminal == nil {
		return nil
	}
	l.attempt.Abandon()
	l.attempt = nil
	// Close may need another UI turn if Viva is still draining callbacks.
	if err := l.terminal.Close(); err != nil {
		return err
	}
	l.terminal = nil
	return nil
}

// Mount runs once on the UI thread. A library load is not a successful open
// until Viva has bound this owner and the runtime feature tables agree.
func (l *TerminalProviderLoad) Mount() (nativeplugin.OpenedTerminal, error) {
	if l == nil || l.terminal == nil || l.attempt == nil {
		return nil, ErrBackendSuperseded
	}
	if err := l.check(); err != nil {
		return nil, errors.Join(err, l.Close())
	}
	t := l.terminal
	attempt := l.attempt
	l.attempt = nil
	err := t.Mount()
	if err == nil {
		if stale := l.check(); stale != nil {
			attempt.Abandon()
			return nil, errors.Join(stale, l.Close())
		}
		l.terminal = nil
		if l.admission.Remember != nil {
			l.admission.Remember()
		}
	} else {
		err = errors.Join(err, l.Close())
		t = nil
	}
	if result, ok := attempt.Ended(l.ctx, core.StageInitialize, err); ok && l.ctx.Err() == nil {
		finish := func() {
			ctx := context.WithoutCancel(l.ctx)
			l.service.RecordOperation(ctx, result)
			if err == nil && l.admission.Persist != nil && l.check() == nil {
				if saveErr := l.admission.Persist(); saveErr != nil && l.service.RecordFailed != nil {
					l.service.RecordFailed(ctx, saveErr)
				}
			}
		}
		if l.run != nil {
			l.run(finish)
		} else {
			go finish()
		}
	}
	return t, err
}
