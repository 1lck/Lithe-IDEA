package pluginservice

import (
	"context"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

// DisplacedPlugin records a plugin turned off by Core when another plugin
// serving the same language became enabled, together with its displacement
// generation observation.
type DisplacedPlugin struct {
	pluginmanager.Displaced
	Observation LifecycleObservation
}

// InstallOutcome reports the result of committing a reviewed plugin archive
// and applying Core's post-install enablement rules.
type InstallOutcome struct {
	Installed   bool
	Enabled     bool
	ApprovalErr error
	CommitErr   error
	EnableErr   error
	CleanupErr  error
	Displaced   []DisplacedPlugin
}

// Uninstall stops what plugin id runs and then removes it, in the order Core
// plans (pluginmanager.Manager.ApplyPhased): every installed version, its
// approvals, the enablement choice and its state directory. server is the
// plugin's language server session, which the window tracks, or nil; the
// plugin's backend is the host's.
//
// The programs stop first, and Uninstall waits for them (bounded): one still
// running could write its state again after the removal, and Windows cannot
// move the directory of a program that runs. stopNative waits for the window's
// other native owners, including other project tabs and peer windows, before
// stopping the language server and backend. A failed stop preserves the package
// and state for retry.
func (s *Service) Uninstall(ctx context.Context, id string, server *LanguageSession, stopNative ...func(context.Context) error) error {
	return s.UninstallWithTicket(ctx, nil, id, server, stopNative...)
}

// UninstallWithTicket executes Uninstall under a caller-reserved LifecycleTicket
// (or reserves one when ticket is nil), holding a cross-process per-plugin lock
// across Phase 1 → stop → Phase 3 while releasing the global package-changes
// lock during native program stop so unrelated plugins run concurrently.
func (s *Service) UninstallWithTicket(ctx context.Context, ticket *LifecycleTicket, id string, server *LanguageSession, stopNative ...func(context.Context) error) (err error) {
	if ticket == nil {
		ticket = s.ReserveLifecycle(id)
	}
	ticket.Suppress()
	defer ticket.Release()
	if err := ticket.Acquire(ctx); err != nil {
		return err
	}
	release := s.holdRuntimeStop(id)
	defer release()
	// A commit already past its cancellation check may finish while stopping.
	// Await it before Core snapshots installed versions for the removal plan.
	if err := s.stopRuntimePreparations(ctx, id); err != nil {
		return err
	}
	finishStaging, err := pluginpkg.ProtectStaging(ctx, s.Root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, finishStaging()) }()
	unlockPlugin, err := s.lockPluginLifecycle(ctx, id)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlockPlugin()) }()
	_, _, err = s.Manager.ApplyPhased(
		ctx,
		core.PluginUninstall,
		id,
		s.lockPackageChanges,
		func() error { return s.stopWithNativePrograms(ctx, id, server, stopNative) },
		func() error {
			return errors.Join(s.Installer.DiscardPending(s.Root, id), s.clearProof(id), plugintrust.NewNativeTrust(s.preferences).Revoke(id),
				s.SetNativeExecution(id, core.NativeExecutionAuto), s.ResumeNative(id))
		},
	)
	duplicate := errors.Is(err, pluginmanager.ErrUnknownPlugin)
	ticket.recordOutcome(false, err == nil || duplicate)
	return err
}

// Disable records that the user turned plugin id off and stops what it runs,
// as Uninstall does, so a disabled plugin keeps no process. Core plans the
// choice before the stop, so nothing starts the plugin again while it stops.
func (s *Service) Disable(ctx context.Context, id string, server *LanguageSession, stopNative ...func(context.Context) error) error {
	return s.DisableWithTicket(ctx, nil, id, server, stopNative...)
}

// DisableWithTicket executes Disable under a caller-reserved LifecycleTicket
// (or reserves one when ticket is nil), holding a cross-process per-plugin lock
// while releasing the global package-changes lock during native program stop.
func (s *Service) DisableWithTicket(ctx context.Context, ticket *LifecycleTicket, id string, server *LanguageSession, stopNative ...func(context.Context) error) (err error) {
	if ticket == nil {
		ticket = s.ReserveLifecycle(id)
	}
	ticket.Suppress()
	defer ticket.Release()
	if err := ticket.Acquire(ctx); err != nil {
		return err
	}
	release := s.holdRuntimeStop(id)
	defer release()
	if err := s.stopRuntimePreparations(ctx, id); err != nil {
		return err
	}
	unlockPlugin, err := s.lockPluginLifecycle(ctx, id)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, unlockPlugin()) }()
	_, _, err = s.Manager.ApplyPhased(
		ctx,
		core.PluginDisable,
		id,
		s.lockPackageChanges,
		func() error { return s.stopWithNativePrograms(ctx, id, server, stopNative) },
		nil,
	)
	ticket.recordOutcome(false, err == nil)
	return err
}

// Enable records that the user turned plugin id on under the per-plugin
// lifecycle transaction lane and returns any plugins displaced by Core.
func (s *Service) Enable(ctx context.Context, id string) ([]DisplacedPlugin, error) {
	return s.EnableWithTicket(ctx, nil, id)
}

// EnableWithTicket executes Enable under a caller-reserved LifecycleTicket.
func (s *Service) EnableWithTicket(ctx context.Context, ticket *LifecycleTicket, id string) (displaced []DisplacedPlugin, err error) {
	if ticket == nil {
		ticket = s.ReserveLifecycle(id)
	}
	defer ticket.Release()
	if err := ticket.Acquire(ctx); err != nil {
		return nil, err
	}
	unlockPlugin, err := s.lockPluginLifecycle(ctx, id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, unlockPlugin()) }()
	outcome, _, err := s.Manager.ApplyPhased(ctx, core.PluginEnable, id, s.lockPackageChanges, nil, nil)
	ticket.recordOutcome(err == nil, err == nil)
	return s.observeDisplacedList(outcome.Displaced), err
}

// CommitInstall commits a reviewed plugin archive and applies Core's
// confirmInstall rules under a single serialized transaction and package lock.
func (s *Service) CommitInstall(ctx context.Context, ticket *LifecycleTicket, plan plugininstall.Plan, preparing func()) (out InstallOutcome) {
	return s.commitInstall(ctx, ticket, plan, preparing, s.BeginRuntimeInstallation)
}

func (s *Service) commitInstall(ctx context.Context, ticket *LifecycleTicket, plan plugininstall.Plan, preparing func(), beginInstall func(context.Context, string) (context.Context, func() error, error)) (out InstallOutcome) {
	if ticket == nil {
		ticket = s.ReserveLifecycle(plan.ID)
	}
	defer ticket.Release()
	defer func() {
		ticket.recordOutcome(out.Installed && out.Enabled && plan.ID != "", out.Installed)
	}()
	if err := ticket.Acquire(ctx); err != nil {
		return InstallOutcome{CommitErr: err}
	}
	work, finish, err := beginInstall(ctx, plan.ID)
	if err != nil {
		return InstallOutcome{CommitErr: err}
	}
	defer func() {
		out.CleanupErr = errors.Join(out.CleanupErr, finish())
	}()
	if err := work.Err(); err != nil {
		out.CommitErr = err
		return out
	}
	if preparing != nil {
		preparing()
	}
	if plan.Root != s.Root || plan.Source == plugintrust.Bundled {
		return InstallOutcome{CommitErr: plugininstall.ErrRequest}
	}
	finishUpdate, err := s.prepareNativeUpdate(work, plan.ID, plan.Version, plan.Staging, plan.ContentDigest, plan.Review)
	if err != nil {
		return InstallOutcome{CommitErr: err}
	}
	out = s.publishInstall(work, plan)
	if out.Installed {
		out.ApprovalErr = errors.Join(out.ApprovalErr, finishUpdate(out.ApprovalErr == nil && out.EnableErr == nil))
	}
	return out
}

// publishInstall runs inside the lifecycle lane and both publication locks.
func (s *Service) publishInstall(work context.Context, plan plugininstall.Plan) (out InstallOutcome) {
	_, err := s.Installer.Commit(plan)
	var approval *plugininstall.ApprovalError
	if err == nil || errors.As(err, &approval) {
		out.Installed = true
		if approval != nil {
			out.ApprovalErr = err
		}
		// Confirming the install is the user choosing to use the plugin, so it
		// works at once; a choice the user already made, such as disabling
		// the plugin before this update, is kept. An enabled plugin turns off
		// the plugins that served one of its languages.
		outcome, enabled, enableErr := s.Manager.ApplyPhased(work, core.PluginConfirmInstall, plan.ID, nil, nil, nil)
		out.EnableErr = enableErr
		out.Enabled = enabled
		out.Displaced = s.observeDisplacedList(outcome.Displaced)
		return out
	}
	out.CommitErr = err
	return out
}

func (s *Service) observeDisplacedList(list []pluginmanager.Displaced) []DisplacedPlugin {
	if len(list) == 0 {
		return nil
	}
	observed := make([]DisplacedPlugin, len(list))
	for i, item := range list {
		observed[i] = DisplacedPlugin{
			Displaced:   item,
			Observation: s.ObserveDisplaced(item.PluginID),
		}
	}
	return observed
}

func (s *Service) stopWithNativePrograms(ctx context.Context, id string, server *LanguageSession, stopNative []func(context.Context) error) error {
	var failures []error
	for _, stop := range stopNative {
		failures = append(failures, stop(ctx))
	}
	failures = append(failures, s.stopPlugin(ctx, id, server))
	return errors.Join(failures...)
}

// StopDisplaced stops what plugin id runs after enabling another plugin turned it
// off (pluginmanager.Displaced): its choice is already recorded, so only the
// programs remain. server is its language server session, or nil.
func (s *Service) StopDisplaced(ctx context.Context, id string, server *LanguageSession, stopNative ...func(context.Context) error) error {
	release := s.holdRuntimeStop(id)
	defer release()
	return s.stopWithNativePrograms(ctx, id, server, stopNative)
}

// StopDisplacedWithTicket executes StopDisplaced under a caller-reserved
// LifecycleTicket so concurrent Enable/Uninstall of the displaced plugin queues
// until its old processes have exited.
func (s *Service) StopDisplacedWithTicket(ctx context.Context, ticket *LifecycleTicket, id string, server *LanguageSession, stopNative ...func(context.Context) error) error {
	if ticket == nil {
		ticket = s.ReserveLifecycle(id)
	}
	defer ticket.Release()
	if err := ticket.Acquire(ctx); err != nil {
		return err
	}
	return s.StopDisplaced(ctx, id, server, stopNative...)
}

// stopPlugin first cancels and awaits preparation/launch work, then stops all
// sessions it could have published before allowing package or state removal.
func (s *Service) stopPlugin(ctx context.Context, id string, server *LanguageSession) error {
	preparationErr := s.stopRuntimePreparations(ctx, id)
	stopObserving := s.toolchainProviders.Invalidate()
	backends := s.Host.detachOwned(id)
	sessions := make(map[*LanguageSession]struct{})
	if server != nil {
		sessions[server] = struct{}{}
	}
	s.lsMu.Lock()
	for session := range s.lsOwned {
		if session.PluginID == id {
			sessions[session] = struct{}{}
		}
	}
	s.lsMu.Unlock()
	failures := []error{preparationErr}
	for session := range sessions {
		failures = append(failures, s.StopLanguageServer(ctx, session))
	}
	stopObserving()
	stopCtx, cancel := context.WithTimeout(ctx, backendStopTimeout)
	defer cancel()
	for _, backend := range backends {
		failures = append(failures, backend.stopAndConfirm(stopCtx))
	}
	return errors.Join(failures...)
}
